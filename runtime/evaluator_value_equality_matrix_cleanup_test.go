package runtime

import (
	"errors"
	"fmt"
	"testing"
)

type matrixEqualityCleanupIterator struct {
	calls int
	pending bool
	firstErr error
}

func (it *matrixEqualityCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *matrixEqualityCleanupIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		if it.pending {
			return it.firstErr
		}
		return it.firstErr
	}
	if it.pending {
		it.pending = false
		return nil
	}
	return nil
}

func (it *matrixEqualityCleanupIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2051 exercises mixed completed-diagnostic and retryable cleanup across
// several nested equality frames. Every bit mask is a deterministic ownership
// layout, avoiding a flaky random test while covering all 62 mixed layouts.
func TestValueEqualityCloseMixedCleanupAcrossNestedFrames(t *testing.T) {
	const frames = 3
	const resources = frames * 2
	for mask := 1; mask < (1<<resources)-1; mask++ {
		t.Run(fmt.Sprintf("mask-%02x", mask), func(t *testing.T) {
			ctx := NewEvaluationContext()
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(valueEqualityPairRetainedBytes * frames); err != nil {
				t.Fatalf("reserve frames: %v", err)
			}

			state := &valueEqualityState{
				pending: make([]valueEqualityPair, frames),
				pendingReservation: reservation,
			}
			iterators := make([]*matrixEqualityCleanupIterator, resources)
			firstErrors := make([]error, resources)
			pendingCount := 0
			for i := 0; i < resources; i++ {
				retry := mask&(1<<i) != 0
				if retry {
					pendingCount++
				}
				firstErrors[i] = fmt.Errorf("cleanup diagnostic resource %d", i)
				iterators[i] = &matrixEqualityCleanupIterator{
					pending: retry,
					firstErr: firstErrors[i],
				}
				owner := &state.pending[i/2]
				if i%2 == 0 {
					owner.leftTableIterator = iterators[i]
				} else {
					owner.rightTableIterator = iterators[i]
				}
			}

			firstErr := state.Close()
			for i, want := range firstErrors {
				if !errors.Is(firstErr, want) {
					t.Fatalf("first Close error does not contain resource %d diagnostic: %v", i, firstErr)
				}
			}
			for i, diagnostic := range firstErrors {
				wantRetained := mask&(1<<i) == 0
				if errors.Is(state.cleanupErr, diagnostic) != wantRetained {
					t.Fatalf("resource %d cached diagnostic=%t, want completed=%t; cleanupErr=%v",
						i, errors.Is(state.cleanupErr, diagnostic), wantRetained, state.cleanupErr)
				}
			}
			if len(state.pending) != frames || state.pendingReservation != reservation {
				t.Fatalf("first Close discarded pending ownership: frames=%d reservation=%p", len(state.pending), state.pendingReservation)
			}
			if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes*frames {
				t.Fatalf("bytes after partial cleanup = %d, want %d", got, valueEqualityPairRetainedBytes*frames)
			}
			for i, iterator := range iterators {
				if iterator.calls != 1 {
					t.Fatalf("resource %d first Close calls=%d, want 1", i, iterator.calls)
				}
				attached := false
				pair := &state.pending[i/2]
				if i%2 == 0 {
					attached = pair.leftTableIterator != nil
				} else {
					attached = pair.rightTableIterator != nil
				}
				if attached != (mask&(1<<i) != 0) {
					t.Fatalf("resource %d attached=%t, want retryable=%t", i, attached, mask&(1<<i) != 0)
				}
			}

			if err := state.Close(); err != nil {
				t.Fatalf("second Close should recover pending resources: %v", err)
			}
			if len(state.pending) != 0 || state.pendingReservation != nil || ctx.BytesConsumed() != 0 {
				t.Fatalf("recovered state: frames=%d reservation=%p bytes=%d", len(state.pending), state.pendingReservation, ctx.BytesConsumed())
			}
			// A successful retry releases ownership but must not erase
			// diagnostics from resources whose cleanup completed with an error.
			state.finish(true)
			for i, diagnostic := range firstErrors {
				wantRetained := mask&(1<<i) == 0
				if errors.Is(state.terminalErr, diagnostic) != wantRetained {
					t.Fatalf("resource %d terminal diagnostic=%t, want completed=%t; terminalErr=%v",
						i, errors.Is(state.terminalErr, diagnostic), wantRetained, state.terminalErr)
				}
			}
			if state.equal {
				t.Fatal("comparison reported equal despite completed cleanup diagnostics")
			}
			for i, iterator := range iterators {
				wantCalls := 1
				if mask&(1<<i) != 0 {
					wantCalls = 2
				}
				if iterator.calls != wantCalls || iterator.pending {
					t.Fatalf("resource %d final calls=%d pending=%t, want calls=%d pending=false", i, iterator.calls, iterator.pending, wantCalls)
				}
			}
			if err := state.Close(); err != nil {
				t.Fatalf("third Close should be idempotent: %v", err)
			}
			for i, iterator := range iterators {
				wantCalls := 1
				if mask&(1<<i) != 0 {
					wantCalls = 2
				}
				if iterator.calls != wantCalls {
					t.Fatalf("third Close replayed resource %d: calls=%d want=%d", i, iterator.calls, wantCalls)
				}
			}
		})
	}
}
