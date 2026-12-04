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
	export := NewThunk(func(context *EvaluationContext) (Value, error) {
		if attempts.Add(1) == 1 {
			return Value{}, context.HostContext().Err()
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

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, found, firstErr := value.FieldWithContext("Value", NewEvaluationContextWithContext(ctx))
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
