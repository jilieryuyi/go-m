package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type terminalObservedAfterFuncContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *terminalObservedAfterFuncContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *terminalObservedAfterFuncContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func waitForGeneratorWaiters(t *testing.T, hosts []*terminalObservedAfterFuncContext) bool {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		registered := 0
		for _, host := range hosts {
			if host.registrations.Load() > 0 {
				registered++
			}
		}
		if registered == len(hosts) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

func TestListGeneratorEOFPublicationWakesAllWaiters(t *testing.T) {
	const waiterCount = 24
	eofEntered := make(chan struct{})
	releaseEOF := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		if index == 0 {
			return NumberFromInt64(640), true, nil
		}
		close(eofEntered)
		<-releaseEOF
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "640" {
		t.Fatalf("first item = (%v, %v), want (640, nil)", first, err)
	}

	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), 1)
		ownerResult <- err
	}()
	select {
	case <-eofEntered:
	case <-time.After(time.Second):
		t.Fatal("EOF producer did not start")
	}

	hosts := make([]*terminalObservedAfterFuncContext, waiterCount)
	results := make(chan error, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range hosts {
		host := &terminalObservedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		go func(ctx *terminalObservedAfterFuncContext) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 1)
			results <- err
		}(host)
	}
	started.Wait()
	if !waitForGeneratorWaiters(t, hosts) {
		close(releaseEOF)
		t.Fatal("not all waiters registered before EOF publication")
	}
	close(releaseEOF)

	if err := <-ownerResult; !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF owner error = %v, want ErrListIndexOutOfRange", err)
	}
	for i := 0; i < waiterCount; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("waiter %d error = %v, want ErrListIndexOutOfRange", i, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d remained blocked after EOF publication", i)
		}
	}

	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want one item plus one EOF probe", got)
	}
	if !generator.done || generator.err != nil || generator.next != nil {
		t.Fatalf("terminal state: done=%t err=%v next-nil=%t; want done, no error, released producer", generator.done, generator.err, generator.next == nil)
	}
	if len(generator.items) != 1 || generator.items[0].String() != "640" {
		t.Fatalf("published prefix = %v, want [640]", generator.items)
	}
}

func TestListGeneratorPermanentErrorPublicationWakesAllWaiters(t *testing.T) {
	const waiterCount = 24
	producerEntered := make(chan struct{})
	releaseProducer := make(chan struct{})
	var calls atomic.Int32
	permanentErr := ErrTypeMismatch

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		close(producerEntered)
		<-releaseProducer
		return Value{}, false, permanentErr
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
		t.Fatal("error producer did not start")
	}

	hosts := make([]*terminalObservedAfterFuncContext, waiterCount)
	results := make(chan error, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := range hosts {
		host := &terminalObservedAfterFuncContext{Context: context.Background()}
		hosts[i] = host
		go func(ctx *terminalObservedAfterFuncContext) {
			started.Done()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 0)
			results <- err
		}(host)
	}
	started.Wait()
	if !waitForGeneratorWaiters(t, hosts) {
		close(releaseProducer)
		t.Fatal("not all waiters registered before permanent error publication")
	}
	close(releaseProducer)

	if err := <-ownerResult; !errors.Is(err, permanentErr) {
		t.Fatalf("producer owner error = %v, want %v", err, permanentErr)
	}
	for i := 0; i < waiterCount; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, permanentErr) {
				t.Fatalf("waiter %d error = %v, want %v", i, err, permanentErr)
			}
		case <-time.After(time.Second):
			t.Fatalf("waiter %d remained blocked after error publication", i)
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one terminal failure publication", got)
	}
	if generator.err != permanentErr || generator.next != nil || generator.done {
		t.Fatalf("terminal state: err=%v next-nil=%t done=%t; want memoized error, released producer, not EOF", generator.err, generator.next == nil, generator.done)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanentErr) {
		t.Fatalf("subsequent cached error = %v, want %v", err, permanentErr)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls after memoized error read = %d, want one", got)
	}
}
