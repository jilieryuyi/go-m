package semantic

import "testing"

func TestSubstituteTypeDetachesUnmatchedVariable(t *testing.T) {
	child := Type{Kind: TypePrimitive, Name: "number"}
	source := Type{Kind: TypeVariable, Name: "T", Item: &child}

	got := SubstituteType(source, nil)
	if got.Item == nil {
		t.Fatal("malformed variable child was lost")
	}
	if got.Item == &child {
		t.Fatal("unmatched variable retained caller-owned child")
	}
}
