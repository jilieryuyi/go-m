package semantic

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func genericTransformSignature() Type {
	t := Type{Kind: TypeVariable, Name: "T"}
	u := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(t)}
	listU := Type{Kind: TypeList, Item: typePointer(u)}
	mapper := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: t}},
		Return: typePointer(u),
	}
	return Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "values", Type: listT},
			{Name: "mapper", Type: mapper},
		},
		Return: typePointer(listU),
	}
}

func TestInferTypesGenericInvocationBindsNamedArgumentsOutOfOrder(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform(mapper = (item) => "mapped", values = {1, 2})`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-named-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
		t.Fatalf("named generic invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("named generic invocation diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInvocationWithBoundCallbackValue(t *testing.T) {
	program, diagnostics := parser.Parse(`let mapper = (item as number) => "mapped" in Transform({1, 2}, mapper)`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-bound-callback-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
		t.Fatalf("bound callback invocation type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("bound callback invocation diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInstantiationDoesNotMutateRegisteredSignature(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item) => "mapped")`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-isolation-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	for run := 0; run < 2; run++ {
		inferred := InferTypes(program, ResolveWithRegistry(program, registry))
		if got := inferred.Types[program.Expression]; got.String() != "list<text>" {
			t.Fatalf("run %d result = %s; diagnostics=%#v", run, got.String(), inferred.Diagnostics)
		}
		if len(inferred.Diagnostics) != 0 {
			t.Fatalf("run %d diagnostics = %#v", run, inferred.Diagnostics)
		}
	}
	if signature.String() != "function(values: list<T>, mapper: function(item: T) as U) as list<U>" {
		t.Fatalf("inference mutated caller-owned signature: %s", signature.String())
	}
}


func TestInferTypesGenericInvocationInfersCallbackResultFromContextualParameter(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item) => item + 1)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-contextual-callback-result-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got := inferred.Types[program.Expression]; got.String() != "list<number>" {
		t.Fatalf("contextual callback result type = %s; diagnostics=%#v", got.String(), inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("contextual callback diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInvocationRejectsCallbackParameterVarianceMismatch(t *testing.T) {
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item as text) => item)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericTransformSignature()
	registry, err := NewBuiltinRegistry("generic-callback-variance-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("callback accepting text must not satisfy a callback parameterized by number")
	}
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "not assignable to parameter type") ||
			strings.Contains(diagnostic.Message, "callback type") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing callback compatibility diagnostic: %#v", inferred.Diagnostics)
	}
}


func TestInferTypesGenericInvocationInfersNestedRecordCallbackResult(t *testing.T) {
	tValue := Type{Kind: TypeVariable, Name: "T"}
	uValue := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tValue)}
	resultRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Value", Type: uValue}}}
	mapper := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: tValue}},
		Return: typePointer(resultRecord),
	}
	signature := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "values", Type: listT},
			{Name: "mapper", Type: mapper},
		},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(resultRecord)}),
	}
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item) => [Value = item])`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	registry, err := NewBuiltinRegistry("generic-nested-record-callback-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got, want := inferred.Types[program.Expression].String(), "list<record{Value: number}>"; got != want {
		t.Fatalf("nested callback result type = %s, want %s; diagnostics=%#v", got, want, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("nested callback diagnostics = %#v", inferred.Diagnostics)
	}
}


func TestInferTypesGenericInvocationInfersNestedListInsideRecordCallbackResult(t *testing.T) {
	tValue := Type{Kind: TypeVariable, Name: "T"}
	uValue := Type{Kind: TypeVariable, Name: "U"}
	listT := Type{Kind: TypeList, Item: typePointer(tValue)}
	listU := Type{Kind: TypeList, Item: typePointer(uValue)}
	resultRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Values", Type: listU}}}
	mapper := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "item", Type: tValue}},
		Return: typePointer(resultRecord),
	}
	signature := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "values", Type: listT},
			{Name: "mapper", Type: mapper},
		},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(resultRecord)}),
	}
	program, diagnostics := parser.Parse(`Transform({1, 2}, (item) => [Values = {item}])`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	registry, err := NewBuiltinRegistry("generic-nested-list-record-callback-v1", []BuiltinDescriptor{{Name: "Transform", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got, want := inferred.Types[program.Expression].String(), "list<record{Values: list<number>}>"; got != want {
		t.Fatalf("nested list/record callback result type = %s, want %s; diagnostics=%#v", got, want, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("nested list/record callback diagnostics = %#v", inferred.Diagnostics)
	}
}


func genericPairSignature() Type {
	tValue := Type{Kind: TypeVariable, Name: "T"}
	return Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: tValue},
			{Name: "second", Type: tValue},
		},
		Return: typePointer(tValue),
	}
}

func TestInferTypesGenericInvocationMergesEvidenceAcrossArguments(t *testing.T) {
	program, diagnostics := parser.Parse(`Merge(1, 2)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericPairSignature()
	registry, err := NewBuiltinRegistry("generic-pair-evidence-v1", []BuiltinDescriptor{{Name: "Merge", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got, want := inferred.Types[program.Expression].String(), "number"; got != want {
		t.Fatalf("merged generic result = %s, want %s; diagnostics=%#v", got, want, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("unexpected evidence merge diagnostics: %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInvocationReportsConflictingEvidenceSources(t *testing.T) {
	program, diagnostics := parser.Parse(`Merge(1, "two")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericPairSignature()
	registry, err := NewBuiltinRegistry("generic-pair-conflict-v1", []BuiltinDescriptor{{Name: "Merge", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("incompatible evidence for T from first and second must be rejected")
	}
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "conflicts with earlier evidence from parameters first") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing evidence provenance in diagnostic: %#v", inferred.Diagnostics)
	}
	if got, want := signature.String(), "function(first: T, second: T) as T"; got != want {
		t.Fatalf("failed inference mutated registered signature: %s, want %s", got, want)
	}
}


func genericOpenRecordSignature() Type {
	tValue := Type{Kind: TypeVariable, Name: "T"}
	record := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{{Name: "Value", Type: tValue}}}
	return Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "record", Type: record}},
		Return: typePointer(tValue),
	}
}

func TestInferTypesGenericInvocationAcceptsExtraFieldsForOpenRecord(t *testing.T) {
	program, diagnostics := parser.Parse(`ReadValue([Value = 42, Extra = "kept"])`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericOpenRecordSignature()
	registry, err := NewBuiltinRegistry("generic-open-record-v1", []BuiltinDescriptor{{Name: "ReadValue", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if got, want := inferred.Types[program.Expression].String(), "number"; got != want {
		t.Fatalf("open record generic result = %s, want %s; diagnostics=%#v", got, want, inferred.Diagnostics)
	}
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("open record invocation diagnostics = %#v", inferred.Diagnostics)
	}
}

func TestInferTypesGenericInvocationRejectsExtraFieldsForClosedRecord(t *testing.T) {
	program, diagnostics := parser.Parse(`ReadValue([Value = 42, Extra = "kept"])`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	signature := genericOpenRecordSignature()
	record := *signature.Parameters[0].Type
	record.Open = false
	signature.Parameters[0].Type = record
	registry, err := NewBuiltinRegistry("generic-closed-record-v1", []BuiltinDescriptor{{Name: "ReadValue", Signature: &signature}})
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("closed record contract must reject an undeclared extra field")
	}
}
