package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func TestRelationComponentsMatchMutualReachabilityReference(t *testing.T) {
	const vertexCount = 18
	for seed := int64(0); seed < 40; seed++ {
		random := rand.New(rand.NewSource(seed))
		constraints := NewGenericConstraintSet()
		adjacency := make([][]bool, vertexCount)
		for i := range adjacency {
			adjacency[i] = make([]bool, vertexCount)
			if err := constraints.AddLowerBound(fmt.Sprintf("V%02d", i), primitive("number")); err != nil {
				t.Fatal(err)
			}
		}
		for from := 0; from < vertexCount; from++ {
			for to := 0; to < vertexCount; to++ {
				if from == to || random.Intn(5) != 0 {
					continue
				}
				adjacency[from][to] = true
				if err := constraints.AddSubtypeRelation(fmt.Sprintf("V%02d", from), fmt.Sprintf("V%02d", to)); err != nil {
					t.Fatal(err)
				}
			}
		}

		reachable := make([][]bool, vertexCount)
		for start := range reachable {
			reachable[start] = make([]bool, vertexCount)
			reachable[start][start] = true
			for next := 0; next < vertexCount; next++ {
				reachable[start][next] = reachable[start][next] || adjacency[start][next]
			}
		}
		for pivot := 0; pivot < vertexCount; pivot++ {
			for from := 0; from < vertexCount; from++ {
				for to := 0; to < vertexCount; to++ {
					reachable[from][to] = reachable[from][to] || (reachable[from][pivot] && reachable[pivot][to])
				}
			}
		}

		componentOf := make(map[string]int, vertexCount)
		components := constraints.RelationComponents()
		for componentIndex, component := range components {
			for _, name := range component {
				if _, exists := componentOf[name]; exists {
					t.Fatalf("seed %d: variable %s appears in multiple components", seed, name)
				}
				componentOf[name] = componentIndex
			}
		}
		if len(componentOf) != vertexCount {
			t.Fatalf("seed %d: got %d vertices, want %d", seed, len(componentOf), vertexCount)
		}
		for from := 0; from < vertexCount; from++ {
			for to := 0; to < vertexCount; to++ {
				want := reachable[from][to] && reachable[to][from]
				got := componentOf[fmt.Sprintf("V%02d", from)] == componentOf[fmt.Sprintf("V%02d", to)]
				if got != want {
					t.Fatalf("seed %d: component equivalence V%02d/V%02d = %v, want %v", seed, from, to, got, want)
				}
			}
		}
	}
}

func TestRelationComponentGraphMatchesCondensationReference(t *testing.T) {
	constraints := NewGenericConstraintSet()
	relations := [][2]string{
		{"A", "B"}, {"B", "A"}, {"B", "C"}, {"A", "C"},
		{"C", "D"}, {"D", "E"}, {"E", "D"}, {"E", "F"},
		{"A", "C"}, // duplicate logical edge is ignored
	}
	for _, relation := range relations {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}

	graph := constraints.RelationComponentGraph()
	componentOf := make(map[string]int)
	for index, component := range graph.Components {
		for _, name := range component {
			componentOf[name] = index
		}
	}
	wantEdges := make(map[[2]int]bool)
	for _, relation := range relations {
		from, to := componentOf[relation[0]], componentOf[relation[1]]
		if from != to {
			wantEdges[[2]int{from, to}] = true
		}
	}
	gotEdges := make(map[[2]int]bool)
	for _, edge := range graph.Edges {
		if gotEdges[edge] {
			t.Fatalf("duplicate condensation edge %v", edge)
		}
		gotEdges[edge] = true
	}
	if !reflect.DeepEqual(gotEdges, wantEdges) {
		t.Fatalf("condensation edges = %v, want %v", gotEdges, wantEdges)
	}

	position := make([]int, len(graph.Components))
	for index, component := range graph.TopologicalOrder {
		position[component] = index
	}
	for edge := range wantEdges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("topological order violates edge %v", edge)
		}
	}
}

func TestRelationComponentsAreStableAcrossInsertionOrders(t *testing.T) {
	first := [][2]string{{"A", "B"}, {"B", "A"}, {"B", "C"}, {"C", "D"}, {"D", "C"}, {"D", "E"}}
	second := [][2]string{{"D", "E"}, {"C", "D"}, {"D", "C"}, {"B", "C"}, {"B", "A"}, {"A", "B"}}
	build := func(relations [][2]string) [][]string {
		constraints := NewGenericConstraintSet()
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		return constraints.RelationComponents()
	}
	left, right := build(first), build(second)
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("components differ by insertion order: %v != %v", left, right)
	}
	for _, component := range left {
		if !sort.StringsAreSorted(component) {
			t.Fatalf("component members are not sorted: %v", component)
		}
	}
}
