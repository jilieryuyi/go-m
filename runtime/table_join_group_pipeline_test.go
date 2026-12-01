package runtime

import (
	"context"
	"errors"
	"testing"
)

type joinGroupLifecycleIterator struct {
	rows []Value
	index int
	closes *int
}

func (it *joinGroupLifecycleIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *joinGroupLifecycleIterator) Close() error {
	if it.closes != nil {
		*it.closes++
	}
	it.rows = nil
	return nil
}

func joinGroupCountAggregation() TableAggregation {
	return TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CountGroupRows",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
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
}

func joinGroupPipelineTables(t *testing.T, leftCloses, rightCloses *int) (*Table, *Table) {
	t.Helper()
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(5)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(7)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(4)}),
	}
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), leftRows...), closes: leftCloses}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "region"}}, func() (TableRowIterator, error) {
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), rightRows...), closes: rightCloses}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return left, right
}

func TestJoinThenLocalGroupAggregateComposition(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatal(err)
	}

	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 || plan.Children[0].Operation != "Join" {
		t.Fatalf("unexpected composed plan: %#v", plan)
	}
	result, err := grouped.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("group count = %d, want 2", result.RowCount())
	}
	want := []struct {
		region string
		count string
	}{{"North", "2"}, {"South", "2"}}
	for i, row := range result.Rows() {
		region, _ := row.Field("region")
		count, _ := row.Field("rowCount")
		gotRegion, _ := region.Text()
		if gotRegion != want[i].region || count.String() != want[i].count {
			t.Fatalf("group %d = (%q, %s), want (%q, %s)", i, gotRegion, count, want[i].region, want[i].count)
		}
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}

func TestJoinThenLocalGroupEarlyCloseReleasesBothSources(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first grouped row: ok=%v err=%v", ok, err)
	}
	region, _ := row.Field("region")
	if got, _ := region.Text(); got != "North" {
		t.Fatalf("first region = %v, want North", region)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("early-close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}


func TestJoinFilterProjectGroupCancellationClosesBothSources(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	predicate := FunctionValue(&NativeFunction{Name: "CancelAfterFirstJoinedRow", Parameters: []NativeParameter{{Name: "row"}}, Contextual: func([]Value, *EvaluationContext) (Value, error) { cancel(); return LogicalValue(true), nil }})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"region", "amount"})
	if err != nil { t.Fatal(err) }
	grouped, err := projected.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx))
	if ok || !errors.Is(nextErr, context.Canceled) { t.Fatalf("Next: ok=%v err=%v, want context.Canceled", ok, nextErr) }
	if leftCloses != 1 || rightCloses != 1 { t.Fatalf("cancellation close counts: left=%d right=%d, want one each", leftCloses, rightCloses) }
}


func TestJoinBuildBudgetFailureClosesBothSourcesAndKeepsTerminalError(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	// The right side can be materialized within the row budget, but the
	// initial 64-byte hash-index reservation cannot fit in this byte budget.
	ctx := NewEvaluationContextWithLimits(nil, 100, 63)
	_, ok, firstErr := iterator.Next(ctx)
	if ok || !errors.Is(firstErr, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%v err=%v, want byte budget error", ok, firstErr)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("budget-failure close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, ErrEvaluationByteLimit) {
		t.Fatalf("terminal Next: ok=%v err=%v, want cached byte budget error", ok, secondErr)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("repeated terminal Next closed sources again: left=%d right=%d", leftCloses, rightCloses)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("explicit close repeated source cleanup: left=%d right=%d", leftCloses, rightCloses)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("failed initial reservation consumed %d bytes, want 0", ctx.BytesConsumed())
	}
}
