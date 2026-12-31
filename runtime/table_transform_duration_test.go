package runtime

import (
	"math/big"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableTransformColumnTypesDurationConversions(t *testing.T) {
	durationType := semantic.Type{Kind: semantic.TypePrimitive, Name: "duration"}
	cases := []struct {
		name string
		input Value
		want string
	}{
		{name: "numeric day count", input: NumberFromInt64(2), want: "2.00:00:00"},
		{name: "negative fractional day count", input: mustRationalNumberValueForTest(t, "-1/2"), want: "-0.12:00:00"},
		{name: "duration text", input: TextValue("1.02:03:04.5"), want: "1.02:03:04.5"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			source, err := NewTable([]TableColumn{{Name: "span"}}, []Value{
				mustRecord(t, RecordField{Name: "span", Value: test.input}),
			})
			if err != nil { t.Fatal(err) }
			typed, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "span", Type: durationType}})
			if err != nil { t.Fatal(err) }
			result, err := typed.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			value, found, err := result.rows[0].FieldWithContext("span", NewEvaluationContext())
			if err != nil || !found { t.Fatalf("span found=%t err=%v", found, err) }
			duration, ok := value.Duration()
			if !ok || duration.String() != test.want { t.Fatalf("converted span = %s, want %s", value, test.want) }
		})
	}
}

func TestTableTransformColumnTypesDurationFailureIsReportedAtMaterialization(t *testing.T) {
	durationType := semantic.Type{Kind: semantic.TypePrimitive, Name: "duration"}
	source, err := NewTable([]TableColumn{{Name: "span"}}, []Value{
		mustRecord(t, RecordField{Name: "span", Value: TextValue("not-a-duration")}),
	})
	if err != nil { t.Fatal(err) }
	typed, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "span", Type: durationType}})
	if err != nil { t.Fatalf("lazy planning should not parse row values: %v", err) }
	_, err = typed.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), `column "span"`) {
		t.Fatalf("materialization error = %v, want column-qualified conversion error", err)
	}
}

func mustRationalNumberValueForTest(t *testing.T, value string) Value {
	t.Helper()
	number, ok := new(big.Rat).SetString(value)
	if !ok { t.Fatalf("invalid test rational %q", value) }
	return NumberValue(number)
}
