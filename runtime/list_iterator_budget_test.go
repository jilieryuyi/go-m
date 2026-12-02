package runtime

import (
	"errors"
	"testing"
)

func TestListIteratorChargesSharedRowBudget(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	ctx := NewEvaluationContextWithLimits(nil, 2, 1024)
	iterator, err := NewListIterator(list, ctx)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 2; i++ {
		if _, ok, nextErr := iterator.Next(); nextErr != nil || !ok {
			t.Fatalf("Next %d: ok=%t err=%v", i, ok, nextErr)
		}
	}
	if _, ok, nextErr := iterator.Next(); !errors.Is(nextErr, ErrEvaluationRowLimit) || ok {
		t.Fatalf("third Next: ok=%t err=%v, want row budget error", ok, nextErr)
	}
	if got := ctx.RowsConsumed(); got != 2 {
		t.Fatalf("rows consumed = %d, want 2", got)
	}
}

func TestListIteratorRetriesBudgetFailureWithoutSkippingItem(t *testing.T) {
	list := ListValue(NumberFromInt64(10), NumberFromInt64(20))
	ctx := NewEvaluationContextWithLimits(nil, 1, 1024)
	iterator, err := NewListIterator(list, ctx)
	if err != nil { t.Fatal(err) }
	first, ok, err := iterator.Next()
	if err != nil || !ok || first.String() != "10" { t.Fatalf("first = %s, ok=%t err=%v", first.String(), ok, err) }
	if _, ok, err := iterator.Next(); !errors.Is(err, ErrEvaluationRowLimit) || ok {
		t.Fatalf("limited Next: ok=%t err=%v, want row budget error", ok, err)
	}
	if got := iterator.Remaining(); got != 1 {
		t.Fatalf("remaining after rejected item = %d, want 1", got)
	}
	retryContext := NewEvaluationContextWithLimits(nil, 2, 1024)
	second, ok, err := iterator.NextWithContext(retryContext)
	if err != nil || !ok || second.String() != "20" {
		t.Fatalf("retried second = %s, ok=%t err=%v; want 20", second.String(), ok, err)
	}
	if got := retryContext.RowsConsumed(); got != 1 {
		t.Fatalf("retry context rows consumed = %d, want 1", got)
	}
}

func TestDynamicListIteratorRetriesCachedItemAfterBudgetFailure(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 2 { return Value{}, false, nil }
		return NumberFromInt64((index + 1) * 10), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	firstContext := NewEvaluationContextWithLimits(nil, 1, 1024)
	iterator, err := NewListIterator(list, firstContext)
	if err != nil { t.Fatal(err) }
	first, ok, err := iterator.Next()
	if err != nil || !ok || first.String() != "10" {
		t.Fatalf("first = %s, ok=%t err=%v; want 10", first.String(), ok, err)
	}
	if _, ok, err := iterator.Next(); !errors.Is(err, ErrEvaluationRowLimit) || ok {
		t.Fatalf("limited second = ok:%t err:%v; want row budget error", ok, err)
	}
	if calls != 2 {
		t.Fatalf("generator calls after rejected second item = %d, want 2", calls)
	}
	retryContext := NewEvaluationContextWithLimits(nil, 1, 1024)
	second, ok, err := iterator.NextWithContext(retryContext)
	if err != nil || !ok || second.String() != "20" {
		t.Fatalf("retried second = %s, ok=%t err=%v; want 20", second.String(), ok, err)
	}
	if calls != 2 {
		t.Fatalf("generator calls after retry = %d, want cached item (2 calls)", calls)
	}
}

func TestGeneratedListLengthUsesSharedRowBudgetAndCanRetry(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 3 { return Value{}, false, nil }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	limited := NewEvaluationContextWithLimits(nil, 2, 1024)
	if _, err := list.ListLengthWithContext(limited); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("ListLengthWithContext error = %v, want row budget error", err)
	}
	if got := limited.RowsConsumed(); got != 2 {
		t.Fatalf("limited rows consumed = %d, want 2", got)
	}
	if calls != 3 {
		t.Fatalf("generator calls before retry = %d, want 3 (third value cached before charge rejection)", calls)
	}
	retry := NewEvaluationContextWithLimits(nil, 3, 1024)
	length, err := list.ListLengthWithContext(retry)
	if err != nil || length != 3 {
		t.Fatalf("retried length = %d, err=%v; want 3", length, err)
	}
	if got := retry.RowsConsumed(); got != 3 {
		t.Fatalf("retry rows consumed = %d, want 3", got)
	}
	if calls != 4 {
		t.Fatalf("generator calls after retry = %d, want 4 (only one EOF probe)", calls)
	}
}
