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


// P10-1988: after a successful cross-context handoff, a failed refund in the
// receiving context must remain retryable. The outer Close still closes leaf
// iterators once, and a repaired ledger allows the retained state to drain.
func TestJoinDistinctGroupCloseRetriesRefundAfterContextHandoff(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	origin := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, nextErr := iterator.Next(origin); nextErr != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first group", ok, nextErr)
	}
	originCharge := origin.BytesConsumed()
	if originCharge <= 0 { t.Fatal("origin context retained no pipeline budget") }

	receiver := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, nextErr := iterator.Next(receiver); nextErr != nil || !ok {
		t.Fatalf("second Next=(%t,%v), want second group after ownership transfer", ok, nextErr)
	}
	receiverCharge := receiver.BytesConsumed()
	if receiverCharge <= 0 {
		t.Fatal("receiving context retained no budget after cross-context handoff")
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after handoff=%d, want 0", got)
	}

	// The receiving context now owns the retained reservations. Simulate a
	// ledger deficit and ensure Close keeps the reservation tokens reachable.
	if !receiver.releaseBytes(receiverCharge) {
		t.Fatal("failed to inject receiver ledger deficit")
	}
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil {
		t.Fatal("Close unexpectedly succeeded with receiver ledger entries missing")
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after failed refund=(%d,%d), want 1/1", leftCloses, rightCloses)
	}
	if err := receiver.consumeBytes(receiverCharge); err != nil {
		t.Fatalf("restore receiver ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after receiver ledger repair: %v", err)
	}
	if got := receiver.BytesConsumed(); got != 0 {
		t.Fatalf("receiver context after cleanup retry=%d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after cleanup retry=%d, want 0", got)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after retry=(%d,%d), want still 1/1", leftCloses, rightCloses)
	}
	// A completed refund retry must be terminal: another Close cannot
	// refund the same retained reservation twice or revisit leaf resources.
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after successful refund retry: %v", err)
	}
	if got := receiver.BytesConsumed(); got != 0 {
		t.Fatalf("receiver context after repeated Close=%d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after repeated Close=%d, want 0", got)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after repeated Close=(%d,%d), want still 1/1", leftCloses, rightCloses)
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("leaf open counts=(%d,%d), want 1/1", leftOpens, rightOpens)
	}
}
