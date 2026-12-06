package semantic

import (
	"errors"
	"reflect"
	"testing"
)

func recursiveGenericRecord(variable string, field Type) Type {
	root := Type{Kind: TypeRecord, Open: true}
	root.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &root}},
		{Name: "value", Type: field},
	}
	return root
}

func TestGenericUnificationSupportsRecursiveRecordGraphs(t *testing.T) {
	pattern := recursiveGenericRecord("T", Type{Kind: TypeVariable, Name: "T"})
	actual := recursiveGenericRecord("", primitive("number"))
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("unify recursive records: %v", err)
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
}

func TestGenericUnificationSupportsRecursiveListGraphs(t *testing.T) {
	pattern := Type{Kind: TypeList}
	actual := Type{Kind: TypeList}
	pattern.Item, actual.Item = &pattern, &actual
	if err := unifyTypeVariablesDetailed(pattern, actual, map[string]Type{}); err != nil {
		t.Fatalf("unify recursive lists: %v", err)
	}
}

func TestGenericUnificationRecursiveRecordOccursCheck(t *testing.T) {
	actual := Type{Kind: TypeRecord, Open: true}
	actual.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actual}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	variables := map[string]Type{"Existing": primitive("text")}
	err := unifyTypeVariablesDetailed(Type{Kind: TypeVariable, Name: "T"}, actual, variables)
	var unificationError *GenericUnificationError
	if !errors.As(err, &unificationError) {
		t.Fatalf("error = %v, want structured occurs-check failure", err)
	}
	if variables["Existing"].String() != "text" || len(variables) != 1 {
		t.Fatalf("failed recursive occurs check mutated bindings: %#v", variables)
	}
}

func TestGenericUnificationRecursiveMismatchIsAtomic(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Open: true}
	actual := Type{Kind: TypeRecord, Open: true}
	pattern.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &pattern}},
		{Name: "value", Type: primitive("number")},
	}
	actual.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actual}},
		{Name: "value", Type: primitive("text")},
	}
	variables := map[string]Type{"Existing": primitive("logical")}
	err := unifyTypeVariablesDetailed(pattern, actual, variables)
	if err == nil { t.Fatal("expected incompatible recursive record field") }
	if variables["Existing"].String() != "logical" || len(variables) != 1 {
		t.Fatalf("failed recursive unification mutated bindings: %#v", variables)
	}
}

func TestGenericUnificationSupportsRecursiveTableGraphs(t *testing.T) {
	patternRow := Type{Kind: TypeRecord, Open: true}
	actualRow := Type{Kind: TypeRecord, Open: true}
	patternRow.Fields = []TypeField{
		{Name: "rows", Type: Type{Kind: TypeTable, Row: &patternRow}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	actualRow.Fields = []TypeField{
		{Name: "rows", Type: Type{Kind: TypeTable, Row: &actualRow}},
		{Name: "value", Type: primitive("logical")},
	}
	pattern := Type{Kind: TypeTable, Row: &patternRow}
	actual := Type{Kind: TypeTable, Row: &actualRow}
	variables := map[string]Type{}
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("unify recursive tables: %v", err)
	}
	if got := variables["T"].String(); got != "logical" { t.Fatalf("T = %s, want logical", got) }
}

func TestGenericUnificationPreservesCallbackResultVarianceOnRecursiveGraphs(t *testing.T) {
	patternResult := Type{Kind: TypeRecord, Open: true}
	actualResult := Type{Kind: TypeRecord, Open: true}
	patternResult.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &patternResult}},
		{Name: "result", Type: Type{Kind: TypeVariable, Name: "R"}},
	}
	actualResult.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actualResult}},
		{Name: "result", Type: primitive("text")},
	}
	patternCallback := Type{Kind: TypeFunction, Return: &patternResult}
	actualCallback := Type{Kind: TypeFunction, Return: &actualResult}
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: patternCallback}}}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "callback", Type: actualCallback}}}
	variables := map[string]Type{}
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("unify recursive callback signature: %v", err)
	}
	if got := variables["R"].String(); got != "text" { t.Fatalf("R = %s, want text", got) }
}

func TestGenericUnificationPreservesRecursiveGraphBindings(t *testing.T) {
	actual := Type{Kind: TypeList}
	actual.Item = &actual
	variables := map[string]Type{}
	if !unifyTypeVariablesInto(Type{Kind: TypeVariable, Name: "T"}, actual, variables) {
		t.Fatal("recursive type should be bindable when it does not contain T")
	}
	bound, ok := variables["T"]
	if !ok || !typeGraphHasCycle(bound) { t.Fatalf("T binding did not preserve recursive graph: %#v", bound) }
	copy := cloneTypeGraph(bound)
	if !typeGraphHasCycle(copy) { t.Fatal("cloning recursive generic binding lost its cycle") }
}

func TestGenericFunctionSignatureCanInferRecursiveArgumentType(t *testing.T) {
	actual := Type{Kind: TypeList}
	actual.Item = &actual
	pattern := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}}
	implementation := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: actual},
	}}
	variables := map[string]Type{}
	if err := unifyTypeVariablesDetailed(pattern, implementation, variables); err != nil {
		t.Fatalf("infer recursive function argument: %v", err)
	}
	bound, ok := variables["T"]
	if !ok || !typeGraphHasCycle(bound) {
		t.Fatalf("T did not retain recursive argument graph: %#v", variables)
	}
}

func TestGenericUnificationTerminatesCyclicVariableAliases(t *testing.T) {
	variables := map[string]Type{
		"A": {Kind: TypeVariable, Name: "B"},
		"B": {Kind: TypeVariable, Name: "A"},
	}
	if !unifyTypeVariablesInto(Type{Kind: TypeVariable, Name: "T"}, Type{Kind: TypeVariable, Name: "A"}, variables) {
		t.Fatal("cyclic alias evidence should remain symbolic rather than recurse")
	}
	if got := variables["T"].Kind; got != TypeVariable {
		t.Fatalf("T kind = %v, want symbolic type variable", got)
	}
}


func TestGenericUnificationHandlesDeepNestedEvidence(t *testing.T) {
	const depth = 20000
	pattern := Type{Kind: TypeVariable, Name: "T"}
	actual := primitive("number")
	for index := 0; index < depth; index++ {
		patternChild := pattern
		actualChild := actual
		pattern = Type{Kind: TypeList, Item: &patternChild}
		actual = Type{Kind: TypeList, Item: &actualChild}
	}
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("deep generic unification failed: %v", err)
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
}

func TestCovariantGenericUnificationHandlesDeepCallbackResults(t *testing.T) {
	const depth = 20000
	pattern := Type{Kind: TypeVariable, Name: "R"}
	actual := primitive("text")
	for index := 0; index < depth; index++ {
		patternChild := pattern
		actualChild := actual
		pattern = Type{Kind: TypeList, Item: &patternChild}
		actual = Type{Kind: TypeList, Item: &actualChild}
	}
	variables := make(map[string]Type)
	if !unifyCovariantTypeVariables(pattern, actual, variables) {
		t.Fatal("deep covariant callback result should unify")
	}
	if got := variables["R"].String(); got != "text" {
		t.Fatalf("R = %s, want text", got)
	}
}


func TestKnownGenericSubstitutionHandlesDeepNestedTypes(t *testing.T) {
	const depth = 20000
	value := primitive("number")
	for index := 0; index < depth; index++ {
		child := value
		value = Type{Kind: TypeList, Item: &child}
	}
	resolved := substituteKnownTypeVariables(value, nil)
	if !TypesEqual(value, resolved) {
		t.Fatal("deep known-type substitution changed the type")
	}
}


func TestGenericVariableCollectionHandlesDeepTypes(t *testing.T) {
	const depth = 20000
	typ := Type{Kind: TypeVariable, Name: "T"}
	for i := 0; i < depth; i++ {
		child := typ
		typ = Type{Kind: TypeList, Item: &child}
	}
	names := genericTypeVariableNames(typ)
	if len(names) != 1 || names[0] != "T" {
		t.Fatalf("generic variable names = %v, want [T]", names)
	}
}

func TestGenericMismatchPathHandlesDeepTypes(t *testing.T) {
	const depth = 20000
	left, right := primitive("number"), primitive("text")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeList, Item: &l}
		right = Type{Kind: TypeList, Item: &r}
	}
	path := genericUnificationTypeMismatchPath(left, right, "type")
	want := "type"
	for i := 0; i < depth; i++ { want += ".item" }
	if path != want {
		t.Fatalf("mismatch path length = %d, want %d", len(path), len(want))
	}
}

func TestGenericCallbackEvidenceCollectionSkipsParameterDomains(t *testing.T) {
	callback := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: Type{Kind: TypeVariable, Name: "P"}}},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "R"})}),
	}
	names := genericCallbackEvidenceVariableNames(callback)
	if len(names) != 1 || names[0] != "R" {
		t.Fatalf("callback evidence variables = %v, want [R]", names)
	}
}


func TestGenericConstraintMismatchPathHandlesDeepTypes(t *testing.T) {
	const depth = 20000
	left, right := primitive("number"), primitive("text")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeList, Item: &l}
		right = Type{Kind: TypeList, Item: &r}
	}
	path := genericConstraintMismatchPath(left, right)
	want := ""
	for i := 0; i < depth; i++ {
		if want != "" { want += "." }
		want += "item"
	}
	if path != want {
		t.Fatalf("constraint mismatch path length = %d, want %d", len(path), len(want))
	}
}


func TestGenericConstraintEvidenceCompatibilityHandlesDeepTypes(t *testing.T) {
	const depth = 20000
	left, right := primitive("number"), primitive("number")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeList, Item: &l}
		right = Type{Kind: TypeList, Item: &r}
	}
	if !genericConstraintEvidenceCompatible(left, right) {
		t.Fatal("deep equivalent evidence should be compatible")
	}
	right.Item = typePointer(primitive("text"))
	if genericConstraintEvidenceCompatible(left, right) {
		t.Fatal("deep incompatible evidence should be rejected")
	}
}

func TestGenericConstraintEvidenceCompatibilityPreservesNullableNormalization(t *testing.T) {
	nullableAny := Type{Kind: TypeNullable, Item: typePointer(AnyType())}
	if !genericConstraintEvidenceCompatible(nullableAny, primitive("number")) {
		t.Fatal("nullable any should normalize to permissive any evidence")
	}
	nullableUnknown := Type{Kind: TypeNullable}
	if !genericConstraintEvidenceCompatible(nullableUnknown, primitive("number")) {
		t.Fatal("nullable without payload should normalize to unknown evidence")
	}
}


func TestGenericConstraintEvidenceMergeHandlesDeepLists(t *testing.T) {
	const depth = 20000
	left, right := primitive("number"), primitive("number")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeList, Item: &l}
		right = Type{Kind: TypeList, Item: &r}
	}
	merged, ok := mergeGenericConstraintTypes(left, right)
	if !ok { t.Fatal("deep compatible list evidence should merge") }
	for i := 0; i < depth; i++ {
		if merged.Kind != TypeList || merged.Item == nil { t.Fatalf("merged list ended at depth %d", i) }
		merged = *merged.Item
	}
	if merged.Kind != TypePrimitive || merged.Name != "number" {
		t.Fatalf("deep merged leaf = %#v, want number", merged)
	}
}

func TestGenericConstraintEvidenceMergeHandlesDeepNullableChains(t *testing.T) {
	const depth = 20000
	left := primitive("number")
	for i := 0; i < depth; i++ {
		child := left
		left = Type{Kind: TypeNullable, Item: &child}
	}
	merged, ok := mergeGenericConstraintTypes(left, primitive("number"))
	if !ok { t.Fatal("deep nullable evidence should merge") }
	if merged.Kind != TypeNullable || merged.Item == nil || merged.Item.Kind != TypePrimitive || merged.Item.Name != "number" {
		t.Fatalf("normalized nullable merge = %#v, want nullable number", merged)
	}
}

func TestGenericConstraintEvidenceMergePreservesRecordShape(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}},
		{Name: "left", Type: primitive("text")},
	}}
	right := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "right", Type: primitive("logical")},
		{Name: "shared", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}, Optional: true},
	}}
	merged, ok := mergeGenericConstraintTypes(left, right)
	if !ok { t.Fatal("compatible record evidence should merge") }
	if !merged.Open || len(merged.Fields) != 3 { t.Fatalf("merged record shape = %#v", merged) }
	for _, field := range merged.Fields {
		switch field.Name {
		case "left", "right":
			if !field.Optional { t.Fatalf("field %q should be optional", field.Name) }
		case "shared":
			if !field.Optional || field.Type.Kind != TypeList { t.Fatalf("shared field = %#v", field) }
		}
	}
}


func TestGenericVariableCollectionPreservesDepthFirstOrder(t *testing.T) {
	item := Type{Kind: TypeVariable, Name: "item"}
	row := Type{Kind: TypeVariable, Name: "row"}
	returned := Type{Kind: TypeVariable, Name: "return"}
	field := Type{Kind: TypeVariable, Name: "field"}
	parameter := Type{Kind: TypeVariable, Name: "parameter"}
	root := Type{Kind: TypeRecord, Item: &item, Row: &row, Return: &returned,
		Fields: []TypeField{{Name: "f", Type: field}},
		Parameters: []FunctionTypeParameter{{Name: "p", Type: parameter}},
	}
	got := genericTypeVariableNames(root)
	want := []string{"item", "row", "return", "field", "parameter"}
	if !reflect.DeepEqual(got, want) { t.Fatalf("variable order = %v, want %v", got, want) }
}

func TestGenericCallbackEvidenceCollectionPreservesResultOrder(t *testing.T) {
	item := Type{Kind: TypeVariable, Name: "item"}
	row := Type{Kind: TypeVariable, Name: "row"}
	nestedReturn := Type{Kind: TypeVariable, Name: "return"}
	field := Type{Kind: TypeVariable, Name: "field"}
	parameter := Type{Kind: TypeVariable, Name: "parameter"}
	result := Type{Kind: TypeRecord, Item: &item, Row: &row, Return: &nestedReturn,
		Fields: []TypeField{{Name: "f", Type: field}},
		Parameters: []FunctionTypeParameter{{Name: "p", Type: parameter}},
	}
	callback := Type{Kind: TypeFunction, Return: &result}
	got := genericCallbackEvidenceVariableNames(callback)
	want := []string{"item", "row", "return", "field"}
	if !reflect.DeepEqual(got, want) { t.Fatalf("callback evidence order = %v, want %v", got, want) }
}
