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
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 0 || rightCloses != 0 {
		t.Fatalf("source lifecycle while suspended: opens=(%d,%d) closes=(%d,%d), want opened once and still retained",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}

	rows := make([]Value, 0, 2)
	for {
		row, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("resumed Next: %v", nextErr)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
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
