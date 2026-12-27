package runtime

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

// TableAccumulator is an incremental Table.Group aggregation state.
// Implementations must not retain the input row unless that is required by
// their own semantics. Add is called once per source row in source order.
type TableAccumulator interface {
	Add(row Value, context *EvaluationContext) error
	Result(context *EvaluationContext) (Value, error)
}

// TableAccumulatorMemory is an optional accounting contract for accumulators
// whose retained state grows while rows are added. The reported value is a
// deterministic estimate in bytes; it must never be negative.
type TableAccumulatorMemory interface {
	RetainedBytes() int64
}

// TableAccumulatorCloser is an optional lifecycle contract for accumulators
// that own resources beyond ordinary Go-managed values. GroupIncremental
// invokes Close exactly once for each accepted accumulator instance, after
// result extraction or on any earlier exit. Implementations should make Close
// idempotent and release only resources owned by that accumulator.
// Factories must return independent, non-nil mutable state for every group
// and aggregation. GroupIncremental rejects repeated pointer, map, channel,
// and unsafe-pointer identities, as well as overlapping slice capacity
// ranges. These checks cannot discover aliases hidden inside struct values
// or function closures; implementations using those forms remain responsible
// for returning independently owned state. Reuse can otherwise cause
// cross-group state sharing and duplicate Close calls.
type TableAccumulatorCloser interface {
	Close() error
}

// IncrementalTableAggregation describes an aggregation that can be updated
// row-by-row. It is an opt-in alternative to TableAggregation, whose function
// receives the complete subgroup table.
type IncrementalTableAggregation struct {
	Name string
	TypeName string
	Type *semantic.Type
	// InputColumns declares the fields consumed by this accumulator.
	// Empty means unknown dependencies; no lineage is fabricated.
	InputColumns []string
	// InitialRetainedBytes is an optional up-front byte reservation for
	// each accumulator created by this aggregation. When positive, it is
	// reserved before NewAccumulator runs. If the accumulator implements
	// TableAccumulatorMemory, its initial RetainedBytes must not exceed
	// this declaration. Zero preserves legacy post-factory accounting.
	InitialRetainedBytes int64
	NewAccumulator func() TableAccumulator
}

// tableAccumulatorSliceAddressRange computes the byte interval exposed by a
// slice's capacity. It deliberately checks both multiplication and addition:
// either can overflow uintptr on 32-bit and 64-bit platforms.
func tableAccumulatorSliceAddressRange(start uintptr, capacity int, elementSize uintptr) (uintptr, uintptr, bool, error) {
	if capacity <= 0 || elementSize == 0 {
		return 0, 0, false, nil
	}
	maxUintptr := ^uintptr(0)
	capacityUint := uintptr(capacity)
	if capacityUint > maxUintptr/elementSize {
		return 0, 0, false, fmt.Errorf("slice capacity range overflows address space")
	}
	span := capacityUint * elementSize
	if span > maxUintptr-start {
		return 0, 0, false, fmt.Errorf("slice capacity range overflows address space")
	}
	return start, start + span, true, nil
}


// tableAccumulatorOwnershipRegistry tracks reference-backed accumulator
// storage for one complete GroupIncremental invocation. It intentionally
// checks only identities that can be established from the dynamic value;
// aliases hidden inside structs and closures remain the implementation's
// responsibility.
type tableAccumulatorOwnershipRegistry struct {
	pointers       map[uintptr]struct{}
	maps           map[uintptr]struct{}
	channels       map[uintptr]struct{}
	unsafePointers map[uintptr]struct{}
	slices         []tableAccumulatorSliceRange
}

type tableAccumulatorSliceRange struct {
	start uintptr
	end   uintptr
}

func newTableAccumulatorOwnershipRegistry() *tableAccumulatorOwnershipRegistry {
	return &tableAccumulatorOwnershipRegistry{
		pointers:       make(map[uintptr]struct{}),
		maps:           make(map[uintptr]struct{}),
		channels:       make(map[uintptr]struct{}),
		unsafePointers: make(map[uintptr]struct{}),
	}
}

// claim records the mutable storage represented by value. A duplicate claim
// is rejected before the caller takes ownership or invokes accumulator code.
func (r *tableAccumulatorOwnershipRegistry) claim(value reflect.Value) error {
	const reused = "factory reused an accumulator instance"
	switch value.Kind() {
	case reflect.Ptr:
		pointer := value.Pointer()
		if _, exists := r.pointers[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		if _, exists := r.unsafePointers[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		r.pointers[pointer] = struct{}{}
	case reflect.Map:
		pointer := value.Pointer()
		if _, exists := r.maps[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		r.maps[pointer] = struct{}{}
	case reflect.Chan:
		pointer := value.Pointer()
		if _, exists := r.channels[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		r.channels[pointer] = struct{}{}
	case reflect.UnsafePointer:
		pointer := uintptr(value.UnsafePointer())
		if _, exists := r.unsafePointers[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		if _, exists := r.pointers[pointer]; exists {
			return fmt.Errorf("%s", reused)
		}
		r.unsafePointers[pointer] = struct{}{}
	case reflect.Slice:
		if value.Cap() == 0 || value.Type().Elem().Size() == 0 {
			return nil
		}
		start, end, hasRange, err := tableAccumulatorSliceAddressRange(
			value.Pointer(), value.Cap(), value.Type().Elem().Size(),
		)
		if err != nil {
			return fmt.Errorf("accumulator slice range: %w", err)
		}
		if !hasRange {
			return nil
		}
		for _, existing := range r.slices {
			if start < existing.end && existing.start < end {
				return fmt.Errorf("%s", reused)
			}
		}
		r.slices = append(r.slices, tableAccumulatorSliceRange{start: start, end: end})
	}
	return nil
}

// GroupIncremental groups a table while retaining only group keys and
// accumulator states. Unlike Group, it never materializes subgroup row tables.
// The source is consumed once; global groups preserve first-seen key order and
// local groups preserve contiguous-run semantics.
func (t *Table) GroupIncremental(context *EvaluationContext, keys []string, aggregations []IncrementalTableAggregation, kind GroupKind) (*Table, error) {
	result, _, err := t.GroupIncrementalWithStats(context, keys, aggregations, kind)
	return result, err
}

// GroupIncrementalWithStats runs incremental grouping and returns operator
// counters for this execution. Byte fields are deterministic budget estimates,
// not process heap measurements.
func (t *Table) GroupIncrementalWithStats(context *EvaluationContext, keys []string, aggregations []IncrementalTableAggregation, kind GroupKind) (*Table, TableOperatorStats, error) {
	stats := newTableExecutionStats()
	result, err := t.groupIncrementalWithStats(context, keys, aggregations, kind, stats)
	return result, stats.Snapshot().Operators["GroupIncremental"], err
}

func (t *Table) groupIncrementalWithStats(context *EvaluationContext, keys []string, aggregations []IncrementalTableAggregation, kind GroupKind, stats *TableExecutionStats) (result *Table, resultErr error) {
	started := time.Now()
	defer func() { stats.addOperatorElapsed("GroupIncremental", time.Since(started)) }()

	if t == nil { return nil, fmt.Errorf("nil table") }
	if context == nil { context = NewEvaluationContext() }
	workingSet := newTableWorkingSet(context)
	defer func() {
		if releaseErr := workingSet.Release(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.GroupIncremental working-set release: %w", releaseErr))
			result = nil
		}
	}()
	createdAccumulators := make([]TableAccumulator, 0)
	ownership := newTableAccumulatorOwnershipRegistry()
	closeAccumulators := func() error {
		owned := createdAccumulators
		createdAccumulators = nil
		var cleanupErr error
		for i := len(owned)-1; i >= 0; i-- {
			closer, ok := owned[i].(TableAccumulatorCloser)
			if !ok {
				continue
			}
			if closeErr := invokeTableAccumulatorClose(closer); closeErr != nil {
				cleanupErr = errors.Join(cleanupErr, fmt.Errorf("Table.GroupIncremental accumulator close: %w", closeErr))
			}
			if cancelErr := context.HostContext().Err(); cancelErr != nil && !errors.Is(cleanupErr, cancelErr) {
				cleanupErr = errors.Join(cleanupErr, cancelErr)
			}
		}
		return cleanupErr
	}
	defer func() {
		if cleanupErr := closeAccumulators(); cleanupErr != nil {
			resultErr = errors.Join(resultErr, cleanupErr)
			result = nil
		}
	}()
	if len(keys) == 0 { return nil, fmt.Errorf("Table.GroupIncremental requires at least one key column") }
	if kind != GroupKindGlobal && kind != GroupKindLocal { return nil, fmt.Errorf("unsupported group kind %d", kind) }

	keyIndexes := make([]int, len(keys))
	seen := make(map[string]struct{}, len(keys)+len(aggregations))
	for i, key := range keys {
		keyIndexes[i] = tableColumnIndex(t.columns, key)
		if keyIndexes[i] < 0 { return nil, fmt.Errorf("unknown group key column %q", key) }
		if _, exists := seen[key]; exists { return nil, fmt.Errorf("duplicate group key column %q", key) }
		seen[key] = struct{}{}
	}
	for _, aggregation := range aggregations {
		if aggregation.Name == "" { return nil, fmt.Errorf("group aggregation name must not be empty") }
		if _, exists := seen[aggregation.Name]; exists { return nil, fmt.Errorf("duplicate group output column %q", aggregation.Name) }
		if aggregation.NewAccumulator == nil { return nil, fmt.Errorf("group aggregation %q has no accumulator factory", aggregation.Name) }
		if aggregation.InitialRetainedBytes < 0 { return nil, fmt.Errorf("group aggregation %q has negative initial retained-byte declaration", aggregation.Name) }
		if err := validateAggregationInputColumns(t.columns, aggregation.Name, aggregation.InputColumns); err != nil { return nil, err }
		seen[aggregation.Name] = struct{}{}
	}

	type groupState struct {
		keys []Value
		accumulators []TableAccumulator
		accountedAccumulatorBytes []int64
	}
	groups := make([]groupState, 0)
	buckets := make(map[string][]int)
	// Composite keys cannot be encoded by tableValuesKey. Keep only those
	// groups in a separate fallback list so one composite key does not disable
	// hash lookup for every scalar key in the input.
	unhashableGroups := make([]int, 0)
	if kind == GroupKindGlobal {
		if err := workingSet.Reserve(tableHashIndexBaseBytes); err != nil { return nil, err }
		stats.addOperator("GroupIncremental", TableOperatorStats{GroupHashIndexBytes:uint64(tableHashIndexBaseBytes)})
	}

	iterator, err := t.Iterate()
	if err != nil { return nil, err }
	// The source iterator owns published input-row reservations in the same
	// evaluation context. Close it before accumulator callbacks: a callback
	// may cancel the host context, and cleanup must not be delayed until then.
	sourceIteratorClosed := false
	closeSourceIterator := func() error {
		if sourceIteratorClosed { return nil }
		closeErr := invokeTableIteratorClose(iterator)
		pending, stateErr := retainTableIteratorAfterCloseFailure(iterator, closeErr)
		if !pending && stateErr == nil { sourceIteratorClosed = true }
		return joinTableIteratorCloseErrors(closeErr, stateErr)
	}
	defer func() {
		if closeErr := closeSourceIterator(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table.GroupIncremental source iterator close: %w", closeErr))
			// A table is not a successful result when its source failed to
			// release resources. Do not return a usable-looking partial result.
			result = nil
		}
		if cancelErr := context.HostContext().Err(); cancelErr != nil && !errors.Is(resultErr, cancelErr) {
			resultErr = errors.Join(resultErr, cancelErr)
			result = nil
		}
	}()
	var sourceIterationCloseErr error
	for rowIndex := 0; ; rowIndex++ {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		var row Value
		var ok bool
		var nextErr error
		if validating, isValidating := iterator.(*validatingTableIterator); isValidating {
			// GroupIncremental charges published group rows, not each source
			// row it scans. Keep schema normalization and byte reservations,
			// but do not spend the caller's output-row budget on hidden input.
			row, ok, nextErr = validating.nextUnbudgeted(context)
		} else {
			row, ok, nextErr = iterator.Next(context)
		}
		if nextErr != nil {
			// EOF may be joined with a source Close diagnostic by a validating
			// iterator. Some wrappers return only the Close diagnostic after
			// their Next-owned EOF cleanup, so use the explicit Close-attempt
			// marker plus the absence of a stable source/read error to recognize
			// that boundary. Result callbacks must still run before cleanup errors
			// are joined into the final operator error.
			closeAttempted := hasTableIteratorCloseAttempted(iterator)
			stableSourceErr := tableIteratorStableTerminalError(iterator)
			completedCloseErr := tableIteratorCompletedCloseDiagnostic(iterator)
			if (errors.Is(nextErr, io.EOF) && nextErr != io.EOF) ||
				(closeAttempted &&
					(stableSourceErr == nil || errors.Is(stableSourceErr, io.EOF) ||
						sameTableIteratorCloseCauses(nextErr, completedCloseErr)) &&
					!errors.Is(nextErr, io.EOF)) {
				sourceIterationCloseErr = nextErr
				break
			}
			// Preserve non-EOF source failures and recovered Close panics.
			if isTableIteratorClosePanic(nextErr) {
				return nil, fmt.Errorf("Table.GroupIncremental source iterator close: %w", nextErr)
			}
			return nil, nextErr
		}
		// A source may cancel the consumer while returning either a row or EOF.
		// This eager operator aborts the invocation rather than publishing a
		// partial result; check immediately after the source callback boundary.
		if err := context.HostContext().Err(); err != nil { return nil, err }
		if !ok { break }
		stats.addOperator("GroupIncremental", TableOperatorStats{RowsIn:1, GroupRows:1})

		// Materialize the key before reserving its vector. A global hash hit
		// proves equality from the canonical scalar encoding, so repeated rows
		// need no second candidate-vector reservation. New groups and paths
		// that require semantic comparison still reserve the vector below.
		keyVectorBytes := int64(len(keys)) * 24
		keyVectorReserved := false
		values := make([]Value, len(keys))
		for i, key := range keys {
			value, found, fieldErr := row.FieldWithContext(key, context)
			if fieldErr != nil { return nil, fieldErr }
			if !found { return nil, fmt.Errorf("group row %d missing key %q", rowIndex, key) }
			values[i] = value
		}

		match := -1
		var encoded string
		canHash := false
		if kind == GroupKindGlobal {
			encoded, canHash, err = tableValuesKey(values)
			if err != nil { return nil, err }
			if canHash {
				// The scalar key encoding is canonical and unambiguous for every
				// supported hashable value. An exact directory hit is therefore
				// already an equality proof; re-running structural value equality
				// or reserving a second key vector would waste work/budget for
				// every repeated source row.
				if candidates := buckets[encoded]; len(candidates) > 0 {
					match = candidates[0]
				} else {
					if err := workingSet.ReserveItems(len(keys), 24); err != nil { return nil, err }
					keyVectorReserved = true
				}
			} else {
				// Composite/unhashable keys still require semantic equality.
				if err := workingSet.ReserveItems(len(keys), 24); err != nil { return nil, err }
				keyVectorReserved = true
				for _, candidate := range unhashableGroups {
					equal, compareErr := tableGroupKeysEqual(values, groups[candidate].keys, Value{}, context)
					if compareErr != nil { return nil, compareErr }
					if equal { match = candidate; break }
				}
			}
		}
		if kind == GroupKindLocal {
			if err := workingSet.ReserveItems(len(keys), 24); err != nil { return nil, err }
			keyVectorReserved = true
		}
		if kind == GroupKindLocal && len(groups) > 0 {
			last := len(groups)-1
			equal, compareErr := tableGroupKeysEqual(values, groups[last].keys, Value{}, context)
			if compareErr != nil { return nil, compareErr }
			if equal { match = last }
		}


		newGroupCreated := false
		if match < 0 {
			descriptorBytes, descriptorErr := incrementalGroupDescriptorBytes(len(values), len(aggregations))
			if descriptorErr != nil { return nil, descriptorErr }
			nextGroupCapacity, groupSlackBytes := tableSliceGrowthSlack(cap(groups), len(groups)+1, tableGroupStateSlotBytes)
			groupChargeBytes, chargeErr := addIncrementalGroupReservationBytes(descriptorBytes, tableGroupStateSlotBytes)
			if chargeErr != nil { return nil, chargeErr }
			groupChargeBytes, chargeErr = addIncrementalGroupReservationBytes(groupChargeBytes, groupSlackBytes)
			if chargeErr != nil { return nil, chargeErr }
			// Ownership identity maps/ranges and the cleanup-owner slice retain
			// one entry per accumulator for the lifetime of this invocation.
			// Charge that metadata with accumulator-owned state rather than the
			// group descriptor so GroupRetainedBytes remains the group-state
			// estimate and GroupAccumulatorBytes includes its ownership ledger.
			ownershipBytes, ownershipErr := incrementalAccumulatorOwnershipBytes(len(aggregations))
			if ownershipErr != nil { return nil, ownershipErr }

			// Pre-compute every slice reservation needed by this group. The
			// group descriptor and its hash-index entry are admitted as one
			// budget transaction before either retained structure is mutated.
			var hashChargeBytes int64
			var nextBucketCapacity int
			var slack int64
			var bucket []int
			if kind == GroupKindGlobal {
				if canHash {
					bucket = buckets[encoded]
					if _, exists := buckets[encoded]; !exists { hashChargeBytes, chargeErr = addIncrementalGroupReservationBytes(hashChargeBytes, tableHashIndexKeyEntryBytes(encoded)); if chargeErr != nil { return nil, chargeErr } }
					nextBucketCapacity, slack = tableSliceGrowthSlack(cap(bucket), len(bucket)+1, tableHashIndexRowSlotBytes)
					slotCharge, slotErr := addIncrementalGroupReservationBytes(tableHashIndexRowSlotBytes, slack)
					if slotErr != nil { return nil, slotErr }
					hashChargeBytes, chargeErr = addIncrementalGroupReservationBytes(hashChargeBytes, slotCharge)
					if chargeErr != nil { return nil, chargeErr }
				} else {
					nextBucketCapacity, slack = tableSliceGrowthSlack(cap(unhashableGroups), len(unhashableGroups)+1, tableHashIndexRowSlotBytes)
					hashChargeBytes, chargeErr = addIncrementalGroupReservationBytes(tableHashIndexRowSlotBytes, slack)
					if chargeErr != nil { return nil, chargeErr }
				}
			}
			state := groupState{keys: values, accumulators: make([]TableAccumulator, len(aggregations)), accountedAccumulatorBytes: make([]int64, len(aggregations))}
			var declaredInitialBytes int64
			maxInt64 := int64(^uint64(0) >> 1)
			for i, aggregation := range aggregations {
				declared := aggregation.InitialRetainedBytes
				if declared > maxInt64-declaredInitialBytes { return nil, fmt.Errorf("incremental group accumulator reservation overflow") }
				declaredInitialBytes += declared
				state.accountedAccumulatorBytes[i] = declared
			}
			// Declared initial state is admitted before any factory can allocate
			// it. Group descriptor, index entry, and all declared accumulator
			// reservations are one atomic budget transaction.
			// The key vector is already charged. Transfer that reservation into
			// the new group's descriptor and reserve the remaining descriptor,
			// index, and accumulator state as one transaction.
			if groupChargeBytes < keyVectorBytes { return nil, fmt.Errorf("incremental group key-vector reservation accounting underflow") }
			accumulatorChargeBytes, chargeErr := addIncrementalGroupReservationBytes(ownershipBytes, declaredInitialBytes)
			if chargeErr != nil { return nil, chargeErr }
			if err := reserveIncrementalGroupWorkingSet(workingSet, stats, groupChargeBytes-keyVectorBytes, hashChargeBytes, accumulatorChargeBytes, declaredInitialBytes); err != nil { return nil, err }
			match = len(groups)
			if len(groups) == cap(groups) {
				grown := make([]groupState, len(groups), nextGroupCapacity)
				copy(grown, groups)
				groups = grown
			}
			groups = append(groups, state)
			newGroupCreated = true
			stats.addOperator("GroupIncremental", TableOperatorStats{GroupRetainedBytes:uint64(keyVectorBytes)})
			groupAccumulatorStart := len(createdAccumulators)
			applyFirstRow := func(limit int) error {
				for i := 0; i < limit; i++ {
					aggregation := aggregations[i]
					// Read from the ownership ledger, not the group slot that may
					// already contain the rejected alias. This makes the accepted
					// prefix explicit on the partial-factory error path.
					accumulator := createdAccumulators[groupAccumulatorStart+i]
					if addErr := invokeTableAccumulatorAdd(accumulator, row, context); addErr != nil {
					return fmt.Errorf("Table.GroupIncremental row %d aggregation %q: %w", rowIndex, aggregation.Name, addErr)
				}
				stats.addOperator("GroupIncremental", TableOperatorStats{AccumulatorAdds: 1})
				if cancelErr := context.HostContext().Err(); cancelErr != nil {
					return cancelErr
				}
				if memory, ok := accumulator.(TableAccumulatorMemory); ok {
					retained, memoryErr := invokeTableAccumulatorRetainedBytes(memory)
					if memoryErr != nil {
						return fmt.Errorf("Table.GroupIncremental aggregation %q retained-byte callback after Add: %w", aggregation.Name, memoryErr)
					}
					if cancelErr := context.HostContext().Err(); cancelErr != nil {
						return cancelErr
					}
					if retained < 0 {
						return fmt.Errorf("Table.GroupIncremental aggregation %q reported negative retained bytes after Add", aggregation.Name)
					}
					if aggregation.InitialRetainedBytes > 0 {
						if retained > aggregation.InitialRetainedBytes {
							return fmt.Errorf("Table.GroupIncremental aggregation %q retained bytes %d exceed declared reservation %d after Add", aggregation.Name, retained, aggregation.InitialRetainedBytes)
						}
					} else {
						previous := groups[match].accountedAccumulatorBytes[i]
						if retained > previous {
							delta := retained - previous
							if reserveErr := workingSet.Reserve(delta); reserveErr != nil {
								return reserveErr
							}
							stats.addOperator("GroupIncremental", TableOperatorStats{GroupAccumulatorBytes: uint64(delta)})
							groups[match].accountedAccumulatorBytes[i] = retained
						} else if retained < previous {
							delta := previous - retained
							if releaseErr := workingSet.ReleaseBytes(delta); releaseErr != nil {
								return fmt.Errorf("Table.GroupIncremental aggregation %q release retained bytes after Add: %w", aggregation.Name, releaseErr)
							}
							groups[match].accountedAccumulatorBytes[i] = retained
						}
					}
				}
				}
				return nil
			}
			for i, aggregation := range aggregations {
				groups[match].accumulators[i], err = invokeTableAccumulatorFactory(aggregation.NewAccumulator)
				if err != nil {
					return nil, fmt.Errorf("group aggregation %q factory: %w", aggregation.Name, err)
				}
				if groups[match].accumulators[i] == nil {
					return nil, fmt.Errorf("group aggregation %q factory returned nil", aggregation.Name)
				}
				// Pointer accumulators represent owned mutable resources. A
				// factory must return a fresh instance for every group/output;
				// accepting an alias would mix group state and close it twice.
				accumulatorValue := reflect.ValueOf(groups[match].accumulators[i])
				switch accumulatorValue.Kind() {
				case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice, reflect.UnsafePointer:
					if accumulatorValue.IsNil() {
						return nil, fmt.Errorf("group aggregation %q factory returned a typed nil accumulator", aggregation.Name)
					}
				}
				if ownershipErr := ownership.claim(accumulatorValue); ownershipErr != nil {
					// Alias rejection is discovered only after this factory has
					// returned. Preserve the established partial-factory contract:
					// already accepted aggregations receive the first row, while a
					// factory panic (which has no returned alias) still runs none.
					addErr := applyFirstRow(i)
					return nil, errors.Join(
						fmt.Errorf("group aggregation %q factory: %w", aggregation.Name, ownershipErr),
						addErr,
					)
				}
				createdAccumulators = append(createdAccumulators, groups[match].accumulators[i])
				// Reconcile the factory's initial state before Add. Besides
				// validating declared initial bytes, this creates a cancellation
				// boundary between factory setup and the first row mutation.
				if cancelErr := context.HostContext().Err(); cancelErr != nil {
					return nil, cancelErr
				}
				if memory, ok := groups[match].accumulators[i].(TableAccumulatorMemory); ok {
					retained, memoryErr := invokeTableAccumulatorRetainedBytes(memory)
					if memoryErr != nil {
						return nil, fmt.Errorf("Table.GroupIncremental aggregation %q retained-byte callback before Add: %w", aggregation.Name, memoryErr)
					}
					if cancelErr := context.HostContext().Err(); cancelErr != nil {
						return nil, cancelErr
					}
					if retained < 0 {
						return nil, fmt.Errorf("Table.GroupIncremental aggregation %q reported negative retained bytes before Add", aggregation.Name)
					}
					if aggregation.InitialRetainedBytes > 0 {
						if retained > aggregation.InitialRetainedBytes {
							return nil, fmt.Errorf("Table.GroupIncremental aggregation %q initial retained bytes %d exceed declared reservation %d", aggregation.Name, retained, aggregation.InitialRetainedBytes)
						}
					} else if retained > 0 {
						if reserveErr := workingSet.Reserve(retained); reserveErr != nil {
							return nil, reserveErr
						}
						stats.addOperator("GroupIncremental", TableOperatorStats{GroupAccumulatorBytes: uint64(retained)})
						groups[match].accountedAccumulatorBytes[i] = retained
					}
				}
				
			}

			if addErr := applyFirstRow(len(aggregations)); addErr != nil { return nil, addErr }

			if kind == GroupKindGlobal {
				if canHash {
					if len(bucket) == cap(bucket) {
						grown := make([]int, len(bucket), nextBucketCapacity)
						copy(grown, bucket)
						bucket = grown
					}
					buckets[encoded] = append(bucket, match)
				} else {
					if len(unhashableGroups) == cap(unhashableGroups) {
						grown := make([]int, len(unhashableGroups), nextBucketCapacity)
						copy(grown, unhashableGroups)
						unhashableGroups = grown
					}
					unhashableGroups = append(unhashableGroups, match)
				}
			}
			stats.addOperator("GroupIncremental", TableOperatorStats{Groups: 1})
		} else if keyVectorReserved {
			// Existing groups already own their key vectors; refund a candidate
			// vector only on paths that needed to reserve one for comparison.
			if err := workingSet.ReleaseBytes(keyVectorBytes); err != nil {
				return nil, fmt.Errorf("Table.GroupIncremental row %d key-vector release: %w", rowIndex, err)
			}
		}

		if !newGroupCreated {
			for i, aggregation := range aggregations {
				if err := context.HostContext().Err(); err != nil { return nil, err }
			accumulator := groups[match].accumulators[i]
			if addErr := invokeTableAccumulatorAdd(accumulator, row, context); addErr != nil {
				return nil, fmt.Errorf("Table.GroupIncremental row %d aggregation %q: %w", rowIndex, aggregation.Name, addErr)
			}
			stats.addOperator("GroupIncremental", TableOperatorStats{AccumulatorAdds:1})
			// Add may complete its state mutation and cancel the host context.
			// Since GroupIncremental is eager and non-resumable, abort and close
			// all invocation-owned accumulators instead of continuing silently.
			if err := context.HostContext().Err(); err != nil { return nil, err }
			if memory, ok := accumulator.(TableAccumulatorMemory); ok {
				retained, memoryErr := invokeTableAccumulatorRetainedBytes(memory)
				if memoryErr != nil { return nil, fmt.Errorf("Table.GroupIncremental aggregation %q retained-byte callback: %w", aggregation.Name, memoryErr) }
				if cancelErr := context.HostContext().Err(); cancelErr != nil { return nil, cancelErr }
				if retained < 0 { return nil, fmt.Errorf("Table.GroupIncremental aggregation %q reported negative retained bytes", aggregation.Name) }
				previous := groups[match].accountedAccumulatorBytes[i]
				if retained > previous {
					delta := retained-previous
					if err := workingSet.Reserve(delta); err != nil { return nil, err }
					stats.addOperator("GroupIncremental", TableOperatorStats{GroupAccumulatorBytes:uint64(delta)})
					groups[match].accountedAccumulatorBytes[i] = retained
				} else if retained < previous {
					delta := previous-retained
					if err := workingSet.ReleaseBytes(delta); err != nil {
						return nil, fmt.Errorf("Table.GroupIncremental aggregation %q release retained bytes: %w", aggregation.Name, err)
					}
					groups[match].accountedAccumulatorBytes[i] = retained
				}
			}
		}
	}
	}

	columns := make([]TableColumn, 0, len(keys)+len(aggregations))
	for i := range keys { columns = append(columns, t.columns[keyIndexes[i]]) }
	for _, aggregation := range aggregations { columns = append(columns, aggregationResultColumn(aggregation.Name, aggregation.TypeName, aggregation.Type)) }
	rows := make([]Value, 0, len(groups))
	var aggregationResultCause error
aggregationResults:
	for groupIndex, group := range groups {
		if err := context.HostContext().Err(); err != nil { return nil, err }
		fields := make([]RecordField, 0, len(columns))
		for i, key := range keys { fields = append(fields, RecordField{Name: key, Value: group.keys[i]}) }
		for i, aggregation := range aggregations {
			value, aggregationErr := invokeTableAccumulatorResult(group.accumulators[i], context)
			stats.addOperator("GroupIncremental", TableOperatorStats{AggregationCalls:1})
			if aggregationErr != nil {
				aggregationResultCause = errors.Join(
					aggregationResultCause,
					fmt.Errorf("Table.GroupIncremental group %d aggregation %q: %w", groupIndex, aggregation.Name, aggregationErr),
				)
			}
			// Result can finish successfully while canceling the host context.
			// Do not publish its value (or invoke later results) in that turn.
			if err := context.HostContext().Err(); err != nil { return nil, err }
			// Result may release or grow accumulator-owned state. Reconcile its
			// retained-byte estimate before invoking the next accumulator so
			// later results observe the correct working-set budget.
			if memory, ok := group.accumulators[i].(TableAccumulatorMemory); ok {
				retained, memoryErr := invokeTableAccumulatorRetainedBytes(memory)
				if memoryErr != nil {
					if aggregationErr != nil { return nil, errors.Join(fmt.Errorf("Table.GroupIncremental group %d aggregation %q: %w", groupIndex, aggregation.Name, aggregationErr), memoryErr) }
					return nil, fmt.Errorf("Table.GroupIncremental aggregation %q retained-byte callback after Result: %w", aggregation.Name, memoryErr)
				}
				if cancelErr := context.HostContext().Err(); cancelErr != nil { return nil, cancelErr }
				if retained < 0 {
					memoryErr := fmt.Errorf("Table.GroupIncremental aggregation %q reported negative retained bytes after Result", aggregation.Name)
					if aggregationErr != nil { return nil, errors.Join(fmt.Errorf("Table.GroupIncremental group %d aggregation %q: %w", groupIndex, aggregation.Name, aggregationErr), memoryErr) }
					return nil, memoryErr
				}
				previous := group.accountedAccumulatorBytes[i]
				if retained > previous {
					delta := retained - previous
					if reserveErr := workingSet.Reserve(delta); reserveErr != nil {
						if aggregationErr != nil { return nil, errors.Join(fmt.Errorf("Table.GroupIncremental group %d aggregation %q: %w", groupIndex, aggregation.Name, aggregationErr), reserveErr) }
						return nil, fmt.Errorf("Table.GroupIncremental aggregation %q reserve retained bytes after Result: %w", aggregation.Name, reserveErr)
					}
					stats.addOperator("GroupIncremental", TableOperatorStats{GroupAccumulatorBytes:uint64(delta)})
					group.accountedAccumulatorBytes[i] = retained
				} else if retained < previous {
					delta := previous - retained
					if releaseErr := workingSet.ReleaseBytes(delta); releaseErr != nil {
						if aggregationErr != nil { return nil, errors.Join(fmt.Errorf("Table.GroupIncremental group %d aggregation %q: %w", groupIndex, aggregation.Name, aggregationErr), releaseErr) }
						return nil, fmt.Errorf("Table.GroupIncremental aggregation %q release retained bytes after Result: %w", aggregation.Name, releaseErr)
					}
					group.accountedAccumulatorBytes[i] = retained
				}
			}
			if aggregationErr != nil {
				break aggregationResults
			}
			if !value.IsValid() { return nil, fmt.Errorf("Table.GroupIncremental group %d aggregation %q returned an invalid value", groupIndex, aggregation.Name) }
			fields = append(fields, RecordField{Name: aggregation.Name, Value: value})
		}
		record, recordErr := RecordValue(fields...)
		if recordErr != nil { return nil, recordErr }
		if err := context.consumeRows(1); err != nil { return nil, err }
		rows = append(rows, record)
		stats.addOperator("GroupIncremental", TableOperatorStats{RowsOut:1})
	}
	// Finish every temporary owner before constructing the materialized
	// result. Keeping the output reservation out of the working-set cleanup
	// boundary makes its retained charge independent of temporary refunds.
	// Source Close runs first because it owns published input rows; then the
	// temporary Group reservation is refunded before user accumulator callbacks.
	sourceCloseErr := joinTableIteratorCloseErrors(sourceIterationCloseErr, closeSourceIterator())
	if sourceCloseErr != nil {
		sourceCloseErr = fmt.Errorf("Table.GroupIncremental source iterator close: %w", sourceCloseErr)
	}
	// Close user accumulators before refunding the working set: Close may
	// release or otherwise affect resources charged to the same evaluation
	// context, and the final refund must observe those callback effects.
	accumulatorErr := closeAccumulators()
	workingSetErr := workingSet.Release()
	if cleanupErr := errors.Join(resultErr, aggregationResultCause, sourceCloseErr, accumulatorErr, workingSetErr); cleanupErr != nil {
		return nil, fmt.Errorf("Table.GroupIncremental finalize: %w", cleanupErr)
	}
	// GroupIncremental is eager: source rows are hidden input, while each
	// materialized group row is part of the caller-visible result budget.
	// Charge at the publication boundary after temporary working state has
	// been released, so failed output admission cannot leak Group reservations.
	for range rows {
		if resultErr = context.consumeRows(1); resultErr != nil {
			return nil, resultErr
		}
	}
	result, resultErr = newTableWithContext(columns, rows, context)
	if resultErr != nil { return nil, resultErr }
	result.planOperation = "GroupIncremental"
	result.planDetails = fmt.Sprintf("kind=%s, keys=[%s], aggregations=%d", groupKindName(kind), strings.Join(keys, ","), len(aggregations))
	result.planSources = []*Table{t}
	for _, key := range keys {
		result.columnLineage = append(result.columnLineage, ColumnLineage{OutputName:key, SourceName:key, SourceOperation:"GroupIncremental"})
	}
	for _, aggregation := range aggregations {
		if len(aggregation.InputColumns) == 0 { continue }
		result.columnLineage = append(result.columnLineage, ColumnLineage{
			OutputName:aggregation.Name, SourceOperation:"GroupIncremental",
			SourceColumns:append([]string(nil), aggregation.InputColumns...),
		})
	}
	return result, nil
}


// incrementalAccumulatorOwnershipBytes estimates the retained bookkeeping
// for one accepted accumulator: identity-index storage plus its cleanup slot.
// The estimate is deliberately conservative and deterministic; it is charged
// before factories run so a tight working-set limit cannot be bypassed by
// creating ownership metadata after admission.
func incrementalAccumulatorOwnershipBytes(accumulatorCount int) (int64, error) {
	if accumulatorCount < 0 {
		return 0, fmt.Errorf("negative accumulator ownership count")
	}
	const bytesPerAccumulator = int64(64)
	if int64(accumulatorCount) > int64(^uint64(0)>>1)/bytesPerAccumulator {
		return 0, fmt.Errorf("incremental accumulator ownership size overflow")
	}
	return int64(accumulatorCount) * bytesPerAccumulator, nil
}

func incrementalGroupDescriptorBytes(keyCount, aggregationCount int) (int64, error) {
	if keyCount < 0 || aggregationCount < 0 {
		return 0, fmt.Errorf("negative incremental group descriptor dimensions")
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	keys := int64(keyCount)
	aggregations := int64(aggregationCount)
	if keys > (maxInt64-64)/24 {
		return 0, fmt.Errorf("incremental group descriptor size overflow")
	}
	bytes := int64(64) + keys*24
	if aggregations > (maxInt64-bytes)/64 {
		return 0, fmt.Errorf("incremental group descriptor size overflow")
	}
	return bytes + aggregations*64, nil
}

func addIncrementalGroupReservationBytes(left, right int64) (int64, error) {
	const maxInt64 = int64(^uint64(0) >> 1)
	if left < 0 || right < 0 || left > maxInt64-right {
		return 0, fmt.Errorf("incremental group reservation size overflow")
	}
	return left + right, nil
}

func reserveIncrementalGroupWorkingSet(workingSet *tableWorkingSet, stats *TableExecutionStats, groupBytes, indexBytes, accumulatorBytes, reportedAccumulatorBytes int64) error {
	if groupBytes < 0 || indexBytes < 0 || accumulatorBytes < 0 || reportedAccumulatorBytes < 0 || reportedAccumulatorBytes > accumulatorBytes {
		return fmt.Errorf("invalid incremental group reservation metrics: group=%d index=%d accumulator=%d reported-accumulator=%d", groupBytes, indexBytes, accumulatorBytes, reportedAccumulatorBytes)
	}
	maxInt64 := int64(^uint64(0) >> 1)
	if groupBytes > maxInt64-indexBytes || groupBytes+indexBytes > maxInt64-accumulatorBytes {
		return fmt.Errorf("incremental group reservation overflow")
	}
	total := groupBytes + indexBytes + accumulatorBytes
	if err := workingSet.Reserve(total); err != nil {
		return err
	}
	if stats != nil && total > 0 {
		stats.addOperator("GroupIncremental", TableOperatorStats{
			GroupRetainedBytes: uint64(groupBytes),
			GroupHashIndexBytes: uint64(indexBytes),
			GroupAccumulatorBytes: uint64(reportedAccumulatorBytes),
		})
	}
	return nil
}


 
// invokeTableAccumulatorFactory converts a factory panic into an ordinary
// evaluation failure so GroupIncremental's deferred ownership cleanup runs.
func invokeTableAccumulatorFactory(factory func() TableAccumulator) (accumulator TableAccumulator, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			accumulator = nil
			err = fmt.Errorf("factory panicked: %v", recovered)
		}
	}()
	accumulator = factory()
	return accumulator, nil
}

 
// invokeTableAccumulatorClose isolates a cleanup callback panic so remaining
// invocation-owned accumulators are still closed and working-set release runs.
func invokeTableAccumulatorClose(closer TableAccumulatorCloser) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("Close panicked: %v", recovered)
		}
	}()
	return closer.Close()
}


// invokeTableAccumulatorAdd converts an Add callback panic into an evaluation
// error. The caller owns the accumulator and its deferred cleanup remains active.
func invokeTableAccumulatorAdd(accumulator TableAccumulator, row Value, context *EvaluationContext) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("Add panicked: %v", recovered)
		}
	}()
	return accumulator.Add(row, context)
}

// invokeTableAccumulatorResult isolates Result callback panics while preserving
// the ordinary error-return contract used by GroupIncremental.
func invokeTableAccumulatorResult(accumulator TableAccumulator, context *EvaluationContext) (value Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			err = fmt.Errorf("Result panicked: %v", recovered)
		}
	}()
	return accumulator.Result(context)
}

// invokeTableAccumulatorRetainedBytes protects the optional accounting
// callback: a panic must abort the operator rather than bypass owned cleanup.
func invokeTableAccumulatorRetainedBytes(memory TableAccumulatorMemory) (retained int64, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			retained = 0
			err = fmt.Errorf("RetainedBytes panicked: %v", recovered)
		}
	}()
	return memory.RetainedBytes(), nil
}
