package semantic

import (
    "fmt"
    "reflect"
	"sort"
    "testing"
)

func mergeAlgebraTypes() []Type {
    number := primitive("number")
    textType := primitive("text")
    logical := primitive("logical")
    recordA := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "a", Type: number}}}
    recordB := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "b", Type: textType}}}
    tableA := Type{Kind: TypeTable, Row: typePointer(recordA)}
    tableB := Type{Kind: TypeTable, Row: typePointer(recordB)}
    functionA := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: number}}, Return: typePointer(textType)}
    functionB := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "y", Type: AnyType()}}, Return: typePointer(logical)}
    return []Type{NeverType(), Type{Kind: TypeNull}, number, textType, logical, NullableType(number), NullableType(textType), Type{Kind: TypeList, Item: typePointer(number)}, Type{Kind: TypeList, Item: typePointer(textType)}, recordA, recordB, tableA, tableB, functionA, functionB}
}

func TestMergeTypesCommutativeForConcreteTypeShapes(t *testing.T) {
    types := mergeAlgebraTypes()
    for i, left := range types {
        for j, right := range types {
            forward, reverse := MergeTypes(left, right), MergeTypes(right, left)
            if !reflect.DeepEqual(forward, reverse) {
                t.Errorf("commutativity failed for [%d] %s and [%d] %s: forward=%s reverse=%s", i, left.String(), j, right.String(), forward.String(), reverse.String())
            }
        }
    }
}

func TestMergeTypesIdempotentForConcreteTypeShapes(t *testing.T) {
    for index, typ := range mergeAlgebraTypes() {
        merged := MergeTypes(typ, typ)
        if !reflect.DeepEqual(merged, typ) {
            t.Errorf("idempotence failed for [%d] %s: got %#v", index, typ.String(), merged)
        }
    }
}

func TestMergeTypesAssociativeForConcreteTypeShapes(t *testing.T) {
    types := mergeAlgebraTypes()
    for i, first := range types {
        for j, second := range types {
            for k, third := range types {
                left := MergeTypes(MergeTypes(first, second), third)
                right := MergeTypes(first, MergeTypes(second, third))
                if !reflect.DeepEqual(left, right) {
                    t.Errorf("associativity failed for [%d] %s, [%d] %s, [%d] %s: left=%s right=%s", i, first.String(), j, second.String(), k, third.String(), left.String(), right.String())
                    return
                }
            }
        }
    }
}


func TestMergeTypesAtomicFastPathPreservesLatticePrecedence(t *testing.T) {
	cases := []struct {
		name string
		left, right Type
		want Type
	}{
		{name: "same primitive", left: primitive("number"), right: primitive("number"), want: primitive("number")},
		{name: "different primitives", left: primitive("number"), right: primitive("text"), want: AnyType()},
		{name: "same primitive ignores metadata", left: Type{Kind: TypePrimitive, Name: "number", Open: true}, right: primitive("number"), want: Type{Kind: TypePrimitive, Name: "number", Open: true}},
		{name: "unknown dominates never", left: UnknownType(), right: NeverType(), want: AnyType()},
		{name: "any dominates never", left: AnyType(), right: NeverType(), want: AnyType()},
		{name: "never is identity", left: NeverType(), right: primitive("number"), want: primitive("number")},
		{name: "null widens primitive", left: Type{Kind: TypeNull}, right: primitive("number"), want: NullableType(primitive("number"))},
		{name: "same variable", left: Type{Kind: TypeVariable, Name: "T"}, right: Type{Kind: TypeVariable, Name: "T"}, want: Type{Kind: TypeVariable, Name: "T"}},
		{name: "different variables", left: Type{Kind: TypeVariable, Name: "T"}, right: Type{Kind: TypeVariable, Name: "U"}, want: AnyType()},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := MergeTypes(test.left, test.right)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("MergeTypes() = %#v, want %#v", got, test.want)
			}
		})
	}
}


func TestMergeTypesRecordFieldOrderAndOptionality(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "zeta", Type: primitive("number")},
		{Name: "shared", Type: primitive("number")},
		{Name: "alpha", Type: primitive("logical")},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: primitive("number"), Optional: true},
		{Name: "middle", Type: primitive("text")},
		{Name: "alpha", Type: primitive("logical")},
	}}
	got := MergeTypes(left, right)
	if got.Kind != TypeRecord || len(got.Fields) != 4 {
		t.Fatalf("unexpected merged record: %#v", got)
	}
	wantNames := []string{"alpha", "middle", "shared", "zeta"}
	for index, name := range wantNames {
		if got.Fields[index].Name != name {
			t.Fatalf("field %d = %q, want %q", index, got.Fields[index].Name, name)
		}
	}
	if got.Fields[0].Optional || !got.Fields[1].Optional ||
		!got.Fields[2].Optional || !got.Fields[3].Optional {
		t.Fatalf("shared required fields must remain required; fields missing from either side must be optional: %#v", got.Fields)
	}
}

func TestMergeTypesRecordDuplicateRightFieldKeepsLastOccurrence(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: primitive("number")}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "x", Type: primitive("text")},
		{Name: "x", Type: primitive("logical")},
	}}
	got := MergeTypes(left, right)
	if len(got.Fields) != 1 || got.Fields[0].Type.Kind != TypeAny {
		t.Fatalf("duplicate-field compatibility changed: %#v", got)
	}
}


func TestMergeTypesRecordPreservesUnmatchedDuplicateRightFields(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "left", Type: primitive("number")}}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "dup", Type: primitive("text")},
		{Name: "dup", Type: primitive("logical")},
	}}
	got := MergeTypes(left, right)
	if len(got.Fields) != 3 {
		t.Fatalf("unmatched duplicate right fields should retain legacy multiplicity, got %#v", got.Fields)
	}
}


func TestPrepareSmallRecordMergePreservesDuplicateAndOptionalSemantics(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: primitive("number")},
		{Name: "left-only", Type: primitive("logical")},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: primitive("text")},
		{Name: "right-only", Type: primitive("number")},
		{Name: "right-only", Type: primitive("logical")},
		{Name: "shared", Type: primitive("logical"), Optional: true},
	}}
	_, children, finish := prepareSmallRecordMerge(left, right)
	if len(children) != 1 {
		t.Fatalf("children = %d, want 1", len(children))
	}
	got := finish([]Type{AnyType()})
	if len(got.Fields) != 4 {
		t.Fatalf("got %d fields, want shared + left-only + both unmatched duplicates: %#v", len(got.Fields), got.Fields)
	}
	if got.Fields[0].Name != "left-only" || !got.Fields[0].Optional {
		t.Fatalf("left-only field must be optional and sorted first: %#v", got.Fields[0])
	}
	if got.Fields[1].Name != "right-only" || got.Fields[2].Name != "right-only" {
		t.Fatalf("unmatched duplicate right fields must both remain: %#v", got.Fields)
	}
	if got.Fields[3].Name != "shared" || !got.Fields[3].Optional || got.Fields[3].Type.Kind != TypeAny {
		t.Fatalf("shared field must use last right occurrence and optionality union: %#v", got.Fields[3])
	}
}


func TestSmallRecordMergeMatchesIndexedReferenceAcrossDuplicateShapes(t *testing.T) {
	for leftCount := 0; leftCount <= 8; leftCount++ {
		for rightCount := 0; rightCount <= 8; rightCount++ {
			left := Type{Kind: TypeRecord, Open: leftCount%2 == 0}
			right := Type{Kind: TypeRecord, Open: rightCount%2 != 0}
			for index := 0; index < leftCount; index++ {
				left.Fields = append(left.Fields, TypeField{
					Name: fmt.Sprintf("field-%d", index%4),
					Type: primitive([]string{"number", "text", "logical"}[index%3]),
					Optional: index%2 == 0,
				})
			}
			for index := 0; index < rightCount; index++ {
				right.Fields = append(right.Fields, TypeField{
					Name: fmt.Sprintf("field-%d", (index*3)%5),
					Type: primitive([]string{"logical", "number", "text"}[index%3]),
					Optional: index%3 == 0,
				})
			}

			_, smallChildren, smallFinish := prepareSmallRecordMerge(left, right)
			_, indexedChildren, indexedFinish := prepareIndexedRecordMerge(left, right)
			if !reflect.DeepEqual(smallChildren, indexedChildren) {
				t.Fatalf("child pairs differ for left=%d right=%d: small=%#v indexed=%#v",
					leftCount, rightCount, smallChildren, indexedChildren)
			}
			results := make([]Type, len(smallChildren))
			for index := range results {
				results[index] = AnyType()
			}
			small := smallFinish(results)
			indexed := indexedFinish(results)
			if !reflect.DeepEqual(small, indexed) {
				t.Fatalf("merged records differ for left=%d right=%d: small=%#v indexed=%#v",
					leftCount, rightCount, small, indexed)
			}
		}
	}
}


func TestRecordMergeDispatchUsesIndexedPathAboveTinyThreshold(t *testing.T) {
	left := Type{Kind: TypeRecord}
	right := Type{Kind: TypeRecord}
	for index := 0; index < 9; index++ {
		left.Fields = append(left.Fields, TypeField{Name: fmt.Sprintf("left-%d", index), Type: primitive("number")})
		right.Fields = append(right.Fields, TypeField{Name: fmt.Sprintf("right-%d", index), Type: primitive("text")})
	}
	_, dispatchedChildren, dispatchedFinish := prepareRecordMerge(left, right)
	_, indexedChildren, indexedFinish := prepareIndexedRecordMerge(left, right)
	if !reflect.DeepEqual(dispatchedChildren, indexedChildren) {
		t.Fatalf("dispatch did not select indexed reference behavior")
	}
	dispatched := dispatchedFinish(nil)
	indexed := indexedFinish(nil)
	if !reflect.DeepEqual(dispatched, indexed) {
		t.Fatalf("dispatched result differs from indexed result: got %#v want %#v", dispatched, indexed)
	}
}


func TestIndexedRecordMergeBitmapWordBoundaries(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: primitive("number")},
	}}
	right := Type{Kind: TypeRecord}
	sharedIndexes := map[int]bool{0: true, 63: true, 64: true, 127: true, 128: true, 129: true}
	for index := 0; index < 130; index++ {
		name := fmt.Sprintf("field-%03d", index)
		if sharedIndexes[index] {
			name = "shared"
		}
		right.Fields = append(right.Fields, TypeField{Name: name, Type: primitive("number")})
	}

	_, children, finish := prepareIndexedRecordMerge(left, right)
	if len(children) != 1 {
		t.Fatalf("children = %d, want 1 for the shared duplicate name", len(children))
	}
	got := finish([]Type{primitive("number")})
	if len(got.Fields) != 125 {
		t.Fatalf("merged fields = %d, want 125 (one shared plus 124 unmatched), got %#v", len(got.Fields), got.Fields)
	}
	sharedCount := 0
	for _, field := range got.Fields {
		if field.Name == "shared" {
			sharedCount++
			if field.Optional {
				t.Fatalf("shared field unexpectedly optional: %#v", field)
			}
		}
	}
	if sharedCount != 1 {
		t.Fatalf("shared field occurrences = %d, want 1", sharedCount)
	}
}


func TestRecordMergeRandomizedDifferential(t *testing.T) {
	seed := uint32(0x6d2b79f5)
	next := func(limit uint32) uint32 {
		seed = seed*1664525 + 1013904223
		return seed % limit
	}
	names := []string{"a", "b", "c", "d", "e", "f"}
	typeNames := []string{"number", "text", "logical"}
	for sample := 0; sample < 512; sample++ {
		left := Type{Kind: TypeRecord, Open: next(2) == 1}
		right := Type{Kind: TypeRecord, Open: next(2) == 1}
		leftCount := int(next(9))
		rightCount := int(next(9))
		for index := 0; index < leftCount; index++ {
			left.Fields = append(left.Fields, TypeField{
				Name: names[next(uint32(len(names)))],
				Type: primitive(typeNames[next(uint32(len(typeNames)))]),
				Optional: next(2) == 1,
			})
		}
		for index := 0; index < rightCount; index++ {
			right.Fields = append(right.Fields, TypeField{
				Name: names[next(uint32(len(names)))],
				Type: primitive(typeNames[next(uint32(len(typeNames)))]),
				Optional: next(2) == 1,
			})
		}

		_, smallChildren, smallFinish := prepareSmallRecordMerge(left, right)
		_, indexedChildren, indexedFinish := prepareIndexedRecordMerge(left, right)
		if !reflect.DeepEqual(smallChildren, indexedChildren) {
			t.Fatalf("sample %d child pairs differ: small=%#v indexed=%#v", sample, smallChildren, indexedChildren)
		}
		results := make([]Type, len(smallChildren))
		for index := range results {
			results[index] = Type{Kind: TypeNullable, Item: typePointer(primitive(typeNames[next(uint32(len(typeNames)))]))}
		}
		small := smallFinish(results)
		indexed := indexedFinish(results)
		if !reflect.DeepEqual(small, indexed) {
			t.Fatalf("sample %d merged results differ: small=%#v indexed=%#v", sample, small, indexed)
		}
	}
}


// referenceRecordMerge is intentionally straightforward and allocation-heavy.
// It serves as a test oracle rather than sharing the production bitmap algorithm.
func referenceRecordMerge(left, right Type) Type {
	leftNames := make(map[string]struct{}, len(left.Fields))
	for _, field := range left.Fields {
		leftNames[field.Name] = struct{}{}
	}
	plans := make([]TypeField, 0, len(left.Fields)+len(right.Fields))
	for _, field := range left.Fields {
		lastRight := -1
		for index := range right.Fields {
			if right.Fields[index].Name == field.Name {
				lastRight = index
			}
		}
		if lastRight >= 0 {
			plans = append(plans, TypeField{
				Name: field.Name, Type: AnyType(),
				Optional: field.Optional || right.Fields[lastRight].Optional,
			})
		} else {
			plans = append(plans, TypeField{Name: field.Name, Type: field.Type, Optional: true})
		}
	}
	for _, field := range right.Fields {
		if _, exists := leftNames[field.Name]; !exists {
			plans = append(plans, TypeField{Name: field.Name, Type: field.Type, Optional: true})
		}
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].Name < plans[j].Name })
	return Type{Kind: TypeRecord, Fields: plans, Open: left.Open || right.Open}
}

func TestIndexedRecordMergeMatchesIndependentReferenceAtLargeSizes(t *testing.T) {
	seed := uint32(0xa341316c)
	next := func(limit uint32) uint32 {
		seed = seed*22695477 + 1
		return seed % limit
	}
	names := []string{"k0", "k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8"}
	typeNames := []string{"number", "text", "logical"}
	for _, size := range []int{9, 63, 64, 65, 127, 128, 129, 130, 255, 256, 257} {
		for sample := 0; sample < 24; sample++ {
			left := Type{Kind: TypeRecord, Open: next(2) == 1}
			right := Type{Kind: TypeRecord, Open: next(2) == 1}
			for index := 0; index < size; index++ {
				left.Fields = append(left.Fields, TypeField{
					Name: names[next(uint32(len(names)))],
					Type: primitive(typeNames[next(uint32(len(typeNames)))]),
					Optional: next(2) == 1,
				})
				right.Fields = append(right.Fields, TypeField{
					Name: names[next(uint32(len(names)))],
					Type: primitive(typeNames[next(uint32(len(typeNames)))]),
					Optional: next(2) == 1,
				})
			}
			_, children, finish := prepareIndexedRecordMerge(left, right)
			results := make([]Type, len(children))
			for index := range results {
				results[index] = AnyType()
			}
			got := finish(results)
			want := referenceRecordMerge(left, right)
			// Equal-name fields have no stable ordering contract; compare their
			// contents as a multiset while preserving primary name ordering.
			normalize := func(record *Type) {
				sort.Slice(record.Fields, func(i, j int) bool {
					a, b := record.Fields[i], record.Fields[j]
					if a.Name != b.Name { return a.Name < b.Name }
					if a.Optional != b.Optional { return !a.Optional }
					if a.Type.Kind != b.Type.Kind { return a.Type.Kind < b.Type.Kind }
					return a.Type.Name < b.Type.Name
				})
			}
			normalize(&got)
			normalize(&want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("size=%d sample=%d: indexed result differs from independent reference\ngot:  %#v\nwant: %#v", size, sample, got, want)
			}
		}
	}
}


func TestIndexedRecordMergeHandlesHighDuplicateMultiplicity(t *testing.T) {
	const duplicateCount = 2048
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "shared", Type: primitive("number")},
	}}
	right := Type{Kind: TypeRecord}
	for index := 0; index < duplicateCount; index++ {
		right.Fields = append(right.Fields,
			TypeField{Name: "shared", Type: primitive("text")},
			TypeField{Name: "unmatched", Type: primitive("logical")},
		)
	}
	_, children, finish := prepareIndexedRecordMerge(left, right)
	if len(children) != 1 {
		t.Fatalf("composition children = %d, want 1", len(children))
	}
	got := finish([]Type{AnyType()})
	if len(got.Fields) != duplicateCount+1 {
		t.Fatalf("merged fields = %d, want %d", len(got.Fields), duplicateCount+1)
	}
	shared, unmatched := 0, 0
	for _, field := range got.Fields {
		switch field.Name {
		case "shared":
			shared++
		case "unmatched":
			unmatched++
			if !field.Optional {
				t.Fatalf("unmatched duplicate must be optional: %#v", field)
			}
		default:
			t.Fatalf("unexpected field name %q", field.Name)
		}
	}
	if shared != 1 || unmatched != duplicateCount {
		t.Fatalf("field multiplicities shared=%d unmatched=%d", shared, unmatched)
	}
}

func TestMergeTypesDeeplyNestedListRecordComposition(t *testing.T) {
	const depth = 4096
	makeNested := func() Type {
		current := primitive("number")
		for index := 0; index < depth; index++ {
			if index%2 == 0 {
				current = Type{Kind: TypeList, Item: typePointer(current)}
			} else {
				current = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: current}}}
			}
		}
		return current
	}
	left, right := makeNested(), makeNested()
	got := MergeTypes(left, right)
	current := &got
	for index := 0; index < depth; index++ {
		switch current.Kind {
		case TypeList:
			if current.Item == nil { t.Fatalf("nil list item at depth %d", index) }
			current = current.Item
		case TypeRecord:
			if len(current.Fields) != 1 { t.Fatalf("record field count at depth %d = %d", index, len(current.Fields)) }
			current = &current.Fields[0].Type
		default:
			t.Fatalf("unexpected kind %v at depth %d", current.Kind, index)
		}
	}
	if current.Kind != TypePrimitive || current.Name != "number" {
		t.Fatalf("nested leaf = %#v, want number", *current)
	}
}

func TestDeepTypeGraphOperationsAreStackSafe(t *testing.T) {
	const depth = 4096
	makeNested := func() Type {
		current := primitive("number")
		for index := 0; index < depth; index++ {
			if index%2 == 0 {
				current = Type{Kind: TypeList, Item: typePointer(current)}
			} else {
				current = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: current}}}
			}
		}
		return current
	}

	left, right := makeNested(), makeNested()
	if !TypesEqual(left, right) {
		t.Fatal("independently allocated deep type graphs should be equal")
	}
	if !IsAssignable(left, right) || !IsAssignable(right, left) {
		t.Fatal("identical deep type graphs should be mutually assignable")
	}

	cloned := CloneType(left)
	if !TypesEqual(left, cloned) {
		t.Fatal("CloneType did not preserve the deep type graph")
	}
	if got := left.String(); len(got) < depth {
		t.Fatalf("deep type string unexpectedly short: length=%d", len(got))
	}
}
