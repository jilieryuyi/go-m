package runtime

import (
	"strings"
	"sync/atomic"
	"testing"
)

func TestListGeneratorRejectsInvalidPublishedValueAndMemoizesFailure(t *testing.T) {
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		return Value{}, true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	first, firstErr := list.ListItem(NewEvaluationContext(), 0)
	if firstErr == nil {
		t.Fatal("ListItem accepted an invalid generated value")
	}
	if first.IsValid() {
		t.Fatalf("first result = %v, want invalid value alongside error", first)
	}
	if !strings.Contains(firstErr.Error(), "list generator returned an invalid value at index 0") {
		t.Fatalf("first error = %v, want invalid generated-value diagnostic", firstErr)
	}

	second, secondErr := list.ListItem(NewEvaluationContext(), 0)
	if secondErr == nil {
		t.Fatal("cached ListItem accepted an invalid generated value")
	}
	if second.IsValid() {
		t.Fatalf("second result = %v, want invalid value alongside error", second)
	}
	if secondErr != firstErr {
		t.Fatalf("memoized error = %v, want original error identity %v", secondErr, firstErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want 1 after memoized permanent failure", got)
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if generator.generating {
		t.Fatal("generator remained in producing state after invalid result")
	}
	if len(generator.items) != 0 {
		t.Fatalf("published items = %d, want 0", len(generator.items))
	}
	if generator.err == nil || generator.next != nil || generator.pipeline != nil {
		t.Fatalf("terminal failure state: err=%v next-nil=%t pipeline-nil=%t", generator.err, generator.next == nil, generator.pipeline == nil)
	}
}

func TestListGeneratorAllowsInvalidUnusedValueWhenProducerSignalsEnd(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	_, err := list.ListItem(NewEvaluationContext(), 0)
	if err != ErrListIndexOutOfRange {
		t.Fatalf("ListItem error = %v, want %v", err, ErrListIndexOutOfRange)
	}
}

func TestListGeneratorInvalidResultPreservesPreviouslyPublishedPrefix(t *testing.T) {
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		if index == 0 {
			return NumberFromInt64(41), true, nil
		}
		return Value{}, true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	prefix, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || prefix.String() != "41" {
		t.Fatalf("published prefix item = %s, err=%v; want 41", prefix.String(), err)
	}

	_, failure := list.ListItem(NewEvaluationContext(), 1)
	if failure == nil || !strings.Contains(failure.Error(), "invalid value at index 1") {
		t.Fatalf("invalid item error = %v, want invalid-value error at index 1", failure)
	}

	// A later failure must not invalidate the already published immutable
	// prefix, while every read at or beyond the failed boundary sees the
	// same terminal error without invoking the producer again.
	prefix, err = list.ListItem(NewEvaluationContext(), 0)
	if err != nil || prefix.String() != "41" {
		t.Fatalf("previously published prefix was lost: value=%s err=%v", prefix.String(), err)
	}
	_, laterErr := list.ListItem(NewEvaluationContext(), 2)
	if laterErr != failure {
		t.Fatalf("later index error = %v, want memoized failure identity %v", laterErr, failure)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want 2 (valid prefix plus one failing item)", got)
	}

	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 1 || generator.items[0].String() != "41" {
		t.Fatalf("published prefix = %v, want exactly [41]", generator.items)
	}
}
