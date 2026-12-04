package runtime

import "testing"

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
