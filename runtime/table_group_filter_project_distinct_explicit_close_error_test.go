package runtime

import (
	"errors"
	"testing"
)

func TestGroupFilterProjectDistinctPropagatesExplicitCloseFailure(t *testing.T) {
	closeFailure := errors.New("pipeline explicit close failed")
	source := &p8203GroupCloseSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeErr: closeFailure,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := table.GroupLocalStreaming([]string{"region"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8205KeepGroup",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want pipeline row", ok, err)
	}
	region, found := row.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("region=%v found=%t, want North", region, found)
	}

	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close()=%v, want propagated source close failure", err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("repeated Close()=%v, want cached source close failure", err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
}
