package semantic

import (
	"errors"
	"strings"
	"testing"
)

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


func TestCovariantNestedCallbackUsesDirectionalOptionality(t *testing.T) {
	requiredContract := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}}}
	optionalImplementation := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}}}
	if !unifyCovariantTypeVariables(requiredContract, optionalImplementation, map[string]Type{}) {
		t.Fatal("optional nested callback should satisfy required-argument contract")
	}
	optionalContract := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number"), Optional: true}}}
	requiredImplementation := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}}}
	if unifyCovariantTypeVariables(optionalContract, requiredImplementation, map[string]Type{}) {
		t.Fatal("required nested callback must not satisfy optional-argument contract")
	}
}

func TestNestedCallbackConstraintCollectionUsesDirectionalOptionality(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	expectedCallback := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}},
		Return: typePointer(variable),
	}
	actualCallback := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}},
		Return: typePointer(primitive("text")),
	}
	expected := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "map", Type: expectedCallback}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "map", Type: actualCallback}}}
	constraints := NewGenericConstraintSet()
	if !collectGenericBoundsAtPolarity(expected, actual, genericCovariant, constraints, "result") {
		t.Fatal("nested callback with a more permissive optional parameter should be compatible")
	}
	solved, err := constraints.Solve()
	if err != nil {
		t.Fatal(err)
	}
	if solved["T"].String() != "text" {
		t.Fatalf("nested callback return inferred T = %s, want text", solved["T"])
	}

	reversed := NewGenericConstraintSet()
	if collectGenericBoundsAtPolarity(actual, expected, genericCovariant, reversed, "result") {
		t.Fatal("a required callback must not satisfy a contract that permits omission")
	}
	if len(reversed.variables) != 0 {
		t.Fatalf("incompatible nested callback leaked constraints: %#v", reversed.variables)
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


func TestUnifyTypeVariablesHonorsClosedRecordShape(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "A", Type: primitive("number")}}}
	extraField := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "A", Type: primitive("number")},
		{Name: "B", Type: primitive("text")},
	}}
	if unifyTypeVariables(pattern, extraField, map[string]Type{}) {
		t.Fatal("closed record constraint must reject undeclared fields")
	}
	openActual := cloneType(pattern)
	openActual.Open = true
	if unifyTypeVariables(pattern, openActual, map[string]Type{}) {
		t.Fatal("closed record constraint must reject an open actual record")
	}
}

func TestUnifyTypeVariablesAllowsExtraFieldsForOpenRecord(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "A", Type: primitive("number")}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "A", Type: primitive("number")},
		{Name: "B", Type: primitive("text")},
	}}
	if !unifyTypeVariables(pattern, actual, map[string]Type{}) {
		t.Fatal("open record constraint should accept additional fields")
	}
}

func TestUnifyTypeVariablesChecksOptionalRecordFields(t *testing.T) {
	requiredPattern := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "A", Type: primitive("number")}}}
	optionalActual := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "A", Type: primitive("number"), Optional: true}}}
	if unifyTypeVariables(requiredPattern, optionalActual, map[string]Type{}) {
		t.Fatal("required field must not be satisfied by an optional actual field")
	}
	optionalPattern := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "A", Type: primitive("number"), Optional: true}}}
	if !unifyTypeVariables(optionalPattern, Type{Kind: TypeRecord, Open: true}, map[string]Type{}) {
		t.Fatal("missing optional field should be accepted")
	}
}

func TestUnifyTableRowHonorsRecordOpenness(t *testing.T) {
	row := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: Type{Kind: TypeVariable, Name: "T"}}}}
	pattern := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: row.Fields})}
	actualRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
		{Name: "Extra", Type: primitive("text")},
	}}
	actual := Type{Kind: TypeTable, Row: typePointer(actualRow)}
	if unifyTypeVariables(pattern, actual, map[string]Type{}) {
		t.Fatal("closed table row must reject additional columns")
	}
	openRow := cloneType(*pattern.Row)
	openRow.Open = true
	pattern.Row = typePointer(openRow)
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("open table row should accept additional columns")
	}
	if variables["T"].String() != "number" {
		t.Fatalf("T = %v, want number", variables["T"])
	}
}

func TestUnifyCallbackCovariantRecordHonorsShape(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	patternResult := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: tVariable}}}
	actualResult := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
		{Name: "Extra", Type: primitive("text")},
	}}
	pattern := Type{Kind: TypeFunction, Return: typePointer(patternResult)}
	actual := Type{Kind: TypeFunction, Return: typePointer(actualResult)}
	if unifyCallbackTypeVariables(pattern, actual, map[string]Type{}) {
		t.Fatal("closed callback result record must reject additional fields")
	}
	patternResult.Open = true
	pattern.Return = typePointer(patternResult)
	variables := make(map[string]Type)
	if !unifyCallbackTypeVariables(pattern, actual, variables) {
		t.Fatal("open callback result record should accept additional fields")
	}
	if variables["T"].String() != "number" {
		t.Fatalf("T = %v, want number", variables["T"])
	}
}


func TestUnifyTypeVariablesPropagatesKnownBindingToAlias(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	variables := map[string]Type{"T": primitive("number")}
	if !unifyTypeVariables(tVariable, uVariable, variables) {
		t.Fatal("known T binding should propagate to unresolved U")
	}
	if variables["U"].String() != "number" {
		t.Fatalf("U = %s, want number", variables["U"].String())
	}
	if unifyTypeVariables(uVariable, primitive("text"), variables) {
		t.Fatal("alias must not later accept a conflicting concrete type")
	}
	if variables["U"].String() != "number" {
		t.Fatalf("failed conflict changed U binding: %#v", variables)
	}
}

func TestUnifyTypeVariablesRejectsRecursiveReverseAliasPropagation(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	variables := map[string]Type{
		"T": {Kind: TypeList, Item: typePointer(uVariable)},
	}
	if unifyTypeVariables(tVariable, uVariable, variables) {
		t.Fatal("propagating list<U> into U must be rejected as recursive")
	}
	if variables["T"].String() != "list<U>" || len(variables) != 1 {
		t.Fatalf("recursive alias propagation changed substitutions: %#v", variables)
	}
}


func TestUnifyTypeVariablesMergesNullableEvidence(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, primitive("number"), variables) {
		t.Fatal("first numeric constraint should bind")
	}
	if !unifyTypeVariables(variable, NullableType(primitive("number")), variables) {
		t.Fatal("nullable numeric evidence should widen the generic binding")
	}
	if got := variables["T"].String(); got != "number?" {
		t.Fatalf("T = %s, want number?", got)
	}
}

func TestUnifyTypeVariablesMergesCompatibleRecordEvidence(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "A", Type: primitive("number")},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "A", Type: primitive("number")},
		{Name: "B", Type: primitive("text")},
	}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, left, variables) || !unifyTypeVariables(variable, right, variables) {
		t.Fatal("compatible record evidence should merge")
	}
	got := variables["T"]
	if got.Kind != TypeRecord || len(got.Fields) != 2 || !got.Fields[1].Optional {
		t.Fatalf("merged T = %#v, want record with optional B", got)
	}
}

func TestUnifyTypeVariablesRejectsIncompatibleEvidenceAtomically(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, primitive("number"), variables) {
		t.Fatal("initial binding failed")
	}
	if unifyTypeVariables(variable, primitive("text"), variables) {
		t.Fatal("number and text evidence must conflict")
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("failed constraint changed T to %s", got)
	}
}

func TestUnifyTypeVariablesExplicitAnyRemainsValidEvidence(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, primitive("number"), variables) ||
		!unifyTypeVariables(variable, AnyType(), variables) {
		t.Fatal("explicit any should be accepted as generic evidence")
	}
	if variables["T"].Kind != TypeAny {
		t.Fatalf("T = %s, want any", variables["T"].String())
	}
}


func TestGenericConstraintMismatchPathTraversesNestedContainers(t *testing.T) {
	leftRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("number")}}}
	rightRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("text")}}}
	left := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Rows", Type: Type{Kind: TypeList, Item: typePointer(leftRecord)}},
	}})}
	right := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Rows", Type: Type{Kind: TypeList, Item: typePointer(rightRecord)}},
	}})}
	if got := genericConstraintMismatchPath(left, right); got != "row.Rows.item.Value" {
		t.Fatalf("mismatch path = %q, want row.Rows.item.Value", got)
	}
}

func TestGenericConstraintMismatchPathIgnoresCompatibleEvidence(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("number")}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
		{Name: "Extra", Type: primitive("text"), Optional: true},
	}}
	if got := genericConstraintMismatchPath(left, right); got != "" {
		t.Fatalf("compatible evidence mismatch path = %q, want empty", got)
	}
}


func TestUnifyTypeVariablesRejectsNestedRecordEvidenceConflict(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("number")}}}},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("text")}}}},
	}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, left, variables) {
		t.Fatal("initial record evidence should bind")
	}
	if unifyTypeVariables(variable, right, variables) {
		t.Fatal("nested number/text field conflict must be rejected")
	}
	if got := variables["T"].String(); got != left.String() {
		t.Fatalf("failed nested merge changed T to %s, want %s", got, left.String())
	}
}

func TestUnifyTypeVariablesRejectsNestedListEvidenceConflict(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	left := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("number")}}})}
	right := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("text")}}})}
	variables := make(map[string]Type)
	if !unifyTypeVariables(variable, left, variables) || unifyTypeVariables(variable, right, variables) {
		t.Fatal("nested list record conflict should be rejected")
	}
}

func TestGenericTypeVariableNamesCollectsNestedAndDistinctVariables(t *testing.T) {
 tVariable := Type{Kind: TypeVariable, Name: "T"}
 uVariable := Type{Kind: TypeVariable, Name: "U"}
 typ := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
  {Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(tVariable)}},
  {Name: "Next", Type: uVariable},
  {Name: "Again", Type: tVariable},
 }})}
 got := genericTypeVariableNames(typ)
 if len(got) != 2 || got[0] != "T" || got[1] != "U" {
  t.Fatalf("generic variables = %#v, want [T U]", got)
 }
}

func TestAppendEvidenceSourceDeduplicatesAndPreservesOrder(t *testing.T) {
	var sources []string
	sources = appendEvidenceSource(sources, "left")
	sources = appendEvidenceSource(sources, "middle")
	sources = appendEvidenceSource(sources, "left")
	if len(sources) != 2 || sources[0] != "left" || sources[1] != "middle" {
		t.Fatalf("evidence sources = %#v, want [left middle]", sources)
	}
	if got := appendEvidenceSource(sources, ""); len(got) != 2 {
		t.Fatalf("empty source should be ignored, got %#v", got)
	}
}

func TestGenericCallbackEvidenceNamesFollowCovariantResultsOnly(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	vVariable := Type{Kind: TypeVariable, Name: "V"}
	wVariable := Type{Kind: TypeVariable, Name: "W"}
	callback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: tVariable}},
		Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "Value", Type: uVariable},
			{Name: "Next", Type: Type{Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "ignored", Type: vVariable}},
				Return: typePointer(wVariable),
			}},
		}}),
	}
	got := genericCallbackEvidenceVariableNames(callback)
	if len(got) != 2 || got[0] != "U" || got[1] != "W" {
		t.Fatalf("callback result evidence variables = %#v, want [U W]", got)
	}
}


func TestGenericConstraintMismatchPathUsesCovariantFunctionReturn(t *testing.T) {
 tVariable := Type{Kind: TypeVariable, Name: "T"}
 left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("number")}}, Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: tVariable}}})}
 right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("text")}}, Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("logical")}}})}
 if got, want := genericConstraintMismatchPath(left, right), "return.Value"; got != want {
  t.Fatalf("mismatch path = %q, want %q", got, want)
 }
}

func TestGenericConstraintMismatchPathDoesNotUseFunctionParameterDomain(t *testing.T) {
 left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("number")}}, Return: typePointer(primitive("logical"))}
 right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("text")}}, Return: typePointer(primitive("logical"))}
 if got := genericConstraintMismatchPath(left, right); got != "" {
  t.Fatalf("contravariant parameter mismatch must not be reported as result evidence, got %q", got)
 }
}



func TestGenericConstraintMismatchPathPropagatesThroughNestedCallbackReturns(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	logical := primitive("logical")
	innerLeft := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "local", Type: number}},
		Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: number}}}),
	}
	innerRight := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "renamed", Type: textType}},
		Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: logical}}}),
	}
	outerLeft := Type{Kind: TypeFunction, Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Next", Type: innerLeft}}})}
	outerRight := Type{Kind: TypeFunction, Return: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Next", Type: innerRight}}})}
	if got, want := genericConstraintMismatchPath(outerLeft, outerRight), "return.Next.return.Value"; got != want {
		t.Fatalf("nested callback mismatch path = %q, want %q", got, want)
	}
}

func TestGenericConstraintMismatchPathIgnoresNestedCallbackParameterDomains(t *testing.T) {
	leftCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("number")}},
		Return: typePointer(primitive("logical")),
	}
	rightCallback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("text")}},
		Return: typePointer(primitive("logical")),
	}
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Transform", Type: leftCallback}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Transform", Type: rightCallback}}}
	if got := genericConstraintMismatchPath(left, right); got != "" {
		t.Fatalf("nested callback parameter mismatch path = %q, want empty", got)
	}
}

func TestGenericConstraintMismatchPathReportsMissingFunctionReturn(t *testing.T) {
	left := Type{Kind: TypeFunction, Return: typePointer(primitive("number"))}
	right := Type{Kind: TypeFunction}
	if got, want := genericConstraintMismatchPath(left, right), "return"; got != want {
		t.Fatalf("missing return mismatch path = %q, want %q", got, want)
	}
}


func TestUnifyTypeVariablesDoesNotInferFromNestedCallbackParameter(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Transform",
		Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "input", Type: tVariable}},
			Return: typePointer(primitive("logical")),
		},
	}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Transform",
		Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("number")}},
			Return: typePointer(primitive("logical")),
		},
	}}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("nested callback shape should unify without parameter evidence")
	}
	if _, exists := variables["T"]; exists {
		t.Fatalf("contravariant callback parameter unexpectedly inferred T=%s", variables["T"].String())
	}
}

func TestUnifyTypeVariablesInfersFromNestedCallbackReturn(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Transform",
		Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("number")}},
			Return: typePointer(tVariable),
		},
	}}})}
	actual := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Transform",
		Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "input", Type: primitive("text")}},
			Return: typePointer(primitive("logical")),
		},
	}}})}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("nested callback return should provide generic evidence")
	}
	if got, want := variables["T"].String(), "logical"; got != want {
		t.Fatalf("T = %s, want %s", got, want)
	}
}


func TestGenericConstraintSetSolvesLowerAndUpperBounds(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBound("T", AnyType()); err != nil { t.Fatal(err) }
	got, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	if got["T"].String() != "number" { t.Fatalf("T = %s, want number", got["T"].String()) }
}

func TestGenericConstraintSetRejectsConflictingLowerBounds(t *testing.T) {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBound("T", primitive("number"))
	_ = constraints.AddLowerBound("T", primitive("text"))
	if _, err := constraints.Solve(); err == nil {
		t.Fatal("incompatible lower bounds should fail")
	}
}

func TestGenericConstraintSetChecksEveryUpperBound(t *testing.T) {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBound("T", primitive("number"))
	_ = constraints.AddUpperBound("T", AnyType())
	_ = constraints.AddUpperBound("T", primitive("text"))
	if _, err := constraints.Solve(); err == nil {
		t.Fatal("a lower bound violating one upper bound should fail")
	}
}

func TestGenericConstraintSetPropagatesSubtypeRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBound("T", primitive("number"))
	_ = constraints.AddSubtypeRelation("T", "U")
	got, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"T", "U"} {
		if got[name].String() != "number" {
			t.Fatalf("%s = %s, want number (all: %#v)", name, got[name].String(), got)
		}
	}
}

func TestGenericConstraintSetPropagatesUpperBoundsAgainstSubtype(t *testing.T) {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddLowerBound("T", primitive("number"))
	_ = constraints.AddUpperBound("U", primitive("text"))
	_ = constraints.AddSubtypeRelation("T", "U")
	if _, err := constraints.Solve(); err == nil {
		t.Fatal("upper bound on supertype must constrain subtype")
	}
}

func TestGenericConstraintSetLeavesUpperOnlyVariablesUnsolved(t *testing.T) {
	constraints := NewGenericConstraintSet()
	_ = constraints.AddUpperBound("T", primitive("number"))
	got, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	if _, exists := got["T"]; exists {
		t.Fatalf("upper-only variable should remain unresolved: %#v", got)
	}
}

func TestGenericConstraintSetRejectsEmptyNames(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound(" ", primitive("number")); err == nil {
		t.Fatal("empty variable name should be rejected")
	}
	if err := constraints.AddSubtypeRelation("T", ""); err == nil {
		t.Fatal("empty relation endpoint should be rejected")
	}
}

func TestGenericConstraintSetDoesNotMutateStoredEvidenceDuringSolve(t *testing.T) {
	constraints := NewGenericConstraintSet()
	record := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: primitive("number")}}}
	_ = constraints.AddLowerBound("T", record)
	first, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	first["T"].Fields[0].Type = primitive("text")
	second, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	if got, want := second["T"].String(), "record{Value: number}"; got != want {
		t.Fatalf("stored constraint mutated through solution: %s, want %s", got, want)
	}
}


func TestUnifyTypeVariablesUsesBoundSolverToResolveAliases(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	variables := make(map[string]Type)
	if !unifyTypeVariables(tVariable, uVariable, variables) {
		t.Fatal("generic variables should be related before concrete evidence arrives")
	}
	if !unifyTypeVariables(uVariable, primitive("number"), variables) {
		t.Fatal("concrete evidence should resolve the related variables")
	}
	for _, name := range []string{"T", "U"} {
		if got, want := variables[name].String(), "number"; got != want {
			t.Fatalf("%s = %s, want %s (all bindings: %#v)", name, got, want, variables)
		}
	}
}

func TestGenericConstraintSetConvergesAcrossCyclicSubtypeRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("A", primitive("number")); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("C", "A"); err != nil { t.Fatal(err) }
	got, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"A", "B", "C"} {
		if got[name].String() != "number" {
			t.Fatalf("%s = %s, want number (all: %#v)", name, got[name].String(), got)
		}
	}
}


func TestUnifyTypeVariablesChecksContravariantNestedCallbackBounds(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(tVariable)}},
		{Name: "mapper", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "item", Type: tVariable}},
			Return: typePointer(uVariable),
		}},
	}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "mapper", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("text")}},
			Return: typePointer(primitive("text")),
		}},
	}}
	variables := map[string]Type{"Existing": primitive("logical")}
	if unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("number lower bound for T must conflict with text upper bound from callback parameter")
	}
	if len(variables) != 1 || variables["Existing"].String() != "logical" {
		t.Fatalf("failed variance constraint must not publish partial bindings: %#v", variables)
	}
}

func TestUnifyTypeVariablesAcceptsCallbackParameterWhenLowerBoundFits(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(tVariable)}},
		{Name: "mapper", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "item", Type: tVariable}},
			Return: typePointer(primitive("text")),
		}},
	}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "mapper", Type: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "item", Type: AnyType()}},
			Return: typePointer(primitive("text")),
		}},
	}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("number lower bound should satisfy the permissive any upper bound")
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
}


func TestGenericConstraintSetReportsStructuralBoundOrigins(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(variable)}},
		{Name: "mapper", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "item", Type: variable},
		}}},
	}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "mapper", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "item", Type: primitive("text")},
		}}},
	}}
	constraints := NewGenericConstraintSet()
	if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("constraint collection should accept matching structural shapes")
	}
	_, err := constraints.Solve()
	if err == nil {
		t.Fatal("incompatible bounds should fail")
	}
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error type = %T, want *GenericConstraintError", err)
	}
	if constraintErr.Variable != "T" || constraintErr.First.String() != "number" || constraintErr.Second.String() != "text" {
		t.Fatalf("unexpected typed diagnostic: %#v", constraintErr)
	}
	if constraintErr.FirstPath != "parameter.values.item" || constraintErr.SecondPath != "parameter.mapper.callback.item" {
		t.Fatalf("unexpected typed diagnostic paths: %#v", constraintErr)
	}
	message := err.Error()
	for _, want := range []string{"parameter.values.item", "parameter.mapper.callback.item"} {
		if !strings.Contains(message, want) {
			t.Fatalf("diagnostic %q does not include source path %q", message, want)
		}
	}
}


func TestUnifyTypeVariablesDetailedPropagatesConstraintErrorAtomically(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(variable)}},
		{Name: "mapper", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "item", Type: variable},
		}}},
	}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "values", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "mapper", Type: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "item", Type: primitive("text")},
		}}},
	}}
	variables := map[string]Type{"Existing": primitive("logical")}
	err := unifyTypeVariablesDetailed(pattern, actual, variables)
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %T (%v), want *GenericConstraintError", err, err)
	}
	if constraintErr.FirstPath != "parameter.values.item" || constraintErr.SecondPath != "parameter.mapper.callback.item" {
		t.Fatalf("unexpected paths: %#v", constraintErr)
	}
	if len(variables) != 1 || variables["Existing"].String() != "logical" {
		t.Fatalf("failed detailed unification leaked substitutions: %#v", variables)
	}
}

func TestUnifyTypeVariablesDetailedClassifiesStructuralFailure(t *testing.T) {
	pattern := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	actual := Type{Kind: TypeList, Item: typePointer(primitive("text"))}
	err := unifyTypeVariablesDetailed(pattern, actual, map[string]Type{})
	var unificationErr *GenericUnificationError
	if !errors.As(err, &unificationErr) {
		t.Fatalf("error = %T (%v), want *GenericUnificationError", err, err)
	}
	if unificationErr.Stage != "structural unification" {
		t.Fatalf("stage = %q, want structural unification", unificationErr.Stage)
	}
	if unificationErr.Path != "type.item" {
		t.Fatalf("path = %q, want type.item", unificationErr.Path)
	}
}


func TestGenericConstraintSetSelectsConflictsDeterministically(t *testing.T) {
	for attempt := 0; attempt < 20; attempt++ {
		constraints := NewGenericConstraintSet()
		// Deliberately insert Z before A: Solve must still report A first.
		if err := constraints.AddLowerBoundAt("Z", primitive("number"), "z.lower"); err != nil { t.Fatal(err) }
		if err := constraints.AddUpperBoundAt("Z", primitive("text"), "z.upper"); err != nil { t.Fatal(err) }
		if err := constraints.AddLowerBoundAt("A", primitive("number"), "a.lower"); err != nil { t.Fatal(err) }
		if err := constraints.AddUpperBoundAt("A", primitive("text"), "a.upper"); err != nil { t.Fatal(err) }
		_, err := constraints.Solve()
		var constraintErr *GenericConstraintError
		if !errors.As(err, &constraintErr) { t.Fatalf("error = %v, want typed conflict", err) }
		if constraintErr.Variable != "A" {
			t.Fatalf("attempt %d selected variable %q, want deterministic A", attempt, constraintErr.Variable)
		}
	}
}


func TestUnifyCallbackTypeVariablesDetailedReportsShapeAndResultPaths(t *testing.T) {
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "item", Type: primitive("number")},
	}, Return: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("number"))})}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: primitive("number")},
	}, Return: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("text"))})}
	variables := map[string]Type{"Existing": primitive("logical")}
	err := unifyCallbackTypeVariablesDetailed(pattern, actual, variables)
	var unificationErr *GenericUnificationError
	if !errors.As(err, &unificationErr) {
		t.Fatalf("error = %T (%v), want *GenericUnificationError", err, err)
	}
	if unificationErr.Path != "callback.return.item" {
		t.Fatalf("path = %q, want callback.return.item", unificationErr.Path)
	}
	if len(variables) != 1 || variables["Existing"].String() != "logical" {
		t.Fatalf("failed callback inference leaked bindings: %#v", variables)
	}
}

func TestUnifyCallbackTypeVariablesUsesDirectionalOptionality(t *testing.T) {
	requiredContract := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number")}}}
	optionalImplementation := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}}}
	if err := unifyCallbackTypeVariablesDetailed(requiredContract, optionalImplementation, map[string]Type{}); err != nil {
		t.Fatalf("optional callback should satisfy required-argument contract: %v", err)
	}

	optionalContract := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("number"), Optional: true}}}
	requiredImplementation := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}}}
	err := unifyCallbackTypeVariablesDetailed(optionalContract, requiredImplementation, map[string]Type{})
	var unificationErr *GenericUnificationError
	if !errors.As(err, &unificationErr) || unificationErr.Path != "callback.parameter.item.optional" {
		t.Fatalf("error = %#v, want callback optionality path", err)
	}
}

func TestGenericFunctionSignatureUnificationUsesDirectionalOptionality(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	requiredPattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: variable}}}
	optionalActual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number"), Optional: true}}}
	variables := map[string]Type{}
	if err := unifyTypeVariablesDetailed(requiredPattern, optionalActual, variables); err != nil {
		t.Fatalf("optional actual signature should satisfy required parameter pattern: %v", err)
	}
	if variables["T"].String() != "number?" {
		t.Fatalf("inferred T = %s, want number? (the actual optional parameter domain)", variables["T"])
	}

	optionalPattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "item", Type: variable, Optional: true}}}
	requiredActual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}}}
	if err := unifyTypeVariablesDetailed(optionalPattern, requiredActual, map[string]Type{}); err == nil {
		t.Fatal("required actual signature must not satisfy an optional parameter pattern")
	}
}

func TestGenericConstraintErrorReportsNestedRecordMismatchPath(t *testing.T) {
	left := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("number")}}}},
	}})}
	right := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("text")}}}},
	}})}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", left, "argument.values"); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBoundAt("T", right, "argument.mapper"); err != nil { t.Fatal(err) }

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %T (%v), want *GenericConstraintError", err, err)
	}
	if constraintErr.MismatchPath != "item.Meta.Count" {
		t.Fatalf("mismatch path = %q, want item.Meta.Count", constraintErr.MismatchPath)
	}
	if got := []string{constraintErr.FirstPath, constraintErr.SecondPath}; got[0] != "argument.values" && got[1] != "argument.values" {
		t.Fatalf("evidence paths = %q / %q", constraintErr.FirstPath, constraintErr.SecondPath)
	}
	if got := []string{constraintErr.FirstPath, constraintErr.SecondPath}; got[0] != "argument.mapper" && got[1] != "argument.mapper" {
		t.Fatalf("evidence paths = %q / %q", constraintErr.FirstPath, constraintErr.SecondPath)
	}
	if !strings.Contains(err.Error(), "at item.Meta.Count") {
		t.Fatalf("error text %q should expose nested mismatch path", err.Error())
	}
}

func TestGenericConstraintErrorOmitsMismatchPathForPrimitiveConflict(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBound("T", primitive("text")); err != nil { t.Fatal(err) }
	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) { t.Fatalf("error = %v, want typed conflict", err) }
	if constraintErr.MismatchPath != "" {
		t.Fatalf("primitive mismatch path = %q, want empty", constraintErr.MismatchPath)
	}
}

func TestGenericConstraintErrorReportsNestedUpperBoundMismatchPath(t *testing.T) {
	lower := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("number")}}}},
	}})}
	upper := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Meta", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Count", Type: primitive("text")}}}},
	}})}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", lower, "argument.value"); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBoundAt("T", upper, "parameter.callback"); err != nil { t.Fatal(err) }

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %T (%v), want *GenericConstraintError", err, err)
	}
	if constraintErr.Constraint != "lower bound is not assignable to upper bound" {
		t.Fatalf("constraint = %q", constraintErr.Constraint)
	}
	if constraintErr.MismatchPath != "item.Meta.Count" {
		t.Fatalf("mismatch path = %q, want item.Meta.Count", constraintErr.MismatchPath)
	}
	if constraintErr.FirstPath != "argument.value" || constraintErr.SecondPath != "parameter.callback" {
		t.Fatalf("evidence paths = %q / %q", constraintErr.FirstPath, constraintErr.SecondPath)
	}
}

func TestGenericConstraintEvidencePreservesNestedTypeVariableIdentity(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("R", Type{Kind: TypeList, Item: typePointer(tVariable)}); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBound("R", Type{Kind: TypeList, Item: typePointer(uVariable)}); err != nil { t.Fatal(err) }

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %T (%v), want *GenericConstraintError", err, err)
	}
	if constraintErr.MismatchPath != "item" {
		t.Fatalf("mismatch path = %q, want item", constraintErr.MismatchPath)
	}
}

func TestGenericConstraintEvidenceAcceptsSameNestedTypeVariable(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	constraints := NewGenericConstraintSet()
	for range 2 {
		if err := constraints.AddLowerBound("R", Type{Kind: TypeList, Item: typePointer(tVariable)}); err != nil { t.Fatal(err) }
	}
	got, err := constraints.Solve()
	if err != nil { t.Fatal(err) }
	if got["R"].String() != "list<T>" {
		t.Fatalf("R = %s, want list<T>", got["R"].String())
	}
}

func TestGenericConstraintMismatchPathIncludesTableAndRecordNesting(t *testing.T) {
	left := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Payload", Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}},
	}})}
	right := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Payload", Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "U"})}},
	}})}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("R", left); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBound("R", right); err != nil { t.Fatal(err) }
	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) { t.Fatalf("error = %v, want typed conflict", err) }
	if constraintErr.MismatchPath != "row.Payload.item" {
		t.Fatalf("mismatch path = %q, want row.Payload.item", constraintErr.MismatchPath)
	}
}

func TestUnifyTypeVariablesResolvesNestedAliasesTransitively(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Wrapped", Type: tVariable},
		{Name: "Element", Type: uVariable},
	}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Wrapped", Type: Type{Kind: TypeList, Item: typePointer(uVariable)}},
		{Name: "Element", Type: primitive("number")},
	}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("nested generic aliases should resolve from later concrete evidence")
	}
	if got, want := variables["T"].String(), "list<number>"; got != want {
		t.Fatalf("T = %s, want %s (bindings: %#v)", got, want, variables)
	}
	if got, want := variables["U"].String(), "number"; got != want {
		t.Fatalf("U = %s, want %s (bindings: %#v)", got, want, variables)
	}
}

func TestUnifyTypeVariablesPreservesUnboundVariablesInsideCompositeAliases(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Wrapped", Type: tVariable}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Wrapped", Type: Type{Kind: TypeList, Item: typePointer(uVariable)},
	}}}
	variables := make(map[string]Type)
	if !unifyTypeVariables(pattern, actual, variables) {
		t.Fatal("an unbound nested variable should remain a valid generic alias")
	}
	if got, want := variables["T"].String(), "list<U>"; got != want {
		t.Fatalf("T = %s, want %s; unresolved U identity must be preserved", got, want)
	}
}

func TestSubstituteKnownTypeVariablesPreservesUnboundVariablesThroughoutTypeTree(t *testing.T) {
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	source := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: "input",
			Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
				{Name: "Value", Type: Type{Kind: TypeList, Item: typePointer(uVariable)}},
			}})},
		}},
		Return: typePointer(Type{Kind: TypeNullable, Item: typePointer(uVariable)}),
	}
	got := substituteKnownTypeVariables(source, nil)
	if got.String() != source.String() {
		t.Fatalf("substitution changed unbound variables: got %s, want %s", got.String(), source.String())
	}
	resolved := substituteKnownTypeVariables(source, map[string]Type{"U": primitive("number")})
	want := "function(input: table<record{Value: list<number>}>) as number?"
	if resolved.String() != want {
		t.Fatalf("resolved = %s, want %s", resolved.String(), want)
	}
}

func TestGenericEvidenceTreatsNeverAsNeutral(t *testing.T) {
	variable:=Type{Kind:TypeVariable,Name:"T"}
	variables:=make(map[string]Type)
	if err:=unifyTypeVariablesDetailed(variable,NeverType(),variables); err!=nil {
		t.Fatalf("binding T to never failed: %v",err)
	}
	if variables["T"].Kind!=TypeNever {
		t.Fatalf("T after never evidence=%s,want never",variables["T"])
	}
	if err:=unifyTypeVariablesDetailed(variable,primitive("number"),variables); err!=nil {
		t.Fatalf("combining never and number evidence failed: %v",err)
	}
	if variables["T"].String()!="number" {
		t.Fatalf("T after concrete evidence=%s,want number",variables["T"])
	}
}

func TestNestedGenericEvidenceTreatsNeverAsNeutral(t *testing.T) {
	variable:=Type{Kind:TypeVariable,Name:"T"}
	pattern:=Type{Kind:TypeList,Item:typePointer(variable)}
	variables:=make(map[string]Type)
	if err:=unifyTypeVariablesDetailed(pattern,Type{Kind:TypeList,Item:typePointer(NeverType())},variables);err!=nil {
		t.Fatalf("list<never> evidence failed: %v",err)
	}
	if err:=unifyTypeVariablesDetailed(pattern,Type{Kind:TypeList,Item:typePointer(primitive("number"))},variables);err!=nil {
		t.Fatalf("combining list evidence failed: %v",err)
	}
	if variables["T"].String()!="number" {
		t.Fatalf("T after nested evidence=%s,want number",variables["T"])
	}
}

func TestGenericEvidenceMergesBottomInsideNestedCallableAndRecordTypes(t *testing.T) {
	number:=primitive("number")
	makeCallback:=func(result Type) Type {
		return Type{Kind:TypeFunction,
			Parameters:[]FunctionTypeParameter{{Name:"value",Type:number}},
			Return:typePointer(result),
		}
	}
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:Type{Kind:TypeList,Item:typePointer(NeverType())}},
		{Name:"lookup",Type:makeCallback(NeverType())},
	}}
	right:=Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"items",Type:Type{Kind:TypeList,Item:typePointer(number)}},
		{Name:"lookup",Type:makeCallback(number)},
	}}
	merged,ok:=mergeGenericConstraintTypes(left,right)
	if !ok { t.Fatal("bottom nested evidence should be compatible with concrete evidence") }
	items,exists:=findTypeField(merged.Fields,"items")
	if !exists || items.Type.String()!="list<number>" {
		t.Fatalf("merged items=%v,want list<number>",items.Type)
	}
	lookup,exists:=findTypeField(merged.Fields,"lookup")
	if !exists || lookup.Type.Return==nil || lookup.Type.Return.String()!="number" {
		t.Fatalf("merged callback=%v,want callback returning number",lookup.Type)
	}
}

func TestGenericConstraintSolverKeepsNeverWithinUpperBound(t *testing.T) {
	constraints:=NewGenericConstraintSet()
	if err:=constraints.AddLowerBoundAt("T",NeverType(),"unreachable.branch");err!=nil { t.Fatal(err) }
	if err:=constraints.AddUpperBoundAt("T",primitive("number"),"number.contract");err!=nil { t.Fatal(err) }
	solved,err:=constraints.Solve()
	if err!=nil { t.Fatalf("never should satisfy every upper bound: %v",err) }
	if solved["T"].Kind!=TypeNever {
		t.Fatalf("solved T=%s,want never",solved["T"])
	}
}


func TestUnifyTypeVariablesInfersOptionalRecordFieldWhenPresent(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: variable, Optional: true},
	}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
	}}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("optional field evidence should unify: %v", err)
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
}

func TestUnifyTypeVariablesAllowsAbsentOptionalRecordFieldWithoutInventingEvidence(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: variable, Optional: true},
	}}
	actual := Type{Kind: TypeRecord}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("absent optional field should not make the record incompatible: %v", err)
	}
	if _, exists := variables["T"]; exists {
		t.Fatalf("absent optional field must not invent a binding: %#v", variables)
	}
	if got := substituteTypeVariables(variable, variables).String(); got != "unknown" {
		t.Fatalf("unresolved optional field type = %s, want unknown", got)
	}
}

func TestUnifyTypeVariablesRejectsOptionalActualForRequiredGenericRecordField(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: variable},
	}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number"), Optional: true},
	}}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err == nil {
		t.Fatal("optional actual field cannot satisfy a required generic field")
	}
	if _, exists := variables["T"]; exists {
		t.Fatalf("failed optionality check leaked generic evidence: %#v", variables)
	}
}


func TestUnifyTypeVariablesInfersNestedListFromOptionalRecordField(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	listOfT := Type{Kind: TypeList, Item: typePointer(variable)}
	pattern := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "Values", Type: listOfT, Optional: true},
	}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Values", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "Extra", Type: primitive("text")},
	}}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("nested optional list field should unify: %v", err)
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("nested optional field inferred T = %s, want number", got)
	}
}

func TestUnifyTypeVariablesRejectsConflictingEvidenceAcrossNestedRecordFields(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "First", Type: Type{Kind: TypeList, Item: typePointer(variable)}},
		{Name: "Second", Type: Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "Value", Type: variable},
		}}},
	}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "First", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "Second", Type: Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "Value", Type: primitive("text")},
		}}},
	}}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err == nil {
		t.Fatal("nested number/text evidence for T must conflict")
	}
	if len(variables) != 0 {
		t.Fatalf("nested conflict leaked partial generic substitutions: %#v", variables)
	}
}


func TestInferTypeArgumentsMergesEvidenceAcrossParametersAtomically(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	number := primitive("number")
	textType := primitive("text")
	substitution, err := InferTypeArguments(
		[]Type{variable, Type{Kind: TypeList, Item: typePointer(variable)}},
		[]Type{number, Type{Kind: TypeList, Item: typePointer(number)}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := substitution["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
	if _, err := InferTypeArguments([]Type{variable, variable}, []Type{number, textType}); err == nil {
		t.Fatal("conflicting argument evidence unexpectedly succeeded")
	}
}
