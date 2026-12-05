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
