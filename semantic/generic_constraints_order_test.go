package semantic

import (
	"testing"
)

func TestGenericConstraintFingerprintIgnoresBoundInsertionOrder(t *testing.T) {
	first := NewGenericConstraintSet()
	second := NewGenericConstraintSet()

	for _, item := range []struct {
		name string
		typ  Type
		path string
	}{
		{name: "T", typ: primitive("number"), path: "argument.number"},
		{name: "T", typ: primitive("text"), path: "argument.text"},
	} {
		if err := first.AddLowerBoundAt(item.name, item.typ, item.path); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		name string
		typ  Type
		path string
	}{
		{name: "T", typ: primitive("text"), path: "argument.text"},
		{name: "T", typ: primitive("number"), path: "argument.number"},
	} {
		if err := second.AddLowerBoundAt(item.name, item.typ, item.path); err != nil {
			t.Fatal(err)
		}
	}

	if got, want := first.Fingerprint(), second.Fingerprint(); got != want {
		t.Fatalf("equivalent bound sets fingerprint differently: %s != %s", got, want)
	}
}

func TestGenericConstraintSolveConflictIsIndependentOfBoundInsertionOrder(t *testing.T) {
	build := func(reverse bool) error {
		constraints := NewGenericConstraintSet()
		bounds := []struct {
			typ  Type
			path string
		}{
			{typ: primitive("number"), path: "argument.number"},
			{typ: primitive("text"), path: "argument.text"},
		}
		if reverse {
			bounds[0], bounds[1] = bounds[1], bounds[0]
		}
		for _, bound := range bounds {
			if err := constraints.AddLowerBoundAt("T", bound.typ, bound.path); err != nil {
				t.Fatal(err)
			}
		}
		_, err := constraints.Solve()
		return err
	}

	forward := build(false)
	reverse := build(true)
	if forward == nil || reverse == nil {
		t.Fatalf("expected conflicting lower bounds, got forward=%v reverse=%v", forward, reverse)
	}
	if forward.Error() != reverse.Error() {
		t.Fatalf("conflict diagnostic depends on insertion order:\nforward: %s\nreverse: %s", forward, reverse)
	}
}


func TestGenericConstraintTypeOrderingUsesStructuralFingerprint(t *testing.T) {
	functionType := func(parameterName string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: primitive("number")}},
			Return: typePointer(primitive("text")),
		}
	}
	left := functionType("leftName")
	right := functionType("rightName")
	if string(encodeTypeFingerprint(left)) != string(encodeTypeFingerprint(right)) {
		t.Fatal("formal parameter names unexpectedly changed structural identity")
	}
	// Equal semantic encodings use a deterministic diagnostic tie-breaker.
	if genericConstraintTypeLess(left, right) == genericConstraintTypeLess(right, left) {
		t.Fatal("equivalent encodings must have a strict deterministic tie-breaker")
	}

	values := []Type{
		{Kind: TypeRecord, Fields: []TypeField{{Name: "z", Type: primitive("number")}, {Name: "a", Type: primitive("text")}}},
		{Kind: TypeList, Item: typePointer(primitive("logical"))},
		functionType("callback"),
		primitive("number"),
	}
	for i := range values {
		for j := range values {
			if i == j { continue }
			forward := genericConstraintTypeLess(values[i], values[j])
			reverse := genericConstraintTypeLess(values[j], values[i])
			if forward && reverse {
				t.Fatalf("ordering is contradictory for %s and %s", values[i], values[j])
			}
			if !forward && !reverse && string(encodeTypeFingerprint(values[i])) != string(encodeTypeFingerprint(values[j])) {
				t.Fatalf("distinct structural encodings compare equal: %s and %s", values[i], values[j])
			}
		}
	}
}

func TestGenericConstraintSolveUsesStableStructuralOrderForEquivalentFunctionBounds(t *testing.T) {
	build := func(reverse bool) error {
		constraints := NewGenericConstraintSet()
		bounds := []struct {
			typ Type
			path string
		}{
			{
				typ: Type{
					Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{{Name: "alpha", Type: primitive("number")}},
					Return: typePointer(primitive("text")),
				},
				path: "evidence.alpha",
			},
			{
				typ: Type{
					Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{{Name: "beta", Type: primitive("number")}},
					Return: typePointer(primitive("text")),
				},
				path: "evidence.beta",
			},
			{typ: primitive("logical"), path: "evidence.logical"},
		}
		if reverse {
			bounds[0], bounds[2] = bounds[2], bounds[0]
			bounds[1], bounds[2] = bounds[2], bounds[1]
		}
		for _, bound := range bounds {
			if err := constraints.AddLowerBoundAt("T", bound.typ, bound.path); err != nil {
				t.Fatal(err)
			}
		}
		_, err := constraints.Solve()
		return err
	}
	forward, reverse := build(false), build(true)
	if forward == nil || reverse == nil {
		t.Fatalf("expected incompatible evidence, got forward=%v reverse=%v", forward, reverse)
	}
	if forward.Error() != reverse.Error() {
		t.Fatalf("structural solve ordering changed diagnostic:\nforward: %v\nreverse: %v", forward, reverse)
	}
}
