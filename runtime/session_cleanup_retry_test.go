package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestEvaluationSessionRetryFailedCleanup(t *testing.T) {
	session := newResourceTestSession(t, 201)
	sentinel := errors.New("temporary release failure")
	var attempts atomic.Int32
	handle, _, err := session.RegisterCleanupResource("temporary", func() error {
		if attempts.Add(1) == 1 {
			return sentinel
		}
		return nil
	})
	if err != nil { t.Fatal(err) }
	if err := session.Close(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("Close error = %v, want sentinel", err)
	}
	if handle.ID() == 0 { t.Fatal("cleanup handle returned zero ID") }
	if got := session.CleanupReport().Resources[0].State; got != SessionResourceFailed {
		t.Fatalf("initial state = %v, want failed", got)
	}
	if err := session.RetryFailedCleanup(handle.ID()); err != nil {
		t.Fatalf("RetryFailedCleanup failed: %v", err)
	}
	result := session.CleanupReport().Resources[0]
	if result.State != SessionResourceReleased || result.Err != nil {
		t.Fatalf("retry result = %+v, want released", result)
	}
	if got := attempts.Load(); got != 2 { t.Fatalf("attempts = %d, want 2", got) }
	if err := session.RetryFailedCleanup(handle.ID()); err == nil {
		t.Fatal("retrying an already successful resource should fail")
	}
	if got := attempts.Load(); got != 2 { t.Fatalf("successful cleanup repeated: attempts = %d", got) }
}

func TestEvaluationSessionRetryFailedCleanupCanFailAgain(t *testing.T) {
	session := newResourceTestSession(t, 202)
	sentinel := errors.New("still unavailable")
	var attempts atomic.Int32
	handle, _, err := session.RegisterCleanupResource("flaky", func() error {
		if attempts.Add(1) < 3 { return sentinel }
		return nil
	})
	if err != nil { t.Fatal(err) }
	_ = session.Close(context.Background())
	if err := session.RetryFailedCleanup(handle.ID()); !errors.Is(err, sentinel) {
		t.Fatalf("first retry error = %v, want sentinel", err)
	}
	if got := session.CleanupReport().Resources[0].State; got != SessionResourceFailed {
		t.Fatalf("state after failed retry = %v, want failed", got)
	}
	if err := session.RetryFailedCleanup(handle.ID()); err != nil {
		t.Fatalf("second retry failed: %v", err)
	}
	if got := session.CleanupReport().Resources[0].State; got != SessionResourceReleased {
		t.Fatalf("state after successful retry = %v, want released", got)
	}
}

func TestSessionSharedResourceCanRetryFinalRelease(t *testing.T) {
	owner := newResourceTestSession(t, 203)
	sentinel := errors.New("host release temporarily failed")
	var attempts atomic.Int32
	resource, err := owner.RegisterSharedResource("host-handle", func() error {
		if attempts.Add(1) == 1 { return sentinel }
		return nil
	})
	if err != nil { t.Fatal(err) }
	if err := owner.Close(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("Close error = %v, want sentinel", err)
	}
	if err := resource.RetryCleanup(); err != nil {
		t.Fatalf("shared resource retry failed: %v", err)
	}
	if err := resource.RetryCleanup(); err != nil {
		t.Fatalf("retry after success should be idempotent: %v", err)
	}
	if got := attempts.Load(); got != 2 { t.Fatalf("underlying cleanup attempts = %d, want 2", got) }
}
