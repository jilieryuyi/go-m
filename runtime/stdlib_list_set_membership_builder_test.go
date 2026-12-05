package runtime

import (
	"errors"
	"testing"
)

func TestListSetMembershipBuilderResumesAfterByteBudgetFailure(t *testing.T) {
	builder, err := newListSetMembershipBuilder(
		ListValue(NumberFromInt64(10), NumberFromInt64(20)),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}

	firstContext := NewEvaluationContextWithLimits(nil, 10, 64)
	if done, buildErr := builder.advance(firstContext, "intersect", 2); !errors.Is(buildErr, ErrEvaluationByteLimit) || done {
		t.Fatalf("first advance = done:%t err:%v; want retryable byte-limit error", done, buildErr)
	}
	if got := firstContext.BytesConsumed(); got != 64 {
		t.Fatalf("first context consumed %d bytes, want 64", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 10, 64)
	done, err := builder.advance(retryContext, "intersect", 2)
	if err != nil || !done {
		t.Fatalf("retry advance = done:%t err:%v; want completed index", done, err)
	}
	if got := retryContext.BytesConsumed(); got != 64 {
		t.Fatalf("retry context consumed %d bytes, want only the pending entry (64)", got)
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

	limited := NewEvaluationContextWithLimits(nil, 20, 64)
	if _, ok, nextErr := iterator.NextWithContext(limited); !errors.Is(nextErr, ErrEvaluationByteLimit) || ok {
		t.Fatalf("limited first result = ok:%t err:%v; want retryable byte-limit error", ok, nextErr)
	}

	retry := NewEvaluationContextWithLimits(nil, 20, 1024)
	value, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || value.String() != "20" {
		t.Fatalf("retried first result = %v, ok:%t err:%v; want 20", value, ok, err)
	}
	if got := retry.BytesConsumed(); got != 128 {
		t.Fatalf("retry bytes consumed = %d, want remaining membership entry plus output index (128)", got)
	}
}
