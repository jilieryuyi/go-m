package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestGenericConstraintCondensationPreservesReachabilityOnGeneratedGraphs(t *testing.T) {
	const size = 64
	for seed := int64(201); seed < 241; seed++ {
		random := rand.New(rand.NewSource(seed))
		constraints := NewGenericConstraintSet()
		adjacency := make([][]int, size)
		// Register isolated vertices as well as relation endpoints in the SCC graph.
		for index := 0; index < size; index++ {
			if err := constraints.AddLowerBoundAt(fmt.Sprintf("N%03d", index), primitive("number"), "seed"); err != nil {
				t.Fatal(err)
			}
		}
		for from := 0; from < size; from++ {
			for to := 0; to < size; to++ {
				if from == to || random.Intn(23) != 0 {
					continue
				}
				adjacency[from] = append(adjacency[from], to)
				if err := constraints.AddSubtypeRelation(
					fmt.Sprintf("N%03d", from),
					fmt.Sprintf("N%03d", to),
				); err != nil {
					t.Fatal(err)
				}
			}
		}

		graph := constraints.RelationComponentGraph()
		componentOf := make(map[int]int, size)
		for componentIndex, component := range graph.Components {
			for _, name := range component {
				var index int
				if _, err := fmt.Sscanf(name, "N%d", &index); err != nil {
					t.Fatalf("seed %d: parse component member %q: %v", seed, name, err)
				}
				componentOf[index] = componentIndex
			}
		}
		componentAdjacency := make([][]int, len(graph.Components))
		for _, edge := range graph.Edges {
			componentAdjacency[edge[0]] = append(componentAdjacency[edge[0]], edge[1])
		}

		for start := 0; start < size; start++ {
			want := make([]bool, size)
			queue := []int{start}
			want[start] = true
			for cursor := 0; cursor < len(queue); cursor++ {
				for _, next := range adjacency[queue[cursor]] {
					if !want[next] {
						want[next] = true
						queue = append(queue, next)
					}
				}
			}

			got := make([]bool, size)
			startComponent, exists := componentOf[start]
			if !exists {
				t.Fatalf("seed %d: missing component for vertex %d", seed, start)
			}
			visitedComponents := make([]bool, len(graph.Components))
			componentQueue := []int{startComponent}
			visitedComponents[startComponent] = true
			for cursor := 0; cursor < len(componentQueue); cursor++ {
				current := componentQueue[cursor]
				for _, name := range graph.Components[current] {
					var index int
					if _, err := fmt.Sscanf(name, "N%d", &index); err != nil {
						t.Fatalf("seed %d: parse component member %q: %v", seed, name, err)
					}
					got[index] = true
				}
				for _, next := range componentAdjacency[current] {
					if !visitedComponents[next] {
						visitedComponents[next] = true
						componentQueue = append(componentQueue, next)
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d start %d: condensation reachability differs\ngot: %v\nwant: %v", seed, start, got, want)
			}
		}
	}
}

func TestGenericConstraintCondensationTopologicalOrderIsCompleteOnGeneratedGraphs(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"}, {"B", "C"}, {"C", "A"}, {"C", "D"},
		{"D", "E"}, {"F", "G"}, {"G", "H"}, {"H", "G"},
		{"I", "J"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	graph := constraints.RelationComponentGraph()
	if len(graph.TopologicalOrder) != len(graph.Components) {
		t.Fatalf("topological order length = %d, components = %d", len(graph.TopologicalOrder), len(graph.Components))
	}
	position := make([]int, len(graph.Components))
	seen := make([]bool, len(graph.Components))
	for orderIndex, componentIndex := range graph.TopologicalOrder {
		if componentIndex < 0 || componentIndex >= len(graph.Components) {
			t.Fatalf("invalid component index %d", componentIndex)
		}
		if seen[componentIndex] {
			t.Fatalf("component %d occurs more than once", componentIndex)
		}
		seen[componentIndex] = true
		position[componentIndex] = orderIndex
	}
	for _, edge := range graph.Edges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("edge %v violates topological order %v", edge, graph.TopologicalOrder)
		}
	}
}
