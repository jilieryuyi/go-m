package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-177 composes Join -> Distinct -> streaming Group and cancels after a
// completed aggregation callback. The retry must publish the pending group
// without replaying Join, Distinct, or the aggregation callback.
func TestJoinDistinctGroupRetainsAggregationAcrossCancellation(t *testing.T) {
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
	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "uniqueRows",
		Function: FunctionValue(&NativeFunction{
			Name:       "CountUniqueJoinedRows",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, countErr := group.CountRows(ctx)
				if countErr != nil {
					return Value{}, countErr
				}
				if aggregationCalls == 1 {
					cancel()
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}

	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Distinct" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Distinct -> Group plan: %#v", plan)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after aggregation", ok, nextErr)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after cancellation=%d, want 1", aggregationCalls)
	}
	if leftOpens != 1 || rightOpens != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle while suspended: opens=(%d,%d) closes=(%d,%d), want opens 1/1 and right close 1",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first group: ok=%t err=%v", ok, err)
	}
	region, foundRegion := first.Field("region")
	count, foundCount := first.Field("uniqueRows")
	if !foundRegion || !foundCount || region.String() != `"North"` || count.String() != "1" {
		t.Fatalf("first group: region=%v found=%t uniqueRows=%v found=%t, want North/1",
			region, foundRegion, count, foundCount)
	}
	if aggregationCalls != 1 {
		t.Fatalf("retry replayed first aggregation: calls=%d, want 1", aggregationCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group: ok=%t err=%v", ok, err)
	}
	region, foundRegion = second.Field("region")
	count, foundCount = second.Field("uniqueRows")
	if !foundRegion || !foundCount || region.String() != `"South"` || count.String() != "1" {
		t.Fatalf("second group: region=%v found=%t uniqueRows=%v found=%t, want South/1",
			region, foundRegion, count, foundCount)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls after second group=%d, want 2", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}
