package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8198GroupSourceIterator struct {
	row        Value
	failFirst  bool
	nextCalls  int
	closeCalls int
}

func (it *p8198GroupSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.failFirst && it.nextCalls == 1 {
		return Value{}, false, context.Canceled
	}
	if (!it.failFirst && it.nextCalls == 1) || (it.failFirst && it.nextCalls == 2) {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8198GroupSourceIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8198GroupSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLazyRetainsSourceIteratorAfterTransientFailure(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "key", Value: TextValue("retry-group")})
	var sources []*p8198GroupSourceIterator
	source, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		iterator := &p8198GroupSourceIterator{
			row:       sourceRow,
			failFirst: len(sources) == 0,
		}
		sources = append(sources, iterator)
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	grouped, err := source.GroupLazy([]string{"key"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient source cancellation", ok, err)
	}
	if len(sources) != 1 || sources[0].nextCalls != 1 || sources[0].closeCalls != 0 {
		t.Fatalf("failed attempt: sources=%d calls/closes=%d/%d, want retained source and 1/0",
			len(sources), sources[0].nextCalls, sources[0].closeCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("group key found=%t err=%v", found, err)
	}
	if got, _ := key.Text(); got != "retry-group" {
		t.Fatalf("group key=%q, want retry-group", got)
	}
	if len(sources) != 1 || sources[0].nextCalls != 3 {
		t.Fatalf("retry sources=%d retained source Next calls=%d, want one source and error+row+EOF",
			len(sources), sources[0].nextCalls)
	}
	if sources[0].closeCalls != 1 {
		t.Fatalf("source close calls after grouping=%d, want exactly one",
			sources[0].closeCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}
