package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p1985RetryingCloseIterator struct {
	calls       int
	failures    int
	cause       error
	callCauses  []error
	pendingCalls int
}

func (it *p1985RetryingCloseIterator) Next(*EvaluationContext) (Value, bool, error) { return Value{}, false, nil }
func (it *p1985RetryingCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		cause := it.cause
		if it.calls <= len(it.callCauses) && it.callCauses[it.calls-1] != nil {
			cause = it.callCauses[it.calls-1]
		}
		return fmt.Errorf("child cleanup attempt %d: %w", it.calls, cause)
	}
	return nil
}
func (it *p1985RetryingCloseIterator) tableIteratorCleanupPending() bool {
	if it.pendingCalls > 0 {
		return it.calls <= it.pendingCalls
	}
	return it.calls <= it.failures
}

func TestGroupLazyCloseDeduplicatesRepeatedChildDiagnostics(t *testing.T) {
	cause := errors.New("P10-1985 group child refund failure")
	child := &p1985RetryingCloseIterator{failures: 3, cause: cause}
	iterator := &groupLazyIterator{inner: child}
	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) || child.calls != attempt { t.Fatalf("attempt %d: err=%v calls=%d", attempt, err, child.calls) }
		if got := strings.Count(err.Error(), cause.Error()); got != 1 { t.Fatalf("attempt %d diagnostic count=%d: %v", attempt, got, err) }
		if iterator.inner != child { t.Fatalf("attempt %d detached pending child", attempt) }
	}
	if err := iterator.Close(); err != nil { t.Fatalf("successful retry=%v (type %T, nil interface=%t), want nil after recovered attempts", err, err, err == nil) }
	if iterator.inner != nil || child.calls != 4 { t.Fatalf("completed retry child=%p calls=%d", iterator.inner, child.calls) }
	if err := iterator.Close(); err != nil || child.calls != 4 { t.Fatalf("repeated Close=%v (type %T, nil interface=%t) calls=%d, want idempotent success", err, err, err == nil, child.calls) }
}

func TestLocalGroupCloseDeduplicatesRepeatedChildDiagnostics(t *testing.T) {
	cause := errors.New("P10-1985 local group child refund failure")
	child := &p1985RetryingCloseIterator{failures: 3, cause: cause}
	iterator := &localGroupStreamingIterator{inner: child}
	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) { t.Fatalf("attempt %d: %v", attempt, err) }
		if got := strings.Count(err.Error(), cause.Error()); got != 1 { t.Fatalf("attempt %d diagnostic count=%d: %v", attempt, got, err) }
		if iterator.inner != child { t.Fatalf("attempt %d detached pending child", attempt) }
	}
	if err := iterator.Close(); err != nil { t.Fatalf("successful retry=%v (type %T, nil interface=%t), want nil after recovered attempts", err, err, err == nil) }
	if iterator.inner != nil || child.calls != 4 { t.Fatalf("completed retry child=%p calls=%d", iterator.inner, child.calls) }
	if err := iterator.Close(); err != nil || child.calls != 4 { t.Fatalf("repeated Close=%v calls=%d, want idempotent success", err, child.calls) }
}


func TestGroupCloseRetainsEarlierDiagnosticWhenRetryCompletesWithError(t *testing.T) {
	first := errors.New("first child cleanup failure")
	second := errors.New("final child cleanup failure")
	cases := []struct {
		name string
		iterator TableRowIterator
	}{
		{
			name: "lazy",
			iterator: &groupLazyIterator{inner: &p1985RetryingCloseIterator{failures: 2, pendingCalls: 1, callCauses: []error{first, second}}},
		},
		{
			name: "local streaming",
			iterator: &localGroupStreamingIterator{inner: &p1985RetryingCloseIterator{failures: 2, pendingCalls: 1, callCauses: []error{first, second}}},
		},
		{
			name: "local streaming with GroupLazy child",
			iterator: &localGroupStreamingIterator{inner: &groupLazyIterator{
				inner: &p1985RetryingCloseIterator{failures: 2, pendingCalls: 1, callCauses: []error{first, second}},
			}},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := test.iterator.Close(); !errors.Is(err, first) {
				t.Fatalf("first Close() = %v, want first cleanup failure", err)
			}
			err := test.iterator.Close()
			if !errors.Is(err, first) || !errors.Is(err, second) {
				t.Fatalf("final retry = %v (type %T, nil interface=%t, has-first=%t, has-final=%t), want both earlier and final cleanup failures", err, err, err == nil, errors.Is(err, first), errors.Is(err, second))
			}
			switch iterator := test.iterator.(type) {
			case *groupLazyIterator:
				if iterator.inner != nil {
					t.Fatalf("completed retry retained child %T", iterator.inner)
				}
			case *localGroupStreamingIterator:
				if iterator.inner != nil { t.Fatalf("completed retry retained child %T", iterator.inner) }
			}
			if err := test.iterator.Close(); !errors.Is(err, first) || !errors.Is(err, second) {
				t.Fatalf("repeated Close() = %v, want durable cleanup history", err)
			}
		})
	}
}


type groupEOFRetryCloseIterator struct {
	nextCalls int
	closeCalls int
}

func (it *groupEOFRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *groupEOFRetryCloseIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *groupEOFRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.closeCalls == 1
}

func TestGroupLazyMaterializeSourceRetriesEOFChildCloseWithoutNext(t *testing.T) {
	child := &groupEOFRetryCloseIterator{}
	context := NewEvaluationContext()
	iterator := &groupLazyIterator{
		source: &Table{},
		sourceIterator: child,
		// This regression starts after schema admission; keep the reservation
		// in the same context so it exercises only EOF Close retry behavior.
		sourceReservation: newRetainedByteReservation(context),
		sourceSchemaReady: true,
	}

	if _, err := iterator.materializeSource(context); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first materializeSource() error = %v, want pending cleanup diagnostic", err)
	}
	if child.nextCalls != 1 || child.closeCalls != 1 {
		t.Fatalf("first attempt Next/Close calls = %d/%d, want 1/1", child.nextCalls, child.closeCalls)
	}
	if iterator.sourceIterator != child || !iterator.sourceExhausted {
		t.Fatalf("first attempt lost exhausted source ownership: iterator=%p exhausted=%v", iterator.sourceIterator, iterator.sourceExhausted)
	}

	snapshot, err := iterator.materializeSource(context)
	if err != nil {
		t.Fatalf("retry materializeSource() = %v, want successful cleanup", err)
	}
	if snapshot == nil {
		t.Fatal("retry materializeSource() returned nil snapshot")
	}
	if child.nextCalls != 1 || child.closeCalls != 2 {
		t.Fatalf("retry Next/Close calls = %d/%d, want 1/2 (EOF must not be read twice)", child.nextCalls, child.closeCalls)
	}
	if iterator.sourceIterator != nil || iterator.sourceExhausted {
		t.Fatalf("completed retry retained source state: iterator=%p exhausted=%v", iterator.sourceIterator, iterator.sourceExhausted)
	}
}

func TestGroupIteratorsRetainNilButPendingChildCleanup(t *testing.T) {
	cases := []struct {
		name string
		iterator TableRowIterator
		child *p1985RetryingCloseIterator
		sourceIterator bool
	}{
		{
			name: "lazy",
			child: &p1985RetryingCloseIterator{pendingCalls: 1},
		},
		{
			name: "local streaming",
			child: &p1985RetryingCloseIterator{pendingCalls: 1},
		},
		{
			name: "lazy source iterator",
			child: &p1985RetryingCloseIterator{pendingCalls: 1},
			sourceIterator: true,
		},
	}
	cases[0].iterator = &groupLazyIterator{inner: cases[0].child}
	cases[1].iterator = &localGroupStreamingIterator{inner: cases[1].child}
	cases[2].iterator = &groupLazyIterator{sourceIterator: cases[2].child}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := test.iterator.Close()
			if !errors.Is(err, ErrTableRetainedResourceCleanup) {
				t.Fatalf("first Close() = %v, want pending-cleanup diagnostic", err)
			}
			if test.child.calls != 1 {
				t.Fatalf("first Close calls = %d, want 1", test.child.calls)
			}
			switch iterator := test.iterator.(type) {
			case *groupLazyIterator:
				owned := iterator.inner
				if test.sourceIterator { owned = iterator.sourceIterator }
				if owned != test.child {
					t.Fatalf("first Close detached pending child: %T", owned)
				}
			case *localGroupStreamingIterator:
				if iterator.inner != test.child {
					t.Fatalf("first Close detached pending child: %T", iterator.inner)
				}
			}

			if err := test.iterator.Close(); err != nil {
				t.Fatalf("retry Close() = %v, want nil after child cleanup completes", err)
			}
			if test.child.calls != 2 {
				t.Fatalf("retry Close calls = %d, want 2", test.child.calls)
			}
			switch iterator := test.iterator.(type) {
			case *groupLazyIterator:
				owned := iterator.inner
				if test.sourceIterator { owned = iterator.sourceIterator }
				if owned != nil {
					t.Fatalf("completed retry retained child: %T", owned)
				}
			case *localGroupStreamingIterator:
				if iterator.inner != nil {
					t.Fatalf("completed retry retained child: %T", iterator.inner)
				}
			}
		})
	}
}

func TestGroupIteratorsObserveCancellationAfterClose(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithLimits(hostContext, 10, 1024)

	cases := []struct {
		name string
		iterator TableRowIterator
	}{
		{name: "lazy", iterator: &groupLazyIterator{}},
		{name: "local streaming", iterator: &localGroupStreamingIterator{}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := test.iterator.Close(); err != nil {
				t.Fatalf("Close() = %v", err)
			}
			if _, ok, err := test.iterator.Next(evaluation); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("Next() after Close = (ok=%v, err=%v), want context cancellation", ok, err)
			}
		})
	}
}

func TestGroupLazyCleanRetryRemovesPendingHandoffFromRetainedCloseError(t *testing.T) {
	cause := errors.New("GroupLazy pending close diagnostic")
	child := &p1985RetryingCloseIterator{failures: 1, cause: cause}
	iterator := &groupLazyIterator{
		inner: child,
		// Model a prior cleanup path that already retained the same handoff.
		closeErr: cause,
	}

	if err := iterator.Close(); !errors.Is(err, cause) {
		t.Fatalf("first Close() = %v, want pending child diagnostic", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("successful retry = %v, want stale pending diagnostic removed", err)
	}
	if iterator.closeErr != nil {
		t.Fatalf("successful retry retained stale closeErr: %v", iterator.closeErr)
	}
	if iterator.pendingChildErr != nil || iterator.inner != nil {
		t.Fatalf("successful retry retained child state: pending=%v inner=%T", iterator.pendingChildErr, iterator.inner)
	}
}

func TestGroupLazyPublishesComposedCloseDiagnosticsToParent(t *testing.T) {
	pendingErr := errors.New("GroupLazy child cleanup attempt")
	completedErr := errors.New("GroupLazy completed child close diagnostic")
	iterator := &groupLazyIterator{
		pendingChildErr: pendingErr,
		closeErr:        completedErr,
	}

	if !tableIteratorHasComposedCloseDiagnostics(iterator) {
		t.Fatal("GroupLazy is not recognized as a composed cleanup owner")
	}
	if got := tableIteratorPendingCloseAttemptDiagnostic(iterator); !errors.Is(got, pendingErr) {
		t.Fatalf("attempt diagnostic = %v, want GroupLazy pending child diagnostic", got)
	} else if errors.Is(got, completedErr) {
		t.Fatalf("attempt diagnostic = %v, unexpectedly includes completed diagnostic", got)
	}
	if got := tableIteratorPendingCloseDiagnostic(iterator); !errors.Is(got, pendingErr) || !errors.Is(got, completedErr) {
		t.Fatalf("pending diagnostic = %v, want both pending and completed GroupLazy diagnostics", got)
	}
}
