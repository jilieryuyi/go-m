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
