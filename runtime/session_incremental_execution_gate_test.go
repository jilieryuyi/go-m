package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestEvaluateIncrementalStepCanCancelWhileWaitingForSessionOwnership(t *testing.T) {
	program := parseSessionProgram(t, `section Main; A = 1;`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 177)
	if err != nil {
		t.Fatal(err)
	}
	releaseOwner, err := session.acquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer releaseOwner()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, stepErr := session.EvaluateIncrementalStep(IncrementalExecutionPlan{}, 0, NewEvaluationContextWithContext(ctx))
		done <- stepErr
	}()

	// Give the call an opportunity to reach the ownership wait before cancel.
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case callErr := <-done:
		if !errors.Is(callErr, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", callErr)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled step remained blocked waiting for session ownership")
	}

	// The canceled waiter must not steal or release the current owner's token.
	if err := session.EvaluationStatus(); err != ThunkPending {
		t.Fatalf("session initializer status = %v, want pending", err)
	}
}
