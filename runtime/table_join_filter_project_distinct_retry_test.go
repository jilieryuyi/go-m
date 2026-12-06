package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8200JoinDistinctSource struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p8200JoinDistinctSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p8200JoinDistinctSource) Close() error {
	it.closeCalls++
	return nil
}

func TestJoinFilterProjectDistinctResumesAcrossRepeatedCancellation(t *testing.T) {
	var cancelCurrent context.CancelFunc
	idCalls, payloadCalls, predicateCalls := 0, 0, 0
	makeLeftRow := func() Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				idCalls++
				return NumberFromInt64(77), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				payloadCalls++
				if payloadCalls <= 2 && cancelCurrent != nil {
					cancelCurrent()
				}
				return TextValue("same-payload"), nil
			})},
			{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return LogicalValue(true), nil
			})},
		})
	}
	source := &p8200JoinDistinctSource{rows: []Value{makeLeftRow(), makeLeftRow()}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(77)}, RecordField{Name: "label", Value: TextValue("joined")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8200KeepJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "payload", "label"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Project" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Filter -> Project -> Distinct plan: %#v", plan)
	}

	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	for attempt := 1; attempt <= 2; attempt++ {
		host, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
		cancelCurrent = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("attempt %d: ok=%t err=%v, want cancellation during projected payload", attempt, ok, nextErr)
		}
		if idCalls != 1 || payloadCalls != attempt || predicateCalls != 1 || source.nextCalls != 1 {
			t.Fatalf("after cancellation %d: id=%d payload=%d predicate=%d sourceNext=%d, want 1,%d,1,1",
				attempt, idCalls, payloadCalls, predicateCalls, source.nextCalls, attempt)
		}
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want distinct joined row", ok, err)
	}
	id, found := row.Field("id")
	payload, payloadFound := row.Field("payload")
	label, labelFound := row.Field("label")
	if !found || id.String() != "77" || !payloadFound || payload.String() != `"same-payload"` ||
		!labelFound || label.String() != `"joined"` {
		t.Fatalf("result id=%v/%t payload=%v/%t label=%v/%t", id, found, payload, payloadFound, label, labelFound)
	}
	if idCalls != 1 || payloadCalls != 3 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after retry id=%d payload=%d predicate=%d sourceNext=%d, want 1,3,1,1",
			idCalls, payloadCalls, predicateCalls, source.nextCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if idCalls != 2 || payloadCalls != 4 || predicateCalls != 2 {
		t.Fatalf("after duplicate suppression id=%d payload=%d predicate=%d, want 2,4,2",
			idCalls, payloadCalls, predicateCalls)
	}
	if source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("source calls/closes=%d/%d, want 3/1", source.nextCalls, source.closeCalls)
	}
}
