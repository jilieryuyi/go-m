package runtime

import "testing"

func TestTableRowKeyMatchesValueSliceEncoding(t *testing.T) {
	fields := []RecordField{
		{Name: "nil", Value: NullValue()},
		{Name: "enabled", Value: LogicalValue(true)},
		{Name: "count", Value: NumberFromInt64(42)},
		{Name: "label", Value: TextValue("apac:west")},
	}
	row, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	values := make([]Value, len(fields))
	keys := make([]string, len(fields))
	for i, field := range fields {
		values[i] = field.Value
		keys[i] = field.Name
	}
	want, wantOK, err := tableValuesKey(values)
	if err != nil || !wantOK { t.Fatalf("tableValuesKey = (%q, %t, %v)", want, wantOK, err) }
	got, gotOK, err := tableRowKey(row, keys, NewEvaluationContext())
	if err != nil || !gotOK { t.Fatalf("tableRowKey = (%q, %t, %v)", got, gotOK, err) }
	if got != want { t.Fatalf("row key %q != value-slice key %q", got, want) }
}

func TestTableRowKeyCompositeValueFallsBackWithoutPartialKey(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "scalar", Value: NumberFromInt64(1)},
		RecordField{Name: "composite", Value: ListValue(NumberFromInt64(2))},
	)
	if err != nil { t.Fatal(err) }
	if key, ok, err := tableRowKey(row, []string{"scalar", "composite"}, NewEvaluationContext()); err != nil || ok || key != "" {
		t.Fatalf("tableRowKey composite = (%q, %t, %v), want empty non-hashable result", key, ok, err)
	}
}

func TestTableRowKeyReportsMissingColumn(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	if _, ok, err := tableRowKey(row, []string{"missing"}, NewEvaluationContext()); err == nil || ok {
		t.Fatalf("tableRowKey missing column = (ok=%t, err=%v), want error", ok, err)
	}
}


func TestTableRowKeyValuesSnapshotCompositeFallback(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "region", Value: ListValue(TextValue("apac"), NumberFromInt64(3))},
	)
	if err != nil { t.Fatal(err) }
	values, err := tableRowKeyValues(row, []string{"id", "region"}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if len(values) != 2 { t.Fatalf("key values length=%d, want 2", len(values)) }
	if got, _ := values[0].Number(); got.RatString() != "7" { t.Fatalf("first key=%s, want 7", got.RatString()) }
	if got, ok := values[1].ListLength(); !ok || got != 2 { t.Fatalf("composite key list length=(%d, %t), want (2, true)", got, ok) }
}


func TestStreamJoinFallbackProbeKeySnapshotReleasesReservation(t *testing.T) {
	iterator := &streamJoinIterator{}
	reservation := newRetainedByteReservation(NewEvaluationContext())
	if err := reservation.Reserve(48); err != nil { t.Fatal(err) }
	iterator.fallbackLeftKeyValues = []Value{NumberFromInt64(1), ListValue(NumberFromInt64(2))}
	iterator.fallbackLeftKeyValuesReservation = reservation
	iterator.clearFallbackLeftKeyValues()
	if iterator.fallbackLeftKeyValues != nil { t.Fatal("fallback probe key values were retained after clear") }
	if iterator.fallbackLeftKeyValuesReservation != nil { t.Fatal("fallback key reservation token was retained after clear") }
	if got := reservation.Bytes(); got != 0 { t.Fatalf("reservation bytes=%d, want 0", got) }
}
