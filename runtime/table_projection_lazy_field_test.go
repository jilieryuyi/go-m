package runtime

import (
	"sync/atomic"
	"testing"
)

func TestLazyProjectionDoesNotForceUnselectedRecordFields(t *testing.T) {
	var selectedCalls int32
	var omittedCalls int32
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&selectedCalls, 1)
			return NumberFromInt64(42), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&omittedCalls, 1)
			return TextValue("large payload"), nil
		})},
	})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 || atomic.LoadInt32(&selectedCalls) != 0 || atomic.LoadInt32(&omittedCalls) != 0 {
		t.Fatal("projection planning evaluated the source or a record field")
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want one row", ok, err)
	}
	if opens != 1 {
		t.Fatalf("source opens = %d, want 1", opens)
	}
	if got := atomic.LoadInt32(&selectedCalls); got != 0 {
		t.Fatalf("selected field evaluations while producing the row = %d, want 0", got)
	}
	if got := atomic.LoadInt32(&omittedCalls); got != 0 {
		t.Fatalf("unselected field evaluations = %d, want 0", got)
	}
	if _, found := result.Field("payload"); found {
		t.Fatal("projected row retained an unselected field")
	}
	id, found, err := result.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "42" {
		t.Fatalf("projected id = (%v, %v, %v), want 42", id, found, err)
	}
	if got := atomic.LoadInt32(&selectedCalls); got != 1 {
		t.Fatalf("reading projected id reevaluated source field: calls = %d", got)
	}
	if got := atomic.LoadInt32(&omittedCalls); got != 0 {
		t.Fatalf("reading projected id forced omitted field: calls = %d", got)
	}
}

func TestChainedLazyProjectionReadsOnlyFinalRequestedFields(t *testing.T) {
	var calls [3]int32
	row := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&calls[0], 1)
			return NumberFromInt64(1), nil
		})},
		{Name: "b", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&calls[1], 1)
			return NumberFromInt64(2), nil
		})},
		{Name: "c", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&calls[2], 1)
			return NumberFromInt64(3), nil
		})},
	})
	source, err := NewLazyTable([]TableColumn{{Name: "a"}, {Name: "b"}, {Name: "c"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := source.SelectColumnsLazy([]string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := first.SelectColumnsLazy([]string{"b"})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := second.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = (ok=%v, err=%v), want one row", ok, err)
	}
	value, found, err := result.FieldWithContext("b", NewEvaluationContext())
	if err != nil || !found || value.String() != "2" {
		t.Fatalf("projected b = (%v, %v, %v), want 2", value, found, err)
	}
	if got := [3]int32{atomic.LoadInt32(&calls[0]), atomic.LoadInt32(&calls[1]), atomic.LoadInt32(&calls[2])}; got != [3]int32{0, 1, 0} {
		t.Fatalf("source field evaluations = %v, want [0 1 0]", got)
	}
}
