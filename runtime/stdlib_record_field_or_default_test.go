package runtime

import (
	"errors"
	"testing"
)

func TestRecordFieldOrDefaultMConformance(t *testing.T) {
	cases := []struct {
		source string
		want   string
	}{
		{`Record.FieldOrDefault([CustomerID = 1, Name = "Bob"], "Name")`, `"Bob"`},
		{`Record.FieldOrDefault([CustomerID = 1, Name = "Bob"], "Phone")`, `null`},
		{`Record.FieldOrDefault([CustomerID = 1], "Phone", "123-4567")`, `"123-4567"`},
		{`Record.FieldOrDefault([Phone = null], "Phone", "fallback")`, `null`},
		{`Record.FieldOrDefault(null, "Phone", "fallback")`, `"fallback"`},
		{`Record.FieldOrDefault(null, "Phone")`, `null`},
	}
	for _, test := range cases {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestRecordFieldOrDefaultPreservesFieldLaziness(t *testing.T) {
	var selectedCalls, unusedCalls int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "selected", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			selectedCalls++
			return NumberFromInt64(7), nil
		})},
		{Name: "unused", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			unusedCalls++
			return Value{}, errors.New("unused field must not be forced")
		})},
	})
	got, err := recordFieldOrDefault([]Value{record, TextValue("selected")}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.FieldOrDefault: %v", err)
	}
	if got.String() != "7" {
		t.Fatalf("value = %s, want 7", got.String())
	}
	if selectedCalls != 1 || unusedCalls != 0 {
		t.Fatalf("field calls selected=%d unused=%d", selectedCalls, unusedCalls)
	}
}

func TestRecordFieldOrDefaultRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]Value{
		{NumberFromInt64(1), TextValue("field")},
		{NullValue(), NumberFromInt64(1)},
		{NumberFromInt64(1), NumberFromInt64(2)},
	} {
		if _, err := recordFieldOrDefault(args, NewEvaluationContext()); err == nil {
			t.Errorf("Record.FieldOrDefault(%v): expected error", args)
		}
	}
}

func TestRecordMergeOperatorMatchesCombineOverwriteSemantics(t *testing.T) {
	got := evalWithStandardLibrary(t, `[a = 1, b = 2] & [a = 3, c = 4]`)
	if want, rendered := `[a = 3, b = 2, c = 4]`, materializedDiagnostic(t, got); rendered != want {
		t.Fatalf("record merge = %s, want %s", rendered, want)
	}
}
