package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestThunkCanceledWaiterDoesNotCancelOtherEvaluationContext(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return NumberFromInt64(91), nil
	})

	ownerResult := make(chan error, 1)
	go func() {
		value, err := thunk.Force(NewEvaluationContext())
		if err == nil && value.String() != "91" { err = ErrTypeMismatch }
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("owner evaluator did not start")
	}

	waiterContext, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(waiterContext))
		waiterResult <- err
	}()
	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiter error=%v, want context.Canceled", err) }
	case <-time.After(time.Second):
		t.Fatal("canceled waiter did not wake")
	}

	close(release)
	if err := <-ownerResult; err != nil { t.Fatalf("owner result: %v", err) }
	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "91" { t.Fatalf("live-context cache read=%v err=%v", value, err) }
	if got := calls.Load(); got != 1 { t.Fatalf("evaluator calls=%d, want 1", got) }
}

func TestThunkCanceledOwnerCanRetryWithDifferentEvaluationContext(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	thunk := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return NumberFromInt64(17), nil
	})

	ownerContext, cancelOwner := context.WithCancel(context.Background())
	ownerResult := make(chan error, 1)
	go func() {
		_, err := thunk.Force(NewEvaluationContextWithContext(ownerContext))
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("canceled owner evaluator did not start")
	}
	cancelOwner()
	close(release)
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("owner error=%v, want context.Canceled", err)
	}

	value, err := thunk.Force(NewEvaluationContext())
	if err != nil || value.String() != "17" { t.Fatalf("retry result=%v err=%v", value, err) }
	if got := calls.Load(); got != 2 { t.Fatalf("evaluator calls=%d, want 2", got) }
}

func TestListGeneratorCanceledWaiterKeepsProducerAndPublishedPrefix(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		close(entered)
		<-release
		return NumberFromInt64(index + 5), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	ownerResult := make(chan error, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		if err == nil && value.String() != "5" { err = ErrTypeMismatch }
		ownerResult <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("list producer did not start")
	}

	waiterContext, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := list.ListItem(NewEvaluationContextWithContext(waiterContext), 0)
		waiterResult <- err
	}()
	cancelWaiter()
	select {
	case err := <-waiterResult:
		if !errors.Is(err, context.Canceled) { t.Fatalf("waiter error=%v, want context.Canceled", err) }
	case <-time.After(time.Second):
		t.Fatal("canceled list waiter did not wake")
	}

	close(release)
	if err := <-ownerResult; err != nil { t.Fatalf("producer result: %v", err) }
	value, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || value.String() != "5" { t.Fatalf("cached item=%v err=%v", value, err) }
	if got := calls.Load(); got != 1 { t.Fatalf("generator calls=%d, want 1", got) }
}
