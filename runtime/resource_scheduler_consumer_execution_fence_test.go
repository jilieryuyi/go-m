package runtime

import (
	"context"
	"strings"
	"testing"
	"time"
)

func newFencedExecutionFixture(t *testing.T) (*ResourceRecoveryTaskConsumerFencedExecution, *MemoryResourceRecoveryTaskConsumerFencedEffectStore, ResourceRecoveryTaskConsumerOwnershipToken) {
	t.Helper()
	ctx := context.Background()
	groups := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	leases := NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	state := ownershipTestState("worker-a", 3, 8)
	if err := groups.CompareAndSwap(ctx, 0, state); err != nil {
		t.Fatal(err)
	}
	lease, err := leases.Acquire(ctx, state.GroupID, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, err := NewResourceRecoveryTaskConsumerOwnershipToken(state, lease, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	fences := NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	executor, err := NewResourceRecoveryTaskConsumerFencedExecution(groups, leases, fences, fences)
	if err != nil {
		t.Fatal(err)
	}
	return executor, fences, token
}

func TestFencedExecutionCommitsComputedResult(t *testing.T) {
	executor, fences, token := newFencedExecutionFixture(t)
	called := false
	err := executor.Execute(context.Background(), token, "result", func(context.Context) ([]byte, error) {
		called = true
		return []byte("computed"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("compute callback was not called")
	}
	got, ok := fences.GetEffect(token.GroupID, token.TaskID, "result")
	if !ok || string(got.Payload) != "computed" {
		t.Fatalf("committed result = %+v, exists=%v", got, ok)
	}
}

func TestFencedExecutionRejectsOwnershipLostDuringComputation(t *testing.T) {
	executor, fences, token := newFencedExecutionFixture(t)
	replacement := token
	replacement.AssignmentEpoch++
	replacement.ConsumerID = "worker-b"
	replacement.MemberGeneration++
	replacement.LeaseGeneration++
	called := false
	err := executor.Execute(context.Background(), token, "late-result", func(context.Context) ([]byte, error) {
		called = true
		if err := fences.ActivateOwnership(context.Background(), replacement); err != nil {
			t.Fatalf("simulate ownership takeover: %v", err)
		}
		return []byte("must-not-commit"), nil
	})
	if !called {
		t.Fatal("compute callback was not called")
	}
	if err == nil || !strings.Contains(err.Error(), "stale task ownership token") {
		t.Fatalf("execution error = %v, want stale ownership rejection", err)
	}
	if _, ok := fences.GetEffect(token.GroupID, token.TaskID, "late-result"); ok {
		t.Fatal("result from superseded owner was committed")
	}
}

func TestFencedExecutionRejectsInvalidRequestBeforeCompute(t *testing.T) {
	executor, _, token := newFencedExecutionFixture(t)
	called := false
	if err := executor.Execute(context.Background(), token, "", func(context.Context) ([]byte, error) {
		called = true
		return nil, nil
	}); err == nil {
		t.Fatal("empty effect ID accepted")
	}
	if called {
		t.Fatal("compute callback ran for invalid request")
	}
}
