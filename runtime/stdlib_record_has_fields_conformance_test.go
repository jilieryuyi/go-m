package runtime

import (
	"testing"
)

func TestP10682RecordHasFieldsConformance(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"single present", `Record.HasFields([a = 1, b = 2], "a")`, "true"},
		{"single missing", `Record.HasFields([a = 1], "missing")`, "false"},
		{"all present", `Record.HasFields([a = 1, b = 2], {"a", "b"})`, "true"},
		{"one missing", `Record.HasFields([a = 1, b = 2], {"a", "missing"})`, "false"},
		{"empty request", `Record.HasFields([a = 1], {})`, "true"},
		{"empty record", `Record.HasFields([], {})`, "true"},
		{"empty record missing", `Record.HasFields([], "a")`, "false"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestP10682RecordFieldNamesPreservesDeclarationOrder(t *testing.T) {
	got := evalWithStandardLibrary(t, `Record.FieldNames([third = 3, first = 1, second = 2])`).String()
	if want := `{"third", "first", "second"}`; got != want {
		t.Fatalf("Record.FieldNames = %s, want %s", got, want)
	}
	if got := evalWithStandardLibrary(t, `Record.FieldNames([])`).String(); got != `{}` {
		t.Fatalf("empty Record.FieldNames = %s, want {}", got)
	}
}

func TestP10682RecordHasFieldsDoesNotForceFieldValues(t *testing.T) {
	calls := 0
	record := lazyRecordValue([]LazyRecordField{
		{Name: "present", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
		{Name: "alsoPresent", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(2), nil
		})},
	})
	result, err := recordHasFieldsValue([]Value{record, ListValue(TextValue("present"), TextValue("alsoPresent"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "true" {
		t.Fatalf("HasFields = %s, want true", got)
	}
	if calls != 0 {
		t.Fatalf("HasFields forced %d field values, want 0", calls)
	}
}

func TestP10682RecordHasFieldsRejectsInvalidFieldNameTypes(t *testing.T) {
	for _, fieldNames := range []Value{
		NumberFromInt64(1),
		ListValue(TextValue("valid"), NumberFromInt64(2)),
	} {
		_, err := recordHasFieldsValue([]Value{recordValueMustForP10682(RecordField{Name: "valid", Value: NumberFromInt64(1)}), fieldNames}, NewEvaluationContext())
		if err == nil {
			t.Fatalf("HasFields accepted invalid fieldNames %s", fieldNames)
		}
	}
}

func recordValueMustForP10682(fields ...RecordField) Value {
	value, err := RecordValue(fields...)
	if err != nil {
		panic(err)
	}
	return value
}


func TestP10682RecordFieldNamesDoesNotForceFieldValues(t *testing.T) {
	calls := 0
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(2), nil
		})},
	})
	names, err := recordFieldNames([]Value{record}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 {
		t.Fatalf("field name count = %d, want 2", len(names))
	}
	first, firstOK := names[0].Text()
	second, secondOK := names[1].Text()
	if !firstOK || !secondOK || first != "first" || second != "second" {
		t.Fatalf("field names = %v, want [first second]", names)
	}
	if calls != 0 {
		t.Fatalf("FieldNames forced %d field values, want 0", calls)
	}
}
