package runtime

import (
	"context"
	"errors"
	"testing"
)

func joinDistinctGroupPipelineTables(t *testing.T, leftOpens, rightOpens, leftCloses, rightCloses *int) (*Table, *Table) {
	t.Helper()
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
	}
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		*leftOpens++
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), leftRows...), closes: leftCloses}, nil
	})
	if err != nil { t.Fatal(err) }
	right, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "region"}}, func() (TableRowIterator, error) {
		*rightOpens++
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), rightRows...), closes: rightCloses}, nil
	})
	if err != nil { t.Fatal(err) }
	return left, right
}

func buildJoinDistinctGroupFilterPipeline(t *testing.T, left, right *Table, predicate Value) *Table {
	t.Helper()
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLazy([]string{"region"}, nil, GroupKindGlobal)
	if err != nil { t.Fatalf("GroupLazy: %v", err) }
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil { t.Fatalf("SelectRowsLazy: %v", err) }
	return filtered
}

func TestJoinDistinctGroupFilterPipelineRemovesDuplicatesAndPreservesOrder(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepEveryGroup",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	pipeline := buildJoinDistinctGroupFilterPipeline(t, left, right, predicate)

	plan := pipeline.Plan()
	if plan.Operation != "Filter" || len(plan.Children) != 1 || plan.Children[0].Operation != "Group" {
		t.Fatalf("unexpected pipeline root: %#v", plan)
	}
	groupPlan := plan.Children[0]
	if len(groupPlan.Children) != 1 || groupPlan.Children[0].Operation != "Distinct" {
		t.Fatalf("expected Group -> Distinct: %#v", groupPlan)
	}
	distinctPlan := groupPlan.Children[0]
	if len(distinctPlan.Children) != 1 || distinctPlan.Children[0].Operation != "Join" {
		t.Fatalf("expected Distinct -> Join: %#v", distinctPlan)
	}
	if leftOpens != 0 || rightOpens != 0 {
		t.Fatalf("sources opened during planning: left=%d right=%d", leftOpens, rightOpens)
	}

	result, err := pipeline.Materialize(NewEvaluationContextWithRowLimit(nil, 256), 0)
	if err != nil { t.Fatalf("materialize pipeline: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("pipeline rows=%d, want 2", result.RowCount()) }
	for i, want := range []string{"North", "South"} {
		value, found := result.rows[i].Field("region")
		if !found { t.Fatalf("row %d is missing region", i) }
		if got, _ := value.Text(); got != want {
			t.Fatalf("row %d region=%q, want %q", i, got, want)
		}
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each", leftOpens, rightOpens, leftCloses, rightCloses)
	}
}

func TestJoinDistinctGroupFilterPipelineRetriesCanceledPredicateDecision(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "CancelAfterFirstGroupDecision",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			predicateCalls++
			_, found, err := args[0].FieldWithContext("region", ctx)
			if err != nil { return Value{}, err }
			if !found { return Value{}, errors.New("group row is missing region") }
			if predicateCalls == 1 { cancel() }
			return LogicalValue(true), nil
		},
	})
	pipeline := buildJoinDistinctGroupFilterPipeline(t, left, right, predicate)
	iterator, err := pipeline.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation after predicate decision", ok, nextErr)
	}
	if predicateCalls != 1 { t.Fatalf("predicate calls after cancellation=%d, want 1", predicateCalls) }
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("blocking upstream lifecycle after cancellation: opens=(%d,%d) closes=(%d,%d), want one each", leftOpens, rightOpens, leftCloses, rightCloses)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry first row: ok=%v err=%v", ok, err) }
	region, found := first.Field("region")
	if !found { t.Fatal("first row is missing region") }
	if got, _ := region.Text(); got != "North" { t.Fatalf("first region=%q, want North", got) }
	if predicateCalls != 1 { t.Fatalf("retry replayed committed predicate: calls=%d, want 1", predicateCalls) }

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second row: ok=%v err=%v", ok, err) }
	region, found = second.Field("region")
	if !found { t.Fatal("second row is missing region") }
	if got, _ := region.Text(); got != "South" { t.Fatalf("second region=%q, want South", got) }
	if predicateCalls != 2 { t.Fatalf("predicate calls after second row=%d, want 2", predicateCalls) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("pipeline EOF: ok=%v err=%v", ok, err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}


func TestJoinDistinctGroupFilterProjectPipelineSharesBudgetAndProjectsOutput(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLazy([]string{"region", "amount"}, nil, GroupKindGlobal)
	if err != nil { t.Fatalf("GroupLazy: %v", err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepAmountTen",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			amount, found := args[0].Field("amount")
			if !found { return Value{}, errors.New("filter input is missing amount") }
			if _, ok := amount.Number(); !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(amount.String() == "10"), nil
		},
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil { t.Fatalf("SelectRowsLazy: %v", err) }
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil { t.Fatalf("SelectColumnsLazy: %v", err) }

	plan := projected.Plan()
	if plan.Operation != "SelectColumns" || len(plan.Children) != 1 || plan.Children[0].Operation != "Filter" {
		t.Fatalf("unexpected SelectColumns -> Filter plan: %#v", plan)
	}
	if len(plan.Children[0].Children) != 1 || plan.Children[0].Children[0].Operation != "Group" {
		t.Fatalf("expected Filter -> Group: %#v", plan)
	}
	if leftOpens != 0 || rightOpens != 0 {
		t.Fatalf("planning opened source: left=%d right=%d", leftOpens, rightOpens)
	}

	small := NewEvaluationContextWithRowLimit(nil, 2)
	if _, err := projected.Materialize(small, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("small-budget materialization error=%v, want row limit", err)
	}

	result, err := projected.Materialize(NewEvaluationContextWithRowLimit(nil, 256), 0)
	if err != nil { t.Fatalf("retry materialization: %v", err) }
	if result.RowCount() != 1 { t.Fatalf("projected rows=%d, want 1", result.RowCount()) }
	if len(result.Columns()) != 1 || result.Columns()[0].Name != "region" {
		t.Fatalf("projected columns=%v, want only region", result.Columns())
	}
	value, found := result.rows[0].Field("region")
	if !found { t.Fatal("projected row missing region") }
	if got, _ := value.Text(); got != "North" { t.Fatalf("projected region=%q, want North", got) }
	if leftOpens != 2 || rightOpens != 2 || leftCloses != 2 || rightCloses != 2 {
		t.Fatalf("source lifecycle after failed attempt and retry: opens=(%d,%d) closes=(%d,%d), want two each", leftOpens, rightOpens, leftCloses, rightCloses)
	}
}


func TestJoinDistinctGroupPipelineCloseBeforeFirstNextDoesNotAcquireSources(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	pipeline := buildJoinDistinctGroupFilterPipeline(t, left, right, FunctionValue(&NativeFunction{
		Name: "UnusedPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	}))

	iterator, err := pipeline.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	// All sources remain deferred until the blocking Group requests its input.
	// Closing this untouched iterator chain must not open or close either source.
	if leftOpens != 0 || rightOpens != 0 {
		t.Fatalf("source opens before Next=(%d,%d), want both deferred", leftOpens, rightOpens)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if leftCloses != 0 || rightCloses != 0 {
		t.Fatalf("source closes before Next=(%d,%d), want neither source acquired", leftCloses, rightCloses)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if leftCloses != 0 || rightCloses != 0 {
		t.Fatalf("source closes after repeated Close=(%d,%d), want neither source acquired", leftCloses, rightCloses)
	}
}

// P7-919: verify the observable cardinality change across Join -> Distinct -> Group.
// The input deliberately repeats identical left rows, so the join produces two
// copies per region; Distinct must collapse them before the grouped count runs.
func TestJoinDistinctThenGroupUsesDistinctJoinCardinality(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)

	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLazy([]string{"region"}, []TableAggregation{joinGroupCountAggregation()}, GroupKindGlobal)
	if err != nil { t.Fatalf("GroupLazy: %v", err) }

	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 || plan.Children[0].Operation != "Distinct" {
		t.Fatalf("expected Group -> Distinct plan, got %#v", plan)
	}
	if len(plan.Children[0].Children) != 1 || plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("expected Distinct -> Join plan, got %#v", plan.Children[0])
	}
	if leftOpens != 0 || rightOpens != 0 {
		t.Fatalf("planning opened sources: left=%d right=%d", leftOpens, rightOpens)
	}

	result, err := grouped.Materialize(NewEvaluationContextWithRowLimit(nil, 128), 0)
	if err != nil { t.Fatalf("materialize: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("group rows=%d, want 2", result.RowCount()) }
	want := []struct { region, count string }{{"North", "1"}, {"South", "1"}}
	for i, expected := range want {
		region, found, err := result.rows[i].FieldWithContext("region", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("row %d region found=%t err=%v", i, found, err) }
		regionText, _ := region.Text()
		count, found, err := result.rows[i].FieldWithContext("rowCount", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("row %d rowCount found=%t err=%v", i, found, err) }
		if regionText != expected.region || count.String() != expected.count {
			t.Fatalf("group %d=(%q,%s), want (%q,%s)", i, regionText, count, expected.region, expected.count)
		}
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each", leftOpens, rightOpens, leftCloses, rightCloses)
	}
}

// P7-920: a lazy composed pipeline is a reusable query description, not a
// one-shot iterator. Each traversal must acquire fresh sources and produce
// the same stable result after the prior traversal has closed.
func TestJoinDistinctGroupPipelineCanBeTraversedRepeatedly(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepEveryGroupOnRepeatedTraversal",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	pipeline := buildJoinDistinctGroupFilterPipeline(t, left, right, predicate)

	readRegions := func(traversal int) []string {
		t.Helper()
		iterator, err := pipeline.Iterate()
		if err != nil { t.Fatalf("traversal %d Iterate: %v", traversal, err) }
		var regions []string
		for {
			row, ok, nextErr := iterator.Next(NewEvaluationContextWithRowLimit(nil, 256))
			if nextErr != nil {
				_ = iterator.Close()
				t.Fatalf("traversal %d Next: %v", traversal, nextErr)
			}
			if !ok { break }
			value, found, fieldErr := row.FieldWithContext("region", NewEvaluationContext())
			if fieldErr != nil || !found {
				_ = iterator.Close()
				t.Fatalf("traversal %d region found=%t err=%v", traversal, found, fieldErr)
			}
			region, textOK := value.Text()
			if !textOK {
				_ = iterator.Close()
				t.Fatalf("traversal %d region has kind %v, want text", traversal, value.Kind())
			}
			regions = append(regions, region)
		}
		if err := iterator.Close(); err != nil { t.Fatalf("traversal %d Close: %v", traversal, err) }
		return regions
	}

	if leftOpens != 0 || rightOpens != 0 {
		t.Fatalf("pipeline construction opened sources: left=%d right=%d", leftOpens, rightOpens)
	}
	first := readRegions(1)
	if len(first) != 2 || first[0] != "North" || first[1] != "South" {
		t.Fatalf("first traversal regions=%v, want [North South]", first)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("after first traversal opens=(%d,%d) closes=(%d,%d), want one each", leftOpens, rightOpens, leftCloses, rightCloses)
	}

	second := readRegions(2)
	if len(second) != len(first) {
		t.Fatalf("second traversal regions=%v, first traversal=%v", second, first)
	}
	for i := range first {
		if second[i] != first[i] {
			t.Fatalf("second traversal regions=%v, first traversal=%v", second, first)
		}
	}
	if leftOpens != 2 || rightOpens != 2 || leftCloses != 2 || rightCloses != 2 {
		t.Fatalf("after second traversal opens=(%d,%d) closes=(%d,%d), want two each", leftOpens, rightOpens, leftCloses, rightCloses)
	}
}
