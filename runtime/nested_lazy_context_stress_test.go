package runtime

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// P8-49: repeatedly exercise nested lazy values from independent evaluation
// contexts. This is intentionally a stress-style regression rather than a
// throughput benchmark: every round checks memoization and prefix publication.
func TestNestedLazyValuesConcurrentContextStress(t *testing.T) {
	const rounds = 20
	const workers = 24

	for round := 0; round < rounds; round++ {
		var recordCalls atomic.Int32
		var listCalls atomic.Int32
		recordEntered := make(chan struct{})
		recordRelease := make(chan struct{})
		record := lazyRecordValue([]LazyRecordField{{
			Name: "payload",
			Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				recordCalls.Add(1)
				close(recordEntered)
				<-recordRelease
				return NumberFromInt64(int64(round + 100)), nil
			}),
		}})
		listGenerator := &listGeneratorData{}
		listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			listCalls.Add(1)
			if index >= 12 { return Value{}, false, nil }
			return NumberFromInt64(int64(round)*100 + index), true, nil
		}
		nested := lazyRecordValue([]LazyRecordField{{
			Name: "items",
			Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return Value{kind: KindList, listGenerator: listGenerator}, nil
			}),
		}})
		items, found, err := nested.FieldWithContext("items", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("round %d nested list: found=%v err=%v", round, found, err) }

		start := make(chan struct{})
		var ready sync.WaitGroup
		var done sync.WaitGroup
		ready.Add(workers)
		done.Add(workers)
		errs := make(chan error, workers)
		for worker := 0; worker < workers; worker++ {
			worker := worker
			go func() {
				defer done.Done()
				ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
				ready.Done()
				<-start
				value, found, err := record.FieldWithContext("payload", ctx)
				if err != nil || !found || value.String() != fmt.Sprint(round+100) {
					errs <- fmt.Errorf("round %d worker %d record=(%v,%v,%v)", round, worker, value, found, err)
					return
				}
				index := int64(worker % 12)
				item, err := items.ListItem(ctx, index)
				want := fmt.Sprint(int64(round)*100 + index)
				if err != nil || item.String() != want {
					errs <- fmt.Errorf("round %d worker %d item=(%v,%v), want %s", round, worker, item, err, want)
				}
			}()
		}
		ready.Wait()
		close(start)
		select {
		case <-recordEntered:
		default:
			// The workers are released together; wait for the single owner to
			// enter the thunk before allowing its result to be published.
			<-recordEntered
		}
		close(recordRelease)
		done.Wait()
		close(errs)
		for err := range errs { t.Error(err) }
		if got := recordCalls.Load(); got != 1 {
			t.Errorf("round %d record thunk calls=%d, want 1", round, got)
		}
		// All workers request indices in [0,11], so the shared generator must
		// publish exactly one contiguous prefix regardless of request order.
		if got := listCalls.Load(); got != 12 {
			t.Errorf("round %d list generator calls=%d, want 12", round, got)
		}
	}
}
