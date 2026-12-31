package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type deadlineObservedContext struct {
	context.Context
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *deadlineObservedContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *deadlineObservedContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func TestListGeneratorWaiterDeadlinesAreIndependent(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if calls.Add(1) != 1 {
			return Value{}, false, errors.New("generator producer invoked more than once")
		}
		close(entered)
		<-release
		return NumberFromInt64(index + 631), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "631" {
			err = errors.New("owner received an unexpected value")
		}
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("generator owner did not start")
	}

	shortBase, cancelShort := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancelShort()
	shortHost := &deadlineObservedContext{Context: shortBase}
	shortResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(shortHost), 0)
		shortResult <- err
	}()

	longBase, cancelLong := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelLong()
	longHost := &deadlineObservedContext{Context: longBase}
	longResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContextWithContext(longHost), 0)
		if err == nil && value.String() != "631" {
			err = errors.New("long-deadline waiter received an unexpected value")
		}
		longResult <- err
	}()

	registrationDeadline := time.Now().Add(time.Second)
	for shortHost.registrations.Load() == 0 || longHost.registrations.Load() == 0 {
		if time.Now().After(registrationDeadline) {
			close(release)
			t.Fatalf("waiter registrations: short=%d long=%d; want both registered", shortHost.registrations.Load(), longHost.registrations.Load())
		}
		time.Sleep(time.Millisecond)
	}

	select {
	case err := <-shortResult:
		if !errors.Is(err, context.DeadlineExceeded) {
			close(release)
			t.Fatalf("short-deadline waiter error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(time.Second):
		close(release)
		t.Fatal("short-deadline waiter did not time out independently")
	}

	select {
	case err := <-longResult:
		close(release)
		t.Fatalf("long-deadline waiter exited before producer publication: %v", err)
	default:
	}

	if got := calls.Load(); got != 1 {
		close(release)
		t.Fatalf("producer calls after short waiter timed out = %d, want 1", got)
	}
	close(release)

	if err := <-ownerResult; err != nil {
		t.Fatalf("independent producer owner failed: %v", err)
	}
	select {
	case err := <-longResult:
		if err != nil {
			t.Fatalf("long-deadline waiter failed after publication: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("long-deadline waiter remained blocked after publication")
	}

	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("cached read failed: %v", err)
	}
	if value.String() != "631" {
		t.Fatalf("cached value = %s, want 631", value.String())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls after cached read = %d, want 1", got)
	}
}
