package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListRangeResumesAfterSourceCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			if calls == 1 {
				cancel()
			}
			return NumberFromInt64(10), true, nil
		}
		if index == 1 {
			return NumberFromInt64(20), true, nil
		}
		return Value{}, false, nil
	}

	result, err := listRangeValue(
		Value{kind: KindList, listGenerator: source},
		NumberFromInt64(0), NumberFromInt64(2), true, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct range: %v", err)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v, want context.Canceled", err)
	}
	if source.err != nil {
		t.Fatalf("source was permanently failed by cancellation: %v", source.err)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("retried first item = %s, err=%v; want 10", first.String(), err)
	}
	second, err := result.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "20" {
		t.Fatalf("second item = %s, err=%v; want 20", second.String(), err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after range = %v, want EOF", err)
	}
	if calls != 4 {
		t.Fatalf("source calls = %d, want 4 (cancelled attempt, retry, second item, EOF)", calls)
	}
}

func TestListRangeReleasesSourceAtBoundedEOF(t *testing.T) {
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index < 3 {
			return NumberFromInt64(index + 1), true, nil
		}
		return Value{}, false, nil
	}
	result, err := listRangeValue(
		Value{kind: KindList, listGenerator: source},
		NumberFromInt64(1), NumberFromInt64(1), true, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	item, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "2" {
		t.Fatalf("range item = %s, err=%v; want 2", item.String(), err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("bounded EOF = %v, want ErrListIndexOutOfRange", err)
	}
	if source.next != nil {
		t.Fatal("List.Range retained source producer after bounded EOF")
	}
	if result.listGenerator.next != nil {
		t.Fatal("List.Range retained adapter producer after bounded EOF")
	}
}

func TestListRangeMemoizesPermanentSourceFailureAndReleasesIterator(t *testing.T) {
	permanent := errors.New("permanent range source failure")
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, permanent
	}
	result, err := listRangeValue(
		Value{kind: KindList, listGenerator: source},
		NumberFromInt64(0), NullValue(), false, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent source error", attempt, err)
		}
	}
	if source.next != nil {
		t.Fatal("source producer retained after permanent failure")
	}
	if result.listGenerator.next != nil {
		t.Fatal("range adapter producer retained after permanent failure")
	}
}
