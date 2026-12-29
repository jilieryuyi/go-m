package runtime

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type panicPrefixObservedContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *panicPrefixObservedContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *panicPrefixObservedContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func TestListGeneratorPanicPreservesPrefixAcrossDifferentWaiterIndexes(t *testing.T) {
	const waiters = 18
	panicEntered := make(chan struct{})
	releasePanic := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releasePanic) }) }
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(670), true, nil
		case 1:
			return NumberFromInt64(671), true, nil
		case 2:
			close(panicEntered)
			<-releasePanic
			panic("prefix producer panic")
		default:
			return Value{}, false, nil
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 2)
		ownerResult <- err
	}()
	select {
	case <-panicEntered:
	case <-time.After(time.Second):
		release()
		t.Fatal("panic callback did not start at index 2")
	}

	for index, want := range []string{"670", "671"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			release()
			t.Fatalf("cached prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}

	hosts := make([]*panicPrefixObservedContext, waiters)
	results := make(chan error, waiters)
	var started sync.WaitGroup
	started.Add(waiters)
	for i := range hosts {
		host := &panicPrefixObservedContext{Context: context.Background()}
		hosts[i] = host
		index := int64(2 + i%3)
		go func(ctx *panicPrefixObservedContext, requested int64) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), requested)
			results <- err
		}(host, index)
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
			t.Fatalf("only %d/%d waiters joined the panic-producing callback", registered, waiters)
		}
		time.Sleep(time.Millisecond)
	}
	release()

	var publishedErr error
	select {
	case publishedErr = <-ownerResult:
	case <-time.After(time.Second):
		t.Fatal("owner remained blocked after panic publication")
	}
	if publishedErr == nil || !strings.Contains(publishedErr.Error(), "list generator panic: prefix producer panic") {
		t.Fatalf("owner error = %v, want recovered prefix producer panic", publishedErr)
	}
	for i := 0; i < waiters; i++ {
		select {
		case err := <-results:
			if err != publishedErr {
				t.Fatalf("waiter %d error = %v, want identical memoized error %v", i, err, publishedErr)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d remained blocked after panic publication", i)
		}
	}

	for index, want := range []string{"670", "671"} {
		value, err := list.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || value.String() != want {
			t.Fatalf("retained prefix index %d = (%v, %v), want %s", index, value, err, want)
		}
	}
	for _, index := range []int64{2, 3, 100} {
		if _, err := list.ListItem(NewEvaluationContext(), index); err != publishedErr {
			t.Fatalf("post-panic index %d error = %v, want identical memoized error %v", index, err, publishedErr)
		}
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want two prefix values and one panic", got)
	}
	if len(generator.items) != 2 || generator.items[0].String() != "670" || generator.items[1].String() != "671" {
		t.Fatalf("published prefix = %v, want [670 671]", generator.items)
	}
	if generator.err != publishedErr || generator.next != nil || generator.done {
		t.Fatalf("post-panic state: err=%v next-nil=%t done=%t", generator.err, generator.next == nil, generator.done)
	}
}
