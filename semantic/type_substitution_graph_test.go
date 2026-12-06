package semantic

import "testing"

func TestSubstituteTypePreservesRecursivePointerGraph(t *testing.T) {
	source := Type{Kind: TypeList}
	source.Item = &source

	got := SubstituteType(source, nil)
	if got.Item == nil {
		t.Fatal("recursive item pointer was lost")
	}
	if got.Item.Item != got.Item {
		t.Fatal("recursive type graph was not preserved")
	}
	if got.Item == &source {
		t.Fatal("substitution retained caller-owned graph")
	}
}

func TestSubstituteTypePreservesSharedSubgraphs(t *testing.T) {
	shared := &Type{Kind: TypePrimitive, Name: "number"}
	source := Type{Kind: TypeTable, Item: shared, Row: shared}

	got := SubstituteType(source, nil)
	if got.Item == nil || got.Row == nil {
		t.Fatal("shared type pointers were lost")
	}
	if got.Item != got.Row {
		t.Fatal("shared source node was duplicated")
	}
	if got.Item == shared {
		t.Fatal("substitution retained caller-owned pointer")
	}
}

func TestSubstituteTypeClonesRecursiveReplacementGraph(t *testing.T) {
	replacement := Type{Kind: TypeList}
	replacement.Item = &replacement
	source := Type{Kind: TypeVariable, Name: "T"}

	got := SubstituteType(source, map[string]Type{"T": replacement})
	if got.Item == nil || got.Item.Item != got.Item {
		t.Fatal("recursive replacement graph was not preserved")
	}
	if got.Item == &replacement {
		t.Fatal("replacement graph was not detached")
	}
}
