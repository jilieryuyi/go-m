package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinDistinctFilterLocalGroupResumesAfterCancellation(t *testing.T) {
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

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P101002CancelAfterDistinctPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				cancel()
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := distinct.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, nextErr)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation=%d, want 1", predicateCalls)
	}
	// The Join build side is fully materialized before the left-side
	// streaming cursor is consumed. Its source may therefore be closed while
	// the pipeline is suspended; only the probe side must remain open.
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 0 || rightCloses != 1 {
		t.Fatalf("source lifecycle while suspended: opens=(%d,%d) closes=(%d,%d), want build source closed and probe source retained",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}

	rows := make([]Value, 0, 2)
	for {
		row, ok, nextErr := invokeTableIteratorNextOwned(iterator, NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed Next: %v", nextErr)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
		// The output is inspected below, but this regression measures retained
		// pipeline state. Release each owned output row before requesting the next.
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			t.Fatalf("release resumed owned group row: %v", releaseErr)
		}
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls after resume=%d, want one per distinct joined row", predicateCalls)
	}
	if len(rows) != 2 {
		t.Fatalf("grouped rows=%d, want 2", len(rows))
	}
	for i, wantRegion := range []string{"North", "South"} {
		region, found := rows[i].Field("region")
		if !found {
			t.Fatalf("group %d missing region", i)
		}
		if got, ok := region.Text(); !ok || got != wantRegion {
			t.Fatalf("group %d region=%v, want %q", i, region, wantRegion)
		}
		rowCount, found := rows[i].Field("rowCount")
		if !found || rowCount.String() != "1" {
			t.Fatalf("group %d rowCount=%v found=%t, want 1", i, rowCount, found)
		}
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
}


func TestJoinDistinctFilterLocalGroupBudgetTransferFailureIsRetryable(t *testing.T) {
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

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	host2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P101003CancelAfterDistinctDecision",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			switch predicateCalls {
			case 1:
				cancel()
			case 2:
				cancel2()
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := distinct.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(host, 100, 1<<20)
	if _, ok, nextErr := iterator.Next(firstContext); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("canceled Next=(ok=%t, err=%v), want cancellation", ok, nextErr)
	}
	firstCharge := firstContext.BytesConsumed()
	if firstCharge == 0 {
		t.Fatal("suspended pipeline retained no budget in the original context")
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation=%d, want 1", predicateCalls)
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, nextErr := iterator.Next(tooSmall); ok || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(ok=%t, err=%v), want byte-budget transfer failure", ok, nextErr)
	}
	if got := firstContext.BytesConsumed(); got != firstCharge {
		t.Fatalf("original owner charge after failed transfer=%d, want unchanged %d", got, firstCharge)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after failed transfer, want 0", got)
	}
	secondTooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, nextErr := iterator.Next(secondTooSmall); ok || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("second undersized retry=(ok=%t, err=%v), want repeated byte-budget transfer failure", ok, nextErr)
	}
	if firstContext.BytesConsumed() != firstCharge || secondTooSmall.BytesConsumed() != 0 {
		t.Fatalf("second failed transfer changed ownership: original=%d second undersized=%d, want %d/0",
			firstContext.BytesConsumed(), secondTooSmall.BytesConsumed(), firstCharge)
	}
	if predicateCalls != 1 {
		t.Fatalf("budget failure replayed predicate: calls=%d, want 1", predicateCalls)
	}

	retryContext := NewEvaluationContextWithLimits(host2, 100, 1<<20)
	if _, ok, nextErr := iterator.Next(retryContext); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("retry interrupted by second cancellation=(ok=%t, err=%v), want cancellation", ok, nextErr)
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls after second cancellation=%d, want 2", predicateCalls)
	}
	finalContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	var rows []Value
	for {
		// Cancellation can leave a parent-published checkpoint at the public
		// cursor boundary. The prior row has already been copied into rows, so
		// make the release idempotent before asking the cursor to advance.
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			t.Fatalf("release prior owned group row before retry: %v", releaseErr)
		}
		row, ok, nextErr := invokeTableIteratorNextOwned(iterator, finalContext)
		if nextErr != nil {
			t.Fatalf("final retry: %v", nextErr)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
		if releaseErr := releaseOwnedTableIteratorRow(iterator); releaseErr != nil {
			t.Fatalf("release final owned group row: %v", releaseErr)
		}
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls after retry=%d, want 2 distinct rows", predicateCalls)
	}
	if len(rows) != 2 {
		t.Fatalf("grouped rows=%d, want 2", len(rows))
	}
	for i, wantRegion := range []string{"North", "South"} {
		region, found := rows[i].Field("region")
		if !found {
			t.Fatalf("group %d missing region", i)
		}
		if got, ok := region.Text(); !ok || got != wantRegion {
			t.Fatalf("group %d region=%v, want %q", i, region, wantRegion)
		}
		count, found := rows[i].Field("rowCount")
		if !found || count.String() != "1" {
			t.Fatalf("group %d rowCount=%v found=%t, want 1", i, count, found)
		}
	}
	if firstContext.BytesConsumed() != 0 || tooSmall.BytesConsumed() != 0 ||
		secondTooSmall.BytesConsumed() != 0 || retryContext.BytesConsumed() != 0 || finalContext.BytesConsumed() != 0 {
		t.Fatalf("budget after completion: original=%d undersized=%d second undersized=%d retry=%d final=%d, want all zero",
			firstContext.BytesConsumed(), tooSmall.BytesConsumed(), secondTooSmall.BytesConsumed(),
			retryContext.BytesConsumed(), finalContext.BytesConsumed())
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
}


func TestJoinDistinctFilterLocalGroupRepeatedCloseReleasesSourcesOnce(t *testing.T) {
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
	filtered, err := distinct.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "P101004KeepAllRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want first group", ok, nextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle after repeated Close: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
		t.Fatalf("Next after Close=(ok=%t, err=%v), want clean closed state", ok, nextErr)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source close repeated by Next after Close: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}
