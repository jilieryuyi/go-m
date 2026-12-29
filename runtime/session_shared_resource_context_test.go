package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestSessionSharedResourceContextCleanupAndRetry(t *testing.T) {
	owner := newResourceTestSession(t, 212)
	child := newResourceTestSession(t, 213)
	var calls atomic.Int32
	entered := make(chan struct{})
	resource, err := owner.RegisterSharedResourceContext("shared-context", func(ctx context.Context) error {
		n := calls.Add(1)
		switch n {
		case 1:
			return errors.New("initial shared cleanup failure")
		case 2:
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		default:
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ShareTo(child, resource, "borrowed-context"); err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(context.Background()); err != nil {
		t.Fatalf("owner close should only release its lease: %v", err)
	}
	if stats := resource.Stats(); stats.References != 1 || stats.Holders != 1 || stats.Released {
		t.Fatalf("after owner close: %+v", stats)
	}

	if err := child.Close(context.Background()); err == nil {
		t.Fatal("child close should report the final cleanup failure")
	}
	if stats := resource.Stats(); stats.References != 0 || stats.Holders != 0 || !stats.Failed {
		t.Fatalf("after failed final release: %+v", stats)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := resource.RetryCleanupContext(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled retry error = %v, want context.Canceled", err)
	}
	if !resource.Stats().Failed {
		t.Fatal("pre-canceled retry must preserve failed state")
	}

	retryCtx, stop := context.WithCancel(context.Background())
	retryDone := make(chan error, 1)
	go func() { retryDone <- resource.RetryCleanupContext(retryCtx) }()
	<-entered
	stop()
	if err := <-retryDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight retry error = %v, want context.Canceled", err)
	}
	if !resource.Stats().Failed {
		t.Fatal("canceled retry must remain retryable")
	}
	if err := resource.RetryCleanupContext(context.Background()); err != nil {
		t.Fatalf("final retry failed: %v", err)
	}
	if stats := resource.Stats(); stats.References != 0 || stats.Holders != 0 || !stats.Released || stats.Failed || stats.Releasing {
		t.Fatalf("final shared resource stats: %+v", stats)
	}
	if calls.Load() != 3 {
		t.Fatalf("cleanup calls = %d, want 3", calls.Load())
	}
}

func TestSessionSharedResourceContextCloseCancellation(t *testing.T) {
	session := newResourceTestSession(t, 214)
	entered := make(chan struct{})
	var calls atomic.Int32
	resource, err := session.RegisterSharedResourceContext("close-context", func(ctx context.Context) error {
		if calls.Add(1) == 1 {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- session.Close(ctx) }()
	<-entered
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	if stats := resource.Stats(); stats.References != 0 || !stats.Failed {
		t.Fatalf("resource should remain failed and retryable: %+v", stats)
	}
	if err := resource.RetryCleanupContext(context.Background()); err != nil {
		t.Fatalf("retry after canceled Close failed: %v", err)
	}
}
