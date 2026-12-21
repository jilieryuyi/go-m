package runtime

import (
	"errors"
	"testing"
)

func readListErrorTwice(t *testing.T, list Value, want error) {
	t.Helper()
	iterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, ok, got := iterator.NextWithContext(NewEvaluationContext())
		if ok {
			t.Fatalf("attempt %d unexpectedly produced a value", attempt+1)
		}
		if !errors.Is(got, want) {
			t.Fatalf("attempt %d error = %v; want %v", attempt+1, got, want)
		}
	}
}

func TestListSetFilterOuterCollectionRetainsPermanentError(t *testing.T) {
	terminal := errors.New("outer set input failed permanently")
	outerGenerator := &listGeneratorData{}
	outerGenerator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, terminal
	}
	result, err := listSetFilterListsValue(
		Value{kind: KindList, listGenerator: outerGenerator},
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}
	readListErrorTwice(t, result, terminal)
}

func TestListSetFilterFirstInputRetainsPermanentError(t *testing.T) {
	terminal := errors.New("first set input failed permanently")
	firstGenerator := &listGeneratorData{}
	firstGenerator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		return Value{}, false, terminal
	}
	first := Value{kind: KindList, listGenerator: firstGenerator}
	result, err := listSetFilterListsValue(
		ListValue(first, ListValue(NumberFromInt64(1))),
		NewEvaluationContext(),
		"difference",
	)
	if err != nil {
		t.Fatal(err)
	}
	readListErrorTwice(t, result, terminal)
}
