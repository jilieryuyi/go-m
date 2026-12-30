package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestEvaluationSessionCleanupRunsInReverseOrderAndUnregisters(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 180)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	_, err = session.RegisterCleanup("first", func() error {
		order = append(order, "first")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	unregister, err := session.RegisterCleanup("removed", func() error {
		order = append(order, "removed")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	unregister()
	unregister()
	_, err = session.RegisterCleanup("last", func() error {
		order = append(order, "last")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if want := []string{"last", "first"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("cleanup order = %v, want %v", order, want)
	}
	if _, err := session.RegisterCleanup("late", func() error { return nil }); !errors.Is(err, ErrEvaluationSessionClosed) {
		t.Fatalf("late registration error = %v, want ErrEvaluationSessionClosed", err)
	}
}

func TestEvaluationSessionCleanupAggregatesErrorsAndRecoversPanics(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 181)
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("release failed")
	calledAfterFailure := false
	_, err = session.RegisterCleanup("sentinel", func() error { return sentinel })
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.RegisterCleanup("panic", func() error { panic("broken resource") })
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.RegisterCleanup("final", func() error {
		calledAfterFailure = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	closeErr := session.Close(context.Background())
	var cleanupErr *SessionCleanupError
	if !errors.As(closeErr, &cleanupErr) {
		t.Fatalf("Close error = %T %v, want *SessionCleanupError", closeErr, closeErr)
	}
	if len(cleanupErr.Failures) != 2 {
		t.Fatalf("failure count = %d, want 2", len(cleanupErr.Failures))
	}
	if !errors.Is(closeErr, sentinel) {
		t.Fatalf("aggregate error %v does not unwrap sentinel", closeErr)
	}
	if !calledAfterFailure {
		t.Fatal("cleanup after a failing/panicking callback was not executed")
	}
	if got := session.State(); got != EvaluationSessionClosed {
		t.Fatalf("state = %v, want closed despite cleanup failures", got)
	}
	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("repeated Close after cleanup failure = %v, want nil", err)
	}
}

func TestEvaluationSessionCleanupRegistrationRejectedWhileClosing(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 182)
	if err != nil {
		t.Fatal(err)
	}
	releaseOwner, err := session.acquireExecution(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- session.Close(context.Background()) }()
	deadline := time.Now().Add(time.Second)
	for session.State() != EvaluationSessionClosing && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if session.State() != EvaluationSessionClosing {
		t.Fatal("session did not enter Closing")
	}
	if _, err := session.RegisterCleanup("late", func() error { return nil }); !errors.Is(err, ErrEvaluationSessionClosing) {
		t.Fatalf("registration error = %v, want ErrEvaluationSessionClosing", err)
	}
	releaseOwner()
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
}
