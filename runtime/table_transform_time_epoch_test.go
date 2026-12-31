package runtime

import (
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableTransformColumnTypesTimeUsesOLEpochForDateTargets(t *testing.T) {
	clock, err := NewTime(6, 45, 12, 345000000)
	if err != nil { t.Fatal(err) }
	cases := []struct {
		name string
		target string
		want string
	}{
		{name: "date", target: "date", want: "1899-12-30"},
		{name: "datetime", target: "datetime", want: "1899-12-30T06:45:12.345"},
		{name: "datetimezone", target: "datetimezone", want: "1899-12-30T06:45:12.345Z"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
				mustRecord(t, RecordField{Name: "value", Value: mustTemporalValue(t, clock)}),
			})
			if err != nil { t.Fatal(err) }
			targetType := semantic.Type{Kind: semantic.TypePrimitive, Name: test.target}
			converted, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "value", Type: targetType}})
			if err != nil { t.Fatal(err) }
			result, err := converted.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			value, found, err := result.rows[0].FieldWithContext("value", NewEvaluationContext())
			if err != nil || !found { t.Fatalf("field found=%t err=%v", found, err) }
			temporal, ok := value.Temporal()
			if !ok || temporal.String() != test.want {
				t.Fatalf("converted value = %s, want %s", value, test.want)
			}
		})
	}
}

func TestTableTransformColumnTypesTimeToTimePreservesClock(t *testing.T) {
	clock, err := NewTime(23, 59, 58, 987654321)
	if err != nil { t.Fatal(err) }
	source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: mustTemporalValue(t, clock)}),
	})
	if err != nil { t.Fatal(err) }
	converted, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{{
		Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "time"},
	}})
	if err != nil { t.Fatal(err) }
	result, err := converted.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	value, _, _ := result.rows[0].FieldWithContext("value", NewEvaluationContext())
	got, ok := value.Temporal()
	if !ok { t.Fatalf("converted value kind = %v", value.Kind()) }
	actual, _ := got.Time()
	want := time.Date(1, time.January, 1, 23, 59, 58, 987654321, time.UTC)
	if !actual.Equal(want) { t.Fatalf("time = %s, want %s", actual, want) }
}
