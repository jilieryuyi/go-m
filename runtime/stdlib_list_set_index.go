package runtime

import (
	"fmt"
	"time"
	"unsafe"
)

type listValueKey struct {
	kind Kind
	text string
}

type listValueSet struct {
	scalars               map[listValueKey]struct{}
	composites            []Value
	lazyComposites        []Value
	fingerprinted         map[string]struct{}
	stats                 listValueSetStats
}

// addListValueSetBytes combines two non-negative budget components without
// allowing int64 overflow. A negative component is treated as an invalid
// accounting request rather than being allowed to reduce the reservation.
func addListValueSetBytes(left, right int64) (int64, error) {
	if left < 0 || right < 0 || left > int64(^uint64(0)>>1)-right {
		return 0, ErrEvaluationByteLimit
	}
	return left + right, nil
}

type listValueSetStats struct {
	ScalarLookups         uint64
	CompositeComparisons uint64
	ScalarHits            uint64
	CompositeHits         uint64
	FingerprintLookups    uint64
	FingerprintHits       uint64
}

func scalarListValueKey(value Value) (listValueKey, bool) {
	switch value.Kind() {
	case KindInvalid, KindNull:
		return listValueKey{kind: value.Kind()}, true
	case KindLogical:
		if value.logical {
			return listValueKey{kind: KindLogical, text: "true"}, true
		}
		return listValueKey{kind: KindLogical, text: "false"}, true
	case KindNumber:
		if value.number == nil {
			return listValueKey{}, false
		}
		return listValueKey{kind: KindNumber, text: value.number.RatString()}, true
	case KindText:
		return listValueKey{kind: KindText, text: value.text}, true
	case KindTemporal:
		temporal, ok := value.Temporal()
		if !ok || !temporal.IsValid() {
			return listValueKey{}, false
		}
		instant, _ := temporal.Time()
		switch temporal.Kind() {
		case TemporalDateTimeZone:
			// DateTimeZone equality is absolute-instant based, so equal
			// instants with different offsets share one canonical key.
			return listValueKey{kind: KindTemporal, text: "datetimezone:" + instant.UTC().Format(time.RFC3339Nano)}, true
		case TemporalDate:
			return listValueKey{kind: KindTemporal, text: "date:" + temporal.String()}, true
		case TemporalTime:
			return listValueKey{kind: KindTemporal, text: "time:" + temporal.String()}, true
		case TemporalDateTime:
			return listValueKey{kind: KindTemporal, text: "datetime:" + temporal.String()}, true
		default:
			return listValueKey{}, false
		}
	case KindDuration:
		duration, ok := value.Duration()
		if !ok {
			return listValueKey{}, false
		}
		seconds, secondsOK := duration.Seconds()
		if !secondsOK || seconds == nil {
			return listValueKey{}, false
		}
		return listValueKey{kind: KindDuration, text: seconds.RatString()}, true
	default:
		return listValueKey{}, false
	}
}

func (set *listValueSet) add(value Value) {
	var fingerprint string
	fingerprintOK := false
	if value.Kind() == KindList || value.Kind() == KindRecord {
		fingerprint, fingerprintOK = eagerCompositeFingerprint(value)
	}
	set.addWithFingerprint(value, fingerprint, fingerprintOK)
}

func (set *listValueSet) addWithFingerprint(value Value, fingerprint string, fingerprintOK bool) {
	if key, ok := scalarListValueKey(value); ok {
		if set.scalars == nil {
			set.scalars = make(map[listValueKey]struct{})
		}
		set.scalars[key] = struct{}{}
		return
	}
	if value.Kind() != KindList && value.Kind() != KindRecord {
		return
	}
	if !fingerprintOK {
		fingerprint = ""
	}
	set.composites = append(set.composites, value)
	if !fingerprintOK {
		set.lazyComposites = append(set.lazyComposites, value)
	}
	if fingerprintOK {
		if set.fingerprinted == nil {
			set.fingerprinted = make(map[string]struct{})
		}
		set.fingerprinted[fingerprint] = struct{}{}
	}
}

func (set *listValueSet) contains(value Value, context *EvaluationContext, cursor *int) (bool, error) {
	found, _, _, err := set.containsWithFingerprint(value, context, cursor)
	return found, err
}

func (set *listValueSet) containsWithFingerprint(value Value, context *EvaluationContext, cursor *int) (bool, string, bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Scalar map lookups must observe the same cancellation boundary as
	// composite fingerprinting and structural equality.
	if err := context.HostContext().Err(); err != nil {
		return false, "", false, err
	}
	if key, ok := scalarListValueKey(value); ok {
		set.stats.ScalarLookups++
		_, found := set.scalars[key]
		if found {
			set.stats.ScalarHits++
		}
		return found, "", false, nil
	}
	if value.Kind() != KindList && value.Kind() != KindRecord {
		return false, "", false, nil
	}
	if cursor == nil {
		local := 0
		cursor = &local
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	queryFingerprint, queryIsEager, err := eagerCompositeFingerprintQuery(value, context)
	if err != nil {
		return false, "", false, err
	}
	if queryIsEager {
		set.stats.FingerprintLookups++
		if _, found := set.fingerprinted[queryFingerprint]; found {
			set.stats.FingerprintHits++
			set.stats.CompositeHits++
			return true, queryFingerprint, true, nil
		}
	}
	candidates := set.composites
	if queryIsEager {
		candidates = set.lazyComposites
	}
	for *cursor < len(candidates) {
		index := *cursor
		set.stats.CompositeComparisons++
		equal, err := valuesEqualWithContext(value, candidates[index], context)
		if err != nil {
			return false, queryFingerprint, queryIsEager, err
		}
		(*cursor)++
		if equal {
			set.stats.CompositeHits++
			return true, queryFingerprint, queryIsEager, nil
		}
	}
	return false, queryFingerprint, queryIsEager, nil
}

func (set *listValueSet) addWithContext(value Value, context *EvaluationContext, operation string) error {
	cursor := 0
	return set.addWithContextCursor(value, context, operation, &cursor)
}

// listValueSetSliceGrowthBytes reports the additional backing-array storage
// needed for one append. The caller reserves the returned amount before
// allocating, then grows the slice explicitly so append cannot allocate again.
// growBudgetedValueSlice reserves and performs one Value-slice backing-array
// growth. Callers append only after this succeeds, so append cannot allocate
// an unaccounted replacement array.
func growBudgetedValueSlice(values []Value, context *EvaluationContext, operation string) ([]Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	growthBytes, nextCapacity, err := listValueSetSliceGrowthBytes(len(values), cap(values))
	if err != nil {
		return nil, fmt.Errorf("%s slice capacity: %w", operation, err)
	}
	if growthBytes == 0 {
		return values, nil
	}
	if err := context.consumeBytes(growthBytes); err != nil {
		return nil, fmt.Errorf("%s slice allocation: %w", operation, err)
	}
	grown := make([]Value, len(values), nextCapacity)
	copy(grown, values)
	return grown, nil
}

func growUnbudgetedValueSlice(values []Value, operation string) ([]Value, error) {
	_, nextCapacity, err := listValueSetSliceGrowthBytes(len(values), cap(values))
	if err != nil {
		return nil, fmt.Errorf("%s slice capacity: %w", operation, err)
	}
	if nextCapacity == cap(values) {
		return values, nil
	}
	grown := make([]Value, len(values), nextCapacity)
	copy(grown, values)
	return grown, nil
}

func listValueSetSliceGrowthBytes(length, capacity int) (int64, int, error) {
	if length < 0 || capacity < length {
		return 0, 0, ErrEvaluationByteLimit
	}
	if length < capacity {
		return 0, capacity, nil
	}
	maxInt := int(^uint(0) >> 1)
	newCapacity := capacity * 2
	if newCapacity < 1 {
		newCapacity = 1
	}
	if newCapacity < capacity || newCapacity > maxInt/int(unsafe.Sizeof(Value{})) {
		return 0, 0, ErrEvaluationByteLimit
	}
	// A growth allocates a new backing array while the old one is still
	// live for the copy. Charge the full new array, not only its capacity
	// delta; the old allocation was already charged when it was created.
	return int64(newCapacity) * int64(unsafe.Sizeof(Value{})), newCapacity, nil
}

func (set *listValueSet) compositeSliceGrowth(needsLazy bool) (int64, int, int, error) {
	compositeBytes, compositeCapacity, err := listValueSetSliceGrowthBytes(len(set.composites), cap(set.composites))
	if err != nil {
		return 0, 0, 0, err
	}
	var lazyBytes int64
	var lazyCapacity int
	if needsLazy {
		lazyBytes, lazyCapacity, err = listValueSetSliceGrowthBytes(len(set.lazyComposites), cap(set.lazyComposites))
		if err != nil {
			return 0, 0, 0, err
		}
	}
	totalBytes, err := addListValueSetBytes(compositeBytes, lazyBytes)
	if err != nil {
		return 0, 0, 0, err
	}
	return totalBytes, compositeCapacity, lazyCapacity, nil
}

func (set *listValueSet) applyCompositeSliceGrowth(compositeCapacity, lazyCapacity int, needsLazy bool) {
	if compositeCapacity != cap(set.composites) {
		grown := make([]Value, len(set.composites), compositeCapacity)
		copy(grown, set.composites)
		set.composites = grown
	}
	if needsLazy && lazyCapacity != cap(set.lazyComposites) {
		grown := make([]Value, len(set.lazyComposites), lazyCapacity)
		copy(grown, set.lazyComposites)
		set.lazyComposites = grown
	}
}

func (set *listValueSet) addWithContextCursor(value Value, context *EvaluationContext, operation string, cursor *int) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	if cursor == nil {
		local := 0
		cursor = &local
	}
	found, fingerprint, fingerprintOK, err := set.containsWithFingerprint(value, context, cursor)
	if err != nil {
		return fmt.Errorf("%s index duplicate check: %w", operation, err)
	}
	if found {
		return nil
	}

	const (
		scalarEntryOverhead      int64 = 64
		compositeEntryBytes      int64 = 24
		fingerprintEntryOverhead int64 = 64
	)
	var bytes int64
	isComposite := value.Kind() == KindList || value.Kind() == KindRecord
	needsLazy := isComposite && !fingerprintOK
	if key, ok := scalarListValueKey(value); ok {
		bytes, err = addListValueSetBytes(scalarEntryOverhead, int64(len(key.text)))
		if err != nil {
			return fmt.Errorf("%s index entry size: %w", operation, err)
		}
	} else if value.Kind() == KindList || value.Kind() == KindRecord {
		bytes = compositeEntryBytes
		if fingerprintOK {
			bytes, err = addListValueSetBytes(bytes, fingerprintEntryOverhead)
			if err == nil {
				bytes, err = addListValueSetBytes(bytes, int64(len(fingerprint)))
			}
			if err != nil {
				return fmt.Errorf("%s index entry size: %w", operation, err)
			}
		}
	} else {
		return nil
	}
	var compositeCapacity, lazyCapacity int
	if isComposite {
		growthBytes, nextCompositeCapacity, nextLazyCapacity, err := set.compositeSliceGrowth(needsLazy)
		if err != nil {
			return fmt.Errorf("%s index slice capacity: %w", operation, err)
		}
		bytes, err = addListValueSetBytes(bytes, growthBytes)
		if err != nil {
			return fmt.Errorf("%s index allocation budget: %w", operation, err)
		}
		compositeCapacity, lazyCapacity = nextCompositeCapacity, nextLazyCapacity
	}
	if err := context.consumeBytes(bytes); err != nil {
		return fmt.Errorf("%s index: %w", operation, err)
	}
	if isComposite {
		set.applyCompositeSliceGrowth(compositeCapacity, lazyCapacity, needsLazy)
	}
	set.addWithFingerprint(value, fingerprint, fingerprintOK)
	return nil
}
