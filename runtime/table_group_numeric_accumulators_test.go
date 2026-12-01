package runtime

import "testing"

func TestCountDistinctAccumulatorIndexesScalarsAndComparesCompositeValues(t *testing.T) {
	accumulator := NewCountDistinctColumnAccumulator("value")
	rows := []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "value", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "value", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "value", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "value", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "value", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "value", Value: mustRecord(t, RecordField{Name: "x", Value: NumberFromInt64(1)})}),
	}
	for i, row := range rows {
		if err := accumulator.Add(row, NewEvaluationContext()); err != nil {
			t.Fatalf("Add row %d: %v", i, err)
		}
	}
	result, err := accumulator.Result(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "6" {
		t.Fatalf("distinct count = %s, want 6", got)
	}
	if got := len(accumulator.scalarKeys); got != 4 {
		t.Fatalf("scalar index size = %d, want 4 (a, b, null, 1)", got)
	}
	if got := len(accumulator.fallback); got != 2 {
		t.Fatalf("composite fallback size = %d, want 2", got)
	}
	if accumulator.RetainedBytes() <= 0 {
		t.Fatal("retained state was not reported")
	}
}

func TestCountDistinctAccumulatorUsesSemanticCompositeEquality(t *testing.T) {
	accumulator := NewCountDistinctColumnAccumulator("value")
	row := func(value Value) Value {
		return mustRecord(t, RecordField{Name: "value", Value: value})
	}
	if err := accumulator.Add(row(ListValue(NumberFromInt64(7))), NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	if err := accumulator.Add(row(ListValue(NumberFromInt64(7))), NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	result, err := accumulator.Result(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "1" {
		t.Fatalf("distinct count = %s, want 1", got)
	}
}

func BenchmarkCountDistinctAccumulatorScalarHighCardinality(b *testing.B) {
	for i := 0; i < b.N; i++ {
		accumulator := NewCountDistinctColumnAccumulator("value")
		context := NewEvaluationContext()
		for n := 0; n < 10000; n++ {
			row, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(int64(n))})
			if err != nil {
				b.Fatal(err)
			}
			if err := accumulator.Add(row, context); err != nil {
				b.Fatal(err)
			}
		}
	}
}
