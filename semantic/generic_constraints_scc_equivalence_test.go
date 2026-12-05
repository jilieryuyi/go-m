package semantic

import (
	"reflect"
	"testing"
)

func TestGenericConstraintComponentGraphTopologicalOrderRespectsEveryEdge(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "C"}, {"B", "C"}, {"C", "D"},
		{"D", "E"}, {"E", "D"}, {"E", "F"},
		{"B", "G"}, {"G", "H"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	graph := constraints.RelationComponentGraph()
	if got, want := len(graph.TopologicalOrder), len(graph.Components); got != want {
		t.Fatalf("topological order has %d entries for %d components", got, want)
	}
	position := make([]int, len(graph.Components))
	seen := make([]bool, len(graph.Components))
	for index, component := range graph.TopologicalOrder {
		if component < 0 || component >= len(position) {
			t.Fatalf("topological order contains invalid component index %d", component)
		}
		if seen[component] {
			t.Fatalf("topological order repeats component %d", component)
		}
		seen[component] = true
		position[component] = index
	}
	for _, edge := range graph.Edges {
		if position[edge[0]] >= position[edge[1]] {
			t.Fatalf("edge %v violates topological order %v", edge, graph.TopologicalOrder)
		}
	}
}

func TestGenericConstraintSolveIsIndependentOfRelationInsertionOrder(t *testing.T) {
	build := func(relations [][2]string) map[string]Type {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("A", primitive("number"), "input.number"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddLowerBoundAt("B", primitive("number"), "input.other"); err != nil {
			t.Fatal(err)
		}
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		result, err := constraints.Solve()
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	forward := [][2]string{{"A", "C"}, {"B", "C"}, {"C", "D"}}
	reverse := [][2]string{{"C", "D"}, {"B", "C"}, {"A", "C"}}
	if first, second := build(forward), build(reverse); !reflect.DeepEqual(first, second) {
		t.Fatalf("solver result depends on relation insertion order: %#v != %#v", first, second)
	}
}
