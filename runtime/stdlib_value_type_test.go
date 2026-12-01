package runtime

import (
	"context"
	"testing"
	"errors"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func evalTypeLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("evaluate %q: %v", source, err) }
	return value
}

func TestValueIsPrimitiveNullableAndListTypes(t *testing.T) {
	tests := []struct { source string; want bool }{
		{`Value.Is(1, type number)`, true},
		{`Value.Is("x", type number)`, false},
		{`Value.Is(null, type nullable number)`, true},
		{`Value.Is(1, type nullable number)`, true},
		{`Value.Is({1, 2}, type {number})`, true},
		{`Value.Is({1, "x"}, type {number})`, false},
		{`Value.Is({}, type {number})`, true},
	}
	for _, test := range tests {
		got, ok := evalTypeLibrary(t, test.source).Logical()
		if !ok || got != test.want { t.Errorf("%s = %v, want %v", test.source, got, test.want) }
	}
}

func TestValueIsRecordTypesAndOptionalFields(t *testing.T) {
	tests := []struct { source string; want bool }{
		{`Value.Is([Name = "Ada"], type [Name = text, optional Age = nullable number])`, true},
		{`Value.Is([Name = "Ada", Age = 37], type [Name = text, Age = number])`, true},
		{`Value.Is([Name = "Ada"], type [Name = text, Age = number])`, false},
		{`Value.Is([Name = "Ada", Extra = true], type [Name = text])`, false},
		{`Value.Is([Name = "Ada", Extra = true], type [Name = text, ...])`, true},
	}
	for _, test := range tests {
		got, ok := evalTypeLibrary(t, test.source).Logical()
		if !ok || got != test.want { t.Errorf("%s = %v, want %v", test.source, got, test.want) }
	}
}

func TestValueAsAndTypeIs(t *testing.T) {
	if got := evalTypeLibrary(t, `Value.As(42, type number)`); got.String() != "42" { t.Fatalf("Value.As = %s", got.String()) }
	if got, ok := evalTypeLibrary(t, `Type.Is(type number, type any)`).Logical(); !ok || !got { t.Fatal("number should be compatible with any") }
	if got, ok := evalTypeLibrary(t, `Type.Is(type text, type number)`).Logical(); !ok || got { t.Fatal("text should not be compatible with number") }
	for _, source := range []string{`Value.As("42", type number)`, `Value.Is(1, 42)`, `Type.Is(type number, 1)`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil); if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}

func TestValueReplaceTypeStoresDeclaredMetadata(t *testing.T) {
	value := evalTypeLibrary(t, `Value.ReplaceType(42, type number)`)
	declared, ok := value.DeclaredType()
	if !ok { t.Fatal("ReplaceType did not attach declared type metadata") }
	if declared.String() != "number" { t.Fatalf("declared type = %s, want number", declared.String()) }
	if value.String() != "42" { t.Fatalf("metadata changed value representation: %s", value.String()) }
	if number, ok := value.Number(); !ok || number.RatString() != "42" { t.Fatal("metadata changed underlying number") }

	// Metadata is isolated from caller mutation and survives ordinary Value copies.
	declared.Name = "text"
	copy := value
	copiedType, ok := copy.DeclaredType()
	if !ok || copiedType.String() != "number" { t.Fatalf("metadata was mutable or lost in copy: %v %v", copiedType, ok) }
}

func TestValueReplaceTypeRejectsNonconformingValues(t *testing.T) {
	program, diagnostics := parser.Parse(`Value.ReplaceType("42", type number)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Fatal("expected incompatible replacement type to fail") }
}


func TestValueMatchesTypeHonorsCancellationDuringListTraversal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	evalContext := NewEvaluationContextWithContext(ctx)
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2))
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	_, err := valueMatchesType(list, semantic.Type{Kind: semantic.TypeList, Item: &number}, evalContext)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled list type check error = %v, want context.Canceled", err)
	}
}

func TestValueMatchesTypeAcceptsNilContext(t *testing.T) {
	matches, err := valueMatchesType(ListValue(NumberFromInt64(1)), semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}, nil)
	if err != nil || !matches {
		t.Fatalf("nil-context type check = %v, %v; want true, nil", matches, err)
	}
}


func TestValueMatchesTableRowTypeIncrementally(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	expectedRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &expectedRow}, NewEvaluationContext())
	if err != nil || !matches { t.Fatalf("matching table type = %v, %v; want true, nil", matches, err) }

	wrongRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}}}}
	matches, err = valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &wrongRow}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if matches { t.Fatal("number table unexpectedly matched text row type") }
}
