package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func newResourceTestSession(t *testing.T, revision uint64) *EvaluationSession {
	t.Helper()
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), revision)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func TestEvaluationSessionSharedResourceOutlivesOwner(t *testing.T) {
	owner := newResourceTestSession(t, 183)
	child := newResourceTestSession(t, 184)
	var releases atomic.Int32
	resource, err := owner.RegisterSharedResource("host-connection", func() error {
		releases.Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ShareTo(child, resource, "borrowed-host-connection"); err != nil {
		t.Fatalf("ShareTo failed: %v", err)
	}

	if err := owner.Close(context.Background()); err != nil {
		t.Fatalf("owner Close failed: %v", err)
	}
	if got := releases.Load(); got != 0 {
		t.Fatalf("resource released while child still holds it: %d", got)
	}
	if err := child.Close(context.Background()); err != nil {
		t.Fatalf("child Close failed: %v", err)
	}
	if got := releases.Load(); got != 1 {
		t.Fatalf("release count = %d, want 1", got)
	}
}

func TestEvaluationSessionSharedResourceUnregisterAndMultipleBorrowers(t *testing.T) {
	owner := newResourceTestSession(t, 185)
	childA := newResourceTestSession(t, 186)
	childB := newResourceTestSession(t, 187)
	var releases atomic.Int32
	resource, err := owner.RegisterSharedResource("shared", func() error {
		releases.Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	unregisterA, err := owner.ShareTo(childA, resource, "shared-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ShareTo(childB, resource, "shared-b"); err != nil {
		t.Fatal(err)
	}
	unregisterA()
	unregisterA()
	if err := childA.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := releases.Load(); got != 0 {
		t.Fatalf("resource released before owner and second borrower: %d", got)
	}
	if err := owner.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := releases.Load(); got != 0 {
		t.Fatalf("resource released before second borrower: %d", got)
	}
	if err := childB.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := releases.Load(); got != 1 {
		t.Fatalf("release count = %d, want 1", got)
	}
}

func TestEvaluationSessionCannotShareResourceAfterClosingStarts(t *testing.T) {
	owner := newResourceTestSession(t, 188)
	child := newResourceTestSession(t, 189)
	resource, err := owner.RegisterSharedResource("shared", func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	releaseOwner, err := owner.acquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- owner.Close(context.Background()) }()
	deadline := time.Now().Add(time.Second)
	for owner.State() != EvaluationSessionClosing && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if owner.State() != EvaluationSessionClosing {
		t.Fatal("owner did not enter Closing")
	}
	if _, err := owner.ShareTo(child, resource, "late-share"); !errors.Is(err, ErrEvaluationSessionClosing) {
		t.Fatalf("ShareTo error = %v, want ErrEvaluationSessionClosing", err)
	}
	releaseOwner()
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	if err := child.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}
