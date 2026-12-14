package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestValueEqualityStateResumesAfterNestedListCancellation(t *testing.T) {
	firstCalls := 0
	secondCalls := 0
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		}),
	})
	second := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				cancel()
			}
			return NumberFromInt64(2), nil
		}),
	})
	left := ListValue(first, second)
	right := ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	)
	state := newValueEqualityState(left, right)

	if equal, err := state.Next(NewEvaluationContextWithContext(cancelContext)); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("calls after cancellation: first=%d second=%d, want 1 and 1", firstCalls, secondCalls)
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("calls after retry: first=%d second=%d, want completed first child retained", firstCalls, secondCalls)
	}

	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("completed Next = (%t, %v), want memoized equality", equal, err)
	}
}

func TestValueEqualityTransfersPendingStackReservationAcrossRetry(t *testing.T) {
	firstHost, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCalls, rightCalls := 0, 0
	left := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			leftCalls++
			return ListValue(NumberFromInt64(1)), nil
		}),
		NewThunk(func(*EvaluationContext) (Value, error) {
			leftCalls++
			cancel()
			return ListValue(NumberFromInt64(2)), nil
		}),
	})
	right := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			rightCalls++
			return ListValue(NumberFromInt64(1)), nil
		}),
		NewThunk(func(*EvaluationContext) (Value, error) {
			rightCalls++
			return ListValue(NumberFromInt64(2)), nil
		}),
	})
	state := newValueEqualityState(left, right)
	first := NewEvaluationContextWithContext(firstHost)
	if equal, err := state.Next(first); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	// The retained token survives the cancellation so a later context can adopt
	// it, but it owns one frame's worth of bytes per pending frame nested below
	// the root. This attempt had already popped its only nested frame, so the
	// token owns zero bytes and the first context must be fully refunded.
	if state.pendingReservation == nil || state.pending == nil || state.pendingReservation.Context() != first {
		t.Fatalf("pending equality frames were not retained by the first context: reservation=%v pending=%d",
			state.pendingReservation, len(state.pending))
	}
	retained := state.pendingReservation.Bytes()
	if first.BytesConsumed() != retained {
		t.Fatalf("first context charge=%d, want retained stack charge %d", first.BytesConsumed(), retained)
	}

	second := NewEvaluationContext()
	if equal, err := state.Next(second); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if first.BytesConsumed() != 0 || second.BytesConsumed() != 0 {
		t.Fatalf("charges after completion: first=%d second=%d, want both refunded", first.BytesConsumed(), second.BytesConsumed())
	}
	if state.pendingReservation != nil || state.pending != nil {
		t.Fatal("completed equality retained its stack reservation or frames")
	}
	// The second left thunk canceled its own attempt, so it must not publish a
	// memoized value for the canceled comparison. The healthy retry re-runs it
	// while every thunk that did publish is reused, so the left list is forced
	// one extra time and the right list is forced exactly once per item.
	if leftCalls != 3 || rightCalls != 2 {
		t.Fatalf("thunk calls = (%d, %d), want (3, 2): canceled thunk stays retryable", leftCalls, rightCalls)
	}
}

func TestDistinctFallbackResumesNestedEqualityAfterCancellation(t *testing.T) {
	firstCalls := 0
	secondCalls := 0
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	first := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		}),
	})
	second := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				cancel()
			}
			return NumberFromInt64(2), nil
		}),
	})
	// The fallback index retains key *values* as produced by tableRowKeyValue,
	// which wraps the selected key fields in one list. Seeding it with a whole
	// row would make the comparison short-circuit on a record/list kind
	// mismatch before any nested thunk is forced.
	existing := ListValue(ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
	))
	incoming := equalityRecord(t, RecordField{Name: "key", Value: ListValue(first, second)})
	iterator := &distinctTableIterator{
		keyNames: []string{"key"},
		seen:     make(map[string]struct{}),
		fallback: []Value{existing},
	}

	if keep, err := iterator.accept(incoming, NewEvaluationContextWithContext(cancelContext)); !errors.Is(err, context.Canceled) || keep {
		t.Fatalf("first accept = (%t, %v), want cancellation", keep, err)
	}
	if iterator.fallbackCursor != 0 || iterator.pendingEquality == nil {
		t.Fatalf("comparison checkpoint lost: cursor=%d pending=%t", iterator.fallbackCursor, iterator.pendingEquality != nil)
	}

	keep, err := iterator.accept(incoming, NewEvaluationContext())
	if err != nil || keep {
		t.Fatalf("retry accept = (%t, %v), want duplicate rejection", keep, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("nested thunk calls after retry: first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if iterator.index != 1 || iterator.fallbackCursor != 0 || iterator.pendingEquality != nil {
		t.Fatalf("committed duplicate state: index=%d cursor=%d pending=%t", iterator.index, iterator.fallbackCursor, iterator.pendingEquality != nil)
	}
}


func TestValueEqualityStateEnforcesDepthLimitWithoutGoRecursion(t *testing.T) {
	left := NumberFromInt64(1)
	right := NumberFromInt64(1)
	for i := 0; i < maxValueEqualityDepth+2; i++ {
		left = ListValue(left)
		right = ListValue(right)
	}
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("deep equality = (%t, %v), want depth-limit error", equal, err)
	}
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("repeated deep equality = (%t, %v), want stable depth-limit error", equal, err)
	}
}

func TestValueEqualityStateStopsCyclicLazyList(t *testing.T) {
	var cyclic Value
	cyclic = lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return cyclic, nil }),
	})
	state := newValueEqualityState(cyclic, cyclic)
	if equal, err := state.Next(NewEvaluationContext()); !errors.Is(err, ErrValueEqualityDepthLimit) || equal {
		t.Fatalf("cyclic equality = (%t, %v), want depth-limit error", equal, err)
	}
}



func equalityRecord(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil {
		t.Fatalf("RecordValue() error = %v", err)
	}
	return value
}

func TestValueEqualityStateResumesAfterTraversalBudgetExhaustion(t *testing.T) {
	left := equalityRecord(t, RecordField{Name: "nested", Value: equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})})
	right := equalityRecord(t, RecordField{Name: "nested", Value: equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})})
	state := newValueEqualityState(left, right)

	limited := NewEvaluationContextWithRowLimit(context.Background(), 1)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want traversal budget error", equal, err)
	}

	// The root record pair was committed before the nested pair reservation
	// failed. A fresh context resumes at that nested pair.
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("completed Next = (%t, %v), want memoized equality", equal, err)
	}
}

func TestValueEqualityStateChargesRecordAndScalarPairs(t *testing.T) {
	left := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	right := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	state := newValueEqualityState(left, right)
	ctx := NewEvaluationContextWithRowLimit(context.Background(), 2)
	if equal, err := state.Next(ctx); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("Next = (%t, %v), want budget error before third pair", equal, err)
	}
	if got := ctx.RowsConsumed(); got != 2 {
		t.Fatalf("RowsConsumed = %d, want 2", got)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
}


func TestValueEqualityStateResumesAfterWorkStackByteBudgetExhaustion(t *testing.T) {
	left := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	right := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	state := newValueEqualityState(left, right)

	limited := NewEvaluationContextWithLimits(context.Background(), 100, 1)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationByteLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want work-stack byte budget error", equal, err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("failed reservation consumed %d bytes, want atomic zero", got)
	}

	retry := NewEvaluationContextWithLimits(context.Background(), 100, 4096)
	if equal, err := state.Next(retry); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("completed equality retained %d stack bytes, want all frame reservations released", got)
	}
}

func TestValueEqualityReusesReservedChildFrameAfterRowBudgetRetry(t *testing.T) {
	left := equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(7)})
	right := equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(7)})
	state := newValueEqualityState(left, right)

	first := NewEvaluationContextWithLimits(context.Background(), 1, valueEqualityPairRetainedBytes)
	if equal, err := state.Next(first); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("first Next = (%t, %v), want row budget error", equal, err)
	}
	if !state.pending[0].childFrameReserved {
		t.Fatal("child frame reservation checkpoint was not retained")
	}
	if got := state.pendingReservation.Bytes(); got != valueEqualityPairRetainedBytes {
		t.Fatalf("retained frame reservation = %d, want %d", got, valueEqualityPairRetainedBytes)
	}

	// Exactly one frame's capacity is available. A duplicate reservation on
	// retry would fail before the field comparison can complete.
	retry := NewEvaluationContextWithLimits(context.Background(), 100, valueEqualityPairRetainedBytes)
	if equal, err := state.Next(retry); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("bytes after retry: first=%d retry=%d, want both zero", first.BytesConsumed(), retry.BytesConsumed())
	}
}

func TestValueEqualityStateDoesNotCommitContainerBeforeStackReservation(t *testing.T) {
	left := equalityRecord(t, RecordField{Name: "nested", Value: NumberFromInt64(7)})
	right := equalityRecord(t, RecordField{Name: "nested", Value: NumberFromInt64(7)})
	state := newValueEqualityState(left, right)

	limited := NewEvaluationContextWithLimits(context.Background(), 100, 1)
	if _, err := state.Next(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error = %v, want byte budget error", err)
	}
	if len(state.pending) != 1 || state.pending[0].left.Kind() != KindRecord {
		t.Fatalf("container checkpoint changed on failed reservation: %#v", state.pending)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
}


func TestValueEqualityStateProcessesWideListsIncrementally(t *testing.T) {
	leftCalls := []int{0, 0, 0}
	rightCalls := []int{0, 0, 0}
	makeList := func(calls []int) Value {
		thunks := make([]*Thunk, len(calls))
		for i := range calls {
			index := i
			thunks[i] = NewThunk(func(*EvaluationContext) (Value, error) {
				calls[index]++
				return NumberFromInt64(int64(index + 1)), nil
			})
		}
		return lazyListValue(thunks)
	}
	state := newValueEqualityState(makeList(leftCalls), makeList(rightCalls))
	limited := NewEvaluationContextWithRowLimit(context.Background(), 3)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want row budget error", equal, err)
	}
	if leftCalls[0] != 1 || rightCalls[0] != 1 {
		t.Fatalf("first item calls = (%v, %v), want first pair forced once", leftCalls, rightCalls)
	}
	if leftCalls[1] != 0 || rightCalls[1] != 0 {
		t.Fatalf("second item was eagerly forced: (%v, %v)", leftCalls, rightCalls)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	for i := range leftCalls {
		if leftCalls[i] != 1 || rightCalls[i] != 1 {
			t.Fatalf("item %d calls = (%v, %v), want exactly once", i, leftCalls, rightCalls)
		}
	}
}

func TestValueEqualityStateProcessesWideRecordsIncrementally(t *testing.T) {
	leftCalls := []int{0, 0, 0}
	rightCalls := []int{0, 0, 0}
	makeRecord := func(calls []int) Value {
		fields := make([]LazyRecordField, len(calls))
		for i := range calls {
			index := i
			fields[i] = LazyRecordField{
				Name: string(rune('a' + i)),
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					calls[index]++
					return NumberFromInt64(int64(index + 1)), nil
				}),
			}
		}
		return lazyRecordValue(fields)
	}
	state := newValueEqualityState(makeRecord(leftCalls), makeRecord(rightCalls))
	limited := NewEvaluationContextWithRowLimit(context.Background(), 2)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want row budget error", equal, err)
	}
	if leftCalls[0] != 1 || rightCalls[0] != 1 {
		t.Fatalf("first field calls = (%v, %v), want first pair forced once", leftCalls, rightCalls)
	}
	if leftCalls[1] != 0 || rightCalls[1] != 0 {
		t.Fatalf("second field was eagerly forced: (%v, %v)", leftCalls, rightCalls)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	for i := range leftCalls {
		if leftCalls[i] != 1 || rightCalls[i] != 1 {
			t.Fatalf("field %d calls = (%v, %v), want exactly once", i, leftCalls, rightCalls)
		}
	}
}


func equalityGenerator(values []Value, nextError func(int64) error) Value {
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		if nextError != nil {
			if err := nextError(index); err != nil {
				return Value{}, false, err
			}
		}
		if index >= int64(len(values)) {
			return Value{}, false, nil
		}
		return values[index], true, nil
	}
	return Value{kind: KindList, listGenerator: generator}
}

func TestValueEqualityStateStreamsDynamicLists(t *testing.T) {
	left := equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)}, nil)
	right := equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)}, nil)
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("dynamic equality = (%t, %v), want equal", equal, err)
	}
}

func TestValueEqualityStateDetectsDynamicListLengthMismatch(t *testing.T) {
	left := equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil)
	right := equalityGenerator([]Value{NumberFromInt64(1)}, nil)
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContext()); err != nil || equal {
		t.Fatalf("dynamic length mismatch = (%t, %v), want unequal", equal, err)
	}
}

func TestValueEqualityStateResumesAfterOneSidedDynamicRead(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	defer cancel()
	rightCalls := 0
	left := equalityGenerator([]Value{NumberFromInt64(10), NumberFromInt64(20)}, nil)
	right := equalityGenerator([]Value{NumberFromInt64(10), NumberFromInt64(20)}, func(index int64) error {
		rightCalls++
		if index == 0 && rightCalls == 1 {
			cancel()
			return context.Canceled
		}
		return nil
	})
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContextWithContext(cancelled)); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first Next = (%t, %v), want cancellation after left read", equal, err)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	// Four calls: the canceled index-0 attempt, the retried index 0, index 1, and
	// the index-2 EOF probe. The probe runs the error hook before the length
	// check, so it increments the counter even though it publishes no value.
	if rightCalls != 4 {
		t.Fatalf("right generator calls = %d, want 4 (canceled attempt, retry index 0, index 1, EOF probe)", rightCalls)
	}
	if left.listGenerator == nil || len(left.listGenerator.items) != 2 {
		t.Fatalf("left generator produced %d items, want exactly 2", len(left.listGenerator.items))
	}
}


func TestValueEqualityStateResumesDynamicListAfterRowBudget(t *testing.T) {
	left := equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil)
	right := equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil)
	state := newValueEqualityState(left, right)
	limited := NewEvaluationContextWithRowLimit(context.Background(), 2)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want row budget error", equal, err)
	}
	if got := len(left.listGenerator.items); got != 1 {
		t.Fatalf("left generated items = %d, want one buffered item", got)
	}
	if got := len(right.listGenerator.items); got != 0 {
		t.Fatalf("right generated items = %d, want no item before budget retry", got)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if len(left.listGenerator.items) != 2 || len(right.listGenerator.items) != 2 {
		t.Fatalf("generated item counts = (%d, %d), want (2, 2)", len(left.listGenerator.items), len(right.listGenerator.items))
	}
}


func TestDistinctFallbackStreamsDynamicListEqualityAcrossRetry(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	defer cancel()
	rightCalls := 0
	// See TestDistinctFallbackResumesNestedEqualityAfterCancellation: the
	// fallback index retains tableRowKeyValue key values, not whole rows.
	existing := ListValue(equalityGenerator([]Value{
		NumberFromInt64(1), NumberFromInt64(2),
	}, nil))
	incoming := equalityRecord(t, RecordField{Name: "key", Value: equalityGenerator([]Value{
		NumberFromInt64(1), NumberFromInt64(2),
	}, func(index int64) error {
		rightCalls++
		if index == 0 && rightCalls == 1 {
			cancel()
			return context.Canceled
		}
		return nil
	})})
	iterator := &distinctTableIterator{
		keyNames: []string{"key"},
		seen:     make(map[string]struct{}),
		fallback: []Value{existing},
	}
	if keep, err := iterator.accept(incoming, NewEvaluationContextWithContext(cancelled)); !errors.Is(err, context.Canceled) || keep {
		t.Fatalf("first accept = (%t, %v), want cancellation", keep, err)
	}
	if iterator.pendingEquality == nil || iterator.fallbackCursor != 0 {
		t.Fatalf("dynamic comparison checkpoint lost: pending=%t cursor=%d", iterator.pendingEquality != nil, iterator.fallbackCursor)
	}
	if keep, err := iterator.accept(incoming, NewEvaluationContext()); err != nil || keep {
		t.Fatalf("retry accept = (%t, %v), want duplicate rejection", keep, err)
	}
	if iterator.pendingEquality != nil || iterator.fallbackCursor != 0 || iterator.index != 1 {
		t.Fatalf("committed duplicate state: pending=%t cursor=%d index=%d", iterator.pendingEquality != nil, iterator.fallbackCursor, iterator.index)
	}
	if rightCalls != 4 {
		t.Fatalf("right generator calls = %d, want 4 (transient error, two values, EOF)", rightCalls)
	}
}


func TestValueEqualityStateClearsRetainedFramesOnCompletion(t *testing.T) {
	state := newValueEqualityState(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
	)
	state.pending = make([]valueEqualityPair, 1, 16)
	state.pending[0] = valueEqualityPair{left: ListValue(NumberFromInt64(1), NumberFromInt64(2)), right: ListValue(NumberFromInt64(1), NumberFromInt64(2))}
	backing := state.pending[:cap(state.pending)]
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("Next = (%t, %v), want equal", equal, err)
	}
	if state.pending != nil {
		t.Fatalf("pending stack = %#v, want nil after completion", state.pending)
	}
	for i, frame := range backing {
		if frame.left.Kind() != KindInvalid || frame.right.Kind() != KindInvalid {
			t.Fatalf("retained frame %d still references values: %#v", i, frame)
		}
	}
}

func TestValueEqualityStateClearsRetainedFramesOnMismatch(t *testing.T) {
	state := newValueEqualityState(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		ListValue(NumberFromInt64(9), NumberFromInt64(2)),
	)
	state.pending = make([]valueEqualityPair, 1, 16)
	state.pending[0] = valueEqualityPair{left: ListValue(NumberFromInt64(1), NumberFromInt64(2)), right: ListValue(NumberFromInt64(9), NumberFromInt64(2))}
	backing := state.pending[:cap(state.pending)]
	if equal, err := state.Next(NewEvaluationContext()); err != nil || equal {
		t.Fatalf("Next = (%t, %v), want unequal", equal, err)
	}
	if state.pending != nil {
		t.Fatalf("pending stack = %#v, want nil after mismatch", state.pending)
	}
	for i, frame := range backing {
		if frame.left.Kind() != KindInvalid || frame.right.Kind() != KindInvalid {
			t.Fatalf("retained frame %d still references values: %#v", i, frame)
		}
	}
}


func TestValueEqualityStateComparesDynamicAndKnownLengthLists(t *testing.T) {
	cases := []struct {
		name string
		left func() Value
		right func() Value
		want bool
	}{
		{
			name: "dynamic left equals known right",
			left: func() Value { return equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil) },
			right: func() Value { return ListValue(NumberFromInt64(1), NumberFromInt64(2)) },
			want: true,
		},
		{
			name: "known left equals dynamic right",
			left: func() Value { return ListValue(NumberFromInt64(1), NumberFromInt64(2)) },
			right: func() Value { return equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil) },
			want: true,
		},
		{
			name: "dynamic left is shorter",
			left: func() Value { return equalityGenerator([]Value{NumberFromInt64(1)}, nil) },
			right: func() Value { return ListValue(NumberFromInt64(1), NumberFromInt64(2)) },
			want: false,
		},
		{
			name: "known left is shorter",
			left: func() Value { return ListValue(NumberFromInt64(1)) },
			right: func() Value { return equalityGenerator([]Value{NumberFromInt64(1), NumberFromInt64(2)}, nil) },
			want: false,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			state := newValueEqualityState(test.left(), test.right())
			got, err := state.Next(NewEvaluationContext())
			if err != nil || got != test.want {
				t.Fatalf("Next = (%t, %v), want (%t, nil)", got, err, test.want)
			}
			if !state.done || state.pending != nil {
				t.Fatalf("terminal state: done=%t pending=%d, want done and released stack", state.done, len(state.pending))
			}
		})
	}
}

func TestValueEqualityResumesInsideStructuredErrorReason(t *testing.T) {
	calls := 0
	cancelContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftReason := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				cancel()
			}
			return NumberFromInt64(42), nil
		}),
	})
	rightReason := ListValue(NumberFromInt64(42))
	left := ErrorValue("calculation failed", leftReason)
	right := ErrorValue("calculation failed", rightReason)
	state := newValueEqualityState(left, right)

	if equal, err := state.Next(NewEvaluationContextWithContext(cancelContext)); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first Next = (%t, %v), want cancellation", equal, err)
	}
	if calls != 1 {
		t.Fatalf("reason thunk calls after cancellation = %d, want 1", calls)
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
	if calls != 2 {
		t.Fatalf("reason thunk calls after retry = %d, want 2: a thunk canceled mid-production stays retryable", calls)
	}
}

func TestValueEqualityResumesStructuredErrorAfterStackBudgetExhaustion(t *testing.T) {
	left := ErrorValue("failed", TextValue("reason"))
	right := ErrorValue("failed", TextValue("reason"))
	state := newValueEqualityState(left, right)

	limited := NewEvaluationContextWithLimits(context.Background(), 100, 1)
	if equal, err := state.Next(limited); !errors.Is(err, ErrEvaluationByteLimit) || equal {
		t.Fatalf("limited Next = (%t, %v), want byte budget error", equal, err)
	}
	if len(state.pending) != 1 || state.pending[0].left.Kind() != KindError {
		t.Fatalf("error pair checkpoint changed on failed reservation: %#v", state.pending)
	}

	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("retry Next = (%t, %v), want equal", equal, err)
	}
}

func TestValueEqualityKeepsOriginalReservationWhenContextTransferFails(t *testing.T) {
	left := equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(11)})
	right := equalityRecord(t, RecordField{Name: "value", Value: NumberFromInt64(11)})
	state := newValueEqualityState(left, right)

	origin := NewEvaluationContextWithLimits(context.Background(), 1, valueEqualityPairRetainedBytes)
	if equal, err := state.Next(origin); !errors.Is(err, ErrEvaluationRowLimit) || equal {
		t.Fatalf("initial Next = (%t, %v), want row budget interruption", equal, err)
	}
	reservation := state.pendingReservation
	if reservation == nil || reservation.Bytes() != valueEqualityPairRetainedBytes || reservation.Context() != origin {
		t.Fatal("initial comparison did not retain its stack reservation in the origin context")
	}
	originCharge := origin.BytesConsumed()

	undersized := NewEvaluationContextWithLimits(context.Background(), 100, valueEqualityPairRetainedBytes-1)
	if equal, err := state.Next(undersized); !errors.Is(err, ErrEvaluationByteLimit) || equal {
		t.Fatalf("Next with undersized destination = (%t, %v), want byte limit", equal, err)
	}
	if state.pendingReservation != reservation {
		t.Fatal("failed context transfer replaced the reservation token")
	}
	if reservation.Context() != origin || reservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatal("failed context transfer changed reservation ownership or balance")
	}
	if origin.BytesConsumed() != originCharge || undersized.BytesConsumed() != 0 {
		t.Fatalf("charges after failed transfer: origin=%d (want %d), destination=%d (want 0)", origin.BytesConsumed(), originCharge, undersized.BytesConsumed())
	}

	retry := NewEvaluationContextWithLimits(context.Background(), 100, valueEqualityPairRetainedBytes)
	if equal, err := state.Next(retry); err != nil || !equal {
		t.Fatalf("retry after failed transfer = (%t, %v), want equal", equal, err)
	}
	if origin.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("charges after successful retry: origin=%d retry=%d, want both zero", origin.BytesConsumed(), retry.BytesConsumed())
	}
}


// P10-2052 connects nested List Generator panic recovery to the resumable
// structural Equality state. The first inner production is canceled and panics;
// a later equality attempt must retry the generator without losing its cursor.
func TestValueEqualityResumesAfterNestedGeneratorCanceledPanic(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	var innerCalls, outerCalls int
	inner := &listGeneratorData{}
	inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index != 0 {
			return Value{}, false, nil
		}
		innerCalls++
		if innerCalls == 1 {
			cancel()
			panic("canceled equality inner generator panic")
		}
		if innerCalls == 2 {
			return NumberFromInt64(2052), true, nil
		}
		return Value{}, false, errors.New("inner generator invoked unexpectedly")
	}
	innerList := Value{kind: KindList, listGenerator: inner}

	outer := &listGeneratorData{}
	outer.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		outerCalls++
		value, err := innerList.ListItem(ctx, index)
		if errors.Is(err, ErrListIndexOutOfRange) {
			return Value{}, false, nil
		}
		if err != nil {
			return Value{}, false, err
		}
		return value, true, nil
	}
	left := Value{kind: KindList, listGenerator: outer}
	right := ListValue(NumberFromInt64(2052))
	state := newValueEqualityState(left, right)

	if equal, err := state.Next(NewEvaluationContextWithContext(host)); equal || !errors.Is(err, context.Canceled) {
		t.Fatalf("first equality Next = (%t, %v), want cancellation", equal, err)
	}
	if innerCalls != 1 || outerCalls != 1 {
		t.Fatalf("producer calls after canceled attempt: inner=%d outer=%d, want 1 each", innerCalls, outerCalls)
	}
	if len(state.pending) == 0 {
		t.Fatal("canceled equality discarded its dynamic List frame")
	}

	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality Next = (%t, %v), want equal", equal, err)
	}
	// The inner generator is probed only for index 0 (its callback returns early
	// for any other index), so it observes the canceled attempt plus one retry.
	// The outer generator additionally performs the index-1 EOF probe.
	if innerCalls != 2 || outerCalls != 3 {
		t.Fatalf("producer calls after retry: inner=%d outer=%d, want inner=2 and outer=3 (canceled attempt, retry, EOF probe)", innerCalls, outerCalls)
	}
	if state.pending != nil || state.pendingReservation != nil {
		t.Fatal("completed equality retained pending frames or reservation")
	}
	if equal, err := state.Next(NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("completed equality replay = (%t, %v), want memoized equality", equal, err)
	}
	if innerCalls != 2 || outerCalls != 3 {
		t.Fatalf("completed equality replayed producers: inner=%d outer=%d", innerCalls, outerCalls)
	}
}
