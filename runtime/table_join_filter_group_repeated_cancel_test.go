package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestJoinFilterGroupResumesAcrossRepeatedHostCancellations(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}

	host1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	host2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()

	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P101000CancelAtTwoPipelineBoundaries",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			switch predicateCalls {
			case 1:
				cancel1()
			case 3:
				cancel2()
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "P101000CountGroups",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, err := group.CountRows(ctx)
				if err != nil {
					return Value{}, err
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"region"}, []TableAggregation{count})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host1)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first attempt=(ok=%t, err=%v), want first cancellation", ok, nextErr)
	}
	if predicateCalls != 1 || aggregationCalls != 0 {
		t.Fatalf("after first cancellation: predicate=%d aggregation=%d, want 1/0", predicateCalls, aggregationCalls)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host2)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("second attempt=(ok=%t, err=%v), want second cancellation", ok, nextErr)
	}
	if predicateCalls != 3 || aggregationCalls != 0 {
		t.Fatalf("after second cancellation: predicate=%d aggregation=%d, want 3/0", predicateCalls, aggregationCalls)
	}
	if leftCloses != 0 || rightCloses != 0 {
		t.Fatalf("sources closed before pipeline completion: left=%d right=%d, want 0/0", leftCloses, rightCloses)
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
	if predicateCalls != 4 {
		t.Fatalf("predicate calls=%d, want exactly 4 joined rows", predicateCalls)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls=%d, want exactly 2 groups", aggregationCalls)
	}
	if len(rows) != 2 {
		t.Fatalf("grouped rows=%d, want 2", len(rows))
	}
	for i, wantRegion := range []string{"North", "South"} {
		region, found := rows[i].Field("region")
		if !found {
			t.Fatalf("group %d missing region", i)
		}
		gotRegion, textOK := region.Text()
		if !textOK || gotRegion != wantRegion {
			t.Fatalf("group %d region=%q, want %q", i, gotRegion, wantRegion)
		}
		rowCount, found := rows[i].Field("rowCount")
		if !found || rowCount.String() != "2" {
			t.Fatalf("group %d rowCount=%v found=%t, want 2", i, rowCount, found)
		}
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}
