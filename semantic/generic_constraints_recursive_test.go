package semantic

import "testing"

func TestCollectGenericBoundsAtPolarityHandlesRecursiveRecords(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Open: true}
	actual := Type{Kind: TypeRecord, Open: true}
	pattern.Fields = []TypeField{
		{Name: "self", Type: Type{Kind: TypeList, Item: &pattern}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	actual.Fields = []TypeField{
		{Name: "self", Type: Type{Kind: TypeList, Item: &actual}},
		{Name: "value", Type: primitive("number")},
	}
	constraints := NewGenericConstraintSet()
	if !collectGenericBoundsAtPolarity(pattern, actual, genericCovariant, constraints, "argument") {
		t.Fatal("constraint collection rejected compatible recursive records")
	}
	substitution, err := constraints.Solve()
	if err != nil { t.Fatalf("solve recursive record evidence: %v", err) }
	if got := substitution["T"].String(); got != "number" { t.Fatalf("T = %s, want number", got) }
}

func TestCollectGenericBoundsAtPolarityClosesRecursiveListPair(t *testing.T) {
	pattern := Type{Kind: TypeList}
	actual := Type{Kind: TypeList}
	pattern.Item, actual.Item = &pattern, &actual
	constraints := NewGenericConstraintSet()
	if !collectGenericBoundsAtPolarity(pattern, actual, genericCovariant, constraints, "list") {
		t.Fatal("constraint collection rejected equivalent recursive lists")
	}
	if got := len(constraints.Constraints()); got != 0 { t.Fatalf("recursive list produced %d constraints, want none", got) }
}

func TestCollectGenericBoundsAtPolarityHandlesRecursiveCallbackResult(t *testing.T) {
	patternResult := Type{Kind: TypeRecord, Open: true}
	actualResult := Type{Kind: TypeRecord, Open: true}
	patternResult.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &patternResult}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	actualResult.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actualResult}},
		{Name: "value", Type: primitive("number")},
	}
	pattern := Type{Kind: TypeFunction, Return: &patternResult}
	actual := Type{Kind: TypeFunction, Return: &actualResult}
	constraints := NewGenericConstraintSet()
	if !collectGenericBoundsAtPolarity(pattern, actual, genericCovariant, constraints, "callback") {
		t.Fatal("callback result constraint collection failed")
	}
	substitution, err := constraints.Solve()
	if err != nil { t.Fatalf("solve callback result evidence: %v", err) }
	if got := substitution["T"].String(); got != "number" { t.Fatalf("T = %s, want number", got) }
}
