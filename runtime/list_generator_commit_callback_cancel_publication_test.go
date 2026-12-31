package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListGeneratorCommitCallbackResultOnlyRetainsSuccessfulItemsAfterCancellation(t *testing.T) {
	permanentErr := errors.New("producer failure")
	tests := []struct {
		name          string
		first         func() (Value, bool, error)
		wantFirst     Value
		wantRetained  bool
	}{
		{
			name: "successful item",
			first: func() (Value, bool, error) {
				return NumberFromInt64(41), true, nil
			},
			wantFirst:    NumberFromInt64(41),
			wantRetained: true,
		},
		{
			name: "EOF",
			first: func() (Value, bool, error) {
				return Value{}, false, nil
			},
		},
		{
			name: "permanent error",
			first: func() (Value, bool, error) {
				return Value{}, false, permanentErr
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()

			calls := 0
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if calls == 1 {
					// Cancellation happens inside the callback, immediately before
					// it returns its successful or terminal outcome.
					cancel()
					return test.first()
				}
				return NumberFromInt64(99 + index), true, nil
			}
			list := Value{kind: KindList, listGenerator: generator}
			iterator, err := NewListIterator(list, NewEvaluationContext())
			if err != nil {
				t.Fatalf("NewListIterator: %v", err)
			}

			_, ok, err := iterator.NextWithContextCommitCallbackResult(
				NewEvaluationContextWithContext(host),
			)
			if ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled first Next = (ok=%t, err=%v), want context.Canceled", ok, err)
			}

			generator.mu.Lock()
			publishedItems := len(generator.items)
			publishedErr := generator.err
			publishedDone := generator.done
			producerRetained := generator.next != nil
			generator.mu.Unlock()
			wantItems := 0
			if test.wantRetained {
				wantItems = 1
			}
			if publishedItems != wantItems || publishedErr != nil || publishedDone || !producerRetained {
				t.Fatalf("generator state after cancellation: items=%d err=%v done=%t producer-retained=%t; want items=%d, no terminal state",
					publishedItems, publishedErr, publishedDone, producerRetained, wantItems)
			}

			value, ok, err := iterator.NextWithContextCommitCallbackResult(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("live retry = (value=%s, ok=%t, err=%v), want an item", value.String(), ok, err)
			}
			if test.wantRetained {
				if value.String() != test.wantFirst.String() {
					t.Fatalf("retry value = %s, want retained callback value %s", value.String(), test.wantFirst.String())
				}
				if calls != 1 {
					t.Fatalf("producer calls = %d, want 1 (successful callback result retained)", calls)
				}
			} else {
				if want := NumberFromInt64(99).String(); value.String() != want {
					t.Fatalf("retry value = %s, want fresh producer value %s", value.String(), want)
				}
				if calls != 2 {
					t.Fatalf("producer calls = %d, want 2 (canceled terminal outcome retried)", calls)
				}
			}
		})
	}
}
