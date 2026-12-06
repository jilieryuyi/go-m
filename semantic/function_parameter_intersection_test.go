package semantic

import "testing"

func TestNarrowerFunctionParameterTypeNullableNullIntersection(t *testing.T) {
	number := primitive("number")
	nullableNumber := NullableType(number)
	nullType := Type{Kind:TypeNull}
	for _, test := range []struct{name string; left, right Type}{
		{name:"nullable then null", left:nullableNumber, right:nullType},
		{name:"null then nullable", left:nullType, right:nullableNumber},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := narrowerFunctionParameterType(test.left, test.right)
			if !ok { t.Fatal("expected null to be in nullable parameter domain") }
			if got.Kind != TypeNull { t.Fatalf("intersection = %s, want null", got.String()) }
		})
	}
}

func TestNarrowerFunctionParameterTypeIsSymmetricForRepresentableDomains(t *testing.T) {
	number := primitive("number")
	cases := []struct{name string; left, right Type; want string}{
		{name:"nullable and payload", left:NullableType(number), right:number, want:"number"},
		{name:"nullable and null", left:NullableType(number), right:Type{Kind:TypeNull}, want:"null"},
		{name:"nested list payload", left:Type{Kind:TypeList, Item:typePointer(NullableType(number))}, right:Type{Kind:TypeList, Item:typePointer(number)}, want:"list<number>"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			forward, forwardOK := narrowerFunctionParameterType(test.left, test.right)
			reverse, reverseOK := narrowerFunctionParameterType(test.right, test.left)
			if forwardOK != reverseOK || !forwardOK { t.Fatalf("forward/reverse ok = %v/%v, want true/true", forwardOK, reverseOK) }
			if forward.String() != test.want || reverse.String() != test.want {
				t.Fatalf("forward/reverse = %s/%s, want %s", forward.String(), reverse.String(), test.want)
			}
		})
	}
}
