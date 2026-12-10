package runtime

import (
	"encoding/json"
	"testing"
)

func TestTemporalValueEqualityOrderingAndTypeInference(t *testing.T) {
	dateA, _ := NewDate(2024, 2, 29)
	dateB, _ := NewDate(2024, 3, 1)
	a, err := TemporalValue(dateA); if err != nil { t.Fatal(err) }
	b, err := TemporalValue(dateB); if err != nil { t.Fatal(err) }
	equal, err := valuesEqualWithContext(a, a, NewEvaluationContext())
	if err != nil || !equal { t.Fatalf("same temporal values equal=%v err=%v", equal, err) }
	equal, err = valuesEqualWithContext(a, b, NewEvaluationContext())
	if err != nil || equal { t.Fatalf("different dates equal=%v err=%v", equal, err) }
	if comparison, err := a.Compare(b); err != nil || comparison >= 0 { t.Fatalf("date comparison=%d err=%v", comparison, err) }
	inferred, err := inferRuntimeValueType(a, NewEvaluationContext(), 0)
	if err != nil || inferred.Kind != 3 || inferred.Name != "date" { t.Fatalf("inferred type=%v err=%v", inferred, err) }
	if a.String() != "2024-02-29" { t.Fatalf("diagnostic value=%s", a) }
}

func TestTemporalValueCodecRoundTripAllDomains(t *testing.T) {
	values := []Temporal{
		mustTemporal(t, ParseDateText("2024-02-29", "invariant")),
		mustTemporal(t, ParseTimeText("23:59:58.123456789")),
		mustTemporal(t, ParseDateTimeText("2024-03-01T12:30:45.123", "invariant")),
		mustTemporal(t, ParseDateTimeZoneText("2024-03-01T12:30:45+08:00")),
	}
	codec := NewValueCodec()
	for _, original := range values {
		value, err := TemporalValue(original); if err != nil { t.Fatal(err) }
		envelope, err := codec.Encode(value, nil); if err != nil { t.Fatalf("encode %s: %v", original, err) }
		wire, err := json.Marshal(envelope); if err != nil { t.Fatal(err) }
		var decodedEnvelope HostValue
		if err := json.Unmarshal(wire, &decodedEnvelope); err != nil { t.Fatal(err) }
		decoded, err := codec.Decode(decodedEnvelope); if err != nil { t.Fatalf("decode %s: %v", original, err) }
		got, ok := decoded.Temporal()
		if !ok || got.Kind() != original.Kind() || got.String() != original.String() { t.Fatalf("round trip %s -> %s", original, decoded) }
	}
}

func mustTemporal(t *testing.T, value Temporal, err error) Temporal {
	t.Helper(); if err != nil { t.Fatal(err) }; return value
}

func TestTemporalStandardLibraryModules(t *testing.T) {
	library, err := NewStandardLibrary(); if err != nil { t.Fatal(err) }
	tests := []struct{ module, function string; args []Value; want string }{
		{"Date", "FromText", []Value{TextValue("29.02.2024"), TextValue("de-DE")}, "2024-02-29"},
		{"Time", "FromText", []Value{TextValue("12:34:56.123")}, "12:34:56.123"},
		{"DateTime", "FromText", []Value{TextValue("2024-03-01T12:30:45"), TextValue("invariant")}, "2024-03-01T12:30:45"},
		{"DateTimeZone", "FromText", []Value{TextValue("2024-03-01T12:30:45+08:00")}, "2024-03-01T12:30:45+08:00"},
	}
	for _, test := range tests {
		module, ok := library[test.module]; if !ok { t.Fatalf("missing module %s", test.module) }
		functionValue, found := module.Field(test.function)
		if !found { t.Fatalf("missing %s.%s", test.module, test.function) }
		callable, ok := functionValue.Function(); if !ok { t.Fatalf("%s.%s is not callable", test.module, test.function) }
		result := callable.Call(test.args)
		if result.Kind() == KindError { t.Fatalf("%s.%s returned %s", test.module, test.function, result) }
		temporal, ok := result.Temporal()
		if !ok || temporal.String() != test.want { t.Fatalf("%s.%s = %s, want %s", test.module, test.function, result, test.want) }
	}
}
