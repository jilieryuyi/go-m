package runtime

import (
	"errors"
	"testing"
)

func TestTableEqualityResumesAfterIteratorFactoryFailure(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}

	factoryErr := errors.New("temporary iterator initialization failure")
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return nil, factoryErr
		}
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	state := newValueEqualityState(TableValue(left), TableValue(right))
	context := NewEvaluationContext()

	equal, err := state.Next(context)
	if !errors.Is(err, factoryErr) {
		t.Fatalf("first equality attempt error = %v, want %v", err, factoryErr)
	}
	if equal {
		t.Fatal("failed equality attempt unexpectedly returned equal")
	}

	equal, err = state.Next(context)
	if err != nil {
		t.Fatalf("resumed equality attempt: %v", err)
	}
	if !equal {
		t.Fatal("resumed equality attempt = false, want true")
	}
	if factoryCalls != 2 {
		t.Fatalf("left iterator factory calls = %d, want 2", factoryCalls)
	}
}
