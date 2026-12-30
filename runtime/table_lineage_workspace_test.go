package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestLineageTraversalWorkspaceResetClearsPayloadReferences(t *testing.T) {
	payload := new(int)
	workspace := &lineageTraversalWorkspace[*int, int]{
		queue: []lineageTraversalState[*int]{
			{position: 7, payload: payload},
		},
		visited: map[int]struct{}{7: {}},
	}

	workspace.reset(8)

	if len(workspace.queue) != 0 {
		t.Fatalf("queue length after reset = %d, want 0", len(workspace.queue))
	}
	if len(workspace.visited) != 0 {
		t.Fatalf("visited length after reset = %d, want 0", len(workspace.visited))
	}
	if cap(workspace.queue) == 0 {
		t.Fatal("reset unexpectedly discarded reusable queue capacity")
	}
	if got := workspace.queue[:1][0]; got.payload != nil || got.position != 0 {
		t.Fatalf("stale queue entry retained after reset: %#v", got)
	}
}

func TestWalkLineageStatesClearsWorkspaceOnError(t *testing.T) {
	wantErr := errors.New("stop traversal")
	workspace := &lineageTraversalWorkspace[*int, int]{}
	startPayload := new(int)

	err := walkLineageStates(
		context.Background(),
		0,
		startPayload,
		4,
		func(position int, _ *int) int { return position },
		func(position int, _ *int) error {
			if position == 1 {
				return wantErr
			}
			return nil
		},
		func(position int, _ *int, enqueue *lineageStateEnqueuer[*int, int]) error {
			if position != 0 {
				return nil
			}
			if err := enqueue.enqueue(1, new(int)); err != nil {
				return err
			}
			return enqueue.enqueue(2, new(int))
		},
		workspace,
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("walkLineageStates error = %v, want %v", err, wantErr)
	}
	if len(workspace.queue) != 0 {
		t.Fatalf("workspace queue length after error = %d, want 0", len(workspace.queue))
	}
	if len(workspace.visited) != 0 {
		t.Fatalf("workspace visited length after error = %d, want 0", len(workspace.visited))
	}
	for index, state := range workspace.queue[:cap(workspace.queue)] {
		if state.payload != nil || state.position != 0 {
			t.Fatalf("workspace retained state at slot %d: %#v", index, state)
		}
	}
	if cap(workspace.queue) < 3 {
		t.Fatalf("workspace queue capacity = %d, want at least 3", cap(workspace.queue))
	}
}
