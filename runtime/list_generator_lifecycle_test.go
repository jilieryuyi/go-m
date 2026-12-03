package runtime

import (
	"errors"
	"testing"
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
