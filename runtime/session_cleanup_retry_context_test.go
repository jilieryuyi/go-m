package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestEvaluationSessionRetryFailedCleanupContext(t *testing.T) {
	session := newResourceTestSession(t, 210)
	var calls atomic.Int32
	entered := make(chan struct{})
	handle, _, err := session.RegisterCleanupContextResource("context-retry", func(ctx context.Context) error {
		n := calls.Add(1)
		if n == 1 {
			return errors.New("initial release failure")
		}
		if n == 2 {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Close(context.Background()); err == nil {
		t.Fatal("Close should retain the initial cleanup failure")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := session.RetryFailedCleanupContext(canceled, handle.ID()); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled retry error = %v, want context.Canceled", err)
	}
	if got := session.CleanupReport().Resources[0].State; got != SessionResourceFailed {
		t.Fatalf("pre-canceled retry changed state to %v", got)
	}

	retryCtx, stop := context.WithCancel(context.Background())
	retryDone := make(chan error, 1)
	go func() { retryDone <- session.RetryFailedCleanupContext(retryCtx, handle.ID()) }()
	<-entered
	stop()
	if err := <-retryDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled callback retry error = %v, want context.Canceled", err)
	}
	if err := session.RetryFailedCleanupContext(context.Background(), handle.ID()); err != nil {
		t.Fatalf("final retry failed: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("cleanup calls = %d, want 3", calls.Load())
	}
	if got := session.CleanupReport().Resources[0].State; got != SessionResourceReleased {
		t.Fatalf("final cleanup state = %v, want released", got)
	}
}

func TestEvaluationSessionRetryFailedCleanupContextRejectsNil(t *testing.T) {
	session := newResourceTestSession(t, 211)
	if err := session.RetryFailedCleanupContext(nil, 1); err == nil {
		t.Fatal("nil context should be rejected")
	}
}
