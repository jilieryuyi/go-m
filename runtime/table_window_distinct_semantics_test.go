package runtime

import "testing"

func TestTableDistinctAndWindowOrderAreNotInterchangeable(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	distinctFirst, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	distinctThenTake, err := distinctFirst.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}

	takeFirst, err := source.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	takeThenDistinct, err := takeFirst.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	assertIDs := func(label string, table *Table, want []string) {
		t.Helper()
		value, readErr := table.ToRecordsWithContext(NewEvaluationContext())
		if readErr != nil {
			t.Fatalf("%s: %v", label, readErr)
		}
		rows, ok := value.List()
		if !ok {
			t.Fatalf("%s: result is not a list", label)
		}
		if len(rows) != len(want) {
			t.Fatalf("%s: got %d rows, want %d", label, len(rows), len(want))
		}
		for i, row := range rows {
			id, found := row.Field("id")
			if !found || id.String() != want[i] {
				t.Fatalf("%s row %d id = %v, want %s", label, i, id, want[i])
			}
		}
	}

	assertIDs("Distinct -> Take(2)", distinctThenTake, []string{"1", "2"})
	assertIDs("Take(2) -> Distinct", takeThenDistinct, []string{"1"})

	firstPlan := distinctThenTake.Plan()
	if firstPlan.Operation != "Window" || firstPlan.Children[0].Operation != "Distinct" {
		t.Fatalf("Distinct -> Take plan = %#v", firstPlan)
	}
	secondPlan := takeThenDistinct.Plan()
	if secondPlan.Operation != "Distinct" || secondPlan.Children[0].Operation != "Window" {
		t.Fatalf("Take -> Distinct plan = %#v", secondPlan)
	}
}

func TestTableWindowAfterDistinctCanStopAtDistinctOutputBoundary(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	window, err := distinct.TakeRowsLazy(2)
	if err != nil {
		t.Fatal(err)
	}
	count, err := window.CountRows(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	if consumed != 3 {
		t.Fatalf("source rows consumed = %d, want 3 (duplicate plus two distinct values)", consumed)
	}
}
