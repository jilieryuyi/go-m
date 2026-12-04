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
