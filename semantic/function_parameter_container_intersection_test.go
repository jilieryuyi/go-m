package semantic

import "testing"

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
