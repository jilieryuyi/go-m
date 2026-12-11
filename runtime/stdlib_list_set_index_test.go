package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"testing"
	"unsafe"
)

func TestListValueSetScalarKeysPreserveMEquality(t *testing.T) {
	set := &listValueSet{}
	oneDecimal, err := NumberFromString("1.00")
	if err != nil { t.Fatal(err) }
	set.add(oneDecimal)
	set.add(TextValue("1"))
	set.add(LogicalValue(true))
	set.add(NullValue())
	set.add(Value{})

	for _, value := range []Value{NumberFromInt64(1), TextValue("1"), LogicalValue(true), NullValue(), Value{}} {
		cursor := 0
		found, err := set.contains(value, NewEvaluationContext(), &cursor)
		if err != nil || !found {
			t.Fatalf("contains %s = %v, err=%v; want true", value.String(), found, err)
		}
	}
	for _, value := range []Value{NumberFromInt64(2), TextValue("true"), LogicalValue(false)} {
		cursor := 0
		found, err := set.contains(value, NewEvaluationContext(), &cursor)
		if err != nil || found {
			t.Fatalf("contains %s = %v, err=%v; want false", value.String(), found, err)
		}
	}
}

func TestListValueSetUsesEagerCompositeFingerprint(t *testing.T) {
	set := &listValueSet{}
	existing, err := RecordValue(
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(1), TextValue("x"))},
	)
	if err != nil { t.Fatal(err) }
	set.add(existing)
	candidate, err := RecordValue(
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(1), TextValue("x"))},
	)
	if err != nil { t.Fatal(err) }
	cursor := 0
	found, err := set.contains(candidate, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("structural contains = %v, err=%v; want true", found, err)
	}
	if cursor != 0 {
		t.Fatalf("fingerprint lookup cursor = %d, want 0", cursor)
	}
}

func TestListValueSetRetainsStructuralCursorAfterTransientFailure(t *testing.T) {
	failed := false
	nested := &listGeneratorData{}
	nested.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 && !failed {
			failed = true
			return Value{}, false, ErrEvaluationRowLimit
		}
		if index == 0 { return NumberFromInt64(9), true, nil }
		return Value{}, false, nil
	}
	set := &listValueSet{}
	set.add(ListValue(Value{kind: KindList, listGenerator: nested}))
	candidate := ListValue(ListValue(NumberFromInt64(9)))
	cursor := 0
	if found, err := set.contains(candidate, NewEvaluationContext(), &cursor); !errors.Is(err, ErrEvaluationRowLimit) || found {
		t.Fatalf("first structural comparison = %v, err=%v; want retryable row-limit error", found, err)
	}
	if cursor != 0 {
		t.Fatalf("cursor advanced on failed comparison: %d, want 0", cursor)
	}
	found, err := set.contains(candidate, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("retried structural comparison = %v, err=%v; want true", found, err)
	}
	if cursor != 1 {
		t.Fatalf("cursor after successful comparison = %d, want 1", cursor)
	}
}

func BenchmarkListValueSetScalarLookup10K(b *testing.B) {
	const size = 10000
	set := &listValueSet{}
	for i := 0; i < size; i++ {
		set.add(NumberFromInt64(int64(i)))
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for i := 0; i < size; i++ {
			cursor := 0
			found, err := set.contains(NumberFromInt64(int64(i)), nil, &cursor)
			if err != nil || !found {
				b.Fatalf("lookup %d = %v, err=%v", i, found, err)
			}
		}
	}
}


func TestListValueSetAddWithContextReservesBeforeMutation(t *testing.T) {
	set := &listValueSet{}
	limited := NewEvaluationContextWithLimits(nil, 10, 64)
	if err := set.addWithContext(NumberFromInt64(1), limited, "test set"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("add with 64-byte budget = %v, want byte-limit error", err)
	}
	if len(set.scalars) != 0 || len(set.composites) != 0 {
		t.Fatalf("failed reservation mutated set: scalars=%d composites=%d", len(set.scalars), len(set.composites))
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 65)
	if err := set.addWithContext(NumberFromInt64(1), allowed, "test set"); err != nil {
		t.Fatalf("add with exact 65-byte estimate failed: %v", err)
	}
	if allowed.BytesConsumed() != 65 {
		t.Fatalf("charged bytes = %d, want 65", allowed.BytesConsumed())
	}
	cursor := 0
	found, err := set.contains(NumberFromInt64(1), allowed, &cursor)
	if err != nil || !found {
		t.Fatalf("contains after successful add = %v, err=%v; want true", found, err)
	}
}

func TestListValueSetAddWithContextChargesCompositeFingerprint(t *testing.T) {
	set := &listValueSet{}
	value := ListValue(NumberFromInt64(1))
	fingerprint, ok := eagerCompositeFingerprint(value)
	if !ok { t.Fatal("eager list did not receive a fingerprint") }
	wantBytes := int64(128 + 24 + 64 + len(fingerprint) + int(unsafe.Sizeof(Value{})))
	ctx := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	if err := set.addWithContext(value, ctx, "test composite"); err != nil {
		t.Fatalf("add composite with exact fingerprint budget failed: %v", err)
	}
	if ctx.BytesConsumed() != wantBytes {
		t.Fatalf("charged bytes = %d, want %d", ctx.BytesConsumed(), wantBytes)
	}
}


func TestListValueSetAddWithContextDoesNotChargeDuplicateScalar(t *testing.T) {
	set := &listValueSet{}
	ctx := NewEvaluationContextWithLimits(nil, 10, 65)
	if err := set.addWithContext(NumberFromInt64(1), ctx, "test duplicate"); err != nil {
		t.Fatalf("first insertion failed: %v", err)
	}
	if err := set.addWithContext(NumberValue(big.NewRat(1, 1)), ctx, "test duplicate"); err != nil {
		t.Fatalf("duplicate insertion failed: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 65 {
		t.Fatalf("charged bytes after duplicate = %d, want 65", got)
	}
	if got := len(set.scalars); got != 1 {
		t.Fatalf("scalar entries = %d, want 1", got)
	}
}

func TestListValueSetAddWithContextDoesNotChargeDuplicateComposite(t *testing.T) {
	set := &listValueSet{}
	first := ListValue(NumberFromInt64(1))
	fingerprint, ok := eagerCompositeFingerprint(first)
	if !ok { t.Fatal("eager list did not receive a fingerprint") }
	wantBytes := int64(2*128 + 24 + 64 + len(fingerprint) + int(unsafe.Sizeof(Value{})))
	ctx := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	duplicate := ListValue(NumberFromInt64(1))
	if err := set.addWithContext(first, ctx, "test composite duplicate"); err != nil {
		t.Fatalf("first insertion failed: %v", err)
	}
	if err := set.addWithContext(duplicate, ctx, "test composite duplicate"); err != nil {
		t.Fatalf("duplicate insertion failed: %v", err)
	}
	if got := ctx.BytesConsumed(); got != wantBytes {
		t.Fatalf("charged bytes after duplicate = %d, want %d", got, wantBytes)
	}
	if got := len(set.composites); got != 1 {
		t.Fatalf("composite entries = %d, want 1", got)
	}
}

func NumberFromStringMustForTest(t *testing.T, value string) Value {
	t.Helper()
	result, err := NumberFromString(value)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestListValueSetAddWithContextResumesStructuralDuplicateCheck(t *testing.T) {
	failed := false
	nested := &listGeneratorData{}
	nested.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 && !failed {
			failed = true
			return Value{}, false, ErrEvaluationRowLimit
		}
		if index == 0 {
			return NumberFromInt64(9), true, nil
		}
		return Value{}, false, nil
	}

	set := &listValueSet{}
	original := ListValue(Value{kind: KindList, listGenerator: nested})
	initialContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	if err := set.addWithContext(ListValue(NumberFromInt64(7)), initialContext, "test structural retry"); err != nil {
		t.Fatalf("insert preceding non-match: %v", err)
	}
	if err := set.addWithContext(original, initialContext, "test structural retry"); err != nil {
		t.Fatalf("insert original composite: %v", err)
	}

	candidate := ListValue(ListValue(NumberFromInt64(9)))
	cursor := 0
	firstAttempt := NewEvaluationContextWithLimits(nil, 10, 1024)
	if err := set.addWithContextCursor(candidate, firstAttempt, "test structural retry", &cursor); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first duplicate check = %v; want row-limit error", err)
	}
	if cursor != 0 {
		t.Fatalf("cursor after failed comparison = %d, want 0 at the first lazy fallback", cursor)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	if err := set.addWithContextCursor(candidate, retryContext, "test structural retry", &cursor); err != nil {
		t.Fatalf("retry duplicate check: %v", err)
	}
	if cursor != 1 {
		t.Fatalf("cursor after successful comparison = %d, want 1", cursor)
	}
	if len(set.composites) != 2 {
		t.Fatalf("composite entries after duplicate retry = %d, want 2", len(set.composites))
	}
	if retryContext.BytesConsumed() != 128 {
		t.Fatalf("retry charged %d bytes; want only the 128-byte temporary fingerprint encoder", retryContext.BytesConsumed())
	}
}


func BenchmarkListValueSetCompositeLookup100(b *testing.B) {
	const size = 100
	set := &listValueSet{}
	for i := 0; i < size; i++ {
		value, err := RecordValue(
			RecordField{Name: "id", Value: NumberFromInt64(int64(i))},
			RecordField{Name: "payload", Value: ListValue(TextValue("stable"), NumberFromInt64(int64(i%7)))},
		)
		if err != nil {
			b.Fatal(err)
		}
		set.add(value)
	}
	queries := make([]Value, size)
	for i := range queries {
		value, err := RecordValue(
			RecordField{Name: "id", Value: NumberFromInt64(int64(i))},
			RecordField{Name: "payload", Value: ListValue(TextValue("stable"), NumberFromInt64(int64(i%7)))},
		)
		if err != nil {
			b.Fatal(err)
		}
		queries[i] = value
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for _, query := range queries {
			cursor := 0
			found, err := set.contains(query, NewEvaluationContext(), &cursor)
			if err != nil || !found {
				b.Fatalf("composite lookup = %v, err=%v; want true", found, err)
			}
		}
	}
}


func TestListValueSetStatsSeparateScalarAndStructuralWork(t *testing.T) {
	set := &listValueSet{}
	first := ListValue(NumberFromInt64(1))
	second := ListValue(NumberFromInt64(2))
	set.add(first)
	set.add(second)

	for _, candidate := range []Value{NumberFromInt64(7), NumberFromInt64(7)} {
		cursor := 0
		if found, err := set.contains(candidate, NewEvaluationContext(), &cursor); err != nil || found {
			t.Fatalf("scalar miss = %t, err=%v; want false", found, err)
		}
	}
	cursor := 0
	if found, err := set.contains(NumberFromInt64(1), NewEvaluationContext(), &cursor); err != nil || !found {
		t.Fatalf("scalar hit = %t, err=%v; want true", found, err)
	}

	cursor = 0
	if found, err := set.contains(ListValue(NumberFromInt64(2)), NewEvaluationContext(), &cursor); err != nil || !found {
		t.Fatalf("composite hit = %t, err=%v; want true", found, err)
	}
	if got := set.stats.ScalarLookups; got != 3 {
		t.Fatalf("scalar lookups = %d, want 3", got)
	}
	if got := set.stats.ScalarHits; got != 1 {
		t.Fatalf("scalar hits = %d, want 1", got)
	}
	if got := set.stats.CompositeComparisons; got != 0 {
		t.Fatalf("composite comparisons = %d, want 0 for exact eager fingerprints", got)
	}
	if got := set.stats.FingerprintHits; got != 1 {
		t.Fatalf("fingerprint hits = %d, want 1", got)
	}
	if got := set.stats.CompositeHits; got != 1 {
		t.Fatalf("composite hits = %d, want 1", got)
	}
}


func BenchmarkListValueSetCompositeLookupScale(b *testing.B) {
	for _, size := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprintf("records-%d", size), func(b *testing.B) {
			set := &listValueSet{}
			var target Value
			for i := 0; i < size; i++ {
				payload := ListValue(
					TextValue("stable"),
					ListValue(NumberFromInt64(int64(i%13)), NumberFromInt64(int64(i%17))),
				)
				value, err := RecordValue(
					RecordField{Name: "id", Value: NumberFromInt64(int64(i))},
					RecordField{Name: "payload", Value: payload},
				)
				if err != nil {
					b.Fatal(err)
				}
				set.add(value)
				if i == size-1 {
					target = value
				}
			}

			b.ReportAllocs()
			b.ResetTimer()
			startComparisons := set.stats.CompositeComparisons
			startFingerprintHits := set.stats.FingerprintHits
			for i := 0; i < b.N; i++ {
				cursor := 0
				found, err := set.contains(target, NewEvaluationContext(), &cursor)
				if err != nil || !found {
					b.Fatalf("lookup = %t, err=%v; want hit", found, err)
				}
			}
			b.StopTimer()
			comparisons := set.stats.CompositeComparisons - startComparisons
			fingerprintHits := set.stats.FingerprintHits - startFingerprintHits
			b.ReportMetric(float64(comparisons)/float64(b.N), "cmp/op")
			b.ReportMetric(float64(fingerprintHits)/float64(b.N), "fp-hit/op")
		})
	}
}

func TestListValueSetMatchesRecordsRegardlessOfFieldOrder(t *testing.T) {
	stored, err := RecordValue(
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: ListValue(TextValue("x"), NumberFromInt64(2))},
	)
	if err != nil {
		t.Fatal(err)
	}
	query, err := RecordValue(
		RecordField{Name: "b", Value: ListValue(TextValue("x"), NumberFromInt64(2))},
		RecordField{Name: "a", Value: NumberFromInt64(1)},
	)
	if err != nil {
		t.Fatal(err)
	}
	set := &listValueSet{}
	set.add(stored)
	cursor := 0
	found, err := set.contains(query, NewEvaluationContext(), &cursor)
	if err != nil || !found {
		t.Fatalf("reordered Record lookup = (%t, %v), want true", found, err)
	}
	if cursor != 0 {
		t.Fatalf("fingerprint lookup cursor = %d, want 0", cursor)
	}
}


func TestListValueSetCompositeSliceGrowthIsBudgetedBeforeAllocation(t *testing.T) {
	value := ListValue(NumberFromInt64(1))
	fingerprint, ok := eagerCompositeFingerprint(value)
	if !ok {
		t.Fatal("eager List did not receive a fingerprint")
	}
	growthBytes := int64(unsafe.Sizeof(Value{}))
	entryBytes := int64(24 + 64 + len(fingerprint))
	ctx := NewEvaluationContextWithLimits(nil, 10, 128+entryBytes+growthBytes-1)
	set := &listValueSet{}
	if err := set.addWithContext(value, ctx, "budgeted composite"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("add with one byte below full allocation budget = %v, want byte-limit error", err)
	}
	if len(set.composites) != 0 || cap(set.composites) != 0 || len(set.lazyComposites) != 0 {
		t.Fatalf("failed insertion allocated or mutated composite slices: len=%d cap=%d lazy=%d",
			len(set.composites), cap(set.composites), len(set.lazyComposites))
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("failed insertion consumed %d bytes, want only the fingerprint encoder's 128-byte scratch reservation", got)
	}
}

func TestListValueSetCompositeSliceGrowthUsesCapacityDoubling(t *testing.T) {
	set := &listValueSet{}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	for index := int64(0); index < 5; index++ {
		value := ListValue(NumberFromInt64(index))
		if err := set.addWithContext(value, ctx, "capacity growth"); err != nil {
			t.Fatalf("insert %d: %v", index, err)
		}
	}
	if len(set.composites) != 5 || cap(set.composites) != 8 {
		t.Fatalf("composite slice len/cap = %d/%d, want 5/8", len(set.composites), cap(set.composites))
	}
	wantGrowth := int64(1+2+4+8) * int64(unsafe.Sizeof(Value{}))
	// Account for every fingerprint scratch reservation, each indexed entry,
	// and every replacement backing array (including the final 4 -> 8 growth).
	wantBytes := wantGrowth
	for index := int64(0); index < 5; index++ {
		item := ListValue(NumberFromInt64(index))
		fingerprint, ok := eagerCompositeFingerprint(item)
		if !ok {
			t.Fatalf("item %d did not receive an eager fingerprint", index)
		}
		wantBytes += 128 + 24 + 64 + int64(len(fingerprint))
	}
	if got := ctx.BytesConsumed(); got != wantBytes {
		t.Fatalf("bytes consumed = %d, want exact accounting %d", got, wantBytes)
	}
}


func TestListValueSetSliceGrowthChargesFullReplacementArray(t *testing.T) {
	gotBytes, gotCapacity, err := listValueSetSliceGrowthBytes(1, 1)
	if err != nil {
		t.Fatalf("slice growth: %v", err)
	}
	wantBytes := int64(2) * int64(unsafe.Sizeof(Value{}))
	if gotBytes != wantBytes {
		t.Fatalf("growth bytes = %d, want full replacement array size %d", gotBytes, wantBytes)
	}
	if gotCapacity != 2 {
		t.Fatalf("next capacity = %d, want 2", gotCapacity)
	}
}


func TestListValueSetFingerprintBudgetFailureDoesNotPublishIndexEntry(t *testing.T) {
	value := ListValue(NumberFromInt64(42))
	fingerprint, ok := eagerCompositeFingerprint(value)
	if !ok {
		t.Fatal("eager list did not receive a fingerprint")
	}
	entryBytes := int64(24 + 64 + len(fingerprint))
	ctx := NewEvaluationContextWithLimits(nil, 10, 128+entryBytes-1)
	set := &listValueSet{}
	if err := set.addWithContext(value, ctx, "fingerprint budget"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("insert below fingerprint-entry budget = %v, want byte-limit error", err)
	}
	if len(set.composites) != 0 || cap(set.composites) != 0 {
		t.Fatalf("composite slice mutated: len/cap=%d/%d", len(set.composites), cap(set.composites))
	}
	if set.fingerprinted != nil || set.lazyComposites != nil {
		t.Fatalf("fingerprint index partially published: fingerprinted=%v lazy=%v", set.fingerprinted != nil, set.lazyComposites != nil)
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("bytes consumed = %d, want only 128-byte fingerprint scratch", got)
	}
}


func TestListValueSetLazyCompositeGrowthBudgetsBothSlicesAtomically(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, nil
	}
	value := Value{kind: KindList, listGenerator: generator}
	growthBytes := int64(2) * int64(unsafe.Sizeof(Value{}))
	entryBytes := int64(24)
	limited := NewEvaluationContextWithLimits(nil, 10, entryBytes+growthBytes-1)
	set := &listValueSet{}
	if err := set.addWithContext(value, limited, "lazy composite growth"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("insert below dual-slice budget = %v, want byte-limit error", err)
	}
	if len(set.composites) != 0 || cap(set.composites) != 0 ||
		len(set.lazyComposites) != 0 || cap(set.lazyComposites) != 0 {
		t.Fatalf("failed insertion mutated slices: composites=%d/%d lazy=%d/%d",
			len(set.composites), cap(set.composites), len(set.lazyComposites), cap(set.lazyComposites))
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, entryBytes+growthBytes)
	if err := set.addWithContext(value, allowed, "lazy composite growth"); err != nil {
		t.Fatalf("insert with exact dual-slice budget: %v", err)
	}
	if len(set.composites) != 1 || cap(set.composites) != 1 ||
		len(set.lazyComposites) != 1 || cap(set.lazyComposites) != 1 {
		t.Fatalf("successful insertion slices: composites=%d/%d lazy=%d/%d; want 1/1 each",
			len(set.composites), cap(set.composites), len(set.lazyComposites), cap(set.lazyComposites))
	}
	if got := allowed.BytesConsumed(); got != entryBytes+growthBytes {
		t.Fatalf("charged bytes = %d, want %d", got, entryBytes+growthBytes)
	}
}


func TestAddListValueSetBytesChecksOverflowAndNegativeComponents(t *testing.T) {
	maxInt64 := int64(^uint64(0) >> 1)
	for _, test := range []struct {
		name string
		left int64
		right int64
	}{
		{name: "positive overflow", left: maxInt64, right: 1},
		{name: "negative left", left: -1, right: 0},
		{name: "negative right", left: 0, right: -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := addListValueSetBytes(test.left, test.right); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("addListValueSetBytes(%d, %d) = %d, %v; want byte-limit error",
					test.left, test.right, got, err)
			}
		})
	}
	if got, err := addListValueSetBytes(17, 25); err != nil || got != 42 {
		t.Fatalf("valid sum = %d, %v; want 42, nil", got, err)
	}
}


func TestListValueSetEmptyFingerprintIsStillIndexed(t *testing.T) {
	value := ListValue(NumberFromInt64(1))
	set := &listValueSet{}
	set.addWithFingerprint(value, "", true)

	if len(set.composites) != 1 {
		t.Fatalf("composite entries = %d, want 1", len(set.composites))
	}
	if len(set.lazyComposites) != 0 {
		t.Fatalf("lazy composite entries = %d, want 0 for a valid empty fingerprint", len(set.lazyComposites))
	}
	if _, ok := set.fingerprinted[""]; !ok {
		t.Fatal("empty fingerprint was not indexed")
	}

	// Classification is driven by fingerprintOK, not by a sentinel string.
}


func TestListValueSetSliceGrowthRejectsInvalidAndOverflowingCapacities(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, tc := range []struct {
		name     string
		length   int
		capacity int
	}{
		{name: "negative length", length: -1, capacity: 0},
		{name: "capacity below length", length: 2, capacity: 1},
		{name: "capacity doubling overflow", length: maxInt, capacity: maxInt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if bytes, capacity, err := listValueSetSliceGrowthBytes(tc.length, tc.capacity); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("growth(%d, %d) = (%d, %d, %v); want byte-limit error",
					tc.length, tc.capacity, bytes, capacity, err)
			}
		})
	}
}

func TestListValueSetSliceGrowthDoesNotAllocateWhenCapacityRemains(t *testing.T) {
	bytes, capacity, err := listValueSetSliceGrowthBytes(2, 4)
	if err != nil {
		t.Fatalf("growth with spare capacity: %v", err)
	}
	if bytes != 0 || capacity != 4 {
		t.Fatalf("growth with spare capacity = (%d, %d); want (0, 4)", bytes, capacity)
	}
}


func TestGrowBudgetedValueSliceReservesBeforeAllocation(t *testing.T) {
	valueSize := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, valueSize-1)
	grown, err := growBudgetedValueSlice(nil, context, "test")
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("growth below budget = %v, want byte-limit error", err)
	}
	if grown != nil {
		t.Fatalf("failed growth returned slice with len/cap %d/%d, want nil", len(grown), cap(grown))
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed growth consumed %d bytes, want 0", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, valueSize)
	grown, err = growBudgetedValueSlice(nil, allowed, "test")
	if err != nil {
		t.Fatalf("growth at exact budget: %v", err)
	}
	if len(grown) != 0 || cap(grown) != 1 {
		t.Fatalf("grown slice len/cap = %d/%d, want 0/1", len(grown), cap(grown))
	}
	if got := allowed.BytesConsumed(); got != valueSize {
		t.Fatalf("successful growth charged %d bytes, want %d", got, valueSize)
	}
}

func TestGrowBudgetedValueSliceDoesNotChargeWithSpareCapacity(t *testing.T) {
	values := make([]Value, 1, 4)
	context := NewEvaluationContextWithLimits(nil, 10, 0)
	grown, err := growBudgetedValueSlice(values, context, "test")
	if err != nil {
		t.Fatal(err)
	}
	if cap(grown) != cap(values) || &grown[0] != &values[0] {
		t.Fatal("slice with spare capacity was unexpectedly replaced")
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("spare-capacity check consumed %d bytes, want 0", got)
	}
}
