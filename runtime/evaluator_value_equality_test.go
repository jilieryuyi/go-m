package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type equalityIdentityCallable struct{ marker int }

func (c *equalityIdentityCallable) Call(arguments []Value) Value {
	return NullValue()
}

func TestValueEqualityComparesTypeValuesStructurally(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left := semantic.TypeValue(semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "id", Type: number},
			{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		},
	})
	right := semantic.TypeValue(semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
			{Name: "id", Type: number},
		},
	})
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("structurally equal type values must compare equal")
	}
}

func TestValueEqualityComparesFunctionValuesByIdentity(t *testing.T) {
	callable := &equalityIdentityCallable{marker: 1}
	same := FunctionValue(callable)
	other := FunctionValue(&equalityIdentityCallable{marker: 1})

	equal, err := valuesEqualWithContext(same, same, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("the same callable object must compare equal to itself")
	}

	equal, err = valuesEqualWithContext(same, other, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("distinct callable objects must not compare equal")
	}
}
