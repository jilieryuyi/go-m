package semantic

import "testing"

func TestIncrementalAnalysisPlanCloneDetachesMutableContainers(t *testing.T) {
	previousProgram := parseDependencyProgram(t, "section Main; A = B; B = 1; C = 2;")
	currentProgram := parseDependencyProgram(t, "section Main; A = B + 1; B = 1; C = 2;")
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)
	plan := diff.PlanIncrementalAnalysis(previous, current)
	if len(plan.InvalidationPaths) == 0 || len(plan.Components) == 0 {
		t.Fatalf("fixture did not produce paths and components: %#v", plan)
	}

	clone := plan.Clone()
	if clone.PreviousSnapshotVersion != plan.PreviousSnapshotVersion || clone.CurrentSnapshotVersion != plan.CurrentSnapshotVersion {
		t.Fatal("clone did not preserve snapshot versions")
	}
	if err := clone.ValidateCurrentSnapshot(current.CloneSnapshot()); err != nil {
		t.Fatalf("clone should remain bound to the same logical target snapshot: %v", err)
	}

	// Mutating every plan-owned container in one copy must not affect the other.
	plan.Diff.Modified[0].Identity.Member = "corrupted"
	plan.AffectedMembers[0] = nil
	plan.Components[0][0].Member = "corrupted"
	if len(plan.CyclicComponents) > 0 && len(plan.CyclicComponents[0]) > 0 {
		plan.CyclicComponents[0][0].Member = "corrupted"
	}
	plan.InvalidationPaths[0].Path[0].Member = "corrupted"

	if clone.Diff.Modified[0].Identity.Member == "corrupted" {
		t.Fatal("diff slices are shared")
	}
	if clone.AffectedMembers[0] == nil {
		t.Fatal("affected-member slice is shared")
	}
	if clone.Components[0][0].Member == "corrupted" {
		t.Fatal("component slices are shared")
	}
	if len(clone.CyclicComponents) > 0 && len(clone.CyclicComponents[0]) > 0 && clone.CyclicComponents[0][0].Member == "corrupted" {
		t.Fatal("cyclic-component slices are shared")
	}
	if clone.InvalidationPaths[0].Path[0].Member == "corrupted" {
		t.Fatal("invalidation path slices are shared")
	}

	clone.Components[0][0].Member = "clone-only"
	if plan.Components[0][0].Member == "clone-only" {
		t.Fatal("mutating clone changed original plan")
	}
}
