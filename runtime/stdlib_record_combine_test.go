package runtime

import (
	"errors"
	"testing"
)

func TestRecordCombineLastRecordWinsAndPreservesFirstFieldPosition(t *testing.T) {
	got := evalWithStandardLibrary(t, `Record.Combine({[a = 1, b = 2], [b = 3, c = 4], [a = 5]})`)
	if want, rendered := `[a = 5, b = 3, c = 4]`, materializedDiagnostic(t, got); rendered != want {
		t.Fatalf("Record.Combine = %s, want %s", rendered, want)
	}
}

func TestRecordCombineDoesNotForceSupersededFields(t *testing.T) {
	oldCalls := 0
	oldRecord := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			oldCalls++
			return Value{}, errors.New("superseded field must remain unevaluated")
		}),
	}})
	newCalls := 0
	newRecord := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			newCalls++
			return NumberFromInt64(42), nil
		}),
	}})

	combined, err := recordCombine([]Value{ListValue(oldRecord, newRecord)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Record.Combine: %v", err)
	}
	value, found, err := combined.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("combined field: found=%v err=%v", found, err)
	}
	if value.String() != "42" {
		t.Fatalf("combined value = %s, want 42", value.String())
	}
	if oldCalls != 0 {
		t.Fatalf("superseded field forced %d times, want 0", oldCalls)
	}
	if newCalls != 1 {
		t.Fatalf("winning field forced %d times, want 1", newCalls)
	}
}

func TestRecordCombineRejectsNonRecordItemsBeforePublishing(t *testing.T) {
	record, err := RecordValue(RecordField{Name: "a", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []Value{
		NumberFromInt64(1),
		ListValue(record, NumberFromInt64(2)),
	} {
		if _, err := recordCombine([]Value{input}, NewEvaluationContext()); err == nil {
			t.Errorf("Record.Combine(%s): expected type error", input.String())
		}
	}
}
