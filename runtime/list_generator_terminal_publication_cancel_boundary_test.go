package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// publicationGateContext pauses the fourth Err check in listGeneratorData.item:
// initial consumer check, pre-producer check, then post-callback publication
// check. This makes cancellation at the publication boundary deterministic.
type publicationGateContext struct {
	context.Context
	errCalls atomic.Int32
	canceled atomic.Bool
	done     chan struct{}
	gate     chan struct{}
	release  chan struct{}
}

func newPublicationGateContext() *publicationGateContext {
	return &publicationGateContext{
		Context: context.Background(),
		done:    make(chan struct{}),
		gate:    make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (c *publicationGateContext) Err() error {
	if c.errCalls.Add(1) == 4 {
		close(c.gate)
		<-c.release
	}
	if c.canceled.Load() { return context.Canceled }; return nil
}

func (c *publicationGateContext) Done() <-chan struct{} { return c.done }
func (c *publicationGateContext) Cancel() { if c.canceled.CompareAndSwap(false, true) { close(c.done) } }

func TestListGeneratorCancellationAtTerminalPublicationBoundary(t *testing.T) {
	permanentErr := errors.New("terminal producer failure")
	tests := []struct {
		name string
		terminal func() (Value, bool, error)
	}{
		{name: "EOF", terminal: func() (Value, bool, error) { return Value{}, false, nil }},
		{name: "permanent error", terminal: func() (Value, bool, error) { return Value{}, false, permanentErr }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gate := newPublicationGateContext()
			host := gate
			var calls atomic.Int32

			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if calls.Add(1) == 1 {
					return test.terminal()
				}
				return NumberFromInt64(970 + index), true, nil
			}
			list := Value{kind: KindList, listGenerator: generator}
			ownerResult := make(chan error, 1)
			go func() {
				_, err := list.ListItem(NewEvaluationContextWithContext(host), 0)
				ownerResult <- err
			}()

			select {
			case <-gate.gate:
			case <-time.After(time.Second):
				close(gate.release)
				t.Fatal("producer did not reach the post-callback publication check")
			}

			// The callback has returned, but the publication mutex has not yet
			// been reacquired. Cancellation must win before EOF/error is stored.
			gate.Cancel()
			close(gate.release)

			select {
			case err := <-ownerResult:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("owner error = %v, want context.Canceled", err)
				}
			case <-time.After(time.Second):
				t.Fatal("owner remained blocked at publication boundary")
			}

			generator.mu.Lock()
			publishedItems := len(generator.items)
			publishedErr := generator.err
			publishedDone := generator.done
			publishedGenerating := generator.generating
			producerRetained := generator.next != nil
			generator.mu.Unlock()
			if publishedItems != 0 || publishedErr != nil || publishedDone ||
				publishedGenerating || !producerRetained {
				t.Fatalf("canceled terminal outcome was published: items=%d err=%v done=%t generating=%t producer-retained=%t",
					publishedItems, publishedErr, publishedDone, publishedGenerating, producerRetained)
			}

			value, err := list.ListItem(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatalf("live consumer could not take over after cancellation: %v", err)
			}
			if want := NumberFromInt64(970).String(); value.String() != want {
				t.Fatalf("takeover value = %s, want %s", value.String(), want)
			}
			if got := calls.Load(); got != 2 {
				t.Fatalf("producer calls = %d, want canceled terminal attempt plus live retry", got)
			}
		})
	}
}
