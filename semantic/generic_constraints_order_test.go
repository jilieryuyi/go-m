package semantic

import (
	"strings"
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


func TestGenericConstraintBoundsDeduplicateByStructuralFingerprintAndMergeProvenance(t *testing.T) {
	makeFunction := func(parameterName string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: primitive("number")}},
			Return: typePointer(primitive("text")),
		}
	}
	first, second := makeFunction("first"), makeFunction("second")
	if first.String() == second.String() {
		t.Fatal("fixture requires distinct diagnostic strings")
	}
	if string(encodeTypeFingerprint(first)) != string(encodeTypeFingerprint(second)) {
		t.Fatal("fixture function types should have identical structural fingerprints")
	}

	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", first, "callback.first"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", second, "callback.second"); err != nil {
		t.Fatal(err)
	}
	bounds := constraints.variables["T"].lower
	if len(bounds) != 1 {
		t.Fatalf("structurally equivalent bounds retained %d entries, want 1", len(bounds))
	}
	key := bounds[0].String()
	if len(constraints.lowerSources["T"]) != 1 {
		t.Fatalf("provenance entries = %#v, want one canonical entry", constraints.lowerSources["T"])
	}
	if got, want := constraints.lowerSources["T"][key], "callback.first; callback.second"; got != want {
		t.Fatalf("merged provenance = %q, want %q", got, want)
	}

	fingerprint := constraints.Fingerprint()
	reversed := NewGenericConstraintSet()
	if err := reversed.AddLowerBoundAt("T", second, "callback.second"); err != nil {
		t.Fatal(err)
	}
	if err := reversed.AddLowerBoundAt("T", first, "callback.first"); err != nil {
		t.Fatal(err)
	}
	if got := reversed.Fingerprint(); got != fingerprint {
		t.Fatalf("equivalent bounds with reversed insertion order changed fingerprint: %s != %s", got, fingerprint)
	}
	if got, want := reversed.variables["T"].lower[0].String(), first.String(); got != want {
		t.Fatalf("canonical display representative = %q, want %q", got, want)
	}
	if got := reversed.lowerSources["T"][reversed.variables["T"].lower[0].String()]; got != "callback.first; callback.second" {
		t.Fatalf("reversed provenance = %q", got)
	}

	upper := NewGenericConstraintSet()
	if err := upper.AddUpperBoundAt("T", first, "upper.first"); err != nil {
		t.Fatal(err)
	}
	if err := upper.AddUpperBoundAt("T", second, "upper.second"); err != nil {
		t.Fatal(err)
	}
	if got := len(upper.variables["T"].upper); got != 1 {
		t.Fatalf("structurally equivalent upper bounds retained %d entries, want 1", got)
	}
	if got := upper.upperSources["T"][upper.variables["T"].upper[0].String()]; got != "upper.first; upper.second" {
		t.Fatalf("upper provenance = %q", got)
	}

	untracked := NewGenericConstraintSet()
	if err := untracked.AddLowerBoundAt("T", second, "retained.provenance"); err != nil {
		t.Fatal(err)
	}
	if err := untracked.AddLowerBound("T", first); err != nil {
		t.Fatal(err)
	}
	if got, want := untracked.variables["T"].lower[0].String(), first.String(); got != want {
		t.Fatalf("untracked canonical representative = %q, want %q", got, want)
	}
	if got := untracked.lowerSources["T"][first.String()]; got != "retained.provenance" {
		t.Fatalf("provenance was lost during untracked representative change: %q", got)
	}
}

func TestGenericConstraintPropagationMergesProvenanceForStructuralDuplicates(t *testing.T) {
	makeFunction := func(parameterName string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: primitive("number")}},
			Return: typePointer(primitive("text")),
		}
	}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", makeFunction("left"), "source.left"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", makeFunction("right"), "source.right"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("U", primitive("logical"), "downstream.logical"); err != nil {
		t.Fatal(err)
	}
	_, err := constraints.Solve()
	if err == nil {
		t.Fatal("expected propagated function/logical conflict")
	}
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Solve() error type = %T, want *GenericConstraintError: %v", err, err)
	}
	combined := constraintErr.FirstPath + "; " + constraintErr.SecondPath
	if !strings.Contains(combined, "source.left") || !strings.Contains(combined, "source.right") {
		t.Fatalf("propagated diagnostic lost equivalent-bound provenance: %+v", constraintErr)
	}
	if got := len(constraints.variables["T"].lower); got != 1 {
		t.Fatalf("source structural duplicates = %d, want 1", got)
	}
}
