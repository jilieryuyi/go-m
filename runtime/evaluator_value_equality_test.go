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
	left := TypeValue(semantic.Type{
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

func TestValueEqualityComparesStructuredErrors(t *testing.T) {
	reasonA, err := RecordValue(
		RecordField{Name: "code", Value: NumberFromInt64(7)},
		RecordField{Name: "detail", Value: TextValue("invalid input")},
	)
	if err != nil {
		t.Fatal(err)
	}
	reasonB, err := RecordValue(
		RecordField{Name: "detail", Value: TextValue("invalid input")},
		RecordField{Name: "code", Value: NumberFromInt64(7)},
	)
	if err != nil {
		t.Fatal(err)
	}
	left := ErrorValue("request failed", reasonA)
	right := ErrorValue("request failed", reasonB)
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("errors with equal messages and structurally equal reasons must compare equal")
	}

	differentMessage := ErrorValue("different message", reasonB)
	equal, err = valuesEqualWithContext(left, differentMessage, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("error messages must participate in equality")
	}

	differentReason := ErrorValue("request failed", TextValue("different reason"))
	equal, err = valuesEqualWithContext(left, differentReason, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("error reasons must participate in equality")
	}
}

func TestValueEqualityDoesNotTreatTypedNilCallablesAsIdentical(t *testing.T) {
	var callable *equalityIdentityCallable
	value := FunctionValue(callable)
	equal, err := valuesEqualWithContext(value, value, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if equal {
		t.Fatal("typed-nil callable values must not compare equal by their zero pointer")
	}
}
