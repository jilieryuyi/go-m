package semantic

import (
	"errors"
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


func TestGenericConstraintSolveReusesTopologyCacheAcrossEvidenceUpdates(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.A"); err != nil {
		t.Fatal(err)
	}

	firstGraph := constraints.relationComponentGraph()
	if _, err := constraints.Solve(); err != nil {
		t.Fatalf("first Solve() error = %v", err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("Solve() did not retain the relation component graph cache")
	}
	cachedGraph := constraints.relationComponentGraph()
	if len(cachedGraph.Components) != len(firstGraph.Components) ||
		&cachedGraph.Components[0][0] != &firstGraph.Components[0][0] {
		t.Fatal("Solve() unexpectedly replaced an unchanged topology cache")
	}

	// Evidence changes must be observed by the next solve without rebuilding
	// the relation graph. B receives A's lower bound and its own conflicting
	// evidence, so the diagnostic must identify B.
	if err := constraints.AddLowerBoundAt("B", primitive("text"), "argument.B"); err != nil {
		t.Fatal(err)
	}
	if !constraints.componentGraphCached {
		t.Fatal("adding bound evidence invalidated the relation graph cache")
	}
	_, err := constraints.Solve()
	var constraintError *GenericConstraintError
	if !errors.As(err, &constraintError) {
		t.Fatalf("second Solve() error = %v, want *GenericConstraintError", err)
	}
	if constraintError.Variable != "B" {
		t.Fatalf("conflict variable = %q, want B", constraintError.Variable)
	}
	if constraintError.FirstPropagation == "" || constraintError.SecondPropagation == "" {
		t.Fatalf("conflict is missing propagation routes: %#v", constraintError)
	}
	if got := constraints.relationComponentGraph(); &got.Components[0][0] != &firstGraph.Components[0][0] {
		t.Fatal("evidence-only update replaced the cached relation graph")
	}
}

func TestGenericConstraintSolvePropagatesUpperBoundsAgainstSubtypeDirection(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("Sub", "Super"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("Sub", primitive("number"), "argument.Sub"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("Super", primitive("text"), "return.Super"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintError *GenericConstraintError
	if !errors.As(err, &constraintError) {
		t.Fatalf("Solve() error = %v, want *GenericConstraintError", err)
	}
	if constraintError.Variable != "Sub" {
		t.Fatalf("conflict variable = %q, want Sub (upper bounds flow Super -> Sub)", constraintError.Variable)
	}
	if constraintError.FirstPath == "" || constraintError.SecondPath == "" {
		t.Fatalf("conflict is missing source provenance: %#v", constraintError)
	}
	if constraintError.SecondPropagation == "" {
		t.Fatalf("upper-bound conflict is missing propagation route: %#v", constraintError)
	}
}


func TestGenericConstraintSolveCyclicSCCWithMultipleEvidenceEntries(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"}, {"B", "C"}, {"C", "A"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, evidence := range []struct{name, path string}{
		{"A", "lower.A"}, {"C", "lower.C"},
	} {
		if err := constraints.AddLowerBoundAt(evidence.name, primitive("number"), evidence.path); err != nil {
			t.Fatal(err)
		}
	}
	for _, evidence := range []struct{name, path string}{
		{"B", "upper.B"}, {"C", "upper.C"},
	} {
		if err := constraints.AddUpperBoundAt(evidence.name, primitive("number"), evidence.path); err != nil {
			t.Fatal(err)
		}
	}
	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for _, name := range []string{"A", "B", "C"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("substitution[%s] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

func TestGenericConstraintCyclicConflictDiagnosticIsIndependentOfEvidenceAndRelationOrder(t *testing.T) {
	type evidence struct { name, path, typ string }
	build := func(relations [][2]string, lower, upper []evidence) string {
		constraints := NewGenericConstraintSet()
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		for _, item := range lower {
			if err := constraints.AddLowerBoundAt(item.name, primitive(item.typ), item.path); err != nil {
				t.Fatal(err)
			}
		}
		for _, item := range upper {
			if err := constraints.AddUpperBoundAt(item.name, primitive(item.typ), item.path); err != nil {
				t.Fatal(err)
			}
		}
		_, err := constraints.Solve()
		var constraintErr *GenericConstraintError
		if !errors.As(err, &constraintErr) {
			t.Fatalf("Solve() error = %v, want *GenericConstraintError", err)
		}
		return constraintErr.Error()
	}
	relationsForward := [][2]string{{"A", "B"}, {"B", "C"}, {"C", "A"}}
	relationsReverse := [][2]string{{"C", "A"}, {"B", "C"}, {"A", "B"}}
	lowerForward := []evidence{{"A", "lower.number", "number"}, {"B", "lower.text", "text"}}
	lowerReverse := []evidence{{"B", "lower.text", "text"}, {"A", "lower.number", "number"}}
	upper := []evidence{{"C", "upper.any", "any"}}
	first := build(relationsForward, lowerForward, upper)
	second := build(relationsReverse, lowerReverse, upper)
	if first != second {
		t.Fatalf("cyclic diagnostic depends on insertion order:\nfirst:  %s\nsecond: %s", first, second)
	}
}
