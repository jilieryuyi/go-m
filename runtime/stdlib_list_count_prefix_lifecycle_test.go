package runtime

import (
	"errors"
	"testing"
)

func TestListCountPrefixClosesCursorWhenLastRequestedItemIsRead(t *testing.T) {
	for _, operation := range []string{"List.FirstN", "List.Take"} {
		t.Run(operation, func(t *testing.T) {
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index >= 3 {
					return Value{}, false, nil
				}
				return NumberFromInt64(index + 1), true, nil
			}
			result, state, err := listCountPrefixValue(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext(), operation)
			if err != nil {
				t.Fatal(err)
			}
			if state.iterator == nil {
				t.Fatal("prefix cursor closed before any item was requested")
			}
			first, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || first.String() != "1" {
				t.Fatalf("first item = %v, %v; want 1", first, err)
			}
			if state.iterator == nil {
				t.Fatal("prefix cursor closed before the requested count was reached")
			}
			second, err := result.ListItem(NewEvaluationContext(), 1)
			if err != nil || second.String() != "2" {
				t.Fatalf("second item = %v, %v; want 2", second, err)
			}
			if state.iterator != nil {
				t.Fatal("prefix cursor retained after the last requested item")
			}
		})
	}
}

func TestListCountPrefixRetainsCursorAcrossTransientFailure(t *testing.T) {
	calls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 && calls == 1 {
			return Value{}, false, ErrEvaluationRowLimit
		}
		if index == 0 {
			return NumberFromInt64(9), true, nil
		}
		return Value{}, false, nil
	}
	result, state, err := listCountPrefixValue(Value{kind: KindList, listGenerator: source}, 1, NewEvaluationContext(), "List.FirstN")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first read error = %v, want row limit", err)
	}
	if state.iterator == nil {
		t.Fatal("transient failure prematurely closed prefix cursor")
	}
	item, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "9" {
		t.Fatalf("retried item = %v, %v; want 9", item, err)
	}
	if state.iterator != nil {
		t.Fatal("prefix cursor retained after successful final item")
	}
	if calls != 2 {
		t.Fatalf("source calls = %d, want 2", calls)
	}
}

func TestListCountPrefixClosesCursorWhenSourceEndsEarly(t *testing.T) {
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 { return NumberFromInt64(7), true, nil }
		return Value{}, false, nil
	}
	result, state, err := listCountPrefixValue(Value{kind: KindList, listGenerator: source}, 3, NewEvaluationContext(), "List.FirstN")
	if err != nil { t.Fatal(err) }
	item, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "7" { t.Fatalf("first item = %v, %v; want 7", item, err) }
	if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) { t.Fatalf("second item = %v, want EOF", err) }
	if state.iterator != nil { t.Fatal("prefix cursor retained after source EOF") }
	if source.next != nil { t.Fatal("source producer retained after source EOF") }
}

func TestListCountPrefixReleasesCursorAfterPermanentFailure(t *testing.T) {
	permanent := errors.New("permanent prefix source failure")
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) { return Value{}, false, permanent }
	result, state, err := listCountPrefixValue(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext(), "List.Take")
	if err != nil { t.Fatal(err) }
	for attempt := 0; attempt < 2; attempt++ {
		_, readErr := result.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(readErr, permanent) { t.Fatalf("attempt %d error = %v, want permanent source failure", attempt+1, readErr) }
	}
	if state.iterator != nil { t.Fatal("prefix cursor retained after permanent source failure") }
	if source.next != nil { t.Fatal("source producer retained after permanent source failure") }
	if result.listGenerator.next != nil { t.Fatal("prefix producer retained after permanent source failure") }
}
