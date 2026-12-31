package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorCachedIndexReadsBypassBlockedLaterProducer(t *testing.T) {
	producerEntered := make(chan struct{})
	releaseProducer := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		switch index {
		case 0:
			calls.Add(1)
			return NumberFromInt64(1200), true, nil
		case 1:
			calls.Add(1)
			close(producerEntered)
			<-releaseProducer
			return NumberFromInt64(1201), true, nil
		default:
			return Value{}, false, errors.New("unexpected producer index")
		}
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 1)
		if err == nil && value.String() != NumberFromInt64(1201).String() {
			err = errors.New("producer owner received incorrect value")
		}
		ownerResult <- err
	}()

	// The first item is published before the owner enters the blocked callback
	// for index 1. Cached reads must remain independent of that callback.
	select {
	case <-producerEntered:
	case <-time.After(2 * time.Second):
		close(releaseProducer)
		t.Fatal("producer did not reach the blocked second index")
	}

	const liveReaders = 32
	const canceledReaders = 8
	var readers sync.WaitGroup
	readerErrors := make(chan error, liveReaders+canceledReaders)
	readers.Add(liveReaders + canceledReaders)

	for i := 0; i < liveReaders; i++ {
		go func() {
			defer readers.Done()
			value, err := list.ListItem(NewEvaluationContext(), 0)
			if err != nil {
				readerErrors <- err
				return
			}
			if got, want := value.String(), NumberFromInt64(1200).String(); got != want {
				readerErrors <- errors.New("cached reader received incorrect value")
			}
		}()
	}
	for i := 0; i < canceledReaders; i++ {
		go func() {
			defer readers.Done()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := list.ListItem(NewEvaluationContextWithContext(ctx), 0)
			if !errors.Is(err, context.Canceled) {
				readerErrors <- errors.New("canceled cached reader did not receive context.Canceled")
			}
		}()
	}

	readersDone := make(chan struct{})
	go func() {
		readers.Wait()
		close(readersDone)
	}()
	select {
	case <-readersDone:
	case <-time.After(2 * time.Second):
		close(releaseProducer)
		t.Fatal("cached-index readers blocked behind later-index producer")
	}
	close(readerErrors)
	for err := range readerErrors {
		t.Error(err)
	}

	generator.mu.Lock()
	published := len(generator.items)
	generating := generator.generating
	generatorErr := generator.err
	generator.mu.Unlock()
	if published != 1 || !generating || generatorErr != nil {
		close(releaseProducer)
		t.Fatalf("state during blocked producer: published=%d generating=%t err=%v", published, generating, generatorErr)
	}
	if got := calls.Load(); got != 2 {
		close(releaseProducer)
		t.Fatalf("producer calls while cached readers ran = %d, want 2", got)
	}

	close(releaseProducer)
	select {
	case err := <-ownerResult:
		if err != nil {
			t.Fatalf("later-index owner failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("later-index owner remained blocked after producer release")
	}

	generator.mu.Lock()
	published = len(generator.items)
	generating = generator.generating
	generatorErr = generator.err
	done := generator.done
	generator.mu.Unlock()
	if published != 2 || generating || generatorErr != nil || done {
		t.Fatalf("final state: published=%d generating=%t err=%v done=%t", published, generating, generatorErr, done)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("final producer calls = %d, want 2", got)
	}
}
