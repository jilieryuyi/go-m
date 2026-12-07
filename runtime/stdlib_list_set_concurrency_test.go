package runtime

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestListSetFilterConcurrentIndependentConsumersSharePublishedResults(t *testing.T) {
	const workers = 24
	var firstReads atomic.Int32
	var membershipReads atomic.Int32

	first := &listGeneratorData{}
	first.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		firstReads.Add(1)
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	membership := &listGeneratorData{}
	membership.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		membershipReads.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(2), true, nil
		case 1:
			return NumberFromInt64(4), true, nil
		default:
			return Value{}, false, nil
		}
	}

	result, err := listSetFilterListsValue(
		ListValue(
			Value{kind: KindList, listGenerator: first},
			Value{kind: KindList, listGenerator: membership},
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var ready sync.WaitGroup
	var done sync.WaitGroup
	ready.Add(workers)
	done.Add(workers)
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		go func(worker int) {
			defer done.Done()
			iterator, iteratorErr := NewListIterator(result, NewEvaluationContext())
			if iteratorErr != nil {
				errs <- fmt.Errorf("worker %d create iterator: %w", worker, iteratorErr)
				return
			}
			defer iterator.Close()
			ready.Done()
			<-start
			var got []string
			for {
				item, ok, nextErr := iterator.NextWithContext(NewEvaluationContext())
				if nextErr != nil {
					errs <- fmt.Errorf("worker %d next: %w", worker, nextErr)
					return
				}
				if !ok {
					break
				}
				got = append(got, item.String())
			}
			if len(got) != 2 || got[0] != "2" || got[1] != "4" {
				errs <- fmt.Errorf("worker %d results=%v, want [2 4]", worker, got)
			}
		}(worker)
	}
	ready.Wait()
	close(start)
	done.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	// The shared lazy generator publishes one output prefix. Its internal
	// source iterators and membership builder must therefore not be replayed
	// independently for each consumer.
	if got := firstReads.Load(); got != 5 {
		t.Fatalf("first source reads=%d, want four items plus one EOF probe", got)
	}
	if got := membershipReads.Load(); got != 3 {
		t.Fatalf("membership source reads=%d, want two items plus one EOF probe", got)
	}
}
