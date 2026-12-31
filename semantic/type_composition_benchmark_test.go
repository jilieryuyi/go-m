package semantic

import (
	"fmt"
	"testing"
)

func benchmarkCompositionType(depth int, kind TypeKind) Type {
	result := primitive("number")
	for index := 0; index < depth; index++ {
		child := result
		switch kind {
		case TypeList:
			result = Type{Kind: TypeList, Item: &child}
		case TypeNullable:
			result = Type{Kind: TypeNullable, Item: &child}
		case TypeFunction:
			result = Type{
				Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "value", Type: child}},
				Return: typePointer(primitive("number")),
			}
		case TypeRecord:
			result = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: child}}}
		default:
			panic(fmt.Sprintf("unsupported benchmark kind %d", kind))
		}
	}
	return result
}

func BenchmarkNestedTypeComposition(b *testing.B) {
	for _, depth := range []int{16, 64, 256, 1024} {
		for _, shape := range []struct {
			name string
			kind TypeKind
		}{
			{name: "list", kind: TypeList},
			{name: "nullable", kind: TypeNullable},
			{name: "record", kind: TypeRecord},
			{name: "function", kind: TypeFunction},
		} {
			left := benchmarkCompositionType(depth, shape.kind)
			right := benchmarkCompositionType(depth, shape.kind)
			b.Run(fmt.Sprintf("%s/%d/meet", shape.name, depth), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					if _, ok := narrowerFunctionParameterType(left, right); !ok {
						b.Fatal("unexpected unrepresentable meet")
					}
				}
			})
			b.Run(fmt.Sprintf("%s/%d/join", shape.name, depth), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					if _, ok := joinNestedBranchTypes(left, right); !ok {
						b.Fatal("unexpected unrepresentable join")
					}
				}
			})
		}
	}
}

func TestNestedTypeCompositionPreservesVarianceAcrossCallableBoundaries(t *testing.T) {
	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: "callback",
			Type: Type{Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
				Return: typePointer(primitive("number")),
			},
		}},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("number"))}),
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: "callback",
			Type: Type{Kind: TypeFunction,
				Parameters: []FunctionTypeParameter{{Name: "value", Type: AnyType()}},
				Return: typePointer(AnyType()),
			},
		}},
		Return: typePointer(Type{Kind: TypeList, Item: typePointer(AnyType())}),
	}

	meet, ok := narrowerFunctionParameterType(left, right)
	if !ok {
		t.Fatal("nested callable meet should be representable")
	}
	if meet.Parameters[0].Type.Kind != TypeFunction ||
		meet.Parameters[0].Type.Parameters[0].Type.Kind != TypePrimitive ||
		meet.Parameters[0].Type.Parameters[0].Type.Name != "number" ||
		meet.Parameters[0].Type.Return == nil ||
		meet.Parameters[0].Type.Return.Kind != TypeAny {
		t.Fatalf("nested callable parameter variance mismatch: %s", meet.String())
	}

	join, ok := joinFunctionBranchTypes(left, right)
	if !ok {
		t.Fatal("nested callable join should be representable")
	}
	if join.Parameters[0].Type.Kind != TypeFunction ||
		join.Parameters[0].Type.Parameters[0].Type.Kind != TypeAny ||
		join.Parameters[0].Type.Return == nil ||
		join.Parameters[0].Type.Return.Kind != TypePrimitive ||
		join.Parameters[0].Type.Return.Name != "number" {
		t.Fatalf("nested callable branch variance mismatch: %s", join.String())
	}
}


func BenchmarkMergeTypesAtomic(b *testing.B) {
	cases := []struct {
		name string
		left, right Type
	}{
		{name: "same-primitive", left: primitive("number"), right: primitive("number")},
		{name: "different-primitive", left: primitive("number"), right: primitive("text")},
		{name: "unknown-never", left: UnknownType(), right: NeverType()},
		{name: "null-primitive", left: Type{Kind: TypeNull}, right: primitive("number")},
	}
	for _, test := range cases {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				_ = MergeTypes(test.left, test.right)
			}
		})
	}
}


func benchmarkWideRecord(width int, prefix string) Type {
	fields := make([]TypeField, width)
	for index := range fields {
		fields[index] = TypeField{
			Name: fmt.Sprintf("%s_%06d", prefix, index),
			Type: primitive("number"),
		}
	}
	return Type{Kind: TypeRecord, Fields: fields}
}

func BenchmarkMergeTypesWideRecord(b *testing.B) {
	for _, width := range []int{10, 100, 1000, 10000} {
		left := benchmarkWideRecord(width, "field")
		right := benchmarkWideRecord(width, "field")
		// Add a disjoint half-width tail to exercise optional right-only fields.
		right.Fields = append(right.Fields, benchmarkWideRecord(width/2, "extra").Fields...)
		b.Run(fmt.Sprintf("width-%d", width), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				merged := MergeTypes(left, right)
				if merged.Kind != TypeRecord {
					b.Fatal("expected record result")
				}
			}
		})
	}
}
