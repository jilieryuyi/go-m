package runtime

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// P7-913 uses fixed seeds so randomized pipeline coverage is reproducible.
func TestRandomizedFusedFilterProjectDistinctMatchesComposedReference(t *testing.T) {
	for seed := int64(0); seed < 48; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			count := random.Intn(49)
			input := make([]Value, count)
			for i := range input {
				input[i] = retryTestRowWithKeep(int64(random.Intn(9)), random.Intn(2) == 1)
			}

			fusedCalls, composedCalls := 0, 0
			newPredicate := func(calls *int) Value {
				return retryTestFunction("randomized-keep", func(args []Value) (Value, error) {
					*calls++
					keep, found := args[0].Field("keep")
					if !found { return Value{}, ErrTypeMismatch }
					return keep, nil
				})
			}
			fused := &filterThenProjectDistinctTableIterator{
				inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
				predicates: []Value{newPredicate(&fusedCalls)},
				indexes: []int{0},
				names: []string{"id"},
				distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
			}
			filtered := &filterTableIterator{
				inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
				predicate: newPredicate(&composedCalls),
			}
			projected := &transformTableIterator{
				inner: filtered,
				label: "Table.SelectColumns",
				transform: func(row Value, _ *EvaluationContext) (Value, error) {
					id, found := row.Field("id")
					if !found { return Value{}, ErrTypeMismatch }
					return RecordValue(RecordField{Name: "id", Value: id})
				},
			}
			composed := &distinctTableIterator{
				inner: projected,
				keyNames: []string{"id"},
				seen: make(map[string]struct{}),
			}

			fusedRows := collectTableIteratorRows(t, fused)
			composedRows := collectTableIteratorRows(t, composed)
			if !reflect.DeepEqual(fusedRows, composedRows) {
				t.Fatalf("fused differs from composed: fused=%#v composed=%#v", fusedRows, composedRows)
			}

			want := make([]string, 0)
			seen := make(map[int64]bool)
			for _, row := range input {
				keepValue, _ := row.Field("keep")
				keep, _ := keepValue.Logical()
				if !keep { continue }
				idValue, _ := row.Field("id")
				number, _ := idValue.Number()
				id := number.Num().Int64()
				if !seen[id] {
					seen[id] = true
					want = append(want, idValue.String())
				}
			}
			if got := tableRowIDs(t, fusedRows); !reflect.DeepEqual(got, want) {
				t.Fatalf("output ids=%v, want %v", got, want)
			}

		})
	}
}

// P7-914 compares a lazy materialized pipeline with an independent eager
// reference implementation over the same deterministic generated inputs.
func TestRandomizedLazyWindowFilterProjectDistinctMatchesEagerReference(t *testing.T) {
	for seed := int64(100); seed < 140; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			count := 1 + random.Intn(64)
			input := make([]Value, count)
			for i := range input {
				input[i] = retryTestRowWithKeep(int64(random.Intn(13)), random.Intn(2) == 1)
			}
			offset := random.Intn(count + 1)
			limit := random.Intn(count + 1)

			source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
				return &sliceTableIterator{rows: append([]Value(nil), input...)}, nil
			})
			if err != nil { t.Fatal(err) }
			window, err := source.SliceRowsLazy(offset, limit)
			if err != nil { t.Fatal(err) }
			filtered, err := window.SelectRowsLazy(retryTestFunction("eager-reference-keep", func(args []Value) (Value, error) {
				keep, found := args[0].Field("keep")
				if !found { return Value{}, ErrTypeMismatch }
				return keep, nil
			}))
			if err != nil { t.Fatal(err) }
			projected, err := filtered.SelectColumnsLazy([]string{"id"})
			if err != nil { t.Fatal(err) }
			distinct, err := projected.DistinctLazy()
			if err != nil { t.Fatal(err) }
			got, err := distinct.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatalf("lazy materialize: %v; cleanup trace: %s", err, randomizedLazyPipelineCleanupTrace(distinct))
			}

			end := offset + limit
			if end > len(input) { end = len(input) }
			wantRows := make([]Value, 0)
			seen := make(map[string]bool)
			for _, row := range input[offset:end] {
				keepValue, _ := row.Field("keep")
				keep, _ := keepValue.Logical()
				if !keep { continue }
				id, _ := row.Field("id")
				key := id.String()
				if seen[key] { continue }
				seen[key] = true
				want, err := RecordValue(RecordField{Name: "id", Value: id})
				if err != nil { t.Fatal(err) }
				wantRows = append(wantRows, want)
			}
			if !reflect.DeepEqual(got.rows, wantRows) {
				t.Fatalf("lazy rows=%#v, eager reference=%#v (offset=%d limit=%d)", got.rows, wantRows, offset, limit)
			}
		})
	}
}

// A deferred source is commonly used by Filter/Project/Distinct fusion.
// Its first Close can retain a child after a concrete cleanup failure; a
// later explicit retry must return the new result, not replay the first one.
func TestDeferredTableIteratorRefreshesCloseResultAfterCleanupRetry(t *testing.T) {
	child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
	iterator := &deferredTableIterator{inner: child}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first deferred Close = %v, want retained cleanup diagnostic", firstErr)
	}
	if child.closeCalls != 1 || !child.pending || iterator.inner == nil {
		t.Fatalf("after first Close: calls=%d pending=%t childAttached=%t; want 1/true/true", child.closeCalls, child.pending, iterator.inner != nil)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second deferred Close retry = %v, want success", err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("after successful retry: calls=%d pending=%t childAttached=%t; want 2/false/false", child.closeCalls, child.pending, iterator.inner != nil)
	}
}

func randomizedLazyPipelineCleanupTrace(table *Table) string {
	iterator, err := table.Iterate()
	if err != nil {
		return fmt.Sprintf("reopen iterator: %v", err)
	}
	context := NewEvaluationContext()
	rows := 0
	for rows < 1024 {
		_, ok, nextErr := invokeTableIteratorNextOwned(iterator, context)
		if nextErr != nil {
			before := describeRandomizedCleanupOwner(iterator)
			var cleanupOnly joinCleanupOnlyError
			if errors.As(nextErr, &cleanupOnly) {
				return traceRandomizedCleanupRetries(iterator, rows, nextErr, before)
			}
			closeErr := invokeTableIteratorClose(iterator)
			return fmt.Sprintf("rows=%d Next=%v before={%s} Close=%v after={%s}",
				rows, nextErr, before, closeErr, describeRandomizedCleanupOwner(iterator))
		}
		if !ok {
			before := describeRandomizedCleanupOwner(iterator)
			return traceRandomizedCleanupRetries(iterator, rows, nil, before)
		}
		rows++
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			return fmt.Sprintf("rows=%d row-release=%v owner={%s}",
				rows, releaseErr, describeRandomizedCleanupOwner(iterator))
		}
	}
	return fmt.Sprintf("row limit reached; owner={%s}", describeRandomizedCleanupOwner(iterator))
}

// traceRandomizedCleanupRetries mirrors the EOF retry boundary but records
// every Close attempt. This makes a stale skip marker distinguishable from a
// child whose Close returns nil while its cleanup-state probe remains pending.
func traceRandomizedCleanupRetries(iterator TableRowIterator, rows int, initialErr error, before string) string {
	const maxAttempts = 64
	var trace strings.Builder
	fmt.Fprintf(&trace, "rows=%d initial=%v before={%s}", rows, initialErr, before)
	clearTableIteratorCloseAttemptedFromNext(iterator)
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		stateBefore := describeRandomizedCleanupOwner(iterator)
		closeErr := invokeTableIteratorClose(iterator)
		pending, probeErr := tableIteratorCleanupPendingSafely(iterator)
		stateAfter := describeRandomizedCleanupOwner(iterator)
		fmt.Fprintf(&trace, "\n retry[%d] pending=%t probeErr=%v Close=%v before={%s} after={%s}",
			attempt, pending, probeErr, closeErr, stateBefore, stateAfter)
		if probeErr != nil || !pending {
			break
		}
	}
	return trace.String()
}

func describeRandomizedCleanupOwner(iterator TableRowIterator) string {
	if iterator == nil {
		return "<detached>"
	}
	pending, probeErr := tableIteratorCleanupPendingSafely(iterator)
	probe := fmt.Sprintf("pending=%t probeErr=%v", pending, probeErr)
	switch it := iterator.(type) {
	case *validatingTableIterator:
		return fmt.Sprintf("validating{%s closed=%t nextClose=%t skip=%t index=%t pendingChild=%v inner=%s}",
			probe, it.closed, it.closeAttemptedFromNext, it.skipChildCloseOnce,
			it.indexReservation != nil, it.pendingChildErr, describeRandomizedCleanupOwner(it.inner))
	case *filterThenProjectDistinctTableIterator:
		return fmt.Sprintf("filter-project-distinct{%s closed=%t skip=%t pendingChild=%v close=%v distinctReservation=%t equality=%t callbacks=%d distinctCallbacks=%d inner=%s}",
			probe, it.closed, it.skipChildCloseOnce, it.pendingChildErr, it.closeErr,
			it.distinct.resourceReservation != nil, it.distinct.pendingEquality != nil,
			len(it.callbackArgumentReservations), len(it.distinct.callbackArgumentReservations),
			describeRandomizedCleanupOwner(it.inner))
	case *filterProjectDistinctTableIterator:
		return fmt.Sprintf("project-filter-distinct{%s closed=%t skip=%t pendingChild=%v close=%v distinctReservation=%t equality=%t inner=%s}",
			probe, it.closed, it.skipChildCloseOnce, it.pendingChildErr, it.closeErr,
			it.distinct.resourceReservation != nil, it.distinct.pendingEquality != nil,
			describeRandomizedCleanupOwner(it.inner))
	case *deferredTableIterator:
		return fmt.Sprintf("deferred{%s closed=%t pendingChild=%v close=%v tableRetained=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, it.table != nil,
			describeRandomizedCleanupOwner(it.inner))
	case *windowTableIterator:
		return fmt.Sprintf("window{%s closed=%t pendingChild=%v close=%v inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr,
			describeRandomizedCleanupOwner(it.inner))
	case *distinctTableIterator:
		return fmt.Sprintf("distinct{%s closed=%t skip=%t pendingChild=%v close=%v reservation=%t equality=%t callbacks=%d inner=%s}",
			probe, it.closed, it.skipChildCloseOnce, it.pendingChildErr, it.closeErr,
			it.resourceReservation != nil, it.pendingEquality != nil, len(it.callbackArgumentReservations),
			describeRandomizedCleanupOwner(it.inner))
	case *projectDistinctTableIterator:
		return fmt.Sprintf("project-distinct{%s closed=%t pendingChild=%v close=%v sourceOwned=%t published=%t distinctReservation=%t equality=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, it.pendingSourceRowOwned, it.publishedRowOwned,
			it.distinct.resourceReservation != nil, it.distinct.pendingEquality != nil,
			describeRandomizedCleanupOwner(it.inner))
	case *filterTableIterator:
		return fmt.Sprintf("filter{%s closed=%t pendingChild=%v close=%v callbackReservations=%d pendingRow=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, len(it.callbackArgumentReservations), it.hasPendingRow,
			describeRandomizedCleanupOwner(it.inner))
	case *fusedFilterTableIterator:
		return fmt.Sprintf("fused-filter{%s closed=%t pendingChild=%v close=%v callbackReservations=%d pendingRow=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, len(it.callbackArgumentReservations), it.hasPendingRow,
			describeRandomizedCleanupOwner(it.inner))
	case *projectFilterTableIterator:
		return fmt.Sprintf("project-filter{%s closed=%t pendingChild=%v close=%v callbacks=%d pendingRow=%t workingSet=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, len(it.callbackArgumentReservations), it.hasPendingRow,
			it.workingSet != nil, describeRandomizedCleanupOwner(it.inner))
	case *filterProjectTableIterator:
		return fmt.Sprintf("filter-project{%s closed=%t pendingChild=%v close=%v callbacks=%d pendingRow=%t workingSet=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, len(it.callbackArgumentReservations), it.hasPendingRow,
			it.workingSet != nil, describeRandomizedCleanupOwner(it.inner))
	case *transformTableIterator:
		return fmt.Sprintf("transform{%s closed=%t pendingChild=%v close=%v pendingRow=%t workingSet=%t sourceOwned=%t inner=%s}",
			probe, it.closed, it.pendingChildErr, it.closeErr, it.hasPendingRow, it.workingSet != nil,
			it.pendingSourceRowOwned, describeRandomizedCleanupOwner(it.inner))
	case *sliceTableIterator:
		return fmt.Sprintf("slice{%s rows=%d index=%d}", probe, len(it.rows), it.index)
	default:
		return fmt.Sprintf("%T{%s}", iterator, probe)
	}
}

// randomizedPendingEOFIterator models a child that reports EOF while its
// cleanup state remains pending. Close-attempt provenance is intentionally
// optional: the cleanup-state contract is authoritative on its own.
type randomizedPendingEOFIterator struct {
	pending       bool
	closeAttempted bool
	nextCalls      int
	closeCalls     int
}

func (it *randomizedPendingEOFIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *randomizedPendingEOFIterator) Close() error {
	it.closeCalls++
	it.pending = false
	return nil
}

func (it *randomizedPendingEOFIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func (it *randomizedPendingEOFIterator) tableIteratorCloseAttempted() bool {
	return it.closeAttempted
}

// Both fused Filter/Project/Distinct orders must preserve cleanup-only
// classification whenever clean EOF still owns descendant cleanup state,
// regardless of Close-attempt provenance.
func TestRandomizedFilterThenProjectDistinctPreservesDeferredEOFCleanupOnly(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: child}
		}},
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: child}
		}},
	}
	for _, builder := range builders {
		for _, closeAttempted := range []bool{false, true} {
			name := "without-close-attempt"
			if closeAttempted {
				name = "with-close-attempt"
			}
			t.Run(builder.name+"/"+name, func(t *testing.T) {
				child := &randomizedPendingEOFIterator{pending: true, closeAttempted: closeAttempted}
				iterator := builder.build(child)

				childPending, childProbeErr := tableIteratorCleanupPendingSafely(child)
				if !childPending || childProbeErr != nil {
					t.Fatalf("fixture cleanup probe = (pending=%t, err=%v), want (true, nil)", childPending, childProbeErr)
				}
				_, ok, err := iterator.Next(NewEvaluationContext())
				var cleanupOnly joinCleanupOnlyError
				if ok || !errors.As(err, &cleanupOnly) || !errors.Is(err, ErrTableRetainedResourceCleanup) {
					pending, probeErr := tableIteratorCleanupPendingSafely(child)
					wrapperPending, wrapperProbeErr := tableIteratorCleanupPendingSafely(iterator)
					t.Fatalf("Next() = (ok=%t, err=%v), want cleanup-only retained-resource diagnostic; child=(pending=%t probeErr=%v nextCalls=%d closeCalls=%d closeAttempted=%t), wrapper=(pending=%t probeErr=%v)",
						ok, err, pending, probeErr, child.nextCalls, child.closeCalls, child.closeAttempted, wrapperPending, wrapperProbeErr)
				}
				attached := false
				switch it := iterator.(type) {
				case *filterProjectDistinctTableIterator:
					attached = it.inner == child
				case *filterThenProjectDistinctTableIterator:
					attached = it.inner == child
				}
				if child.nextCalls != 1 || child.closeCalls != 0 || !child.pending || !attached {
					t.Fatalf("after EOF deferral: nextCalls=%d closeCalls=%d pending=%t childAttached=%t; want 1/0/true/true",
						child.nextCalls, child.closeCalls, child.pending, attached)
				}
				deferred := false
				switch it := iterator.(type) {
				case *filterProjectDistinctTableIterator:
					deferred = it.skipChildCloseOnce && errors.Is(it.pendingChildErr, ErrTableRetainedResourceCleanup)
				case *filterThenProjectDistinctTableIterator:
					deferred = it.skipChildCloseOnce && errors.Is(it.pendingChildErr, ErrTableRetainedResourceCleanup)
				}
				if !deferred {
					t.Fatalf("after EOF deferral: skipChildCloseOnce/pendingChildErr not preserved; iterator=%s", describeRandomizedCleanupOwner(iterator))
				}

				// The fused owner published a one-shot cleanup boundary from
				// Next. Its first explicit Close consumes that handoff without
				// re-entering the child; the following Close performs the retry.
				firstCloseErr := iterator.Close()
				if firstCloseErr == nil || !errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
					t.Fatalf("first explicit Close = %v, want retained-cleanup diagnostic; iterator=%s; child=(closeCalls=%d pending=%t closeAttempted=%t)", firstCloseErr, describeRandomizedCleanupOwner(iterator), child.closeCalls, child.pending, child.closeAttempted)
				}
				attached = false
				switch it := iterator.(type) {
				case *filterProjectDistinctTableIterator:
					attached = it.inner == child
				case *filterThenProjectDistinctTableIterator:
					attached = it.inner == child
				}
				if child.closeCalls != 0 || !child.pending || !attached {
					t.Fatalf("after first explicit Close: closeCalls=%d pending=%t childAttached=%t; want 0/true/true",
						child.closeCalls, child.pending, attached)
				}
				if err := iterator.Close(); err != nil {
					t.Fatalf("second explicit Close retry = %v, want success", err)
				}
				attached = false
				switch it := iterator.(type) {
				case *filterProjectDistinctTableIterator:
					attached = it.inner != nil
				case *filterThenProjectDistinctTableIterator:
					attached = it.inner != nil
				}
				if child.closeCalls != 1 || child.pending || attached {
					t.Fatalf("after second explicit Close: closeCalls=%d pending=%t childAttached=%t; want 1/false/false",
						child.closeCalls, child.pending, attached)
				}
			})
		}
	}
}
