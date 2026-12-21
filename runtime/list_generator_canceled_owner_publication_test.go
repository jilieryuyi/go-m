package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestListGeneratorCanceledOwnerCannotPublishSuccessfulCallbackResult(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			// Deliberately ignore cancellation and return a successful value.
			return NumberFromInt64(41 + index), true, nil
		}
		return NumberFromInt64(41 + index), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	host, cancel := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(host), 0)
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("producer callback did not start")
	}
	cancel()
	close(release)

	select {
	case err := <-ownerResult:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled owner error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled owner remained blocked after callback returned")
	}

	generator.mu.Lock()
	published := len(generator.items)
	terminalErr := generator.err
	done := generator.done
	producerRetained := generator.next != nil
	generator.mu.Unlock()
	if published != 0 {
		t.Fatalf("canceled callback published %d items, want none", published)
	}
	if terminalErr != nil || done || !producerRetained {
		t.Fatalf("state after canceled owner: err=%v done=%t producer-retained=%t", terminalErr, done, producerRetained)
	}

	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("live retry failed: %v", err)
	}
	if want := NumberFromInt64(41).String(); value.String() != want {
		t.Fatalf("retry value = %s, want %s", value.String(), want)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want 2 (canceled attempt plus live retry)", got)
	}
}
