package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestSpecializeCallableTypesUsesStaticEvidenceWithoutForcing(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	patterns := []semantic.Type{variable, semantic.Type{Kind: semantic.TypeList, Item: &variable}}
	calls := 0
	first := NewTypedThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(1), nil
	}, semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	second := NewTypedThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return ListValue(NumberFromInt64(2)), nil
	}, semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}})
	got, substitution, err := specializeCallableTypes(patterns, []*Thunk{first, second}, []bool{true, true})
	if err != nil {
		t.Fatal(err)
	}
	if substitution["T"].String() != "number" {
		t.Fatalf("T substitution = %s, want number", substitution["T"].String())
	}
	if got[0].String() != "number" || got[1].String() != "list<number>" {
		t.Fatalf("specialized parameter types = %s, %s", got[0].String(), got[1].String())
	}
	if calls != 0 || first.Status() != ThunkPending || second.Status() != ThunkPending {
		t.Fatalf("specialization forced arguments: calls=%d states=%v/%v", calls, first.Status(), second.Status())
	}
}

func TestSpecializeCallableTypesRejectsConflictingEvidence(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	_, substitution, err := specializeCallableTypes(
		[]semantic.Type{variable, variable},
		[]*Thunk{
			NewTypedThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }, number),
			NewTypedThunk(func(*EvaluationContext) (Value, error) { return TextValue("x"), nil }, text),
		},
		[]bool{true, true},
	)
	if err == nil {
		t.Fatal("conflicting evidence unexpectedly succeeded")
	}
	if len(substitution) != 0 {
		t.Fatalf("failed specialization leaked partial substitutions: %#v", substitution)
	}
}
