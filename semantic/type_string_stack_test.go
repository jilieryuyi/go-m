package semantic

import (
	"fmt"
	"strings"
	"testing"
)

func referenceTypeString(typ Type) string {
	return referenceTypeStringValue(typ, make(map[*Type]bool))
}

func referenceTypeStringPointer(typ *Type, active map[*Type]bool) string {
	if typ == nil {
		return "unknown"
	}
	if active[typ] {
		return "<recursive>"
	}
	active[typ] = true
	defer delete(active, typ)
	return referenceTypeStringValue(*typ, active)
}

func referenceTypeStringValue(typ Type, active map[*Type]bool) string {
	switch typ.Kind {
	case TypeUnknown:
		return "unknown"
	case TypeNever:
		return "never"
	case TypeVariable:
		return typ.Name
	case TypeAny:
		return "any"
	case TypeNull:
		return "null"
	case TypePrimitive:
		return typ.Name
	case TypeNullable:
		if typ.Item == nil {
			return "nullable<unknown>"
		}
		return referenceTypeStringPointer(typ.Item, active) + "?"
	case TypeList:
		if typ.Item == nil {
			return "list<unknown>"
		}
		return "list<" + referenceTypeStringPointer(typ.Item, active) + ">"
	case TypeRecord:
		parts := make([]string, 0, len(typ.Fields))
		for _, field := range typ.Fields {
			name := field.Name
			if field.Optional {
				name = "optional " + name
			}
			parts = append(parts, name+": "+referenceTypeStringValue(field.Type, active))
		}
		open := ""
		if typ.Open {
			open = ", ..."
		}
		return "record{" + strings.Join(parts, ", ") + open + "}"
	case TypeTable:
		if typ.Row == nil {
			return "table<unknown>"
		}
		return "table<" + referenceTypeStringPointer(typ.Row, active) + ">"
	case TypeFunction:
		parts := make([]string, 0, len(typ.Parameters))
		for _, parameter := range typ.Parameters {
			name := parameter.Name
			if parameter.Optional {
				name = "optional " + name
			}
			parts = append(parts, name+": "+referenceTypeStringValue(effectiveFunctionParameterType(parameter), active))
		}
		result := "unknown"
		if typ.Return != nil {
			result = referenceTypeStringPointer(typ.Return, active)
		}
		return "function(" + strings.Join(parts, ", ") + ") as " + result
	default:
		return fmt.Sprintf("type(%d)", typ.Kind)
	}
}

func TestTypeStringMatchesRecursiveReference(t *testing.T) {
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	record := Type{Kind: TypeRecord, Open: true}
	record.Fields = []TypeField{
		{Name: "name", Type: primitive("text")},
		{Name: "items", Optional: true, Type: Type{Kind: TypeList, Item: &record}},
	}
	fixtures := []Type{
		primitive("number"),
		{Kind: TypeNullable, Item: typePointer(primitive("text"))},
		{Kind: TypeList},
		{Kind: TypeTable, Row: typePointer(record)},
		{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "x", Type: primitive("number")},
			{Name: "y", Optional: true, Type: primitive("text")},
		}, Return: typePointer(record)},
		recursive,
		record,
	}
	for index, fixture := range fixtures {
		got := fixture.String()
		want := referenceTypeString(fixture)
		if got != want {
			t.Errorf("fixture %d: String() mismatch\n got: %s\nwant: %s", index, got, want)
		}
	}
}

func TestTypeStringHandlesDeeplyNestedTypes(t *testing.T) {
	const depth = 20000
	typ := primitive("number")
	for index := 0; index < depth; index++ {
		child := typ
		typ = Type{Kind: TypeList, Item: &child}
	}
	want := strings.Repeat("list<", depth) + "number" + strings.Repeat(">", depth)
	if got := typ.String(); got != want {
		t.Fatalf("deep type formatting produced %d bytes, want %d", len(got), len(want))
	}
}
