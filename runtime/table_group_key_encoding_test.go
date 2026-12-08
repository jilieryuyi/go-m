package runtime

import "testing"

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
