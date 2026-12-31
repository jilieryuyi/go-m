package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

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

func TestIncrementalAnalysisPlanClonePreservesNilAndEmptySlices(t *testing.T) {
	plan := IncrementalAnalysisPlan{
		Diff: DependencyGraphDiff{
			Added: []MemberChange{},
			Removed: nil,
			Modified: []MemberChange{},
			DependenciesChanged: nil,
			Ambiguous: []MemberIdentity{},
			AddedEdges: nil,
			RemovedEdges: []DependencyEdgeChange{},
		},
		AffectedMembers: []*ast.SectionMember{},
		Components: [][]MemberIdentity{{}},
		CyclicComponents: make([][]MemberIdentity, 0),
		InvalidationPaths: []InvalidationPath{{Path: []MemberIdentity{}}},
	}
	clone := plan.Clone()

	if clone.Diff.Added == nil || clone.Diff.Removed != nil ||
		clone.Diff.Modified == nil || clone.Diff.DependenciesChanged != nil ||
		clone.Diff.Ambiguous == nil || clone.Diff.AddedEdges != nil ||
		clone.Diff.RemovedEdges == nil {
		t.Fatal("clone did not preserve nil/empty diff slice distinctions")
	}
	if clone.AffectedMembers == nil {
		t.Fatal("clone converted non-nil empty affected-member slice to nil")
	}
	if clone.Components == nil || len(clone.Components) != 1 || clone.Components[0] == nil {
		t.Fatal("clone did not preserve empty nested component")
	}
	if clone.CyclicComponents == nil || len(clone.CyclicComponents) != 0 {
		t.Fatal("clone did not preserve non-nil empty cyclic-components slice")
	}
	if clone.InvalidationPaths == nil || len(clone.InvalidationPaths) != 1 || clone.InvalidationPaths[0].Path == nil {
		t.Fatal("clone did not preserve empty invalidation path")
	}

	// A non-nil empty slice must remain independently allocated when capacity
	// is observable; appending to either copy must not affect the other.
	plan.Components[0] = append(plan.Components[0], MemberIdentity{Section: "S", Member: "M"})
	if len(clone.Components[0]) != 0 {
		t.Fatal("mutating original nested empty slice affected clone")
	}
}
