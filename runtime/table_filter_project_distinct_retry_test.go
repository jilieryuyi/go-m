package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-172 exercises partial projection recovery through the real
// Filter -> Project -> Distinct composition rather than testing Project/Distinct
// in isolation. A successful first field must remain committed when evaluating
// the second field cancels the consumer; retry must not replay Filter or the
// already-completed field.
func TestFilterProjectDistinctResumesPartialProjectionAcrossCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	idCalls, tagCalls, predicateCalls, consumed := 0, 0, 0, 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(172), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			tagCalls++
			if tagCalls == 1 {
				cancel()
			}
			return TextValue("stable"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	source, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "tag"}, {Name: "keep"}},
		func() (TableRowIterator, error) {
			return &countingDistinctIterator{rows: []Value{row}, consumed: &consumed}, nil
		},
	)
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id", "tag"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }

	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during second projected field", ok, err)
	}
	if idCalls != 1 || tagCalls != 1 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("state after cancellation: id=%d tag=%d predicate=%d consumed=%d, want 1,1,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want one row", ok, err)
	}
	id, foundID := result.Field("id")
	tag, foundTag := result.Field("tag")
	if !foundID || id.String() != "172" || !foundTag || tag.String() != "\\"stable\\"" {
		t.Fatalf("retry row fields: id=%v found=%t tag=%v found=%t", id, foundID, tag, foundTag)
	}
	if idCalls != 1 || tagCalls != 2 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("state after retry: id=%d tag=%d predicate=%d consumed=%d, want 1,2,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}
