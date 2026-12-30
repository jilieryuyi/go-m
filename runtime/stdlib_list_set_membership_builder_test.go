package runtime

import (
	"errors"
	"strings"
	"testing"
	"unsafe"
)

func TestListSetMembershipBuilderCloseReleasesPartialIndexAndPendingValue(t *testing.T) {
	builder, err := newListSetMembershipBuilder(
		ListValue(NumberFromInt64(11), NumberFromInt64(12)),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationContextWithLimits(nil, 20, 66)
	if done, advanceErr := builder.advance(limited, "intersect", 2); !errors.Is(advanceErr, ErrEvaluationByteLimit) || done {
		t.Fatalf("advance = done:%t err:%v; want retryable byte-limit error", done, advanceErr)
	}
	if len(builder.set.scalars) != 1 || !builder.hasPending || builder.pending.String() != "12" {
		t.Fatalf("expected one indexed value and pending second item: scalars:%d hasPending:%t pending:%v",
			len(builder.set.scalars), builder.hasPending, builder.pending)
	}
	if err := builder.close("intersect", 2); err != nil {
		t.Fatalf("close builder: %v", err)
	}
	if builder.iterator != nil || builder.hasPending || builder.pending.Kind() != KindInvalid {
		t.Fatalf("builder retained iterator or pending item after close: iterator:%v hasPending:%t pending:%#v",
			builder.iterator, builder.hasPending, builder.pending)
	}
	if len(builder.set.scalars) != 0 || len(builder.set.composites) != 0 || len(builder.set.lazyComposites) != 0 || len(builder.set.fingerprinted) != 0 {
		t.Fatalf("builder retained partial index after close: %#v", builder.set)
	}
	if err := builder.close("intersect", 2); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
}

func TestListSetMembershipBuilderCannotAdvanceAfterClose(t *testing.T) {
	builder, err := newListSetMembershipBuilder(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := builder.close("intersect", 2); err != nil {
		t.Fatalf("close builder: %v", err)
	}
	if done, advanceErr := builder.advance(NewEvaluationContext(), "intersect", 2); !errors.Is(advanceErr, errListSetMembershipBuilderClosed) || done {
		t.Fatalf("advance after close = done:%t err:%v; want closed-builder error", done, advanceErr)
	}
	if builder.done {
		t.Fatal("advancing a closed builder incorrectly marked it complete")
	}
}

func TestListSetMembershipBuildersCloseEarlierInputsWhenInitializationFails(t *testing.T) {
	first := &listGeneratorData{}
	first.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(1), true, nil
		}
		return Value{}, false, nil
	}
	builders, err := newListSetMembershipBuilders(
		[]Value{
			{kind: KindList, listGenerator: first},
			{kind: KindList}, // Invalid list representation fails after input 1 is initialized.
		},
		NewEvaluationContext(),
		"intersect",
	)
	if err == nil || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("initialize builders error = %v; want input-2 type mismatch", err)
	}
	if !strings.Contains(err.Error(), "List.intersect input 2") {
		t.Fatalf("initialization error lacks failing input index: %v", err)
	}
	if builders != nil {
		t.Fatalf("partially initialized builders escaped on failure: %#v", builders)
	}
}

func TestListSetMembershipBuilderResumesAfterByteBudgetFailure(t *testing.T) {
	first := NumberFromInt64(10)
	key, ok := scalarListValueKey(first)
	if !ok {
		t.Fatal("first scalar did not produce a membership key")
	}
	// Match the exact scalar-entry reservation. The key's canonical text is
	// part of the accounted storage, so a fixed 64-byte budget is too small
	// for multi-digit numbers and would fail before the first entry is added.
	entryBytes := int64(64 + len(key.text))

	builder, err := newListSetMembershipBuilder(
		ListValue(first, NumberFromInt64(20)),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)

	firstContext := NewEvaluationContextWithLimits(nil, 10, entryBytes)
	if done, buildErr := builder.advance(firstContext, "intersect", 2); !errors.Is(buildErr, ErrEvaluationByteLimit) || done {
		t.Fatalf("first advance = done:%t err:%v; want retryable byte-limit error", done, buildErr)
	}
	if got := firstContext.BytesConsumed(); got != entryBytes {
		t.Fatalf("first context consumed %d bytes, want completed first entry reservation %d", got, entryBytes)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 10, entryBytes)
	done, err := builder.advance(retryContext, "intersect", 2)
	if err != nil || !done {
		t.Fatalf("retry advance = done:%t err:%v; want completed index", done, err)
	}
	if got := retryContext.BytesConsumed(); got != entryBytes {
		t.Fatalf("retry context consumed %d bytes, want only the pending entry (%d)", got, entryBytes)
	}

	for _, candidate := range []int64{10, 20} {
		cursor := 0
		found, containsErr := builder.set.contains(NumberFromInt64(candidate), retryContext, &cursor)
		if containsErr != nil || !found {
			t.Fatalf("membership index contains %d = %t, err=%v", candidate, found, containsErr)
		}
	}
}

func TestListSetFilterListsValueRetriesMembershipPreparation(t *testing.T) {
	result, err := listSetFilterListsValue(
		ListValue(
			ListValue(NumberFromInt64(10), NumberFromInt64(20)),
			ListValue(NumberFromInt64(20), NumberFromInt64(30)),
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List-set result iterator: %v", closeErr)
		}
	})

	// The retry must reach the membership-entry reservation, not fail
	// earlier while growing the retained outer-input slice or allocating the
	// builder/membership state. Derive those costs from the actual Go layouts.
	key, ok := scalarListValueKey(NumberFromInt64(20))
	if !ok {
		t.Fatal("membership scalar did not produce a key")
	}
	entryBytes := int64(64 + len(key.text))
	outerGrowthBytes := int64(unsafe.Sizeof(Value{}))
	builderStateBytes := int64(unsafe.Sizeof(listSetMembershipBuilder{})) + int64(unsafe.Sizeof(listValueSet{}))
	limitedBudget := outerGrowthBytes + builderStateBytes + entryBytes - 1

	limited := NewEvaluationContextWithLimits(nil, 20, limitedBudget)
	if _, ok, nextErr := iterator.NextWithContext(limited); !errors.Is(nextErr, ErrEvaluationByteLimit) || ok {
		t.Fatalf("limited first result = ok:%t err:%v; want retryable membership-entry byte-limit error", ok, nextErr)
	}
	wantLimitedBytes := outerGrowthBytes + builderStateBytes
	if got := limited.BytesConsumed(); got != wantLimitedBytes {
		t.Fatalf("limited bytes consumed = %d, want outer and builder state reservations %d before the membership entry fails", got, wantLimitedBytes)
	}

	// The builder and its pending item survive the failed reservation. A fresh
	// context can finish indexing both membership values and publish the
	// first intersected output.
	retry := NewEvaluationContextWithLimits(nil, 20, 4096)
	value, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || value.String() != "20" {
		t.Fatalf("retried first result = %v, ok:%t err:%v; want 20", value, ok, err)
	}
	if got, minimum := retry.BytesConsumed(), 3*entryBytes; got < minimum {
		t.Fatalf("retry bytes consumed = %d, want at least three scalar index entries (%d)", got, minimum)
	}
}

func TestListSetMembershipBuilderResumesStructuralDuplicateComparison(t *testing.T) {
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
	source := ListValue(
		ListValue(NumberFromInt64(7)),
		Value{kind: KindList, listGenerator: nested},
		ListValue(NumberFromInt64(9)),
	)
	builder, err := newListSetMembershipBuilder(source, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)

	if done, err := builder.advance(NewEvaluationContext(), "intersect", 2); !errors.Is(err, ErrEvaluationRowLimit) || done {
		t.Fatalf("first advance = done:%t err:%v; want retryable structural comparison error", done, err)
	}
	if len(builder.set.composites) != 1 || len(builder.set.lazyComposites) != 0 ||
		builder.duplicateCursor != 0 || !builder.hasPending || builder.pending.Kind() != KindList {
		t.Fatalf("partial builder state = composites:%d lazy:%d cursor:%d pending:%t kind:%v; want the first composite indexed and the second item retained at comparison 0",
			len(builder.set.composites), len(builder.set.lazyComposites), builder.duplicateCursor,
			builder.hasPending, builder.pending.Kind())
	}

	done, err := builder.advance(NewEvaluationContext(), "intersect", 2)
	if err != nil || !done {
		t.Fatalf("retry advance = done:%t err:%v; want completed index", done, err)
	}
	if len(builder.set.composites) != 2 || len(builder.set.lazyComposites) != 1 {
		t.Fatalf("index entries after retry = eager:%d lazy:%d; want two unique composites: the first eager value and the lazy value (third item duplicates the lazy value)",
			len(builder.set.composites), len(builder.set.lazyComposites))
	}
	if builder.itemIndex != 3 {
		t.Fatalf("builder item index = %d, want 3", builder.itemIndex)
	}
}

func TestListSetMembershipBuilderResumesNestedRecordEquality(t *testing.T) {
	failed := false
	nested := &listGeneratorData{}
	nested.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 && !failed {
			failed = true
			return Value{}, false, ErrEvaluationRowLimit
		}
		if index == 0 {
			return NumberFromInt64(42), true, nil
		}
		return Value{}, false, nil
	}
	original, err := RecordValue(RecordField{
		Name:  "payload",
		Value: Value{kind: KindList, listGenerator: nested},
	})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := RecordValue(RecordField{
		Name:  "payload",
		Value: ListValue(NumberFromInt64(42)),
	})
	if err != nil {
		t.Fatal(err)
	}
	builder, err := newListSetMembershipBuilder(ListValue(original, candidate), NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)

	if done, err := builder.advance(NewEvaluationContext(), "intersect", 2); !errors.Is(err, ErrEvaluationRowLimit) || done {
		t.Fatalf("first record-index advance = done:%t err:%v; want retryable nested equality failure", done, err)
	}
	if builder.duplicateCursor != 0 || builder.itemIndex != 1 || len(builder.set.composites) != 1 {
		t.Fatalf("record builder checkpoint = cursor:%d item:%d composites:%d; want 0, 1, 1",
			builder.duplicateCursor, builder.itemIndex, len(builder.set.composites))
	}

	done, err := builder.advance(NewEvaluationContext(), "intersect", 2)
	if err != nil || !done {
		t.Fatalf("record-index retry = done:%t err:%v; want completed index", done, err)
	}
	if builder.itemIndex != 2 || len(builder.set.composites) != 1 {
		t.Fatalf("record index after retry = item:%d composites:%d; want 2, 1",
			builder.itemIndex, len(builder.set.composites))
	}
}

func TestListSetMembershipBuilderClosesCursorAtEOF(t *testing.T) {
	builder, err := newListSetMembershipBuilder(ListValue(NumberFromInt64(1)), NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)
	done, err := builder.advance(NewEvaluationContext(), "intersect", 2)
	if err != nil || !done {
		t.Fatalf("advance = done:%t err:%v; want complete", done, err)
	}
	if builder.iterator != nil {
		t.Fatal("membership builder retained its iterator after EOF")
	}
	if !builder.done {
		t.Fatal("membership builder did not record completion")
	}
}

func TestListSetMembershipBuilderClosesCursorAfterPermanentReadError(t *testing.T) {
	terminal := errors.New("terminal source failure")
	generator := &listGeneratorData{}
	generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, terminal
	}
	builder, err := newListSetMembershipBuilder(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "difference", 3)
	done, err := builder.advance(NewEvaluationContext(), "difference", 3)
	if done || !errors.Is(err, terminal) {
		t.Fatalf("advance = done:%t err:%v; want terminal source failure", done, err)
	}
	if builder.iterator != nil {
		t.Fatal("membership builder retained its iterator after permanent failure")
	}
}

func TestListSetMembershipBuilderReleasesPartialIndexOnPermanentReadFailure(t *testing.T) {
	terminal := errors.New("membership source failed after a prefix")
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(17), true, nil
		}
		return Value{}, false, terminal
	}
	builder, err := newListSetMembershipBuilder(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)
	if done, advanceErr := builder.advance(NewEvaluationContext(), "intersect", 2); done || !errors.Is(advanceErr, terminal) {
		t.Fatalf("advance = done:%t err:%v; want permanent source failure", done, advanceErr)
	}
	if !builder.closed || builder.iterator != nil || builder.hasPending || builder.pending.Kind() != KindInvalid {
		t.Fatalf("failed builder retained live state: closed:%t iterator:%v pending:%#v hasPending:%t",
			builder.closed, builder.iterator, builder.pending, builder.hasPending)
	}
	if len(builder.set.scalars) != 0 || len(builder.set.composites) != 0 || len(builder.set.lazyComposites) != 0 || len(builder.set.fingerprinted) != 0 {
		t.Fatalf("failed builder retained partial membership index: %#v", builder.set)
	}
	if _, secondErr := builder.advance(NewEvaluationContext(), "intersect", 2); secondErr == nil || secondErr.Error() != advanceErrorMessage(builder.terminalErr) {
		t.Fatalf("subsequent advance error = %v; want retained terminal error %v", secondErr, builder.terminalErr)
	}
}

func advanceErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestListSetMembershipBuilderRetainsPermanentReadFailure(t *testing.T) {
	terminal := errors.New("permanent membership source failure")
	generator := &listGeneratorData{}
	generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, terminal
	}
	builder, err := newListSetMembershipBuilder(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 2)

	_, firstErr := builder.advance(NewEvaluationContext(), "intersect", 2)
	if !errors.Is(firstErr, terminal) {
		t.Fatalf("first advance error = %v; want permanent source failure", firstErr)
	}
	if builder.iterator != nil || builder.terminalErr == nil {
		t.Fatalf("terminal state = iterator:%v terminalErr:%v; want closed iterator and retained error", builder.iterator, builder.terminalErr)
	}

	_, secondErr := builder.advance(NewEvaluationContext(), "intersect", 2)
	if !errors.Is(secondErr, terminal) {
		t.Fatalf("second advance error = %v; want the same permanent source failure", secondErr)
	}
	if secondErr.Error() != firstErr.Error() {
		t.Fatalf("terminal error changed on repeated advance: first=%q second=%q", firstErr, secondErr)
	}
}

func TestListSetFilterListsValueReservesMembershipStateBeforeAllocation(t *testing.T) {
	result, err := listSetFilterListsValue(
		ListValue(
			ListValue(NumberFromInt64(10), NumberFromInt64(20)),
			ListValue(NumberFromInt64(20), NumberFromInt64(30)),
			ListValue(NumberFromInt64(20), NumberFromInt64(40)),
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List-set result iterator: %v", closeErr)
		}
	})

	outerStorage := int64(2) * int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 20, outerStorage)
	if _, ok, nextErr := iterator.NextWithContext(limited); !errors.Is(nextErr, ErrEvaluationByteLimit) || ok {
		t.Fatalf("limited first result = ok:%t err:%v; want retryable membership-state allocation budget error", ok, nextErr)
	}

	retry := NewEvaluationContextWithLimits(nil, 20, 4096)
	value, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || value.String() != "20" {
		t.Fatalf("retried first result = %v, ok:%t err:%v; want 20", value, ok, err)
	}
}

func TestListSetOuterInputGrowthBudgetFailureRetainsConsumedItem(t *testing.T) {
	reads := make(map[int64]int)
	outer := &listGeneratorData{}
	outer.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		reads[index]++
		switch index {
		case 0:
			return ListValue(NumberFromInt64(1), NumberFromInt64(2)), true, nil
		case 1:
			return ListValue(NumberFromInt64(2), NumberFromInt64(3)), true, nil
		case 2:
			return ListValue(NumberFromInt64(2), NumberFromInt64(4)), true, nil
		default:
			return Value{}, false, nil
		}
	}
	result, err := listSetFilterListsValue(Value{kind: KindList, listGenerator: outer}, NewEvaluationContext(), "intersect")
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List-set result iterator: %v", closeErr)
		}
	})

	limited := NewEvaluationContextWithLimits(nil, 20, 0)
	if _, ok, nextErr := iterator.NextWithContext(limited); !errors.Is(nextErr, ErrEvaluationByteLimit) || ok {
		t.Fatalf("limited first result = ok:%t err:%v; want outer-input growth budget error", ok, nextErr)
	}
	if reads[1] != 1 {
		t.Fatalf("second outer input was read %d times before retry, want once", reads[1])
	}

	retry := NewEvaluationContextWithLimits(nil, 20, 4096)
	value, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || value.String() != "2" {
		t.Fatalf("retried first result = %v, ok:%t err:%v; want 2", value, ok, err)
	}
	if reads[1] != 1 {
		t.Fatalf("pending outer input was reread %d times after retry, want once", reads[1])
	}
}

func TestListSetFilterListsStopsAfterCompletion(t *testing.T) {
	reads := make(map[int64]int)
	outer := &listGeneratorData{}
	outer.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		reads[index]++
		switch index {
		case 0:
			return ListValue(NumberFromInt64(1), NumberFromInt64(2)), true, nil
		case 1:
			return ListValue(NumberFromInt64(2), NumberFromInt64(3)), true, nil
		default:
			return Value{}, false, nil
		}
	}
	result, err := listSetFilterListsValue(Value{kind: KindList, listGenerator: outer}, NewEvaluationContext(), "intersect")
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List-set result iterator: %v", closeErr)
		}
	})
	value, ok, err := iterator.Next()
	if err != nil || !ok || value.String() != "2" {
		t.Fatalf("first result = %v, ok:%t err:%v; want 2", value, ok, err)
	}
	if _, ok, err = iterator.Next(); err != nil || ok {
		t.Fatalf("completion = ok:%t err:%v; want EOF", ok, err)
	}
	readsAtEOF := reads[0] + reads[1] + reads[2]
	for attempt := 0; attempt < 3; attempt++ {
		if _, ok, err = iterator.Next(); err != nil || ok {
			t.Fatalf("post-completion read %d = ok:%t err:%v; want stable EOF", attempt, ok, err)
		}
	}
	if got := reads[0] + reads[1] + reads[2]; got != readsAtEOF {
		t.Fatalf("outer generator reads after completion = %d, want unchanged %d", got, readsAtEOF)
	}
}

func TestListSetBuilderAllocationBudgetRetryKeepsCollectedInputs(t *testing.T) {
	reads := 0
	later := &listGeneratorData{}
	later.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		reads++
		switch index {
		case 0:
			return NumberFromInt64(20), true, nil
		case 1:
			return NumberFromInt64(40), true, nil
		default:
			return Value{}, false, nil
		}
	}
	result, err := listSetFilterListsValue(
		ListValue(
			ListValue(NumberFromInt64(10), NumberFromInt64(20), NumberFromInt64(30)),
			Value{kind: KindList, listGenerator: later},
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := iterator.Close(); closeErr != nil {
			t.Errorf("close List-set result iterator: %v", closeErr)
		}
	})

	outerStorage := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 20, outerStorage)
	if _, ok, nextErr := iterator.NextWithContext(limited); !errors.Is(nextErr, ErrEvaluationByteLimit) || ok {
		t.Fatalf("limited first result = ok:%t err:%v; want retryable builder-state allocation failure", ok, nextErr)
	}
	if reads != 0 {
		t.Fatalf("membership source reads before builder allocation succeeds = %d, want 0", reads)
	}

	retry := NewEvaluationContextWithLimits(nil, 20, 4096)
	value, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || value.String() != "20" {
		t.Fatalf("retried first result = %v, ok:%t err:%v; want 20", value, ok, err)
	}
	if reads != 3 {
		t.Fatalf("membership source reads after retry = %d, want two items and one EOF probe", reads)
	}

	if _, ok, err := iterator.NextWithContext(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final result = ok:%t err:%v; want EOF", ok, err)
	}
	if reads != 3 {
		t.Fatalf("membership source reads after completion = %d, want unchanged 3", reads)
	}
}

func TestListSetMembershipBuilderAddsContextToRetryableIndexError(t *testing.T) {
	builder, err := newListSetMembershipBuilder(
		ListValue(NumberFromInt64(23)),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	cleanupListSetMembershipBuilder(t, &builder, "intersect", 4)

	limited := NewEvaluationContextWithLimits(nil, 10, 0)
	done, advanceErr := builder.advance(limited, "intersect", 4)
	if done || !errors.Is(advanceErr, ErrEvaluationByteLimit) {
		t.Fatalf("advance = done:%t err:%v; want retryable byte-limit failure", done, advanceErr)
	}
	for _, fragment := range []string{"List.intersect input 4 item 0", "byte"} {
		if !strings.Contains(strings.ToLower(advanceErr.Error()), strings.ToLower(fragment)) {
			t.Fatalf("advance error %q does not contain %q", advanceErr, fragment)
		}
	}
	if !builder.hasPending || builder.pending.String() != "23" || builder.closed {
		t.Fatalf("retry checkpoint lost after wrapped error: pending:%v hasPending:%t closed:%t",
			builder.pending, builder.hasPending, builder.closed)
	}
}

func cleanupListSetMembershipBuilder(t *testing.T, builder *listSetMembershipBuilder, operation string, inputIndex int) {
	t.Helper()
	t.Cleanup(func() {
		if err := builder.close(operation, inputIndex); err != nil {
			t.Errorf("close membership builder: %v", err)
		}
	})
}
