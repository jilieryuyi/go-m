package semantic

import "testing"

func TestNarrowerFunctionParameterTypePreservesGenericVariableIdentity(t *testing.T) {
	variableT := Type{Kind:TypeVariable,Name:"T"}
	variableU := Type{Kind:TypeVariable,Name:"U"}
	tests:=[]struct{name string; left,right Type; want string; ok bool}{
		{name:"same variable",left:variableT,right:variableT,want:"T",ok:true},
		{name:"variable with any",left:variableT,right:AnyType(),want:"T",ok:true},
		{name:"any with variable",left:AnyType(),right:variableT,want:"T",ok:true},
		{name:"different variables",left:variableT,right:variableU,ok:false},
		{name:"variable with concrete primitive",left:variableT,right:primitive("number"),ok:false},
		{name:"same variable in list",left:Type{Kind:TypeList,Item:typePointer(variableT)},right:Type{Kind:TypeList,Item:typePointer(variableT)},want:"list<T>",ok:true},
		{name:"different variables in nullable list",left:Type{Kind:TypeList,Item:typePointer(NullableType(variableT))},right:Type{Kind:TypeList,Item:typePointer(NullableType(variableU))},ok:false},
	}
	for _,test:=range tests { t.Run(test.name,func(t *testing.T){
		got,ok:=narrowerFunctionParameterType(test.left,test.right)
		if ok!=test.ok { t.Fatalf("intersection ok=%v, want %v (got %s)",ok,test.ok,got.String()) }
		if ok && got.String()!=test.want { t.Fatalf("intersection=%s, want %s",got.String(),test.want) }
	})}
}

func TestNarrowerFunctionParameterTypeIntersectionLawsForRepresentableTypes(t *testing.T) {
	number:=primitive("number")
	textType:=primitive("text")
	types:=[]Type{
		NeverType(),AnyType(),number,textType,Type{Kind:TypeNull},NullableType(number),
		Type{Kind:TypeList,Item:typePointer(number)},
		Type{Kind:TypeList,Item:typePointer(NullableType(number))},
		Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:number}}},
	}
	for i,left:=range types {
		self,ok:=narrowerFunctionParameterType(left,left)
		if !ok || self.String()!=left.String() {
			t.Errorf("idempotence failed for %s: got %s (ok=%v)",left.String(),self.String(),ok)
		}
		for j,right:=range types {
			forward,forwardOK:=narrowerFunctionParameterType(left,right)
			reverse,reverseOK:=narrowerFunctionParameterType(right,left)
			if forwardOK!=reverseOK { t.Errorf("symmetry existence failed for [%d,%d]: %s vs %s",i,j,left.String(),right.String()); continue }
			if !forwardOK { continue }
			if !IsAssignable(forward,left) || !IsAssignable(forward,right) {
				t.Errorf("intersection %s is not below both %s and %s",forward.String(),left.String(),right.String())
			}
			if !IsAssignable(reverse,left) || !IsAssignable(reverse,right) {
				t.Errorf("reverse intersection %s is not below both %s and %s",reverse.String(),left.String(),right.String())
			}
		}
	}
}
