package runtime

import (
	"errors"
	"testing"
	"strings"
)

func TestListGeneratorReleasesProducerAfterEOF(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			return NumberFromInt64(10), true, nil
		}
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("first item = %s, err=%v; want 10", first.String(), err)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF error = %v, want ErrListIndexOutOfRange", err)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after EOF")
	}
	if calls != 2 {
		t.Fatalf("producer calls = %d, want value plus EOF probe", calls)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("cached item after producer release: %v", err)
	}
	if calls != 2 {
		t.Fatalf("cached read called producer again: calls=%d", calls)
	}
}

func TestListGeneratorReleasesProducerAfterPermanentError(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, ErrTypeMismatch
	}
	list := Value{kind: KindList, listGenerator: generator}

	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("item error = %v, want ErrTypeMismatch", err)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after permanent error")
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("memoized error = %v, want ErrTypeMismatch", err)
	}
}

func TestListGeneratorRetainsProducerAfterTransientError(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		if calls == 1 {
			return Value{}, false, ErrEvaluationRowLimit
		}
		return NumberFromInt64(42), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first item error = %v, want ErrEvaluationRowLimit", err)
	}
	if generator.next == nil {
		t.Fatal("producer callback released after transient error")
	}
	item, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "42" {
		t.Fatalf("retried item = %s, err=%v; want 42", item.String(), err)
	}
	if generator.next == nil {
		t.Fatal("producer callback released before EOF")
	}
	if calls != 2 {
		t.Fatalf("producer calls = %d, want 2", calls)
	}
}


func TestListGeneratorRecoversProducerPanicAndReleasesCallback(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		panic("producer exploded")
	}
	list := Value{kind: KindList, listGenerator: generator}

	_, firstErr := list.ListItem(NewEvaluationContext(), 0)
	if firstErr == nil || firstErr.Error() != "list generator panic: producer exploded" {
		t.Fatalf("first error = %v, want recovered producer panic", firstErr)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after permanent panic")
	}
	_, secondErr := list.ListItem(NewEvaluationContext(), 0)
	if secondErr == nil || secondErr.Error() != firstErr.Error() {
		t.Fatalf("memoized error = %v, want %v", secondErr, firstErr)
	}
	if calls != 1 {
		t.Fatalf("producer calls = %d, want 1", calls)
	}
}


func TestListGeneratorLifecycleStateMatrix(t *testing.T) {
	producer := func(*EvaluationContext, int64) (Value, bool, error) {
		return NumberFromInt64(1), true, nil
	}
	permanentErr := errors.New("terminal producer failure")
	tests := []struct {
		name string
		generator *listGeneratorData
		want listGeneratorState
	}{
		{name: "idle", generator: &listGeneratorData{next: producer}, want: listGeneratorIdle},
		{name: "running", generator: &listGeneratorData{generating: true, next: producer}, want: listGeneratorRunning},
		{name: "exhausted by EOF", generator: &listGeneratorData{done: true}, want: listGeneratorExhausted},
		{name: "exhausted without producer", generator: &listGeneratorData{}, want: listGeneratorExhausted},
		{name: "failed", generator: &listGeneratorData{err: permanentErr}, want: listGeneratorFailed},
		{name: "invalid running and EOF", generator: &listGeneratorData{generating: true, done: true, next: producer}, want: listGeneratorInvalid},
		{name: "invalid EOF and error", generator: &listGeneratorData{done: true, err: permanentErr}, want: listGeneratorInvalid},
		{name: "invalid EOF retains producer", generator: &listGeneratorData{done: true, next: producer}, want: listGeneratorInvalid},
		{name: "invalid failure retains producer", generator: &listGeneratorData{err: permanentErr, next: producer}, want: listGeneratorInvalid},
		{name: "invalid terminal pipeline retention", generator: &listGeneratorData{done: true, pipeline: &listTransformPipeline{}}, want: listGeneratorInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := test.generator.lifecycleStateLocked()
			if got != test.want {
				t.Fatalf("lifecycle state = %s, want %s", got, test.want)
			}
		})
	}
}

func TestListGeneratorRejectsInvalidLifecycleBeforeProducing(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{
		generating: true,
		done: true,
		next: func(*EvaluationContext, int64) (Value, bool, error) {
			calls++
			return NumberFromInt64(1), true, nil
		},
	}
	list := Value{kind: KindList, listGenerator: generator}
	_, err := list.ListItem(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "invalid list generator lifecycle state") {
		t.Fatalf("error = %v, want invalid lifecycle state", err)
	}
	if calls != 0 {
		t.Fatalf("producer calls = %d, want 0 for invalid state", calls)
	}
}
