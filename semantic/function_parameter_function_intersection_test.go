package semantic

import "testing"

func TestNarrowerFunctionParameterTypeIntersectsCallableValues(t *testing.T) {
	number := primitive("number")
	any := AnyType()
	left := Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"value",Type:number}},
		Return:typePointer(any),
	}
	right := Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"value",Type:any}},
		Return:typePointer(number),
	}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("expected callable intersection") }
	if got.Kind!=TypeFunction || len(got.Parameters)!=1 { t.Fatalf("unexpected callable result: %s",got.String()) }
	if got.Parameters[0].Type.String()!="any" { t.Fatalf("parameter = %s, want any",got.Parameters[0].Type.String()) }
	if got.Return==nil || got.Return.String()!="number" { t.Fatalf("return = %v, want number",got.Return) }
	if !IsAssignable(got,left) || !IsAssignable(got,right) {
		t.Fatalf("intersection %s must be assignable to both operands",got.String())
	}
}

func TestNarrowerFunctionParameterTypeCallableOptionalDomain(t *testing.T) {
	number:=primitive("number")
	left:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"value",Type:number}},
		Return:typePointer(number),
	}
	right:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"value",Type:number,Optional:true}},
		Return:typePointer(number),
	}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("expected callable intersection") }
	if !got.Parameters[0].Optional { t.Fatal("intersection must accept omission when either contract permits it") }
	if !IsAssignable(got,left) || !IsAssignable(got,right) {
		t.Fatalf("intersection %s must satisfy both callable contracts",got.String())
	}
}

func TestNarrowerFunctionParameterTypeRejectsUnrepresentableCallableParameterUnion(t *testing.T) {
	number,textType:=primitive("number"),primitive("text")
	left:=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:number}},Return:typePointer(number)}
	right:=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:textType}},Return:typePointer(number)}
	if got,ok:=narrowerFunctionParameterType(left,right); ok {
		t.Fatalf("unexpected callable intersection without representable parameter union: %s",got.String())
	}
}

func TestNarrowerFunctionParameterTypeIgnoresFormalParameterNames(t *testing.T) {
	number:=primitive("number")
	left:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"leftName",Type:number}},
		Return:typePointer(number),
	}
	right:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"rightName",Type:number}},
		Return:typePointer(number),
	}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("formal parameter names must not prevent callable intersection") }
	if !IsAssignable(got,left) || !IsAssignable(got,right) {
		t.Fatalf("intersection %s must satisfy both differently named contracts",got.String())
	}
}


func TestNarrowerFunctionParameterTypeHandlesDeepNestedCallableTypes(t *testing.T) {
	const depth = 12000
	left,right:=primitive("number"),primitive("number")
	for i:=0;i<depth;i++ {
		l,r:=left,right
		left=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:l}},Return:typePointer(primitive("number"))}
		right=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:r}},Return:typePointer(primitive("number"))}
	}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("deep nested callable types should intersect") }
	for i:=0;i<depth;i++ {
		if got.Kind!=TypeFunction||len(got.Parameters)!=1 { t.Fatalf("intersection stopped at callable depth %d",i) }
		got=got.Parameters[0].Type
	}
	if got.Kind!=TypePrimitive||got.Name!="number" { t.Fatalf("intersection leaf = %#v, want number",got) }
}

func TestJoinFunctionBranchTypesHandlesDeepNestedCallableTypes(t *testing.T) {
	const depth = 12000
	left,right:=primitive("text"),primitive("text")
	for i:=0;i<depth;i++ {
		l,r:=left,right
		left=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:l}},Return:typePointer(primitive("text"))}
		right=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"value",Type:r}},Return:typePointer(primitive("text"))}
	}
	got,ok:=joinFunctionBranchTypes(left,right)
	if !ok { t.Fatal("deep nested callable types should join") }
	for i:=0;i<depth;i++ {
		if got.Kind!=TypeFunction||len(got.Parameters)!=1 { t.Fatalf("join stopped at callable depth %d",i) }
		got=got.Parameters[0].Type
	}
	if got.Kind!=TypePrimitive||got.Name!="text" { t.Fatalf("join leaf = %#v, want text",got) }
}


func TestNestedTypeCompositionRejectsCyclicInputs(t *testing.T) {
	var leftCycle,rightCycle Type
	leftCycle=Type{Kind:TypeList,Item:&leftCycle}
	rightCycle=Type{Kind:TypeList,Item:&rightCycle}

	if _,ok:=narrowerFunctionParameterType(leftCycle,primitive("number"));ok {
		t.Fatal("meet must reject a recursive input graph")
	}
	if _,ok:=joinNestedBranchTypes(leftCycle,rightCycle);ok {
		t.Fatal("join must reject recursive input graphs")
	}

	functionCycle:=Type{Kind:TypeFunction}
	functionCycle.Return=&functionCycle
	if _,ok:=joinFunctionBranchTypes(functionCycle,functionCycle);ok {
		t.Fatal("function join must reject a recursive return graph")
	}
}

func TestNestedTypeCompositionPreservesSharedAcyclicSubgraphs(t *testing.T) {
	shared:=Type{Kind:TypeList,Item:typePointer(primitive("number"))}
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{
		{Name:"first",Type:Type{Kind:TypeList,Item:&shared}},
		{Name:"second",Type:Type{Kind:TypeList,Item:&shared}},
	}}
	right:=CloneType(left)

	for name,combine:=range map[string]func(Type,Type)(Type,bool){
		"meet":narrowerFunctionParameterType,
		"join":joinNestedBranchTypes,
	} {
		got,ok:=combine(left,right)
		if !ok { t.Fatalf("%s rejected shared acyclic subgraph",name) }
		if got.Kind!=TypeRecord||len(got.Fields)!=2 { t.Fatalf("%s result = %s",name,got.String()) }
		for _,field:=range got.Fields {
			if field.Type.Kind!=TypeList||field.Type.Item==nil||field.Type.Item.Kind!=TypeList {
				t.Fatalf("%s field %s = %s",name,field.Name,field.Type.String())
			}
			if field.Type.Item.Item==nil||field.Type.Item.Item.Kind!=TypePrimitive||field.Type.Item.Item.Name!="number" {
				t.Fatalf("%s field %s lost shared subtree: %s",name,field.Name,field.Type.String())
			}
		}
	}
}
