package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorConcurrentPrefixDemandPublishesEachIndexOnce(t *testing.T) {
	const callers = 32
	const maxIndex = 7
	var producerCalls atomic.Int32
	producerEntered := make(chan struct{})
	releaseProducer := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		producerCalls.Add(1)
		if index == 0 {
			close(producerEntered)
			<-releaseProducer
		}
		if index > maxIndex {
			return Value{}, false, nil
		}
		return NumberFromInt64(index * 10), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	type result struct {
		index int64
		value Value
		err error
	}
	results := make(chan result, callers)
	start := make(chan struct{})
	contexts := make([]*observedAfterFuncContext, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	for i := 0; i < callers; i++ {
		index := int64(i % (maxIndex + 1))
		host := &observedAfterFuncContext{Context: context.Background()}
		contexts[i] = host
		go func() {
			ready.Done()
			<-start
			value, err := list.ListItem(NewEvaluationContextWithContext(host), index)
			results <- result{index: index, value: value, err: err}
		}()
	}
	ready.Wait()
	close(start)
	select {
	case <-producerEntered:
	case <-time.After(time.Second):
		close(releaseProducer)
		t.Fatal("list producer did not start")
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		registered := 0
		for _, host := range contexts {
			if host.registrations.Load() > 0 {
				registered++
			}
		}
		// The caller that becomes the producer executes generator.next itself
		// instead of waiting on it, so exactly one caller never registers.
		if registered == callers-1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseProducer)
			t.Fatalf("only %d/%d callers joined generator wait path, want %d waiters", registered, callers, callers-1)
		}
		time.Sleep(time.Millisecond)
	}
	close(releaseProducer)

	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			want := got.index * 10
			if got.err != nil || got.value.String() != NumberFromInt64(want).String() {
				t.Fatalf("index %d = (%v, %v), want %d", got.index, got.value, got.err, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("caller %d did not receive its generated prefix item", i)
		}
	}
	if got := producerCalls.Load(); got != maxIndex+1 {
		t.Fatalf("producer calls = %d, want %d (one publication per prefix index)", got, maxIndex+1)
	}
	if got := len(generator.items); got != maxIndex+1 {
		t.Fatalf("published prefix length = %d, want %d", got, maxIndex+1)
	}
	for index := int64(0); index <= maxIndex; index++ {
		item, err := list.ListItem(NewEvaluationContext(), index)
		if err != nil || item.String() != NumberFromInt64(index*10).String() {
			t.Fatalf("cached index %d = (%v, %v)", index, item, err)
		}
	}
	if got := producerCalls.Load(); got != maxIndex+1 {
		t.Fatalf("cached reads invoked producer: calls=%d", got)
	}
}
