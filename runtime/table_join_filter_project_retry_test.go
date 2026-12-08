package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8199JoinPipelineSource struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p8199JoinPipelineSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8199JoinPipelineSource) Close() error {
	it.closeCalls++
	return nil
}

func TestJoinFilterProjectPipelineResumesAfterProjectedFieldCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	idCalls, payloadCalls, predicateCalls := 0, 0, 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(42), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				cancel()
			}
			return TextValue("resumed-payload"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	leftSource := &p8199JoinPipelineSource{row: leftRow}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return leftSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(42)}, RecordField{Name: "label", Value: TextValue("matched")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8199KeepJoinedRow",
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

	plan := projected.Plan()
	if plan.Operation != "Project" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Filter -> Project plan: %#v", plan)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation during projected payload", ok, nextErr)
	}
	if idCalls != 1 || payloadCalls != 1 || predicateCalls != 1 || leftSource.nextCalls != 1 {
		t.Fatalf("after cancellation id=%d payload=%d predicate=%d sourceNext=%d, want 1,1,1,1",
			idCalls, payloadCalls, predicateCalls, leftSource.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want projected joined row", ok, err)
	}
	id, found := row.Field("id")
	payload, payloadFound := row.Field("payload")
	label, labelFound := row.Field("label")
	if !found || id.String() != "42" || !payloadFound || payload.String() != `"resumed-payload"` ||
		!labelFound || label.String() != `"matched"` {
		t.Fatalf("projected result id=%v/%t payload=%v/%t label=%v/%t",
			id, found, payload, payloadFound, label, labelFound)
	}
	if idCalls != 1 || payloadCalls != 2 || predicateCalls != 1 || leftSource.nextCalls != 1 {
		t.Fatalf("after retry id=%d payload=%d predicate=%d sourceNext=%d, want 1,2,1,1",
			idCalls, payloadCalls, predicateCalls, leftSource.nextCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if leftSource.closeCalls != 1 {
		t.Fatalf("left source Close calls=%d, want exactly one", leftSource.closeCalls)
	}
}


func TestJoinFilterProjectDoesNotForceProjectedFieldsForRejectedRows(t *testing.T) {
	payloadCalls := 0
	predicateCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(false), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("must-not-be-forced"), nil
		})},
	})
	source := &p8199JoinPipelineSource{row: leftRow}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(9)},
			RecordField{Name: "label", Value: TextValue("matched")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "RejectBeforeProjection",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			predicateCalls++
			keep, found, fieldErr := args[0].FieldWithContext("keep", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"payload"})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("Next = (ok=%t, err=%v), want clean EOF after Filter rejection", ok, nextErr)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls=%d, want 1", predicateCalls)
	}
	if payloadCalls != 0 {
		t.Fatalf("projected payload thunk calls=%d, want 0 for rejected row", payloadCalls)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls/closes=%d/%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}
