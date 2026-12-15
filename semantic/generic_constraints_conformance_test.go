package semantic

import "testing"

func genericVariable(name string) Type {
	return Type{Kind: TypeVariable, Name: name}
}

func genericList(item Type) Type {
	return Type{Kind: TypeList, Item: typePointer(item)}
}

func genericNullable(item Type) Type {
	return Type{Kind: TypeNullable, Item: typePointer(item)}
}

func genericRecord(fields ...TypeField) Type {
	return Type{Kind: TypeRecord, Fields: fields}
}

func genericTable(row Type) Type {
	return Type{Kind: TypeTable, Row: typePointer(row)}
}

func requireGenericBound(t *testing.T, set *GenericConstraintSet, name string, upper bool, want Type, wantPath string) {
	t.Helper()
	bounds := set.variables[name]
	values := bounds.lower
	sources := set.lowerSources[name]
	if upper {
		values = bounds.upper
		sources = set.upperSources[name]
	}
	for _, got := range values {
		if got.String() != want.String() {
			continue
		}
		if wantPath != "" && sources[got.String()] != wantPath {
			t.Fatalf("%s bound %s provenance = %q, want %q", name, got, sources[got.String()], wantPath)
		}
		return
	}
	kind := "lower"
	if upper {
		kind = "upper"
	}
	t.Fatalf("%s has no %s bound %s; bounds = %#v", name, kind, want, values)
}

func TestGenericFunctionSignaturePropagatesTableNullableAndNestedFunctionEvidence(t *testing.T) {
	pattern := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{
				Name: "tableArg",
				Type: genericTable(genericRecord(TypeField{
					Name: "Payload",
					Type: genericNullable(genericVariable("T")),
				})),
			},
			{
				Name: "callback",
				Type: Type{
					Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{{Name: "item", Type: genericVariable("U")}},
					Return: typePointer(genericVariable("V")),
				},
			},
		},
		Return: typePointer(genericList(genericVariable("W"))),
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{
				Name: "tableArg",
				Type: genericTable(genericRecord(TypeField{
					Name: "Payload",
					Type: genericNullable(primitive("number")),
				})),
			},
			{
				Name: "callback",
				Type: Type{
					Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{{Name: "item", Type: primitive("text")}},
					Return: typePointer(primitive("logical")),
				},
			},
		},
		Return: typePointer(genericList(primitive("binary"))),
	}

	constraints := NewGenericConstraintSet()
	if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("compatible nested function signature should collect generic evidence")
	}

	requireGenericBound(t, constraints, "T", false, primitive("number"), "parameter.tableArg.row.field.Payload.item")
	requireGenericBound(t, constraints, "U", true, primitive("text"), "parameter.callback.callback.item")
	requireGenericBound(t, constraints, "V", false, primitive("logical"), "parameter.callback.return")
	requireGenericBound(t, constraints, "W", false, primitive("binary"), "return.item")
}

func TestGenericFunctionSignatureCollectionIsAtomicAcrossNestedShapeFailure(t *testing.T) {
	pattern := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: genericList(genericVariable("T"))},
			{Name: "second", Type: genericRecord(TypeField{Name: "Required", Type: primitive("number")})},
		},
		Return: typePointer(primitive("logical")),
	}
	actual := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: genericList(primitive("number"))},
			{Name: "second", Type: genericRecord()},
		},
		Return: typePointer(primitive("logical")),
	}
	constraints := NewGenericConstraintSet()
	before := constraints.Fingerprint()
	if collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		t.Fatal("missing required record field should reject collection")
	}
	if got := constraints.Fingerprint(); got != before {
		t.Fatalf("failed collection mutated caller constraints: before %s, after %s", before, got)
	}
	if len(constraints.variables) != 0 || len(constraints.relations) != 0 {
		t.Fatalf("failed collection leaked evidence: %#v", constraints)
	}
}

func makeMergeLawConstraintSet(t *testing.T, path string, lower, upper *Type, relation *GenericTypeRelation) *GenericConstraintSet {
	t.Helper()
	set := NewGenericConstraintSet()
	if lower != nil {
		if err := set.AddLowerBoundAt("T", *lower, path+".lower"); err != nil {
			t.Fatal(err)
		}
	}
	if upper != nil {
		if err := set.AddUpperBoundAt("T", *upper, path+".upper"); err != nil {
			t.Fatal(err)
		}
	}
	if relation != nil {
		if err := set.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
			t.Fatal(err)
		}
	}
	return set
}

func TestGenericConstraintMergeIsAssociativeCommutativeAndIdempotent(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	any := AnyType()
	a := makeMergeLawConstraintSet(t, "a", &number, nil, &GenericTypeRelation{Sub: "T", Super: "U"})
	b := makeMergeLawConstraintSet(t, "b", &text, &any, &GenericTypeRelation{Sub: "U", Super: "V"})
	c := makeMergeLawConstraintSet(t, "c", nil, &any, nil)

	left := a.Clone()
	if err := left.Merge(b); err != nil { t.Fatal(err) }
	if err := left.Merge(c); err != nil { t.Fatal(err) }

	rightTail := b.Clone()
	if err := rightTail.Merge(c); err != nil { t.Fatal(err) }
	right := a.Clone()
	if err := right.Merge(rightTail); err != nil { t.Fatal(err) }
	if left.Fingerprint() != right.Fingerprint() {
		t.Fatalf("merge is not associative: left=%s right=%s", left.Fingerprint(), right.Fingerprint())
	}

	reversed := c.Clone()
	if err := reversed.Merge(b); err != nil { t.Fatal(err) }
	if err := reversed.Merge(a); err != nil { t.Fatal(err) }
	if left.Fingerprint() != reversed.Fingerprint() {
		t.Fatalf("merge is not commutative: forward=%s reverse=%s", left.Fingerprint(), reversed.Fingerprint())
	}

	idempotent := left.Clone()
	if err := idempotent.Merge(left); err != nil { t.Fatal(err) }
	if left.Fingerprint() != idempotent.Fingerprint() {
		t.Fatalf("merge is not idempotent: original=%s merged=%s", left.Fingerprint(), idempotent.Fingerprint())
	}
}

func TestGenericConstraintMergeFailureLeavesReceiverUnchanged(t *testing.T) {
	number := primitive("number")
	receiver := makeMergeLawConstraintSet(t, "receiver", &number, nil, nil)
	before := receiver.Fingerprint()

	invalid := NewGenericConstraintSet()
	cyclic := Type{Kind: TypeList}
	cyclic.Item = &cyclic
	invalid.variables["T"] = genericVariableBounds{lower: []Type{cyclic}}

	if err := receiver.Merge(invalid); err == nil {
		t.Fatal("merge should reject cyclic source evidence")
	}
	if got := receiver.Fingerprint(); got != before {
		t.Fatalf("failed merge mutated receiver: before %s, after %s", before, got)
	}
}

func TestGenericConstraintCloneDetachesNestedBoundGraphs(t *testing.T) {
	list := genericList(primitive("number"))
	source := makeMergeLawConstraintSet(t, "source", &list, nil, nil)
	clone := source.Clone()
	clone.variables["T"].lower[0].Item.Name = "text"
	if got := source.variables["T"].lower[0].String(); got != "list<number>" {
		t.Fatalf("mutating clone changed source bound: %s", got)
	}
}
