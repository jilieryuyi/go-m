package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestListGeneratorCanceledOwnerCannotPublishTerminalState(t *testing.T) {
	tests := []struct {
		name string
		terminal func() (Value, bool, error)
	}{
		{
			name: "eof",
			terminal: func() (Value, bool, error) { return Value{}, false, nil },
		},
		{
			name: "permanent error",
			terminal: func() (Value, bool, error) { return Value{}, false, errors.New("producer failure") },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entered := make(chan struct{})
			release := make(chan struct{})
			calls := 0

			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if calls == 1 {
					close(entered)
					<-release
					// Ignore cancellation and return the terminal outcome.
					return test.terminal()
				}
				return NumberFromInt64(70 + index), true, nil
			}
			list := Value{kind: KindList, listGenerator: generator}

			host, cancel := context.WithCancel(context.Background())
			defer cancel()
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
			if want := NumberFromInt64(70).String(); value.String() != want {
				t.Fatalf("retry value = %s, want %s", value.String(), want)
			}
			if calls != 2 {
				t.Fatalf("producer calls = %d, want 2 (canceled attempt plus live retry)", calls)
			}
		})
	}
}
