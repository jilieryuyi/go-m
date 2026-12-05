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

func TestUnifyTypeVariablesRollsBackPartialBindingsOnFailure(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"U"}
	pattern := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"A", Type:variable}, {Name:"B", Type:primitive("text")}}}
	actual := Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"A", Type:primitive("number")}, {Name:"B", Type:primitive("logical")}}}
	variables := map[string]Type{"T":primitive("number")}
	if unifyTypeVariables(pattern, actual, variables) { t.Fatal("expected structural constraint failure") }
	if len(variables) != 1 || variables["T"].String() != "number" { t.Fatalf("failed unification leaked bindings: %#v", variables) }
	if _, exists := variables["U"]; exists { t.Fatal("partial U binding leaked after failure") }
}

func TestTypeVariablesAreNotAssignableWildcards(t *testing.T) {
	tVariable := Type{Kind:TypeVariable, Name:"T"}
	uVariable := Type{Kind:TypeVariable, Name:"U"}
	if !IsAssignable(tVariable, tVariable) { t.Fatal("same type variable should be assignable") }
	if IsAssignable(tVariable, uVariable) { t.Fatal("distinct type variables must not be interchangeable") }
	if IsAssignable(AnyType(), tVariable) { t.Fatal("any must not satisfy an uninstantiated type variable") }
	if !IsAssignable(tVariable, AnyType()) { t.Fatal("a type variable should be accepted by any") }
}

func TestUnifyTypeVariablesIgnoresCallbackLocalParameterNames(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	pattern := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"item", Type:variable}}, Return:typePointer(variable)}
	actual := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:primitive("number")}}, Return:typePointer(primitive("number"))}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) { t.Fatal("callback-local parameter names must not block generic inference") }
	if variables["T"].String() != "number" { t.Fatalf("T = %s", variables["T"].String()) }
}


func TestUnifyCallbackTypeVariablesUsesReturnButNotParameterDomain(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	pattern := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: tVariable}},
		Return: typePointer(uVariable),
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("logical")),
	}
	variables := map[string]Type{"T": primitive("text")}
	if !unifyCallbackTypeVariables(pattern, actual, variables) {
		t.Fatal("callback parameter domains must be deferred to variance-aware validation")
	}
	if variables["T"].String() != "text" {
		t.Fatalf("callback parameter annotation overwrote data-derived T: %s", variables["T"].String())
	}
	if variables["U"].String() != "logical" {
		t.Fatalf("callback return did not infer U: %#v", variables)
	}
}

func TestCallbackAssignableAllowsMorePermissiveOptionalParameter(t *testing.T) {
	expected := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}}}
	if !callbackAssignable(actual, expected) {
		t.Fatal("callback accepting an optional argument must satisfy a required-argument host contract")
	}
	if callbackAssignable(expected, actual) {
		t.Fatal("callback requiring an argument must not satisfy an optional-argument host contract")
	}
}


func TestUnifyCallbackTypeVariablesTraversesNestedCovariantResults(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	vVariable := Type{Kind: TypeVariable, Name: "V"}
	// Host callback returns record{items: list<T>, next: () => U}.
	// The supplied callback returns the same shape with concrete types,
	// while its nested callback parameter annotation must not infer V.
	patternResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(tVariable)}},
		{Name: "next", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "ignored", Type: vVariable}}, Return: typePointer(uVariable)}},
	}}
	actualResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "items", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "next", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "local", Type: primitive("logical")}}, Return: typePointer(primitive("text"))}},
	}}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "source", Type: primitive("any")}}, Return: typePointer(patternResult)}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("any")}}, Return: typePointer(actualResult)}
	variables := map[string]Type{"V": primitive("date")}
	if !unifyCallbackTypeVariables(pattern, actual, variables) {
		t.Fatal("nested covariant callback result should unify")
	}
	if variables["T"].String() != "number" || variables["U"].String() != "text" {
		t.Fatalf("nested result variables not inferred: %#v", variables)
	}
	if variables["V"].String() != "date" {
		t.Fatalf("nested callback parameter changed invariant binding: %#v", variables)
	}
}

func TestUnifyCallbackTypeVariablesRollsBackNestedPartialBindings(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	patternResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "first", Type: tVariable},
		{Name: "second", Type: primitive("text")},
	}}
	actualResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "first", Type: primitive("number")},
		{Name: "second", Type: primitive("logical")},
	}}
	pattern := Type{Kind: TypeFunction, Return: typePointer(patternResult)}
	actual := Type{Kind: TypeFunction, Return: typePointer(actualResult)}
	variables := map[string]Type{"Existing": primitive("date")}
	if unifyCallbackTypeVariables(pattern, actual, variables) {
		t.Fatal("incompatible nested callback return must fail")
	}
	if len(variables) != 1 || variables["Existing"].String() != "date" {
		t.Fatalf("failed nested inference leaked bindings: %#v", variables)
	}
}


func TestUnifyTypeVariablesRejectsDirectRecursiveBinding(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeList, Item: typePointer(variable)}
	variables := map[string]Type{"Existing": primitive("date")}
	if unifyTypeVariables(variable, recursive, variables) {
		t.Fatal("T = list<T> must be rejected")
	}
	if len(variables) != 1 || variables["Existing"].String() != "date" {
		t.Fatalf("recursive binding changed prior substitutions: %#v", variables)
	}
}

func TestUnifyTypeVariablesRejectsNestedRecursiveBinding(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	recursive := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(variable)}},
	}}
	variables := make(map[string]Type)
	if unifyTypeVariables(variable, recursive, variables) {
		t.Fatal("T = record{Items: list<T>} must be rejected")
	}
	if len(variables) != 0 {
		t.Fatalf("failed recursive binding leaked substitutions: %#v", variables)
	}
}

func TestTypeContainsVariableTraversesFunctionAndTableTypes(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	typ := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Map", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
			Return: typePointer(variable),
		}},
	}})}
	if !typeContainsVariable(typ, "T") {
		t.Fatal("expected nested function return variable to be found")
	}
	if typeContainsVariable(typ, "U") {
		t.Fatal("unrelated type variable must not be found")
	}
}


func TestSubstituteTypeVariablesResolvesAliasChains(t *testing.T) {
	variables := map[string]Type{
		"T": {Kind: TypeVariable, Name: "U"},
		"U": primitive("number"),
	}
	resolved := substituteTypeVariables(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}, variables)
	if resolved.String() != "list<number>" {
		t.Fatalf("resolved alias chain = %s, want list<number>", resolved.String())
	}
}

func TestUnifyTypeVariablesRejectsIndirectRecursiveAlias(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	variables := map[string]Type{
		"U": {Kind: TypeList, Item: typePointer(tVariable)},
	}
	if unifyTypeVariables(tVariable, uVariable, variables) {
		t.Fatal("T = U where U = list<T> must be rejected")
	}
	if variables["U"].String() != "list<T>" || len(variables) != 1 {
		t.Fatalf("failed indirect recursive binding changed substitutions: %#v", variables)
	}
}

func TestSubstituteTypeVariablesStopsAliasCycles(t *testing.T) {
	variables := map[string]Type{
		"T": {Kind: TypeVariable, Name: "U"},
		"U": {Kind: TypeVariable, Name: "T"},
	}
	resolved := substituteTypeVariables(Type{Kind: TypeVariable, Name: "T"}, variables)
	if resolved.Kind != TypeUnknown {
		t.Fatalf("cyclic alias resolved to %s, want unknown", resolved.String())
	}
}
