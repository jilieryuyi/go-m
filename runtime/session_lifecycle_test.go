package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEvaluationSessionCloseWaitsAndRejectsNewExecution(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 178)
	if err != nil {
		t.Fatal(err)
	}
	releaseOwner, err := session.acquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	closeCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := session.Close(closeCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	if got := session.State(); got != EvaluationSessionOpen {
		t.Fatalf("state after canceled Close = %v, want open", got)
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- session.Close(context.Background()) }()
	deadline := time.Now().Add(time.Second)
	for session.State() != EvaluationSessionClosing && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := session.State(); got != EvaluationSessionClosing {
		t.Fatalf("state while Close waits = %v, want closing", got)
	}
	if _, err := session.acquireExecution(context.Background()); !errors.Is(err, ErrEvaluationSessionClosing) {
		t.Fatalf("new execution error while closing = %v, want ErrEvaluationSessionClosing", err)
	}

	releaseOwner()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not finish after active owner released")
	}
	if got := session.State(); got != EvaluationSessionClosed {
		t.Fatalf("final state = %v, want closed", got)
	}
	if _, err := session.acquireExecution(context.Background()); !errors.Is(err, ErrEvaluationSessionClosed) {
		t.Fatalf("execution after close error = %v, want ErrEvaluationSessionClosed", err)
	}
	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("repeated Close should be idempotent: %v", err)
	}
}

func TestEvaluationSessionCloseHonorsAlreadyCanceledContext(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 179)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := session.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close error = %v, want context.Canceled", err)
	}
	if got := session.State(); got != EvaluationSessionOpen {
		t.Fatalf("state = %v, want open", got)
	}
}
