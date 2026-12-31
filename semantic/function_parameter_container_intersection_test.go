package semantic

import (
	"sort"
	"testing"
)

func TestNarrowerFunctionParameterTypeTopAndNullDomains(t *testing.T) {
	any := AnyType()
	nullType := Type{Kind:TypeNull}
	for _, test := range []struct{name string; left, right Type; want string}{
		{name:"any intersect null", left:any, right:nullType, want:"null"},
		{name:"null intersect any", left:nullType, right:any, want:"null"},
		{name:"nullable intersect null", left:NullableType(primitive("number")), right:nullType, want:"null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := narrowerFunctionParameterType(test.left, test.right)
			if !ok { t.Fatal("expected representable intersection") }
			if got.String()!=test.want { t.Fatalf("intersection = %s, want %s",got.String(),test.want) }
		})
	}
}

func TestNarrowerFunctionParameterTypeRecursesIntoContainers(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	cases := []struct{name string; left, right Type; want string}{
		{name:"list payload", left:Type{Kind:TypeList,Item:typePointer(NullableType(number))}, right:Type{Kind:TypeList,Item:typePointer(number)}, want:"list<number>"},
		{name:"table row", left:Type{Kind:TypeTable,Row:typePointer(Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:NullableType(number)}}})}, right:Type{Kind:TypeTable,Row:typePointer(Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:number}}})}, want:"table<record{id: number}>"},
		{name:"incompatible list payload", left:Type{Kind:TypeList,Item:typePointer(number)}, right:Type{Kind:TypeList,Item:typePointer(textType)}, want:"list<never>"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, ok := narrowerFunctionParameterType(test.left,test.right)
			if !ok { t.Fatal("expected representable intersection") }
			if got.String()!=test.want { t.Fatalf("intersection = %s, want %s",got.String(),test.want) }
		})
	}
}


func TestNarrowerFunctionParameterTypePreservesNullableWhenIntersectedWithAny(t *testing.T) {
	number := primitive("number")
	nullable := NullableType(number)
	for _, pair := range []struct{name string; left, right Type}{
		{name: "nullable on left", left: nullable, right: AnyType()},
		{name: "nullable on right", left: AnyType(), right: nullable},
	} {
		t.Run(pair.name, func(t *testing.T) {
			got, ok := narrowerFunctionParameterType(pair.left, pair.right)
			if !ok {
				t.Fatal("expected representable intersection")
			}
			if got.Kind != TypeNullable || got.Item == nil || got.Item.String() != "number" {
				t.Fatalf("intersection = %s, want number?", got.String())
			}
		})
	}
}


func TestNarrowerFunctionParameterTypeHandlesDeepListDomains(t *testing.T) {
	const depth = 20000
	left, right := primitive("number"), primitive("number")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeList, Item: &l}
		right = Type{Kind: TypeList, Item: &r}
	}
	got, ok := narrowerFunctionParameterType(left, right)
	if !ok { t.Fatal("deep compatible list domains should intersect") }
	for i := 0; i < depth; i++ {
		if got.Kind != TypeList || got.Item == nil { t.Fatalf("intersection stopped at depth %d", i) }
		got = *got.Item
	}
	if got.Kind != TypePrimitive || got.Name != "number" { t.Fatalf("intersection leaf = %#v, want number", got) }
}

func TestNarrowerFunctionParameterTypeHandlesDeepRecordDomains(t *testing.T) {
	const depth = 12000
	left, right := primitive("logical"), primitive("logical")
	for i := 0; i < depth; i++ {
		l, r := left, right
		left = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: l}}}
		right = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: r}}}
	}
	got, ok := narrowerFunctionParameterType(left, right)
	if !ok { t.Fatal("deep compatible record domains should intersect") }
	for i := 0; i < depth; i++ {
		if got.Kind != TypeRecord || len(got.Fields) != 1 { t.Fatalf("intersection stopped at depth %d", i) }
		got = got.Fields[0].Type
	}
	if got.Kind != TypePrimitive || got.Name != "logical" { t.Fatalf("intersection leaf = %#v, want logical", got) }
}

func TestNarrowerFunctionParameterTypeKeepsRecordIntersectionTargetsStable(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "z", Type: primitive("number")},
		{Name: "a", Type: Type{Kind: TypeList, Item: typePointer(primitive("text"))}},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "z", Type: primitive("number")},
		{Name: "a", Type: Type{Kind: TypeList, Item: typePointer(primitive("text"))}},
	}}
	got, ok := narrowerFunctionParameterType(left, right)
	if !ok { t.Fatal("record domains should intersect") }
	if len(got.Fields) != 2 || got.Fields[0].Name != "a" || got.Fields[1].Name != "z" {
		t.Fatalf("record fields not canonical: %#v", got.Fields)
	}
	if got.Fields[0].Type.Kind != TypeList || got.Fields[0].Type.Item == nil || got.Fields[0].Type.Item.Name != "text" {
		t.Fatalf("record field a = %#v", got.Fields[0])
	}
	if got.Fields[1].Type.Name != "number" { t.Fatalf("record field z = %#v", got.Fields[1]) }
}


// referenceNarrowerFunctionParameterType is a shallow recursive oracle kept in
// tests to compare the iterative implementation against the pre-worklist rules.
func referenceNarrowerFunctionParameterType(a, b Type) (Type, bool) {
	if a.Kind == TypeUnknown { return cloneTypeGraph(b), true }
	if b.Kind == TypeUnknown { return cloneTypeGraph(a), true }
	if a.Kind == TypeNever || b.Kind == TypeNever { return NeverType(), true }
	if a.Kind == TypeNull {
		if b.Kind == TypeNull || b.Kind == TypeAny || b.Kind == TypeNullable { return Type{Kind: TypeNull}, true }
		return NeverType(), true
	}
	if b.Kind == TypeNull {
		if a.Kind == TypeAny || a.Kind == TypeNullable { return Type{Kind: TypeNull}, true }
		return NeverType(), true
	}
	if a.Kind == TypeAny { return cloneTypeGraph(b), true }
	if b.Kind == TypeAny { return cloneTypeGraph(a), true }
	if a.Kind == TypeNullable && a.Item != nil {
		if b.Kind == TypeNullable && b.Item != nil {
			item, ok := referenceNarrowerFunctionParameterType(*a.Item, *b.Item)
			if !ok { return Type{}, false }
			return NullableType(item), true
		}
		return referenceNarrowerFunctionParameterType(*a.Item, b)
	}
	if b.Kind == TypeNullable && b.Item != nil {
		return referenceNarrowerFunctionParameterType(a, *b.Item)
	}
	if a.Kind == TypeVariable || b.Kind == TypeVariable {
		if a.Kind == TypeVariable && b.Kind == TypeVariable && a.Name == b.Name { return cloneTypeGraph(a), true }
		return Type{}, false
	}
	if a.Kind == b.Kind {
		switch a.Kind {
		case TypeList:
			item, ok := referenceNarrowerFunctionParameterType(typeOrUnknown(a.Item), typeOrUnknown(b.Item))
			if !ok { return Type{}, false }
			return Type{Kind: TypeList, Item: typePointer(item)}, true
		case TypeTable:
			row, ok := referenceNarrowerFunctionParameterType(typeOrUnknown(a.Row), typeOrUnknown(b.Row))
			if !ok { return Type{}, false }
			return Type{Kind: TypeTable, Row: typePointer(row)}, true
		case TypeRecord:
			leftFields:=make(map[string]TypeField,len(a.Fields));rightFields:=make(map[string]TypeField,len(b.Fields))
			for _,field:=range a.Fields { leftFields[field.Name]=field }
			for _,field:=range b.Fields { rightFields[field.Name]=field }
			result:=Type{Kind:TypeRecord,Open:a.Open&&b.Open}
			seen:=make(map[string]struct{},len(a.Fields)+len(b.Fields))
			for _,left:=range a.Fields {
				right,exists:=rightFields[left.Name]
				if !exists { if !b.Open { if left.Optional { continue };return NeverType(),true };result.Fields=append(result.Fields,TypeField{Name:left.Name,Type:cloneTypeGraph(left.Type),Optional:left.Optional});seen[left.Name]=struct{}{};continue }
				fieldType,ok:=referenceNarrowerFunctionParameterType(left.Type,right.Type);if !ok{return Type{},false}
				optional:=left.Optional&&right.Optional
				if fieldType.Kind==TypeNever&&!optional{return NeverType(),true}
				result.Fields=append(result.Fields,TypeField{Name:left.Name,Type:fieldType,Optional:optional});seen[left.Name]=struct{}{}
			}
			for _,right:=range b.Fields { if _,exists:=seen[right.Name];exists{continue};if !a.Open{if right.Optional{continue};return NeverType(),true};result.Fields=append(result.Fields,TypeField{Name:right.Name,Type:cloneTypeGraph(right.Type),Optional:right.Optional}) }
			sort.Slice(result.Fields,func(i,j int)bool{return result.Fields[i].Name<result.Fields[j].Name})
			return result,true
		}
	}
	if IsAssignable(a,b) { return cloneTypeGraph(a),true }
	if IsAssignable(b,a) { return cloneTypeGraph(b),true }
	return NeverType(),true
}

func TestNarrowerFunctionParameterTypeMatchesRecursiveReference(t *testing.T) {
	leafTypes:=[]Type{
		primitive("number"),primitive("text"),primitive("logical"),
		AnyType(),UnknownType(),NeverType(),Type{Kind:TypeNull},
		Type{Kind:TypeVariable,Name:"T"},
	}
	types:=append([]Type(nil),leafTypes...)
	for _,leaf:=range leafTypes {
		types=append(types,NullableType(leaf))
		types=append(types,Type{Kind:TypeList,Item:typePointer(leaf)})
		types=append(types,Type{Kind:TypeTable,Row:typePointer(Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:leaf}}})})
	}
	types=append(types,
		Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"id",Type:primitive("number")}}},
		Type{Kind:TypeRecord,Open:true,Fields:[]TypeField{{Name:"id",Type:NullableType(primitive("number")),Optional:true},{Name:"tag",Type:primitive("text")}}},
		Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"tag",Type:primitive("text")},{Name:"id",Type:primitive("number")}}},
	)
	for i,left:=range types {
		for j,right:=range types {
			got,gotOK:=narrowerFunctionParameterType(left,right)
			want,wantOK:=referenceNarrowerFunctionParameterType(left,right)
			if gotOK!=wantOK { t.Fatalf("pair (%d,%d) %s ∩ %s: ok=%v, reference=%v",i,j,left.String(),right.String(),gotOK,wantOK) }
			if gotOK&&!TypesEqual(got,want) { t.Fatalf("pair (%d,%d) %s ∩ %s: got %s, reference %s",i,j,left.String(),right.String(),got.String(),want.String()) }
		}
	}
}


func TestNarrowerFunctionParameterTypeReturnsNeverForRequiredEmptyRecordField(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:primitive("number")}}}
	right:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:primitive("text")}}}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("record meet should be representable") }
	if got.Kind!=TypeNever { t.Fatalf("record meet = %s, want never because required field has empty domain",got.String()) }
}

func TestNarrowerFunctionParameterTypeKeepsOptionalEmptyRecordField(t *testing.T) {
	left:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:primitive("number"),Optional:true}}}
	right:=Type{Kind:TypeRecord,Fields:[]TypeField{{Name:"value",Type:primitive("text"),Optional:true}}}
	got,ok:=narrowerFunctionParameterType(left,right)
	if !ok { t.Fatal("record meet should be representable") }
	if got.Kind!=TypeRecord||len(got.Fields)!=1||!got.Fields[0].Optional||got.Fields[0].Type.Kind!=TypeNever {
		t.Fatalf("optional empty field should remain optional in record meet, got %s",got.String())
	}
}
