package semantic

import "testing"

func TestUnifyTypeVariablesAcrossNestedGenericShapes(t *testing.T) {
	tVariable := Type{Kind:TypeVariable, Name:"T"}
	uVariable := Type{Kind:TypeVariable, Name:"U"}
	pattern := Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{
			{Name:"values", Type:Type{Kind:TypeList, Item:typePointer(tVariable)}},
			{Name:"mapper", Type:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"item", Type:tVariable}}, Return:typePointer(uVariable)}},
		},
		Return:typePointer(Type{Kind:TypeList, Item:typePointer(uVariable)}),
	}
	number, textType := primitive("number"), primitive("text")
	actual := Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{
			{Name:"values", Type:Type{Kind:TypeList, Item:typePointer(number)}},
			{Name:"mapper", Type:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"item", Type:number}}, Return:typePointer(textType)}},
		},
		Return:typePointer(Type{Kind:TypeList, Item:typePointer(textType)}),
	}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) { t.Fatal("expected generic function types to unify") }
	if variables["T"].String() != "number" || variables["U"].String() != "text" {
		t.Fatalf("variables = %#v", variables)
	}
	resolved := substituteTypeVariables(pattern, variables)
	if resolved.String() != actual.String() { t.Fatalf("resolved = %s, want %s", resolved.String(), actual.String()) }
}

func TestUnifyTypeVariablesRejectsConflictingBindings(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	pattern := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"A", Type:variable}, {Name:"B", Type:variable}}}
	actual := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"A", Type:primitive("number")}, {Name:"B", Type:primitive("text")}}}
	variables := make(map[string]Type)
	if unifyTypeVariables(pattern, actual, variables) { t.Fatal("conflicting generic constraints must not unify") }
}

func TestSubstituteTypeVariablesLeavesUnresolvedVariablesUnknown(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	resolved := substituteTypeVariables(Type{Kind:TypeList, Item:typePointer(variable)}, nil)
	if resolved.String() != "list<unknown>" { t.Fatalf("resolved = %s", resolved.String()) }
}
