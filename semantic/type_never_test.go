package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestNeverTypeIsBottomForAssignability(t *testing.T) {
	number:=primitive("number")
	cases:=[]struct{name string; source,target Type; want bool}{
		{"never to number",NeverType(),number,true},
		{"never to any",NeverType(),AnyType(),true},
		{"never to nullable",NeverType(),NullableType(number),true},
		{"number to never",number,NeverType(),false},
		{"any to never",AnyType(),NeverType(),false},
		{"never to never",NeverType(),NeverType(),true},
	}
	for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){
		if got:=IsAssignable(tc.source,tc.target);got!=tc.want {
			t.Fatalf("IsAssignable(%s,%s)=%v,want %v",tc.source,tc.target,got,tc.want)
		}
	})}
}

func TestNeverTypeNullableAndStringCanonicalization(t *testing.T) {
	if got:=NeverType().String();got!="never" { t.Fatalf("NeverType string=%q",got) }
	if got:=NullableType(NeverType()).String();got!="null" { t.Fatalf("nullable never=%s,want null",got) }
	if got:=NullableType(Type{Kind:TypeList,Item:typePointer(NeverType())}).String();got!="list<never>?" {
		t.Fatalf("nullable list<never>=%s",got)
	}
}

func TestNeverTypeIsIdentityForBranchJoin(t *testing.T) {
	number:=primitive("number")
	for _,pair:=range [][2]Type{{NeverType(),number},{number,NeverType()},{NeverType(),NeverType()}} {
		got,ok:=joinNestedBranchTypes(pair[0],pair[1])
		if !ok { t.Fatalf("join(%s,%s) unexpectedly failed",pair[0],pair[1]) }
		want:=number
		if pair[0].Kind==TypeNever && pair[1].Kind==TypeNever { want=NeverType() }
		if got.String()!=want.String() { t.Fatalf("join(%s,%s)=%s,want %s",pair[0],pair[1],got,want) }
	}
	inferencer:=typeInferencer{result:&TypeInference{Types:make(map[ast.Expr]Type)}}
	if got:=inferencer.commonType(NeverType(),number,ast.Span{});got.String()!="number" {
		t.Fatalf("common branch type=%s,want number",got)
	}
	if got:=inferencer.commonType(number,NeverType(),ast.Span{});got.String()!="number" {
		t.Fatalf("reverse common branch type=%s,want number",got)
	}
	if got:=inferencer.commonType(NeverType(),UnknownType(),ast.Span{});got.Kind!=TypeNever {
		t.Fatalf("never/unknown common type=%s,want never",got)
	}
	if got:=inferencer.commonType(UnknownType(),NeverType(),ast.Span{});got.Kind!=TypeNever {
		t.Fatalf("unknown/never common type=%s,want never",got)
	}
}

func TestNeverTypeFlowsThroughContainerJoins(t *testing.T) {
	number:=primitive("number")
	neverList:=Type{Kind:TypeList,Item:typePointer(NeverType())}
	numberList:=Type{Kind:TypeList,Item:typePointer(number)}
	joined,ok:=joinNestedBranchTypes(neverList,numberList)
	if !ok || joined.String()!="list<number>" {
		t.Fatalf("list branch join=%s (ok=%v),want list<number>",joined,ok)
	}
	if !IsAssignable(neverList,numberList) {
		t.Fatal("list<never> should be assignable to list<number>")
	}
	row:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:number}}}
	neverTable:=Type{Kind:TypeTable,Row:typePointer(NeverType())}
	numberTable:=Type{Kind:TypeTable,Row:typePointer(row)}
	joined,ok=joinNestedBranchTypes(neverTable,numberTable)
	if !ok || joined.String()!="table<record{id: number}>" {
		t.Fatalf("table branch join=%s (ok=%v),want table<record{id: number}>",joined,ok)
	}
}

func TestNeverTypeRepresentsProvablyEmptyIntersections(t *testing.T) {
	number,textType:=primitive("number"),primitive("text")
	cases:=[]struct{name string;left,right Type;want string}{
		{"different primitives",number,textType,"never"},
		{"null and primitive",Type{Kind:TypeNull},number,"never"},
		{"primitive and null",number,Type{Kind:TypeNull},"never"},
		{"never is absorbing",NeverType(),number,"never"},
		{"disjoint list elements",Type{Kind:TypeList,Item:typePointer(number)},Type{Kind:TypeList,Item:typePointer(textType)},"list<never>"},
		{"nullable disjoint payloads retain null",NullableType(number),NullableType(textType),"null"},
	}
	for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){
		got,ok:=narrowerFunctionParameterType(tc.left,tc.right)
		if !ok { t.Fatalf("expected representable intersection of %s and %s",tc.left,tc.right) }
		if got.String()!=tc.want { t.Fatalf("intersection=%s,want %s",got,tc.want) }
	})}
}

func TestNeverTypeRemainsDistinctFromUnknownAndAny(t *testing.T) {
	if NeverType().Kind==UnknownType().Kind || NeverType().Kind==AnyType().Kind {
		t.Fatal("never must have a distinct semantic kind")
	}
	if got:=joinNestedBranchTypesMust(t,NeverType(),UnknownType());got.Kind!=TypeNever {
		t.Fatalf("joining never with unknown=%s,want never under the current unknown-preserving rule",got)
	}
	if got:=joinNestedBranchTypesMust(t,NeverType(),AnyType());got.Kind!=TypeAny {
		t.Fatalf("joining never with any=%s,want any",got)
	}
}

func joinNestedBranchTypesMust(t *testing.T,a,b Type) Type {
	t.Helper()
	got,ok:=joinNestedBranchTypes(a,b)
	if !ok { t.Fatalf("join(%s,%s) failed",a,b) }
	return got
}
