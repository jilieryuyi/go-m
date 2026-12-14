package runtime

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type panicObservedContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *panicObservedContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *panicObservedContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func TestListGeneratorProducerPanicIsPublishedAsPermanentError(t *testing.T) {
	const waiters = 20
	producerEntered := make(chan struct{})
	releasePanic := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releasePanic) }) }
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		close(producerEntered)
		<-releasePanic
		panic("synthetic producer panic")
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 0)
		ownerResult <- err
	}()
	select {
	case <-producerEntered:
	case <-time.After(time.Second):
		release()
		t.Fatal("panic producer did not start")
	}

	hosts := make([]*panicObservedContext, waiters)
	results := make(chan error, waiters)
	var started sync.WaitGroup
	started.Add(waiters)
	for i := range hosts {
		host := &panicObservedContext{Context: context.Background()}
		hosts[i] = host
		go func(ctx *panicObservedContext) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 0)
			results <- err
		}(host)
	}
	started.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for {
		registered := 0
		for _, host := range hosts {
			if host.registrations.Load() > 0 {
				registered++
			}
		}
		if registered == waiters {
			break
		}
		if time.Now().After(deadline) {
			release()
			t.Fatalf("only %d/%d waiters registered before producer panic", registered, waiters)
		}
		time.Sleep(time.Millisecond)
	}
	release()

	var publishedErr error
	select {
	case publishedErr = <-ownerResult:
	case <-time.After(time.Second):
		t.Fatal("producer owner remained blocked after panic")
	}
	if publishedErr == nil || !strings.Contains(publishedErr.Error(), "list generator panic: synthetic producer panic") {
		t.Fatalf("owner error = %v, want recovered producer panic", publishedErr)
	}
	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if err != publishedErr {
				t.Fatalf("waiter %d error = %v, want the identical memoized error %v", i, err, publishedErr)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d remained blocked after panic publication", i)
		}
	}

	if _, err := list.ListItem(NewEvaluationContext(), 0); err != publishedErr {
		t.Fatalf("subsequent read error = %v, want identical memoized error %v", err, publishedErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one recovered panic", got)
	}
	if generator.err != publishedErr || generator.next != nil || generator.done {
		t.Fatalf("post-panic state: err=%v next-nil=%t done=%t", generator.err, generator.next == nil, generator.done)
	}
}
