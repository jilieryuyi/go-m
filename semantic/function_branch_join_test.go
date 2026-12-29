package semantic

import "testing"

func TestJoinFunctionBranchTypesVarianceMatrix(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	any := AnyType()
	tests := []struct {
		name string
		left Type
		right Type
		wantOK bool
		wantParameter string
		wantReturn string
		wantOptional bool
	}{
		{name:"parameter intersection narrows any to number", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:any}}, Return:typePointer(number)}, wantOK:true, wantParameter:"number", wantReturn:"number"},
		{name:"return join widens through any", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(any)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}, wantOK:true, wantParameter:"number", wantReturn:"any"},
		{name:"incompatible parameter domains", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:textType}}, Return:typePointer(number)}, wantOK:false},
		{name:"different named argument contracts", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"left", Type:number}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"right", Type:number}}, Return:typePointer(number)}, wantOK:false},
		{name:"optional retained only when both branches allow omission", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number, Optional:true}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}, wantOK:true, wantParameter:"number", wantReturn:"number"},
		{name:"optional survives when both branches allow omission", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number, Optional:true}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:any, Optional:true}}, Return:typePointer(number)}, wantOK:true, wantParameter:"number", wantReturn:"number", wantOptional:true},
		{name:"arity mismatch", left:Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}, right:Type{Kind:TypeFunction, Return:typePointer(number)}, wantOK:false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := joinFunctionBranchTypes(test.left, test.right)
			if ok != test.wantOK { t.Fatalf("join ok = %v, want %v; result=%s", ok, test.wantOK, got.String()) }
			if !ok { return }
			if len(got.Parameters) != len(test.left.Parameters) { t.Fatalf("parameter count = %d, want %d", len(got.Parameters), len(test.left.Parameters)) }
			if got.Return == nil || got.Return.String() != test.wantReturn { t.Fatalf("return type = %v, want %s", got.Return, test.wantReturn) }
			if len(got.Parameters) > 0 {
				if got.Parameters[0].Type.String() != test.wantParameter { t.Fatalf("parameter type = %s, want %s", got.Parameters[0].Type.String(), test.wantParameter) }
				if got.Parameters[0].Optional != test.wantOptional { t.Fatalf("parameter optional = %v, want %v", got.Parameters[0].Optional, test.wantOptional) }
			}
		})
	}
}

func TestJoinFunctionBranchTypesRecursivelyPreservesNestedNullability(t *testing.T) {
	number := primitive("number")
	left := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:Type{Kind:TypeNullable, Item:typePointer(number)}}}, Return:typePointer(Type{Kind:TypeList, Item:typePointer(number)})}
	right := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(Type{Kind:TypeList, Item:typePointer(Type{Kind:TypeNullable, Item:typePointer(number)})})}
	got, ok := joinFunctionBranchTypes(left, right)
	if !ok { t.Fatal("expected nested nullable function branch join") }
	if got.Parameters[0].Type.String() != "number" { t.Fatalf("parameter intersection = %s, want number", got.Parameters[0].Type.String()) }
	if got.Return == nil || got.Return.String() != "list<number?>" { t.Fatalf("return join = %v, want list<number?>", got.Return) }
}


func TestJoinNestedBranchTypesHandlesDeepLists(t *testing.T) {
	const depth = 20000
	left,right:=primitive("number"),primitive("number")
	for i:=0;i<depth;i++ { l,r:=left,right;left=Type{Kind:TypeList,Item:&l};right=Type{Kind:TypeList,Item:&r} }
	got,ok:=joinNestedBranchTypes(left,right)
	if !ok { t.Fatal("deep list branches should join") }
	for i:=0;i<depth;i++ { if got.Kind!=TypeList||got.Item==nil { t.Fatalf("join stopped at depth %d",i) };got=*got.Item }
	if got.Kind!=TypePrimitive||got.Name!="number" { t.Fatalf("joined leaf = %#v, want number",got) }
}

func TestJoinNestedBranchTypesHandlesDeepRecords(t *testing.T) {
	const depth = 12000
	left,right:=primitive("logical"),primitive("logical")
	for i:=0;i<depth;i++ { l,r:=left,right;left=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:l}}};right=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:r}}} }
	got,ok:=joinNestedBranchTypes(left,right)
	if !ok { t.Fatal("deep record branches should join") }
	for i:=0;i<depth;i++ { if got.Kind!=TypeRecord||len(got.Fields)!=1 { t.Fatalf("join stopped at depth %d",i) };got=got.Fields[0].Type }
	if got.Kind!=TypePrimitive||got.Name!="logical" { t.Fatalf("joined leaf = %#v, want logical",got) }
}

func TestJoinNestedBranchTypesHandlesDeepNullableChains(t *testing.T) {
	const depth = 20000
	left,right:=primitive("text"),primitive("text")
	for i:=0;i<depth;i++ { l,r:=left,right;left=Type{Kind:TypeNullable,Item:&l};right=Type{Kind:TypeNullable,Item:&r} }
	got,ok:=joinNestedBranchTypes(left,right)
	if !ok { t.Fatal("deep nullable branches should join") }
	for i:=0;i<depth;i++ { if got.Kind!=TypeNullable||got.Item==nil { t.Fatalf("join stopped at depth %d",i) };got=*got.Item }
	if got.Kind!=TypePrimitive||got.Name!="text" { t.Fatalf("joined leaf = %#v, want text",got) }
}
