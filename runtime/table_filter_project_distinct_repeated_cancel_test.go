package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-174 verifies that a composed Filter -> Project -> Distinct pipeline
// survives cancellation on consecutive consumer contexts while retaining
// completed projection fields and the already-filtered source row.
func TestFilterProjectDistinctResumesAcrossRepeatedProjectionCancellation(t *testing.T) {
	idCalls, tagCalls, predicateCalls, consumed := 0, 0, 0, 0
	var cancelCurrent context.CancelFunc
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(174), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			tagCalls++
			if cancelCurrent != nil { cancelCurrent() }
			return TextValue("recovered"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "tag"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: []Value{row}, consumed: &consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepRepeatedRetry",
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

	for attempt := 1; attempt <= 2; attempt++ {
		host, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
		cancelCurrent = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("attempt %d: ok=%t err=%v, want cancellation during projected field", attempt, ok, nextErr)
		}
	}
	if idCalls != 1 || tagCalls != 2 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("after repeated cancellation: id=%d tag=%d predicate=%d consumed=%d, want 1,2,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("healthy retry: ok=%t err=%v", ok, err) }
	id, foundID := result.Field("id")
	tag, foundTag := result.Field("tag")
	if !foundID || id.String() != "174" || !foundTag || tag.String() != `"recovered"` {
		t.Fatalf("row fields: id=%v found=%t tag=%v found=%t", id, foundID, tag, foundTag)
	}
	if idCalls != 1 || tagCalls != 3 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("healthy retry counts: id=%d tag=%d predicate=%d consumed=%d, want 1,3,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}
