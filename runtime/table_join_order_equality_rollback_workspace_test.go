package runtime

import "testing"

func TestJoinOrderEqualityRollbackWorkspaceReleasesOversizedBuffers(t *testing.T) {
	const count = joinOrderEqualityRollbackWorkspaceMaxRetainedEntries + 1
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, count),
		nodeIDs: make(map[joinOrderEqualityNode]int, count),
	}
	for i := 0; i < count; i++ {
		workspace.changes[i] = joinOrderEqualityUnionChange{child: 1, parent: 0}
		workspace.nodeIDs[joinOrderEqualityNode{relation: i % 16, key: string(rune(i + 1))}] = i
	}
	closure := &joinOrderEqualityClosure{
		parent: []int{0, 0},
		rank: []uint8{1, 0},
	}
	closure.rollback(workspace, 2, 2)

	if workspace.changes != nil {
		t.Fatalf("oversized change buffer retained with capacity %d", cap(workspace.changes))
	}
	if workspace.nodeIDs != nil {
		t.Fatalf("oversized node map retained with %d entries", len(workspace.nodeIDs))
	}
	if closure.parent[1] != 1 || closure.rank[0] != 0 {
		t.Fatalf("rollback did not restore union-find state: parent=%v rank=%v", closure.parent, closure.rank)
	}
}

func TestJoinOrderEqualityRollbackWorkspaceRetainsOrdinaryBuffers(t *testing.T) {
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 32),
		nodeIDs: make(map[joinOrderEqualityNode]int, 32),
	}
	workspace.nodeIDs[joinOrderEqualityNode{relation: 1, key: "customer"}] = 0
	closure := &joinOrderEqualityClosure{
		parent: []int{0, 1},
		rank: []uint8{0, 0},
	}
	changeCapacity := cap(workspace.changes)
	closure.rollback(workspace, 2, 2)

	if workspace.changes == nil || cap(workspace.changes) != changeCapacity {
		t.Fatalf("ordinary change buffer was not retained: %#v", workspace.changes)
	}
	if workspace.nodeIDs == nil || len(workspace.nodeIDs) != 0 {
		t.Fatalf("ordinary node map should be retained and cleared: %#v", workspace.nodeIDs)
	}
}
