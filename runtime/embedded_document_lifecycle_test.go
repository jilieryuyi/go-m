package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestP825LinkDocumentsPreservesLazyExportThunks(t *testing.T) {
	var firstCalls, secondCalls atomic.Int32
	first := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "First", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls.Add(1)
			return NumberFromInt64(41), nil
		})},
	})}
	second := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "Second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls.Add(1)
			return NumberFromInt64(42), nil
		})},
	})}

	linked, err := LinkDocuments(first, second)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	value, err := EmbeddedDocumentValue(embedded)
	if err != nil {
		t.Fatal(err)
	}
	if firstCalls.Load() != 0 || secondCalls.Load() != 0 {
		t.Fatalf("linking forced exports: first=%d second=%d", firstCalls.Load(), secondCalls.Load())
	}

	context := NewEvaluationContext()
	for _, test := range []struct {
		name string
		want string
	}{
		{name: "First", want: "41"},
		{name: "Second", want: "42"},
	} {
		got, found, fieldErr := value.FieldWithContext(test.name, context)
		if fieldErr != nil || !found || got.String() != test.want {
			t.Fatalf("%s = %v, %v, %v; want %s", test.name, got, found, fieldErr, test.want)
		}
	}
	// Linking and embedding retain the original thunk identity, including its
	// memoized result; they must not wrap the export in a second evaluator.
	if _, found, err := value.FieldWithContext("First", context); err != nil || !found {
		t.Fatalf("repeat First lookup: found=%v err=%v", found, err)
	}
	if firstCalls.Load() != 1 || secondCalls.Load() != 1 {
		t.Fatalf("export evaluation counts: first=%d second=%d; want 1 each", firstCalls.Load(), secondCalls.Load())
	}
}

func TestP825LinkDocumentsRejectsDuplicateExportsWithoutForcing(t *testing.T) {
	var calls atomic.Int32
	makeDocument := func(value int64) *LinkedDocument {
		return &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
			{Name: "Collision", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				calls.Add(1)
				return NumberFromInt64(value), nil
			})},
		})}
	}

	_, err := LinkDocuments(makeDocument(1), makeDocument(2))
	if !errors.Is(err, ErrAmbiguousSharedMember) {
		t.Fatalf("duplicate export error = %v, want ErrAmbiguousSharedMember", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("duplicate detection forced %d export(s), want none", calls.Load())
	}
}

func TestP825NestedEmbeddedDocumentFieldAccess(t *testing.T) {
	inner := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "Answer", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(42), nil
		})},
	})}
	innerHandle, err := EmbedLinkedDocument(inner)
	if err != nil {
		t.Fatal(err)
	}
	innerValue, err := EmbeddedDocumentValue(innerHandle)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := RecordValue(RecordField{Name: "Nested", Value: innerValue})
	if err != nil {
		t.Fatal(err)
	}

	context := NewEvaluationContext()
	nested, found, err := outer.FieldWithContext("Nested", context)
	if err != nil || !found || nested.Kind() != KindEmbeddedDocument {
		t.Fatalf("Nested = %v, %v, %v; want embedded document", nested, found, err)
	}
	answer, found, err := nested.FieldWithContext("Answer", context)
	if err != nil || !found || answer.String() != "42" {
		t.Fatalf("Nested.Answer = %v, %v, %v; want 42", answer, found, err)
	}
}

func TestP825EmbeddedExportCancellationCanRetry(t *testing.T) {
	var attempts atomic.Int32
	export := NewThunk(func(*EvaluationContext) (Value, error) {
		if attempts.Add(1) == 1 {
			return Value{}, context.Canceled
		}
		return NumberFromInt64(7), nil
	})
	document := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "Value", Thunk: export},
	})}
	handle, err := EmbedLinkedDocument(document)
	if err != nil {
		t.Fatal(err)
	}
	value, err := EmbeddedDocumentValue(handle)
	if err != nil {
		t.Fatal(err)
	}

	_, found, firstErr := value.FieldWithContext("Value", NewEvaluationContext())
	if !found || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first lookup = found %v err %v; want context.Canceled", found, firstErr)
	}
	got, found, retryErr := value.FieldWithContext("Value", NewEvaluationContext())
	if retryErr != nil || !found || got.String() != "7" {
		t.Fatalf("retry lookup = %v, %v, %v; want 7, true, nil", got, found, retryErr)
	}
	if attempts.Load() != 2 {
		t.Fatalf("export attempts = %d, want 2", attempts.Load())
	}
}

func TestP826RecordFieldIntrospectionSupportsEmbeddedDocumentsWithoutForcing(t *testing.T) {
	var calls atomic.Int32
	document := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "Alpha", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls.Add(1)
			return NumberFromInt64(1), nil
		})},
		{Name: "Beta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls.Add(1)
			return NumberFromInt64(2), nil
		})},
	})}
	handle, err := EmbedLinkedDocument(document)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil {
		t.Fatal(err)
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	recordModule, found := modules["Record"]
	if !found {
		t.Fatal("Record module not installed")
	}
	field := func(name string) *NativeFunction {
		t.Helper()
		value, ok := recordModule.Field(name)
		if !ok {
			t.Fatalf("Record.%s not registered", name)
		}
		callable, ok := value.Function()
		if !ok {
			t.Fatalf("Record.%s is not callable", name)
		}
		native, ok := callable.(*NativeFunction)
		if !ok {
			t.Fatalf("Record.%s is not a native function", name)
		}
		return native
	}
	context := NewEvaluationContext()
	names, err := field("FieldNames").Invoke([]Value{embedded}, context)
	if err != nil {
		t.Fatal(err)
	}
	items, err := names.ListWithContext(context)
	if err != nil || len(items) != 2 {
		t.Fatalf("FieldNames = %v, err=%v; want two names", items, err)
	}
	if got, _ := items[0].Text(); got != "Alpha" {
		t.Fatalf("first field name = %q, want Alpha", got)
	}
	if got, _ := items[1].Text(); got != "Beta" {
		t.Fatalf("second field name = %q, want Beta", got)
	}

	for _, test := range []struct {
		names Value
		want  bool
	}{
		{names: TextValue("Alpha"), want: true},
		{names: ListValue(TextValue("Alpha"), TextValue("Beta")), want: true},
		{names: ListValue(TextValue("Alpha"), TextValue("Missing")), want: false},
		{names: ListValue(), want: true},
	} {
		result, invokeErr := field("HasFields").Invoke([]Value{embedded, test.names}, context)
		if invokeErr != nil {
			t.Fatalf("HasFields(%v): %v", test.names, invokeErr)
		}
		got, ok := result.Logical()
		if !ok || got != test.want {
			t.Fatalf("HasFields(%v) = %v, want %v", test.names, result, test.want)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("field introspection forced %d export thunk(s), want none", calls.Load())
	}
}

func TestP826RecordHasFieldsRejectsInvalidFieldNameInput(t *testing.T) {
	record, err := RecordValue(RecordField{Name: "A", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = recordHasFieldsValue([]Value{record, NumberFromInt64(1)}, NewEvaluationContext())
	if err == nil {
		t.Fatal("expected non-text fieldNames input to be rejected")
	}
	_, err = recordHasFieldsValue([]Value{record, ListValue(TextValue("A"), NumberFromInt64(2))}, NewEvaluationContext())
	if err == nil {
		t.Fatal("expected non-text list member to be rejected")
	}
}
