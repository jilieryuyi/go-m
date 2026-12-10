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
}

func (it *p1985RetryingCloseIterator) Next(*EvaluationContext) (Value, bool, error) { return Value{}, false, nil }
func (it *p1985RetryingCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures { return fmt.Errorf("child cleanup attempt %d: %w", it.calls, it.cause) }
	return nil
}
func (it *p1985RetryingCloseIterator) tableIteratorCleanupPending() bool { return it.calls <= it.failures }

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
