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
			pendingValue := generator.pendingValue
			hasPendingValue := generator.hasPendingValue
			publishedErr := generator.err
			publishedDone := generator.done
			producerRetained := generator.next != nil
			generator.mu.Unlock()

			// Cache admission observes the canceled context too. In that case
			// the completed callback result is retained in pendingValue and is
			// published by the next live consumer; it need not already appear
			// in the committed items slice at this boundary.
			retainedInCache := publishedItems == 1 && !hasPendingValue
			retainedPending := publishedItems == 0 && hasPendingValue &&
				pendingValue.String() == test.wantFirst.String()
			wantRetained := !test.wantRetained ||
				(retainedInCache || retainedPending)
			wantNoPendingTerminal := test.wantRetained || (!hasPendingValue && publishedItems == 0)
			if !wantRetained || !wantNoPendingTerminal || publishedErr != nil || publishedDone || !producerRetained {
				t.Fatalf("generator state after cancellation: items=%d pending=%t pending-value=%s err=%v done=%t producer-retained=%t; want successful result retained without terminal state",
					publishedItems, hasPendingValue, pendingValue.String(), publishedErr, publishedDone, producerRetained)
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

func TestListGeneratorCommitCallbackResultWithoutCacheChargeRetainsCanceledSuccess(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		cancel()
		return NumberFromInt64(41 + index), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	iterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatalf("NewListIterator: %v", err)
	}

	canceledContext := NewEvaluationContextWithContext(host)
	_, ok, err := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(canceledContext)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if got := canceledContext.BytesConsumed(); got != 0 {
		t.Fatalf("source cache consumed %d bytes, want 0 for adapter-owned traversal", got)
	}
	if got := canceledContext.RowsConsumed(); got != 0 {
		t.Fatalf("canceled source row charge = %d, want 0 before cursor publication", got)
	}

	generator.mu.Lock()
	published := len(generator.items)
	pending := generator.hasPendingValue
	generator.mu.Unlock()
	if published != 1 || pending {
		t.Fatalf("generator publication = items:%d pending:%t, want one committed item", published, pending)
	}

	live := NewEvaluationContextWithLimits(nil, 1, 0)
	value, ok, err := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(live)
	if err != nil || !ok || value.String() != "41" {
		t.Fatalf("live retry = (%s, ok:%t, err:%v), want retained 41", value.String(), ok, err)
	}
	if calls != 1 {
		t.Fatalf("producer calls = %d, want 1 after retained-result retry", calls)
	}
	if got := live.BytesConsumed(); got != 0 {
		t.Fatalf("live retry cache bytes = %d, want 0", got)
	}
	if got := live.RowsConsumed(); got != 1 {
		t.Fatalf("live retry row charge = %d, want 1", got)
	}
}
