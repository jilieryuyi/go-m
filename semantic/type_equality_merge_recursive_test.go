package semantic

import "testing"

func TestTypesEqualIgnoresRecordFieldOrder(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name:"a", Type:primitive("number")}, {Name:"b", Type:primitive("text")}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{{Name:"b", Type:primitive("text")}, {Name:"a", Type:primitive("number")}}}
	if !TypesEqual(left, right) { t.Fatal("record field order must not affect structural equality") }
}

func TestTypesEqualIgnoresFunctionParameterNames(t *testing.T) {
	left := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"x", Type:primitive("number")}}, Return:typePointer(primitive("text"))}
	right := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:primitive("number")}}, Return:typePointer(primitive("text"))}
	if !TypesEqual(left, right) { t.Fatal("formal parameter names must not affect function type identity") }
}

func TestTypesEqualHandlesRecursiveGraphs(t *testing.T) {
	left := Type{Kind:TypeList}
	right := Type{Kind:TypeList}
	left.Item, right.Item = &left, &right
	if !TypesEqual(left, right) { t.Fatal("equivalent recursive list graphs should be equal") }
	right.Name = "different"
	if TypesEqual(left, right) { t.Fatal("different recursive graph metadata must not compare equal") }
}

func TestMergeTypesPreservesEqualRecursiveGraph(t *testing.T) {
	left := Type{Kind:TypeList}
	right := Type{Kind:TypeList}
	left.Item, right.Item = &left, &right
	merged := MergeTypes(left, right)
	if merged.Kind != TypeList || merged.Item == nil || merged.Item.Item != merged.Item {
		t.Fatal("merge should preserve an equivalent recursive graph")
	}
	if merged.Item == left.Item { t.Fatal("merge must detach the result from source graph") }
}

func TestMergeTypesWidensDifferentRecursiveGraphs(t *testing.T) {
	left := Type{Kind:TypeList}
	right := Type{Kind:TypeList, Name:"different"}
	left.Item, right.Item = &left, &right
	merged := MergeTypes(left, right)
	if merged.Kind != TypeAny { t.Fatalf("different recursive graphs should widen conservatively, got %s", merged.String()) }
}

func TestTypesEqualHandlesRecursiveRecordGraphs(t *testing.T) {
	left := Type{Kind:TypeRecord}
	right := Type{Kind:TypeRecord}
	left.Fields = []TypeField{{Name:"next", Type:Type{Kind:TypeList, Item:&left}}}
	right.Fields = []TypeField{{Name:"next", Type:Type{Kind:TypeList, Item:&right}}}
	if !TypesEqual(left, right) { t.Fatal("equivalent recursive records should be equal") }
	right.Open = true
	if TypesEqual(left, right) { t.Fatal("record openness must remain significant") }
}

func TestTypesEqualHandlesRecursiveFunctionParameterTypes(t *testing.T) {
	left := Type{Kind:TypeFunction}
	right := Type{Kind:TypeFunction}
	left.Parameters = []FunctionTypeParameter{{Name:"x", Type:Type{Kind:TypeList, Item:&left}}}
	right.Parameters = []FunctionTypeParameter{{Name:"y", Type:Type{Kind:TypeList, Item:&right}}}
	if !TypesEqual(left, right) { t.Fatal("equivalent recursive function parameter types should be equal") }
}
