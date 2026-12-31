package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type listHandoffWaiterIDKey struct{}

type listHandoffWaiterContext struct {
	context.Context
	id int
	registrations atomic.Int32
	proxy afterFuncDoneProxy
}

func (c *listHandoffWaiterContext) Done() <-chan struct{} { return c.proxy.channel(c.Context) }

func (c *listHandoffWaiterContext) Value(key any) any {
	if key == (listHandoffWaiterIDKey{}) {
		return c.id
	}
	return c.Context.Value(key)
}

func (c *listHandoffWaiterContext) AfterFunc(callback func()) func() bool {
	c.registrations.Add(1)
	return context.AfterFunc(c.Context, callback)
}

func waitForHandoffRegistrations(hosts []*listHandoffWaiterContext, minimum int32, excludedIDs ...int) bool {
	excluded := make(map[int]bool, len(excludedIDs))
	for _, id := range excludedIDs {
		excluded[id] = true
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		registered, required := 0, 0
		for _, host := range hosts {
			if excluded[host.id] {
				continue
			}
			required++
			if host.registrations.Load() >= minimum {
				registered++
			}
		}
		if registered == required {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

func TestListGeneratorMixedIndexWaitersSurviveRepeatedTransientOwnerHandoff(t *testing.T) {
	const waiterCount = 24
	const highestIndex = int64(4)

	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondEntered := make(chan int, 1)
	releaseSecond := make(chan struct{})
	thirdEntered := make(chan int, 1)
	releaseThird := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(eval *EvaluationContext, index int64) (Value, bool, error) {
		switch calls.Add(1) {
		case 1:
			if index != 0 {
				return Value{}, false, errors.New("first attempt did not start at index zero")
			}
			close(firstEntered)
			<-releaseFirst
			return Value{}, false, ErrEvaluationRowLimit
		case 2:
			if index != 0 {
				return Value{}, false, errors.New("second attempt did not restart at index zero")
			}
			id, ok := eval.HostContext().Value(listHandoffWaiterIDKey{}).(int)
			if !ok {
				return Value{}, false, errors.New("second producer owner has no waiter identity")
			}
			secondEntered <- id
			<-releaseSecond
			// Ignore the second owner's cancellation; item() must override this
			// transient error and leave the generator available for another owner.
			return Value{}, false, ErrEvaluationRowLimit
		case 3:
			if index != 0 {
				return Value{}, false, errors.New("third attempt did not restart at index zero")
			}
			id, ok := eval.HostContext().Value(listHandoffWaiterIDKey{}).(int)
			if !ok {
				return Value{}, false, errors.New("third producer owner has no waiter identity")
			}
			thirdEntered <- id
			<-releaseThird
			return NumberFromInt64(1100 + index), true, nil
		default:
			return NumberFromInt64(1100 + index), true, nil
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	initialOwnerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContext(), highestIndex)
		initialOwnerResult <- err
	}()
	select {
	case <-firstEntered:
	case <-time.After(time.Second):
		t.Fatal("initial producer did not start")
	}

	type waiter struct {
		host   *listHandoffWaiterContext
		cancel context.CancelFunc
		result chan error
	}
	waiters := make([]waiter, waiterCount)
	hosts := make([]*listHandoffWaiterContext, waiterCount)
	var started sync.WaitGroup
	started.Add(waiterCount)
	for i := 0; i < waiterCount; i++ {
		base, cancel := context.WithCancel(context.Background())
		host := &listHandoffWaiterContext{Context: base, id: i}
		waiters[i] = waiter{host: host, cancel: cancel, result: make(chan error, 1)}
		hosts[i] = host
		requested := int64(i % int(highestIndex+1))
		go func(w waiter, index int64) {
			started.Done()
			value, err := list.ListItem(NewEvaluationContextWithContext(w.host), index)
			if err == nil && value.String() != NumberFromInt64(1100+index).String() {
				err = errors.New("waiter received incorrect mixed-index value")
			}
			w.result <- err
		}(waiters[i], requested)
	}
	started.Wait()
	if !waitForHandoffRegistrations(hosts, 1, -1) {
		close(releaseFirst)
		t.Fatal("not all waiters joined the first producer")
	}
	close(releaseFirst)

	select {
	case err := <-initialOwnerResult:
		if !errors.Is(err, ErrEvaluationRowLimit) {
			close(releaseSecond)
			t.Fatalf("initial owner error = %v, want transient row-limit error", err)
		}
	case <-time.After(time.Second):
		close(releaseSecond)
		t.Fatal("initial owner did not return its transient error")
	}

	var retryOwnerID int
	select {
	case retryOwnerID = <-secondEntered:
	case <-time.After(2 * time.Second):
		close(releaseSecond)
		t.Fatal("no waiter took ownership of the first retry")
	}
	if retryOwnerID < 0 || retryOwnerID >= waiterCount {
		close(releaseSecond)
		t.Fatalf("retry owner identity = %d, out of range", retryOwnerID)
	}
	if !waitForHandoffRegistrations(hosts, 2, retryOwnerID) {
		close(releaseSecond)
		t.Fatalf("followers did not join retry owned by waiter %d", retryOwnerID)
	}

	// Cancel the actual retry owner while its callback is blocked. The callback
	// deliberately returns a transient error anyway; cancellation must win.
	waiters[retryOwnerID].cancel()
	close(releaseSecond)
	select {
	case err := <-waiters[retryOwnerID].result:
		if !errors.Is(err, context.Canceled) {
			close(releaseThird)
			t.Fatalf("canceled retry owner %d error = %v, want context.Canceled", retryOwnerID, err)
		}
	case <-time.After(time.Second):
		close(releaseThird)
		t.Fatalf("canceled retry owner %d remained blocked", retryOwnerID)
	}

	var thirdOwnerID int
	select {
	case thirdOwnerID = <-thirdEntered:
	case <-time.After(2 * time.Second):
		close(releaseThird)
		t.Fatal("no remaining waiter took ownership after the retry owner canceled")
	}
	// Exclude both active producer owners; all other waiters must have rejoined.
	if !waitForHandoffRegistrations(hosts, 3, retryOwnerID, thirdOwnerID) {
		close(releaseThird)
		t.Fatal("remaining waiters did not rejoin after the second transient attempt")
	}
	close(releaseThird)

	for i := range waiters {
		if i == retryOwnerID {
			continue
		}
		select {
		case err := <-waiters[i].result:
			if err != nil {
				t.Fatalf("waiter %d failed after final takeover: %v", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d remained blocked after final takeover", i)
		}
	}
	if got := calls.Load(); got != int32(highestIndex+3) {
		t.Fatalf("producer calls = %d, want 2 transient attempts plus 5 successful indices", got)
	}

	generator.mu.Lock()
	published := append([]Value(nil), generator.items...)
	err := generator.err
	done := generator.done
	generating := generator.generating
	producerRetained := generator.next != nil
	generator.mu.Unlock()
	if len(published) != int(highestIndex+1) || err != nil || done || generating || !producerRetained {
		t.Fatalf("final generator state: items=%d err=%v done=%t generating=%t producer-retained=%t",
			len(published), err, done, generating, producerRetained)
	}
	for i, value := range published {
		if got, want := value.String(), NumberFromInt64(1100+int64(i)).String(); got != want {
			t.Fatalf("published index %d = %s, want %s", i, got, want)
		}
	}
}
