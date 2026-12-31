package semantic

import "testing"

func TestGraphSnapshotReusesAndWarmsVersionedComponentGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if constraints.componentGraphCached { t.Fatal("component graph should start cold") }

	snapshot := constraints.GraphSnapshot()
	if !constraints.componentGraphCached {
		t.Fatal("GraphSnapshot did not populate the versioned component graph cache")
	}
	if constraints.componentGraphVersion != constraints.relationVersion {
		t.Fatalf("cached graph version = %d, relation version = %d", constraints.componentGraphVersion, constraints.relationVersion)
	}
	cached := constraints.relationComponentGraph()
	if len(snapshot.Components) != len(cached.Components) || len(snapshot.TopologicalOrder) != len(cached.TopologicalOrder) {
		t.Fatalf("snapshot condensation metadata differs from cache: snapshot=%#v cache=%#v", snapshot, cached)
	}
	for i := range cached.TopologicalOrder {
		if snapshot.TopologicalOrder[i] != cached.TopologicalOrder[i] {
			t.Fatalf("snapshot topological order = %v, cached = %v", snapshot.TopologicalOrder, cached.TopologicalOrder)
		}
	}
	// Public snapshots must remain detached from the internal cached graph.
	snapshot.Components[0][0] = "mutated"
	snapshot.TopologicalOrder[0] = 999
	again := constraints.RelationComponentGraph()
	if again.Components[0][0] == "mutated" || again.TopologicalOrder[0] == 999 {
		t.Fatal("mutating GraphSnapshot leaked into the internal graph cache")
	}
}

func TestGraphSnapshotCachesEmptyCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	snapshot := constraints.GraphSnapshot()
	if !constraints.componentGraphCached {
		t.Fatal("empty GraphSnapshot did not cache its empty condensation graph")
	}
	if len(snapshot.Components) != 0 || len(snapshot.Edges) != 0 || len(snapshot.TopologicalOrder) != 0 {
		t.Fatalf("empty graph snapshot = %#v", snapshot)
	}
}
