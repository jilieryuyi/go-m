package semantic

import "testing"

func TestMergeFunctionTypesPreservesStructuralRecordParameterIntersection(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	leftRecord := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: NullableType(number)},
		{Name: "label", Type: textType, Optional: true},
	}}
	rightRecord := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "id", Type: number, Optional: true},
		{Name: "active", Type: primitive("logical")},
	}}
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: leftRecord}}, Return: typePointer(number)}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: rightRecord}}, Return: typePointer(number)}

	merged := MergeTypes(left, right)
	if merged.Kind != TypeFunction || len(merged.Parameters) != 1 {
		t.Fatalf("MergeTypes() = %s, want one-parameter function", merged.String())
	}
	parameter := merged.Parameters[0].Type
	if parameter.Kind != TypeRecord || !parameter.Open {
		t.Fatalf("parameter intersection = %s, want open record", parameter.String())
	}
	id, ok := findTypeField(parameter.Fields, "id")
	if !ok || id.Type.String() != "number" || id.Optional {
		t.Fatalf("id field = %+v (exists=%v), want required number", id, ok)
	}
	label, ok := findTypeField(parameter.Fields, "label")
	if !ok || !label.Optional {
		t.Fatalf("label field = %+v (exists=%v), want optional", label, ok)
	}
	active, ok := findTypeField(parameter.Fields, "active")
	if !ok || active.Optional {
		t.Fatalf("active field = %+v (exists=%v), want required", active, ok)
	}
}

func TestMergeFunctionTypesPreservesNestedTableRecordParameterIntersection(t *testing.T) {
	number := primitive("number")
	leftRow := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "payload", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "id", Type: NullableType(number)}}}},
	}}
	rightRow := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "payload", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "id", Type: number}}}},
	}}
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{
		Name: "rows", Type: Type{Kind: TypeTable, Row: typePointer(leftRow)},
	}}, Return: typePointer(number)}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{
		Name: "rows", Type: Type{Kind: TypeTable, Row: typePointer(rightRow)},
	}}, Return: typePointer(number)}

	merged := MergeTypes(left, right)
	if merged.Kind != TypeFunction || len(merged.Parameters) != 1 {
		t.Fatalf("MergeTypes() = %s, want one-parameter function", merged.String())
	}
	table := merged.Parameters[0].Type
	if table.Kind != TypeTable || table.Row == nil {
		t.Fatalf("parameter intersection = %s, want table row", table.String())
	}
	payload, ok := findTypeField(table.Row.Fields, "payload")
	if !ok || payload.Type.Kind != TypeRecord {
		t.Fatalf("payload field = %+v (exists=%v), want nested record", payload, ok)
	}
	id, ok := findTypeField(payload.Type.Fields, "id")
	if !ok || id.Type.String() != "number" || id.Optional {
		t.Fatalf("nested id field = %+v (exists=%v), want required number", id, ok)
	}
}

func TestMergeFunctionTypesRepresentsDisjointRecordParameterDomainAsNever(t *testing.T) {
	leftRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "left", Type: primitive("number")}}}
	rightRecord := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "right", Type: primitive("number")}}}
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: leftRecord}}, Return: typePointer(primitive("number"))}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: rightRecord}}, Return: typePointer(primitive("number"))}

	merged := MergeTypes(left, right)
	if merged.Kind != TypeFunction || len(merged.Parameters) != 1 {
		t.Fatalf("MergeTypes() = %s, want function with empty parameter domain", merged.String())
	}
	if got := merged.Parameters[0].Type.Kind; got != TypeNever {
		t.Fatalf("parameter intersection kind = %v, want TypeNever (%s)", got, merged.Parameters[0].Type.String())
	}
}

func TestMergeFunctionTypesKeepsOptionalParameterContract(t *testing.T) {
	number := primitive("number")
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}}, Return: typePointer(number)}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(number)}

	merged := MergeTypes(left, right)
	if merged.Kind != TypeFunction || len(merged.Parameters) != 1 {
		t.Fatalf("MergeTypes() = %s, want function", merged.String())
	}
	if merged.Parameters[0].Optional {
		t.Fatal("common callable contract must not promise omission unless both functions allow it")
	}
}
