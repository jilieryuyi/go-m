package runtime

import (
	"strings"
	"testing"
)

// P10-1049: Group, Distinct, and other table operators must use the same
// canonical scalar component encoding for equivalent key vectors.
func TestTableGroupAndDistinctShareCanonicalScalarKeyEncoding(t *testing.T) {
	values := []Value{
		NullValue(),
		LogicalValue(false),
		LogicalValue(true),
		NumberFromInt64(0),
		NumberFromInt64(42),
		TextValue(""),
		TextValue("a:b/中文"),
	}
	fields := make([]RecordField, len(values))
	for i, value := range values {
		fields[i] = RecordField{Name: "k" + NumberFromInt64(int64(i)).String(), Value: value}
	}
	fromFields, fieldsOK, err := tableRecordFieldsKey(fields)
	if err != nil { t.Fatal(err) }
	if !fieldsOK { t.Fatal("scalar record fields unexpectedly require fallback") }
	fromValues, valuesOK, err := tableValuesKey(values)
	if err != nil { t.Fatal(err) }
	if !valuesOK { t.Fatal("scalar values unexpectedly require fallback") }
	if fromFields != fromValues {
		t.Fatalf("record-field key %q differs from value-vector key %q", fromFields, fromValues)
	}
	row, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	keys := make([]string, len(fields))
	for i, field := range fields { keys[i] = field.Name }
	fromGroup, groupOK, err := tableGroupRowKey(row, keys, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !groupOK { t.Fatal("scalar Group row unexpectedly requires fallback") }
	if fromGroup != fromValues {
		t.Fatalf("Group row key %q differs from value-vector key %q", fromGroup, fromValues)
	}
}

func TestTableGroupAndDistinctAgreeOnCompositeFallback(t *testing.T) {
	composite := ListValue(NumberFromInt64(1), TextValue("x"))
	values := []Value{TextValue("prefix"), composite, NumberFromInt64(9)}
	fields := []RecordField{
		{Name: "a", Value: values[0]},
		{Name: "b", Value: values[1]},
		{Name: "c", Value: values[2]},
	}
	if _, ok, err := tableRecordFieldsKey(fields); err != nil || ok {
		t.Fatalf("Distinct scalar key = (%v, %v), want unsupported composite", ok, err)
	}
	if _, ok, err := tableValuesKey(values); err != nil || ok {
		t.Fatalf("value-vector scalar key = (%v, %v), want unsupported composite", ok, err)
	}
	row, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	_, ok, err := tableGroupRowKey(row, []string{"a", "b", "c"}, NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("Group scalar key = (%v, %v), want unsupported composite", ok, err)
	}
}

// P10-1050: canonical scalar key encoding must preserve semantic equality:
// equal numeric representations share a key, while unequal scalar values do not.
func TestTableScalarKeyEncodingMatchesSemanticEquality(t *testing.T) {
	oneDecimal, err := NumberFromString("1.0")
	if err != nil { t.Fatal(err) }
	oneHalf, err := NumberFromString("1/2")
	if err != nil { t.Fatal(err) }
	values := []Value{
		NullValue(),
		LogicalValue(false),
		LogicalValue(true),
		NumberFromInt64(0),
		NumberFromInt64(1),
		oneDecimal,
		oneHalf,
		NumberFromInt64(-1),
		TextValue(""),
		TextValue("0"),
		TextValue("1"),
		TextValue("1/2"),
		TextValue("a:b"),
		TextValue("a"),
		TextValue("b"),
		TextValue("\x00"),
		TextValue("中文"),
	}
	keys := make([]string, len(values))
	for i, value := range values {
		var builder strings.Builder
		ok, err := writeTableValueKey(&builder, value)
		if err != nil { t.Fatalf("value %d: %v", i, err) }
		if !ok { t.Fatalf("scalar value %d unexpectedly unsupported", i) }
		keys[i] = builder.String()
	}
	ctx := NewEvaluationContext()
	for i := range values {
		for j := i + 1; j < len(values); j++ {
			equal, err := valuesEqualWithContext(values[i], values[j], ctx)
			if err != nil { t.Fatalf("compare values %d and %d: %v", i, j, err) }
			if equal && keys[i] != keys[j] {
				t.Fatalf("semantically equal values %d and %d have different keys %q and %q", i, j, keys[i], keys[j])
			}
			if !equal && keys[i] == keys[j] {
				t.Fatalf("unequal values %d and %d share key %q", i, j, keys[i])
			}
		}
	}
}


// P10-1058: fixed key framing overhead is reserved before scalar encoding.
func TestTableKeyBuilderInitialCapacity(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, test := range []struct {
		name string
		count int
		want int
	}{
		{name: "negative", count: -1, want: 0},
		{name: "zero", count: 0, want: 0},
		{name: "one", count: 1, want: 8},
		{name: "many", count: 17, want: 136},
		{name: "overflow", count: maxInt/8 + 1, want: maxInt},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := tableKeyBuilderInitialCapacity(test.count); got != test.want {
				t.Fatalf("initial capacity = %d, want %d", got, test.want)
			}
		})
	}
}
