package semantic

import (
	"fmt"
	"reflect"
	"testing"
)

func TestGenericConstraintRelationComponentsAreDirectedAndDeterministic(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"B", "A"}, {"A", "B"}, // first recursive group
		{"B", "C"},             // one-way edge must not merge groups
		{"D", "C"}, {"C", "D"}, // second recursive group
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBoundAt("E", primitive("number"), "argument.e"); err != nil {
		t.Fatal(err)
	}

	want := [][]string{{"A", "B"}, {"C", "D"}, {"E"}}
	got := constraints.RelationComponents()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("components = %#v, want %#v", got, want)
	}
	cycles := constraints.CyclicRelationComponents()
	wantCycles := [][]string{{"A", "B"}, {"C", "D"}}
	if !reflect.DeepEqual(cycles, wantCycles) {
		t.Fatalf("cyclic components = %#v, want %#v", cycles, wantCycles)
	}

	// Returned slices are detached from the constraint set and from later calls.
	got[0][0] = "mutated"
	again := constraints.RelationComponents()
	if !reflect.DeepEqual(again, want) {
		t.Fatalf("components changed after caller mutation: %#v", again)
	}
}

func TestGenericConstraintRelationComponentsHandleLongAcyclicChain(t *testing.T) {
	constraints := NewGenericConstraintSet()
	const count = 2048
	for index := 0; index < count-1; index++ {
		if err := constraints.AddSubtypeRelation(genericTestVariableName(index), genericTestVariableName(index+1)); err != nil {
			t.Fatal(err)
		}
	}
	components := constraints.RelationComponents()
	if len(components) != count {
		t.Fatalf("component count = %d, want %d", len(components), count)
	}
	if cycles := constraints.CyclicRelationComponents(); len(cycles) != 0 {
		t.Fatalf("cycles = %#v, want none", cycles)
	}
}

func genericTestVariableName(index int) string {
	return fmt.Sprintf("T%04d", index)
}
