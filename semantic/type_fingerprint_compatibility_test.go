package semantic

import (
	"bytes"
	"sort"
	"testing"
)

// referenceTypeFingerprint preserves the pre-iterative recursive encoder as a
// bounded test oracle. It is intentionally used only with small fixtures.
func referenceTypeFingerprint(typ Type) []byte {
	var encoded bytes.Buffer
	active := make(map[*Type]uint64)
	var nextID uint64
	referenceFingerprintValue(&encoded, typ, active, &nextID)
	return encoded.Bytes()
}

func referenceFingerprintValue(dst *bytes.Buffer, typ Type, active map[*Type]uint64, nextID *uint64) {
	writeFingerprintUint(dst, uint64(typ.Kind))
	writeFingerprintString(dst, typ.Name)
	writeFingerprintBool(dst, typ.Open)
	referenceFingerprintPointer(dst, typ.Item, active, nextID)
	referenceFingerprintPointer(dst, typ.Row, active, nextID)
	referenceFingerprintPointer(dst, typ.Return, active, nextID)

	writeFingerprintUint(dst, uint64(len(typ.Fields)))
	fieldOrder := make([]int, len(typ.Fields))
	for index := range fieldOrder {
		fieldOrder[index] = index
	}
	sort.SliceStable(fieldOrder, func(i, j int) bool {
		return typ.Fields[fieldOrder[i]].Name < typ.Fields[fieldOrder[j]].Name
	})
	for _, index := range fieldOrder {
		field := &typ.Fields[index]
		writeFingerprintString(dst, field.Name)
		writeFingerprintBool(dst, field.Optional)
		referenceFingerprintValue(dst, field.Type, active, nextID)
	}

	writeFingerprintUint(dst, uint64(len(typ.Parameters)))
	for index := range typ.Parameters {
		parameter := &typ.Parameters[index]
		writeFingerprintBool(dst, parameter.Optional)
		referenceFingerprintValue(dst, effectiveFunctionParameterType(*parameter), active, nextID)
	}
}

func referenceFingerprintPointer(dst *bytes.Buffer, typ *Type, active map[*Type]uint64, nextID *uint64) {
	if typ == nil {
		writeFingerprintBool(dst, false)
		return
	}
	writeFingerprintBool(dst, true)
	if id, exists := active[typ]; exists {
		writeFingerprintTag(dst, 2)
		writeFingerprintUint(dst, id)
		return
	}
	id := *nextID
	*nextID++
	active[typ] = id
	writeFingerprintTag(dst, 1)
	writeFingerprintUint(dst, id)
	referenceFingerprintValue(dst, *typ, active, nextID)
	delete(active, typ)
}

func fingerprintCompatibilityFixture() Type {
	root := Type{Kind: TypeFunction, Name: "callable", Open: true}
	item := Type{Kind: TypeList}
	row := Type{Kind: TypeRecord, Open: true}
	nested := Type{Kind: TypeTable}
	root.Item = &item
	root.Row = &row
	root.Return = &row
	item.Item = &row
	nested.Row = &row
	row.Fields = []TypeField{
		{Name: "zeta", Optional: true, Type: Type{Kind: TypeList, Item: &root}},
		{Name: "alpha", Type: Type{Kind: TypeTable, Row: &nested}},
		{Name: "middle", Type: primitive("number")},
	}
	root.Fields = []TypeField{
		{Name: "payload", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "child", Type: Type{Kind: TypeList, Item: &row}}}}},
	}
	root.Parameters = []FunctionTypeParameter{
		{Name: "ignoredName", Optional: true, Type: primitive("number")},
		{Name: "otherName", Type: Type{Kind: TypeList, Item: &row}},
	}
	return root
}

func TestIterativeTypeFingerprintMatchesRecursiveReference(t *testing.T) {
	fixtures := []Type{
		primitive("number"),
		{Kind: TypeList, Item: typePointer(primitive("text"))},
		{Kind: TypeRecord, Open: true, Fields: []TypeField{
			{Name: "b", Type: primitive("text")},
			{Name: "a", Optional: true, Type: primitive("number")},
		}},
		fingerprintCompatibilityFixture(),
	}
	for index, fixture := range fixtures {
		got := encodeTypeFingerprint(fixture)
		want := referenceTypeFingerprint(fixture)
		if !bytes.Equal(got, want) {
			t.Errorf("fixture %d: iterative encoding differs from recursive reference\n got: %x\nwant: %x", index, got, want)
		}
	}
}
