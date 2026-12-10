package runtime

import (
	"context"
	"errors"
	"testing"
)

type p101902CountingSource struct {
	rows       []Value
	nextCalls  int
	yielded    int
	closeCalls int
}

func (it *p101902CountingSource) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.yielded >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.yielded]
	it.yielded++
	return row, true, nil
}

func (it *p101902CountingSource) Close() error {
	it.closeCalls++
	return nil
}

// P10-1902 verifies that resuming a canceled composed pipeline continues from
// the exact upstream consumption frontier: Join inputs are not reopened or
// replayed, Distinct does not emit duplicate joined rows, and Group receives
// each distinct row exactly once.
func TestJoinDistinctGroupResumesFromExactSourceConsumptionFrontier(t *testing.T) {
	leftSource := &p101902CountingSource{rows: []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
	}}
	rightSource := &p101902CountingSource{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	}}
	leftOpens, rightOpens := 0, 0
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		leftOpens++
		return leftSource, nil
	})
	if err != nil {
		t.Fatalf("left NewLazyTable: %v", err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "region"}}, func() (TableRowIterator, error) {
		rightOpens++
		return rightSource, nil
	})
	if err != nil {
		t.Fatalf("right NewLazyTable: %v", err)
	}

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
	filtered, err := distinct.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "P101902CancelAtFirstDistinctRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				cancel()
			}
			return LogicalValue(true), nil
		},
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
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(%t,%v), want cancellation after first distinct row", ok, err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls at suspension=%d, want 1", predicateCalls)
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("source opens at suspension=(%d,%d), want one each", leftOpens, rightOpens)
	}
	if rightSource.yielded != 2 {
		t.Fatalf("right rows consumed at suspension=%d, want completed right-side hash build of 2", rightSource.yielded)
	}
	if leftSource.yielded == 0 || leftSource.yielded > len(leftSource.rows) {
		t.Fatalf("left rows consumed at suspension=%d, want a valid partial/full frontier", leftSource.yielded)
	}

	var rows []Value
	for {
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil {
			t.Fatalf("resumed Next: %v", err)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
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
	if predicateCalls != 2 {
		t.Fatalf("predicate calls=%d, want exactly two distinct joined rows", predicateCalls)
	}
	if leftSource.yielded != len(leftSource.rows) || rightSource.yielded != len(rightSource.rows) {
		t.Fatalf("final source consumption left=%d/%d right=%d/%d, want all source rows exactly once",
			leftSource.yielded, len(leftSource.rows), rightSource.yielded, len(rightSource.rows))
	}
	if leftSource.nextCalls != len(leftSource.rows)+1 || rightSource.nextCalls != len(rightSource.rows)+1 {
		t.Fatalf("source Next calls left=%d right=%d, want row count plus one EOF probe", leftSource.nextCalls, rightSource.nextCalls)
	}
	if leftOpens != 1 || rightOpens != 1 || leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("source lifecycle opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftSource.closeCalls, rightSource.closeCalls)
	}
}
