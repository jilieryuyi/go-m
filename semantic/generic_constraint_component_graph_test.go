package semantic

import (
	"reflect"
	"testing"
)

func TestGenericConstraintRelationComponentsIncludeRelationOnlySink(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("Source", "Sink"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Sink"}, {"Source"}}
	if got := constraints.RelationComponents(); !reflect.DeepEqual(got, want) {
		t.Fatalf("components = %#v, want %#v", got, want)
	}
}

func TestGenericConstraintRelationComponentGraphCondensesCycles(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"B", "A"}, {"A", "B"},
		{"B", "C"},
		{"D", "C"}, {"C", "D"},
		{"D", "E"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	graph := constraints.RelationComponentGraph()
	wantComponents := [][]string{{"A", "B"}, {"C", "D"}, {"E"}}
	if !reflect.DeepEqual(graph.Components, wantComponents) {
		t.Fatalf("components = %#v, want %#v", graph.Components, wantComponents)
	}
	wantEdges := [][2]int{{0, 1}, {1, 2}}
	if !reflect.DeepEqual(graph.Edges, wantEdges) {
		t.Fatalf("edges = %#v, want %#v", graph.Edges, wantEdges)
	}
	wantOrder := []int{0, 1, 2}
	if !reflect.DeepEqual(graph.TopologicalOrder, wantOrder) {
		t.Fatalf("topological order = %#v, want %#v", graph.TopologicalOrder, wantOrder)
	}
}

func TestGenericConstraintRelationComponentGraphIsDeterministicAndNilSafe(t *testing.T) {
	if got := (*GenericConstraintSet)(nil).RelationComponentGraph(); len(got.Components)+len(got.Edges)+len(got.TopologicalOrder) != 0 {
		t.Fatalf("nil graph = %#v, want empty", got)
	}
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"Z", "Y"}, {"X", "Y"}, {"Y", "W"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	first := constraints.RelationComponentGraph()
	second := constraints.RelationComponentGraph()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("graph is nondeterministic: %#v != %#v", first, second)
	}
}
