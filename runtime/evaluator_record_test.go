package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluatorLazyRecordFieldAccess(t *testing.T) {
	tests := []struct{ source, want string }{
		{"[a = 1, b = 2][a]", "1"},
		{"let r = [bad = missing, good = 9] in r[good]", "9"},
		{"[a = 1][missing]?", "null"},
		{"[a = 1][a]", "1"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorRecordDoesNotForceUnselectedFields(t *testing.T) {
	got, err := evaluateSource(t, "let r = [first = missing, selected = 42, last = alsoMissing] in r[selected]")
	if err != nil || got.String() != "42" {
		t.Fatalf("selected record field forced another field: %v, %v", got, err)
	}
}

func TestEvaluatorRecordDuplicateFields(t *testing.T) {
	_, err := evaluateSource(t, "[a = 1, a = 2]")
	if err == nil { t.Fatal("duplicate record fields unexpectedly succeeded") }
}

func TestLazyRecordMaterialization(t *testing.T) {
	value, err := evaluateSource(t, "[a = 1, b = 2]")
	if err != nil { t.Fatal(err) }
	fields, err := value.FieldsWithContext(NewEvaluationContext())
	if err != nil || len(fields) != 2 || fields[1].Value.String() != "2" {
		t.Fatalf("materialized fields = %#v, %v", fields, err)
	}
}

func TestEvaluatorRecordEqualityIgnoresFieldOrder(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"[a = 1, b = 2] = [b = 2, a = 1]", "true"},
		{"[a = 1, b = 2] <> [b = 2, a = 1]", "false"},
		{"[a = {1, 2}, b = [x = 3]] = [b = [x = 3], a = {1, 2}]", "true"},
		{"[a = 1, b = 2] = [a = 1, c = 2]", "false"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestRecordEqualityMatchesFieldsByNameForEagerValues(t *testing.T) {
	left, err := RecordValue(
		RecordField{Name: "z", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "a", Value: NumberFromInt64(2)},
	)
	if err != nil {
		t.Fatal(err)
	}
	right, err := RecordValue(
		RecordField{Name: "a", Value: NumberFromInt64(2)},
		RecordField{Name: "z", Value: ListValue(NumberFromInt64(1))},
	)
	if err != nil {
		t.Fatal(err)
	}
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("reordered eager Record equality = (%t, %v), want (true, nil)", equal, err)
	}
}

func TestRecordEqualityMatchesLazyFieldsByName(t *testing.T) {
	leftCalls := map[string]int{}
	rightCalls := map[string]int{}
	makeRecord := func(order []string, values map[string]int64, calls map[string]int) Value {
		fields := make([]LazyRecordField, 0, len(order))
		for _, name := range order {
			fieldName := name
			fieldValue := values[fieldName]
			fields = append(fields, LazyRecordField{
				Name: fieldName,
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					calls[fieldName]++
					return NumberFromInt64(fieldValue), nil
				}),
			})
		}
		return lazyRecordValue(fields)
	}
	left := makeRecord([]string{"z", "a", "m"}, map[string]int64{"z": 3, "a": 1, "m": 2}, leftCalls)
	right := makeRecord([]string{"m", "z", "a"}, map[string]int64{"z": 3, "a": 1, "m": 2}, rightCalls)

	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("lazy reordered Record equality = (%t, %v), want (true, nil)", equal, err)
	}
	for _, name := range []string{"z", "a", "m"} {
		if leftCalls[name] != 1 || rightCalls[name] != 1 {
			t.Errorf("field %q force counts = (%d, %d), want (1, 1)", name, leftCalls[name], rightCalls[name])
		}
	}
}

func TestValueEqualityIgnoresMetadataAnnotations(t *testing.T) {
	metadataA, err := RecordValue(RecordField{Name: "source", Value: TextValue("left")})
	if err != nil { t.Fatal(err) }
	metadataB, err := RecordValue(RecordField{Name: "source", Value: TextValue("right")})
	if err != nil { t.Fatal(err) }
	left, err := NumberFromString("1/2")
	if err != nil { t.Fatal(err) }
	right, err := NumberFromString("2/4")
	if err != nil { t.Fatal(err) }
	left, err = left.WithMetadata(metadataA)
	if err != nil { t.Fatal(err) }
	right, err = right.WithMetadata(metadataB)
	if err != nil { t.Fatal(err) }

	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("equality with distinct metadata = (%t, %v), want (true, nil)", equal, err)
	}
}

func TestEmbeddedDocumentEqualityMatchesExportRecord(t *testing.T) {
	var calls int
	document := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "z", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(3), nil
		})},
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
	})}
	handle, err := EmbedLinkedDocument(document)
	if err != nil { t.Fatal(err) }
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	record := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "z", Value: NumberFromInt64(3)},
	)

	for _, pair := range []struct{ left, right Value }{
		{left: embedded, right: record},
		{left: record, right: embedded},
	} {
		equal, compareErr := valuesEqualWithContext(pair.left, pair.right, NewEvaluationContext())
		if compareErr != nil || !equal {
			t.Fatalf("EmbeddedDocument/Record equality = (%t, %v), want (true, nil)", equal, compareErr)
		}
	}
	if calls != 2 {
		t.Fatalf("embedded export thunk calls = %d, want 2 total (memoized across comparisons)", calls)
	}
}

func TestValueEqualityIgnoresDeclaredTypeAnnotations(t *testing.T) {
	left := NumberFromInt64(7).WithDeclaredType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	right := NumberFromInt64(7).WithDeclaredType(semantic.Type{Kind: semantic.TypePrimitive, Name: "nullable", Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}})
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("equality with distinct declared types = (%t, %v), want (true, nil)", equal, err)
	}
}
