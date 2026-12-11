package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestAddedAcyclicRelationIncrementallyUpdatesCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	before := constraints.RelationComponentGraph()
	if !constraints.componentGraphCached { t.Fatal("expected warmed component graph") }
	version := constraints.relationVersion
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached {
		t.Fatal("acyclic edge between known components should update the warm condensation graph")
	}
	if constraints.componentGraphVersion != version+1 {
		t.Fatalf("cache version = %d, want %d", constraints.componentGraphVersion, version+1)
	}
	got := constraints.RelationComponentGraph()
	want := GenericConstraintComponentGraph{
		Components: before.Components,
		Edges: [][2]int{{0, 1}, {1, 2}, {2, 3}},
		TopologicalOrder: []int{0, 1, 2, 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incremental graph = %#v, want %#v", got, want)
	}
}

func TestAddedCycleFormingRelationFallsBackToFullSCCRebuild(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if err := constraints.AddSubtypeRelation("C", "A"); err != nil { t.Fatal(err) }
	if constraints.componentGraphCached {
		t.Fatal("cycle-forming edge must invalidate the old condensation graph")
	}
	got := constraints.RelationComponentGraph()
	if !reflect.DeepEqual(got.Components, [][]string{{"A", "B", "C"}}) {
		t.Fatalf("rebuilt SCCs = %#v, want one three-node component", got.Components)
	}
	if len(got.Edges) != 0 || !reflect.DeepEqual(got.TopologicalOrder, []int{0}) {
		t.Fatalf("rebuilt condensation graph = %#v", got)
	}
}

func TestAddedParallelComponentRelationKeepsCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"B", "A"}, {"C", "D"}, {"D", "C"}, {"A", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil { t.Fatal(err) }
	}
	_ = constraints.RelationComponentGraph()
	if err := constraints.AddSubtypeRelation("B", "D"); err != nil { t.Fatal(err) }
	if !constraints.componentGraphCached {
		t.Fatal("parallel variable relation should not invalidate existing component edge")
	}
	graph := constraints.RelationComponentGraph()
	if len(graph.Components) != 2 || !reflect.DeepEqual(graph.Edges, [][2]int{{0, 1}}) {
		t.Fatalf("parallel-edge condensation = %#v", graph)
	}
}


func TestAddedBackwardAcyclicRelationReordersCondensationGraph(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := constraints.RelationComponentGraph()
	componentOf := make(map[string]int)
	for index, component := range before.Components {
		for _, name := range component {
			componentOf[name] = index
		}
	}
	from, to := componentOf["D"], componentOf["A"]
	if from == to {
		t.Fatal("test setup expected distinct components")
	}
	if err := constraints.AddSubtypeRelation("D", "A"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("backward acyclic edge should update the warm condensation graph")
	}
	got := constraints.RelationComponentGraph()
	if len(got.Edges) != 3 {
		t.Fatalf("condensation edges = %v, want 3 edges", got.Edges)
	}
	position := make(map[int]int, len(got.TopologicalOrder))
	for order, component := range got.TopologicalOrder {
		position[component] = order
	}
	for _, edge := range got.Edges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("topological order %v violates condensation edge %v", got.TopologicalOrder, edge)
		}
	}
	if position[from] >= position[to] {
		t.Fatalf("new edge D -> A was not reflected in topological order: %v", got.TopologicalOrder)
	}
}


func TestCachedTopologicalPositionsRefreshAfterRelationRemoval(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}, {"D", "A"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := constraints.RelationComponentGraph()
	oldPosition := append([]int(nil), constraints.componentGraphPosition...)
	if len(oldPosition) != len(before.Components) {
		t.Fatalf("cached position length = %d, want %d", len(oldPosition), len(before.Components))
	}
	if !constraints.RemoveSubtypeRelation("D", "A") {
		t.Fatal("expected to remove D <: A")
	}
	if !constraints.componentGraphCached {
		t.Fatal("removing an inter-component edge should preserve the condensation cache")
	}
	afterRemoval := constraints.RelationComponentGraph()
	for position, component := range afterRemoval.TopologicalOrder {
		if constraints.componentGraphPosition[component] != position {
			t.Fatalf("cached position for component %d = %d, want %d",
				component, constraints.componentGraphPosition[component], position)
		}
	}
	if reflect.DeepEqual(oldPosition, constraints.componentGraphPosition) {
		t.Fatalf("test setup expected removal to change topological positions: %v", oldPosition)
	}

	if err := constraints.AddSubtypeRelation("D", "B"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("backward acyclic insertion should incrementally update the refreshed cache")
	}
	got := constraints.RelationComponentGraph()
	position := make(map[int]int, len(got.TopologicalOrder))
	for order, component := range got.TopologicalOrder {
		position[component] = order
	}
	for _, edge := range got.Edges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("topological order %v violates edge %v", got.TopologicalOrder, edge)
		}
	}
}


func TestCachedComponentAdjacencyTracksIncrementalMutations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	assertAdjacency := func(stage string) {
		t.Helper()
		want := genericComponentAdjacency(
			len(constraints.componentGraphCache.Components),
			constraints.componentGraphCache.Edges,
		)
		if !reflect.DeepEqual(constraints.componentGraphAdjacency, want) {
			t.Fatalf("%s adjacency = %v, want %v", stage, constraints.componentGraphAdjacency, want)
		}
	}
	_ = constraints.RelationComponentGraph()
	assertAdjacency("initial build")

	// A forward edge keeps the cached order: A precedes C already.
	if err := constraints.AddSubtypeRelation("A", "C"); err != nil {
		t.Fatal(err)
	}
	assertAdjacency("forward insertion")

	// D sits after B, yet B cannot reach D, so this backward edge stays
	// acyclic and must be absorbed incrementally.
	if err := constraints.AddSubtypeRelation("D", "B"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("backward acyclic insertion should retain the cache")
	}
	assertAdjacency("backward insertion")

	if !constraints.RemoveSubtypeRelation("D", "B") {
		t.Fatal("expected to remove D <: B")
	}
	if !constraints.componentGraphCached {
		t.Fatal("removing the inter-component edge should retain the cache")
	}
	assertAdjacency("edge removal")
}


func TestBackwardAcyclicInsertionReordersOnlyAffectedInterval(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"}, {"C", "D"}, {"E", "F"}, {"G", "H"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := constraints.RelationComponentGraph()
	componentOf := make(map[string]int)
	for index, component := range before.Components {
		for _, name := range component {
			componentOf[name] = index
		}
	}
	from, to := componentOf["D"], componentOf["A"]
	low, high := constraints.componentGraphPosition[to], constraints.componentGraphPosition[from]
	if low >= high {
		t.Fatalf("test setup expected backward edge, positions: from=%d to=%d", high, low)
	}
	oldOrder := append([]int(nil), before.TopologicalOrder...)
	if err := constraints.AddSubtypeRelation("D", "A"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("acyclic backward edge should preserve the cache")
	}
	after := constraints.RelationComponentGraph()
	for index := 0; index < low; index++ {
		if after.TopologicalOrder[index] != oldOrder[index] {
			t.Fatalf("prefix changed outside affected interval at %d: %v -> %v", index, oldOrder, after.TopologicalOrder)
		}
	}
	for index := high + 1; index < len(oldOrder); index++ {
		if after.TopologicalOrder[index] != oldOrder[index] {
			t.Fatalf("suffix changed outside affected interval at %d: %v -> %v", index, oldOrder, after.TopologicalOrder)
		}
	}
	assertGenericComponentGraphTopologicalOrder(t, after)
}

func TestIncrementalCondensationGraphMatchesFullRebuildRandomized(t *testing.T) {
	for seed := int64(0); seed < 12; seed++ {
		random := rand.New(rand.NewSource(seed))
		incremental := NewGenericConstraintSet()
		for index := 0; index < 18; index += 2 {
			if err := incremental.AddSubtypeRelation(
				fmt.Sprintf("N%02d", index), fmt.Sprintf("N%02d", index+1),
			); err != nil {
				t.Fatal(err)
			}
		}
		// Disjoint initial edges introduce every vertex while keeping all
		// eighteen variables in separate singleton SCCs.
		_ = incremental.RelationComponentGraph()
		for step := 0; step < 120; step++ {
			from, to := random.Intn(18), random.Intn(18)
			if from == to {
				to = (to + 1) % 18
			}
			sub := fmt.Sprintf("N%02d", from)
			super := fmt.Sprintf("N%02d", to)
			if random.Intn(4) == 0 {
				incremental.RemoveSubtypeRelation(sub, super)
			} else {
				if err := incremental.AddSubtypeRelation(sub, super); err != nil {
					t.Fatalf("seed %d step %d: %v", seed, step, err)
				}
			}

			got := incremental.RelationComponentGraph()
			full := incremental.Clone().RelationComponentGraph()
			if !reflect.DeepEqual(got, full) {
				t.Fatalf("seed %d step %d incremental graph differs from full rebuild\n got: %#v\nwant: %#v",
					seed, step, got, full)
			}
			assertGenericComponentGraphTopologicalOrder(t, got)
		}
	}
}

func assertGenericComponentGraphTopologicalOrder(t *testing.T, graph GenericConstraintComponentGraph) {
	t.Helper()
	if len(graph.TopologicalOrder) != len(graph.Components) {
		t.Fatalf("topological order length = %d, want %d", len(graph.TopologicalOrder), len(graph.Components))
	}
	position := genericComponentTopologicalPositions(graph.TopologicalOrder, len(graph.Components))
	seen := make([]bool, len(graph.Components))
	for _, component := range graph.TopologicalOrder {
		if component < 0 || component >= len(seen) || seen[component] {
			t.Fatalf("invalid or duplicate component in topological order: %v", graph.TopologicalOrder)
		}
		seen[component] = true
	}
	for _, edge := range graph.Edges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("topological order %v violates edge %v", graph.TopologicalOrder, edge)
		}
	}
}


func TestCachedComponentNameIndexTracksIncrementalMutations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"A", "B"}, {"C", "D"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	graph := constraints.RelationComponentGraph()
	index := constraints.componentGraphComponentOf
	if len(index) != 4 {
		t.Fatalf("cached component-name index has %d entries, want 4", len(index))
	}
	assertIndex := func(stage string) {
		t.Helper()
		want := genericComponentIndexByName(constraints.componentGraphCache.Components)
		if !reflect.DeepEqual(constraints.componentGraphComponentOf, want) {
			t.Fatalf("%s component-name index = %v, want %v",
				stage, constraints.componentGraphComponentOf, want)
		}
	}
	assertIndex("initial build")

	// Existing variables reuse the same SCC index during incremental insertion.
	if err := constraints.AddSubtypeRelation("D", "A"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("backward acyclic insertion should preserve the cache")
	}
	if len(constraints.componentGraphComponentOf) != len(index) {
		t.Fatalf("component-name index size changed after insertion: %d", len(constraints.componentGraphComponentOf))
	}
	assertIndex("backward insertion")

	if !constraints.RemoveSubtypeRelation("D", "A") {
		t.Fatal("expected to remove D <: A")
	}
	if !constraints.componentGraphCached {
		t.Fatal("inter-component removal should preserve the cache")
	}
	assertIndex("edge removal")

	// Introducing a variable outside the cached SCC set must invalidate it.
	if err := constraints.AddSubtypeRelation("X", "A"); err != nil {
		t.Fatal(err)
	}
	if constraints.componentGraphCached {
		t.Fatal("relation with a new variable must invalidate the component index")
	}
	if constraints.componentGraphComponentOf != nil {
		t.Fatal("invalidated graph must release its component-name index")
	}
	rebuilt := constraints.RelationComponentGraph()
	if len(rebuilt.Components) != len(graph.Components)+1 {
		t.Fatalf("rebuilt component count = %d, want %d", len(rebuilt.Components), len(graph.Components)+1)
	}
	assertIndex("full rebuild")
}


func TestCachedCondensationEdgeReferencesTrackParallelRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"}, {"B", "A"}, {"C", "D"}, {"D", "C"}, {"A", "C"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	_ = constraints.RelationComponentGraph()
	componentOf := constraints.componentGraphComponentOf
	edge := [2]int{componentOf["A"], componentOf["C"]}
	if constraints.componentGraphEdgeRefCount[edge] != 1 {
		t.Fatalf("initial edge refcount = %d, want 1", constraints.componentGraphEdgeRefCount[edge])
	}

	if err := constraints.AddSubtypeRelation("B", "D"); err != nil {
		t.Fatal(err)
	}
	if constraints.componentGraphEdgeRefCount[edge] != 2 {
		t.Fatalf("parallel insertion refcount = %d, want 2", constraints.componentGraphEdgeRefCount[edge])
	}
	if !constraints.RemoveSubtypeRelation("A", "C") {
		t.Fatal("expected to remove first component relation")
	}
	if !constraints.componentGraphCached {
		t.Fatal("removing one of multiple represented relations must preserve cache")
	}
	if constraints.componentGraphEdgeRefCount[edge] != 1 {
		t.Fatalf("refcount after first removal = %d, want 1", constraints.componentGraphEdgeRefCount[edge])
	}
	if len(constraints.componentGraphCache.Edges) != 1 {
		t.Fatalf("edge count after first removal = %d, want 1", len(constraints.componentGraphCache.Edges))
	}

	if !constraints.RemoveSubtypeRelation("B", "D") {
		t.Fatal("expected to remove final component relation")
	}
	if !constraints.componentGraphCached {
		t.Fatal("removing final DAG edge must preserve the acyclic component cache")
	}
	if _, exists := constraints.componentGraphEdgeSet[edge]; exists {
		t.Fatal("removed condensation edge remains in membership index")
	}
	if _, exists := constraints.componentGraphEdgeRefCount[edge]; exists {
		t.Fatal("removed condensation edge remains in refcount index")
	}
	graph := constraints.RelationComponentGraph()
	if len(graph.Edges) != 0 {
		t.Fatalf("condensation edges after final removal = %v, want none", graph.Edges)
	}
	assertGenericComponentGraphTopologicalOrder(t, graph)
}
