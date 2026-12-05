package runtime

import (
	"errors"
	"testing"
)

// P8-178 verifies budget ownership when Join, Distinct, and streaming Group
// retain resources across Next calls that use different EvaluationContexts.
func TestJoinDistinctGroupTransfersRetainedBudgetTransactionally(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	region, found := first.Field("region")
	count, foundCount := first.Field("rowCount")
	if !found || !foundCount || region.String() != `"North"` || count.String() != "1" {
		t.Fatalf("first group: region=%v found=%t rowCount=%v found=%t, want North/1",
			region, found, count, foundCount)
	}
	firstCharge := firstContext.BytesConsumed()
	if firstCharge == 0 {
		t.Fatal("first EvaluationContext retained no Join/Distinct/Group budget")
	}

	// A context too small to accept any retained state must fail atomically:
	// the original owner remains charged and the pending next group is intact.
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized-context Next: ok=%t err=%v, want byte-budget error", ok, err)
	}
	if got := firstContext.BytesConsumed(); got != firstCharge {
		t.Fatalf("original context charge after failed transfer=%d, want unchanged %d", got, firstCharge)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after failed transfer, want 0", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry with sufficient context: ok=%t err=%v", ok, err)
	}
	region, found = second.Field("region")
	count, foundCount = second.Field("rowCount")
	if !found || !foundCount || region.String() != `"South"` || count.String() != "1" {
		t.Fatalf("second group: region=%v found=%t rowCount=%v found=%t, want South/1",
			region, found, count, foundCount)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after Close, want 0", got)
	}
	if got := retryContext.BytesConsumed(); got != 0 {
		t.Fatalf("retry context retained %d bytes after Close, want 0", got)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after Close, want 0", got)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
}
