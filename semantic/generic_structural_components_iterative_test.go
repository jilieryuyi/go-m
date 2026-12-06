package semantic

import (
	"fmt"
	"testing"
)

func TestGenericStructuralBoundComponentsHandlesDeepDependencyChain(t *testing.T) {
	const count = 12000
	parameters := make([]GenericParameter, count)
	for index := range parameters {
		parameter := GenericParameter{Name: fmt.Sprintf("T%05d", index)}
		if index+1 < count {
			dependency := Type{Kind: TypeVariable, Name: fmt.Sprintf("T%05d", index+1)}
			parameter.UpperBound = typePointer(Type{Kind: TypeList, Item: typePointer(dependency)})
		}
		parameters[index] = parameter
	}

	components := genericStructuralBoundPropagationComponents(parameters)
	if len(components) != count {
		t.Fatalf("component count = %d, want %d", len(components), count)
	}
	if got, want := components[0][0].Name, "T00000"; got != want {
		t.Fatalf("first scheduled component = %q, want %q", got, want)
	}
	if got, want := components[len(components)-1][0].Name, fmt.Sprintf("T%05d", count-1); got != want {
		t.Fatalf("last scheduled component = %q, want %q", got, want)
	}
}

func TestGenericStructuralBoundComponentsKeepCyclesTogether(t *testing.T) {
	parameters := []GenericParameter{
		{Name: "A", UpperBound: typePointer(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "B"})})},
		{Name: "B", UpperBound: typePointer(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "A"})})},
		{Name: "C", UpperBound: typePointer(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "A"})})},
	}
	components := genericStructuralBoundPropagationComponents(parameters)
	if len(components) != 2 {
		t.Fatalf("components = %#v, want two SCCs", components)
	}
	if len(components[0]) != 1 || components[0][0].Name != "C" {
		t.Fatalf("first component = %#v, want [C] before its dependency", components[0])
	}
	if len(components[1]) != 2 || components[1][0].Name != "A" || components[1][1].Name != "B" {
		t.Fatalf("second component = %#v, want [A B]", components[1])
	}
}
