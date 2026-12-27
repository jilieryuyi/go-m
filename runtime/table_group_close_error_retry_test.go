package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p1985RetryingCloseIterator struct {
	calls int
	failures int
	cause error
	callCauses []error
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
	if it.pendingCalls > 0 { return it.calls <= it.pendingCalls }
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
	if err := iterator.Close(); !errors.Is(err, cause) { t.Fatalf("successful retry=%v", err) }
	if iterator.inner != nil || child.calls != 4 { t.Fatalf("completed retry child=%p calls=%d", iterator.inner, child.calls) }
	if err := iterator.Close(); !errors.Is(err, cause) || child.calls != 4 { t.Fatalf("repeated Close=%v calls=%d", err, child.calls) }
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
	if err := iterator.Close(); !errors.Is(err, cause) { t.Fatalf("successful retry=%v", err) }
	if iterator.inner != nil || child.calls != 4 { t.Fatalf("completed retry child=%p calls=%d", iterator.inner, child.calls) }
	if err := iterator.Close(); !errors.Is(err, cause) || child.calls != 4 { t.Fatalf("repeated Close=%v calls=%d", err, child.calls) }
}


func TestGroupCloseRetainsEarlierDiagnosticWhenRetryCompletesWithError(t *testing.T) {
	first := errors.New("first child cleanup failure")
	second := errors.New("final child cleanup failure")
	cases := []struct {
		name string
		iterator TableRowIterator
		inner func() TableRowIterator
	}{
		{
			name: "lazy",
			iterator: &groupLazyIterator{inner: &p1985RetryingCloseIterator{failures: 2, pendingCalls: 1, callCauses: []error{first, second}}},
			inner: func() TableRowIterator { return nil },
		},
		{
			name: "local streaming",
			iterator: &localGroupStreamingIterator{inner: &p1985RetryingCloseIterator{failures: 2, pendingCalls: 1, callCauses: []error{first, second}}},
			inner: func() TableRowIterator { return nil },
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := test.iterator.Close(); !errors.Is(err, first) {
				t.Fatalf("first Close() = %v, want first cleanup failure", err)
			}
			err := test.iterator.Close()
			if !errors.Is(err, first) || !errors.Is(err, second) {
				t.Fatalf("final retry = %v, want both earlier and final cleanup failures", err)
			}
			switch iterator := test.iterator.(type) {
			case *groupLazyIterator:
				if iterator.inner != nil { t.Fatalf("completed retry retained child %T", iterator.inner) }
			case *localGroupStreamingIterator:
				if iterator.inner != nil { t.Fatalf("completed retry retained child %T", iterator.inner) }
			}
			if err := test.iterator.Close(); !errors.Is(err, first) || !errors.Is(err, second) {
				t.Fatalf("repeated Close() = %v, want durable cleanup history", err)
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
