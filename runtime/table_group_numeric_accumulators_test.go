package runtime

import (
	"strings"
	"testing"
)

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


func TestCountDistinctAccumulatorUsesCanonicalExactNumericKeys(t *testing.T) {
	accumulator := NewCountDistinctColumnAccumulator("value")
	values := []Value{
		NumberFromInt64(1),
		mustNumberFromString(t, "1.0"),
		mustNumberFromString(t, "2/2"),
		mustNumberFromString(t, "3/2"),
		TextValue("1"),
		NullValue(),
		NullValue(),
	}
	for i, value := range values {
		row := mustRecord(t, RecordField{Name: "value", Value: value})
		if err := accumulator.Add(row, NewEvaluationContext()); err != nil {
			t.Fatalf("Add value %d (%v): %v", i, value, err)
		}
	}
	result, err := accumulator.Result(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	// 1, 1.0, and 2/2 are the same exact M number. 3/2, text "1",
	// and null are three additional distinct values.
	if got := result.String(); got != "4" {
		t.Fatalf("distinct count = %s, want 4", got)
	}
	if got := len(accumulator.scalarKeys); got != 4 {
		t.Fatalf("scalar key count = %d, want 4 (1, 3/2, text, null)", got)
	}
	if len(accumulator.fallback) != 0 {
		t.Fatalf("numeric/text/null scalar values unexpectedly used fallback: %d", len(accumulator.fallback))
	}
}

func mustNumberFromString(t *testing.T, input string) Value {
	t.Helper()
	value, err := NumberFromString(input)
	if err != nil {
		t.Fatalf("NumberFromString(%q): %v", input, err)
	}
	return value
}


func TestCountDistinctAccumulatorAccountsForScalarKeyPayloadBytes(t *testing.T) {
	short := NewCountDistinctColumnAccumulator("value")
	long := NewCountDistinctColumnAccumulator("value")
	add := func(accumulator *CountDistinctColumnAccumulator, value string) {
		t.Helper()
		row := mustRecord(t, RecordField{Name: "value", Value: TextValue(value)})
		if err := accumulator.Add(row, NewEvaluationContext()); err != nil {
			t.Fatalf("Add text of length %d: %v", len(value), err)
		}
	}
	add(short, "x")
	add(long, strings.Repeat("x", 4096))
	shortBytes := short.RetainedBytes()
	longBytes := long.RetainedBytes()
	if longBytes-shortBytes < 4095 {
		t.Fatalf("retained bytes short=%d long=%d, want long payload reflected in estimate", shortBytes, longBytes)
	}
	if long.scalarKeyBytes <= short.scalarKeyBytes {
		t.Fatalf("scalar key payload bytes short=%d long=%d, want growth", short.scalarKeyBytes, long.scalarKeyBytes)
	}
}
