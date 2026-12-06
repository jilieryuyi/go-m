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

func TestNeverTypeFlowsThroughFunctionVariance(t *testing.T) {
	number:=primitive("number")
	neverResult:=Type{Kind:TypeFunction,Return:typePointer(NeverType())}
	numberResult:=Type{Kind:TypeFunction,Return:typePointer(number)}
	if !IsAssignable(neverResult,numberResult) {
		t.Fatal("function returning never must satisfy a function returning number")
	}
	if IsAssignable(numberResult,neverResult) {
		t.Fatal("function returning number must not satisfy a function returning never")
	}

	acceptsNumber:=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"x",Type:number}},Return:typePointer(number)}
	acceptsNever:=Type{Kind:TypeFunction,Parameters:[]FunctionTypeParameter{{Name:"x",Type:NeverType()}},Return:typePointer(number)}
	if !IsAssignable(acceptsNumber,acceptsNever) {
		t.Fatal("function accepting number must satisfy a contract whose argument domain is never")
	}
	if IsAssignable(acceptsNever,acceptsNumber) {
		t.Fatal("function accepting only never must not satisfy a contract accepting number")
	}
}

func TestNeverTypeFlowsThroughRecordAndTableAssignability(t *testing.T) {
	number:=primitive("number")
	sourceRecord:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:NeverType()}}}
	targetRecord:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:number}}}
	if !IsAssignable(sourceRecord,targetRecord) {
		t.Fatal("record with never-valued required field must be assignable through bottom covariance")
	}
	if IsAssignable(targetRecord,sourceRecord) {
		t.Fatal("record with number field must not be assignable to record requiring never")
	}

	sourceTable:=Type{Kind:TypeTable,Row:typePointer(NeverType())}
	targetTable:=Type{Kind:TypeTable,Row:typePointer(targetRecord)}
	if !IsAssignable(sourceTable,targetTable) {
		t.Fatal("table<never> must be assignable to a table with a concrete row type")
	}
	if IsAssignable(targetTable,sourceTable) {
		t.Fatal("table with concrete row must not be assignable to table<never>")
	}
}

func TestNeverTypeCallableIntersectionUsesVariance(t *testing.T) {
	number:=primitive("number")
	left:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"x",Type:number}},
		Return:typePointer(NeverType()),
	}
	right:=Type{Kind:TypeFunction,
		Parameters:[]FunctionTypeParameter{{Name:"x",Type:NeverType()}},
		Return:typePointer(number),
	}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("expected representable callable intersection") }
	if got.Return==nil || got.Return.Kind!=TypeNever {
		t.Fatalf("intersection return=%v,want never",got.Return)
	}
	if !IsAssignable(got,left) || !IsAssignable(got,right) {
		t.Fatalf("callable intersection %s must satisfy both operands",got.String())
	}
}

func TestNeverTypeIsIdentityForTypeEvidenceMerging(t *testing.T) {
	number:=primitive("number")
	cases:=[]struct{name string;left,right,want Type}{
		{"never then number",NeverType(),number,number},
		{"number then never",number,NeverType(),number},
		{"never lists",Type{Kind:TypeList,Item:typePointer(NeverType())},Type{Kind:TypeList,Item:typePointer(number)},Type{Kind:TypeList,Item:typePointer(number)}},
		{"never table rows",Type{Kind:TypeTable,Row:typePointer(NeverType())},Type{Kind:TypeTable,Row:typePointer(Type{Kind:TypeRecord})},Type{Kind:TypeTable,Row:typePointer(Type{Kind:TypeRecord})}},
	}
	for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){
		got:=MergeTypes(tc.left,tc.right)
		if got.String()!=tc.want.String() {
			t.Fatalf("MergeTypes(%s,%s)=%s,want %s",tc.left,tc.right,got,tc.want)
		}
	})}
}


func TestGenericConstraintEvidenceMergesNeutralTypesRecursively(t *testing.T) {
	number := primitive("number")
	unknown := UnknownType()
	never := NeverType()
	tests := []struct {
		name string
		left, right Type
		want string
	}{
		{
			name: "unknown list item",
			left: Type{Kind: TypeList, Item: typePointer(unknown)},
			right: Type{Kind: TypeList, Item: typePointer(number)},
			want: "list<number>",
		},
		{
			name: "never list item",
			left: Type{Kind: TypeList, Item: typePointer(never)},
			right: Type{Kind: TypeList, Item: typePointer(number)},
			want: "list<number>",
		},
		{
			name: "unknown record field",
			left: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: unknown}}},
			right: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: number}}},
			want: "record{value: number}",
		},
		{
			name: "never table row field",
			left: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: never}}})},
			right: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: number}}})},
			want: "table<record{value: number}>",
		},
		{
			name: "unknown callback result",
			left: Type{Kind: TypeFunction, Return: typePointer(Type{Kind: TypeList, Item: typePointer(unknown)})},
			right: Type{Kind: TypeFunction, Return: typePointer(Type{Kind: TypeList, Item: typePointer(number)})},
			want: "function() as list<number>",
		},
		{
			name: "nil nullable payload is neutral",
			left: Type{Kind: TypeNullable},
			right: number,
			want: "number",
		},
		{
			name: "nullable and non-nullable evidence",
			left: NullableType(number),
			right: number,
			want: "number?",
		},
		{
			name: "null and concrete evidence",
			left: Type{Kind: TypeNull},
			right: number,
			want: "number?",
		},
		{
			name: "nullable and null evidence",
			left: NullableType(number),
			right: Type{Kind: TypeNull},
			want: "number?",
		},
		{
			name: "nil nullable nested payload is neutral",
			left: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeNullable})},
			right: Type{Kind: TypeList, Item: typePointer(number)},
			want: "list<number>",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := mergeGenericConstraintTypes(test.left, test.right)
			if !ok {
				t.Fatalf("mergeGenericConstraintTypes(%s, %s) rejected compatible evidence", test.left, test.right)
			}
			if got.String() != test.want {
				t.Fatalf("merged evidence = %s, want %s", got, test.want)
			}
		})
	}
}

func TestGenericConstraintEvidenceStillRejectsNestedConcreteConflicts(t *testing.T) {
	left := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	right := Type{Kind: TypeList, Item: typePointer(primitive("text"))}
	if _, ok := mergeGenericConstraintTypes(left, right); ok {
		t.Fatal("nested concrete list conflict was accepted")
	}
}


func TestGenericRecordEvidenceMergeIsCanonicalAndOrderIndependent(t *testing.T) {
	record := func(fields ...TypeField) Type {
		return Type{Kind: TypeRecord, Fields: fields}
	}
	a := record(TypeField{Name: "z", Type: primitive("number")})
	b := record(TypeField{Name: "a", Type: primitive("text")})
	c := record(TypeField{Name: "m", Type: primitive("logical")})

	merge := func(left, right Type) Type {
		t.Helper()
		got, ok := mergeGenericConstraintTypes(left, right)
		if !ok {
			t.Fatalf("mergeGenericConstraintTypes(%s, %s) unexpectedly conflicted", left, right)
		}
		return got
	}

	ab, ba := merge(a, b), merge(b, a)
	if ab.String() != ba.String() {
		t.Fatalf("record evidence merge is not commutative: a+b=%s, b+a=%s", ab, ba)
	}
	if got := merge(a, a).String(); got != a.String() {
		t.Fatalf("record evidence merge is not idempotent: a+a=%s, want %s", got, a)
	}

	leftAssociated := merge(merge(a, b), c)
	rightAssociated := merge(a, merge(b, c))
	if leftAssociated.String() != rightAssociated.String() {
		t.Fatalf("record evidence merge is not associative: (a+b)+c=%s, a+(b+c)=%s", leftAssociated, rightAssociated)
	}

	if len(leftAssociated.Fields) != 3 {
		t.Fatalf("merged record has %d fields, want 3", len(leftAssociated.Fields))
	}
	for index, name := range []string{"a", "m", "z"} {
		field := leftAssociated.Fields[index]
		if field.Name != name {
			t.Fatalf("field[%d]=%q, want canonical field %q", index, field.Name, name)
		}
		if !field.Optional {
			t.Errorf("field %q should be optional because it is absent from some evidence", name)
		}
	}
	if !leftAssociated.Open {
		t.Fatal("merged record should be open after combining disjoint closed shapes")
	}
}

func TestGenericRecordEvidenceMergeCanonicalizesNestedStructures(t *testing.T) {
	record := func(name string, typ Type) Type {
		return Type{Kind: TypeRecord, Fields: []TypeField{{Name: name, Type: typ}}}
	}
	list := func(item Type) Type {
		return Type{Kind: TypeList, Item: typePointer(item)}
	}
	left := list(record("z", primitive("number")))
	right := list(record("a", primitive("text")))

	forward, ok := mergeGenericConstraintTypes(left, right)
	if !ok {
		t.Fatal("nested record evidence unexpectedly conflicted")
	}
	reverse, ok := mergeGenericConstraintTypes(right, left)
	if !ok {
		t.Fatal("reverse nested record evidence unexpectedly conflicted")
	}
	if forward.String() != reverse.String() {
		t.Fatalf("nested merge depends on evidence order: %s vs %s", forward, reverse)
	}
}


func TestGenericFunctionEvidenceMergeIsCanonicalAndOrderIndependent(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	unknown := UnknownType()
	function := func(parameterName string, parameter Type, optional bool, result Type) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{
				Name: parameterName, Type: parameter, Optional: optional,
			}},
			Return: typePointer(result),
		}
	}
	left := function("leftValue", AnyType(), true, Type{Kind: TypeList, Item: typePointer(unknown)})
	right := function("rightValue", number, false, Type{Kind: TypeList, Item: typePointer(number)})

	merge := func(a, b Type) Type {
		t.Helper()
		got, ok := mergeGenericConstraintTypes(a, b)
		if !ok {
			t.Fatalf("mergeGenericConstraintTypes(%s, %s) unexpectedly conflicted", a, b)
		}
		return got
	}
	forward, reverse := merge(left, right), merge(right, left)
	if forward.String() != reverse.String() {
		t.Fatalf("function evidence merge is not commutative: %s vs %s", forward, reverse)
	}
	if got := merge(left, left).String(); got != left.String() {
		t.Fatalf("function evidence merge is not idempotent: %s, want %s", got, left)
	}
	if len(forward.Parameters) != 1 {
		t.Fatalf("merged function has %d parameters, want 1", len(forward.Parameters))
	}
	parameter := forward.Parameters[0]
	if parameter.Type.String() != number.String() {
		t.Fatalf("merged parameter type=%s, want number", parameter.Type)
	}
	if parameter.Name != "" {
		t.Fatalf("different parameter names should canonicalize to empty, got %q", parameter.Name)
	}
	if parameter.Optional {
		t.Fatal("parameter should be required when either evidence requires it")
	}
	if forward.Return == nil || forward.Return.String() != "list<number>" {
		t.Fatalf("merged callback result=%v, want list<number>", forward.Return)
	}

	// Concrete return conflicts must be rejected rather than widened to any.
	conflicting := function("x", AnyType(), true, textType)
	if _, ok := mergeGenericConstraintTypes(left, conflicting); ok {
		t.Fatal("function evidence with incompatible concrete return types was accepted")
	}
}


func TestGenericTableEvidenceMergeIsCanonicalAndOrderIndependent(t *testing.T) {
	record := func(fields ...TypeField) Type {
		return Type{Kind: TypeRecord, Fields: fields}
	}
	table := func(row Type) Type {
		return Type{Kind: TypeTable, Row: typePointer(row)}
	}
	a := table(record(TypeField{Name: "z", Type: primitive("number")}))
	b := table(record(TypeField{Name: "a", Type: primitive("text")}))
	c := table(record(TypeField{Name: "m", Type: primitive("logical")}))

	merge := func(left, right Type) Type {
		t.Helper()
		got, ok := mergeGenericConstraintTypes(left, right)
		if !ok {
			t.Fatalf("mergeGenericConstraintTypes(%s, %s) unexpectedly conflicted", left, right)
		}
		return got
	}
	ab, ba := merge(a, b), merge(b, a)
	if ab.String() != ba.String() {
		t.Fatalf("table evidence merge is not commutative: %s vs %s", ab, ba)
	}
	if got := merge(a, a).String(); got != a.String() {
		t.Fatalf("table evidence merge is not idempotent: %s, want %s", got, a)
	}
	if left, right := merge(merge(a, b), c), merge(a, merge(b, c)); left.String() != right.String() {
		t.Fatalf("table evidence merge is not associative: %s vs %s", left, right)
	}
	if ab.Row == nil || len(ab.Row.Fields) != 2 || ab.Row.Fields[0].Name != "a" || ab.Row.Fields[1].Name != "z" {
		t.Fatalf("table row fields are not canonical: %s", ab)
	}
	if !ab.Row.Open || !ab.Row.Fields[0].Optional || !ab.Row.Fields[1].Optional {
		t.Fatalf("table row did not preserve open/optional widening: %s", ab)
	}
}


func TestGenericConstraintEvidenceCanonicalizesRawNullableWrappers(t *testing.T) {
	number := primitive("number")
	tests := []struct {
		name string
		payload Type
		normalized string
		merged string
	}{
		{name: "nullable unknown", payload: UnknownType(), normalized: "unknown", merged: "number"},
		{name: "nullable any", payload: AnyType(), normalized: "any", merged: "any"},
		{name: "nullable never", payload: NeverType(), normalized: "null", merged: "number?"},
		{name: "nullable null", payload: Type{Kind: TypeNull}, normalized: "null", merged: "number?"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := Type{Kind: TypeNullable, Item: typePointer(test.payload)}
			if got := normalizeGenericConstraintEvidence(raw).String(); got != test.normalized {
				t.Fatalf("normalized evidence=%s, want %s", got, test.normalized)
			}
			merged, ok := mergeGenericConstraintTypes(raw, number)
			if !ok {
				t.Fatal("canonical nullable evidence unexpectedly conflicted")
			}
			if got := merged.String(); got != test.merged {
				t.Fatalf("merged evidence=%s, want %s", got, test.merged)
			}
		})
	}
}

func TestGenericConstraintEvidenceCanonicalizesNestedRawNullableWrappers(t *testing.T) {
	raw := Type{Kind: TypeList, Item: typePointer(Type{
		Kind: TypeNullable, Item: typePointer(UnknownType()),
	})}
	concrete := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	merged, ok := mergeGenericConstraintTypes(raw, concrete)
	if !ok {
		t.Fatal("nested nullable unknown evidence unexpectedly conflicted")
	}
	if got, want := merged.String(), "list<number>"; got != want {
		t.Fatalf("merged nested evidence=%s, want %s", got, want)
	}
}
