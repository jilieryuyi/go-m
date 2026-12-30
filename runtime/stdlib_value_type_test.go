package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func evalTypeLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate %q: %v", source, err)
	}
	return value
}

func TestValueIsPrimitiveNullableAndListTypes(t *testing.T) {
	tests := []struct {
		source string
		want   bool
	}{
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
		if !ok || got != test.want {
			t.Errorf("%s = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestValueIsRecordTypesAndOptionalFields(t *testing.T) {
	tests := []struct {
		source string
		want   bool
	}{
		{`Value.Is([Name = "Ada"], type [Name = text, optional Age = nullable number])`, true},
		{`Value.Is([Name = "Ada", Age = 37], type [Name = text, Age = number])`, true},
		{`Value.Is([Name = "Ada"], type [Name = text, Age = number])`, false},
		{`Value.Is([Name = "Ada", Extra = true], type [Name = text])`, false},
		{`Value.Is([Name = "Ada", Extra = true], type [Name = text, ...])`, true},
	}
	for _, test := range tests {
		got, ok := evalTypeLibrary(t, test.source).Logical()
		if !ok || got != test.want {
			t.Errorf("%s = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestValueAsAndTypeIs(t *testing.T) {
	if got := evalTypeLibrary(t, `Value.As(42, type number)`); got.String() != "42" {
		t.Fatalf("Value.As = %s", got.String())
	}
	if got, ok := evalTypeLibrary(t, `Type.Is(type number, type any)`).Logical(); !ok || !got {
		t.Fatal("number should be compatible with any")
	}
	if got, ok := evalTypeLibrary(t, `Type.Is(type text, type number)`).Logical(); !ok || got {
		t.Fatal("text should not be compatible with number")
	}
	for _, source := range []string{`Value.As("42", type number)`, `Value.Is(1, 42)`, `Type.Is(type number, 1)`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestValueReplaceTypeStoresDeclaredMetadata(t *testing.T) {
	value := evalTypeLibrary(t, `Value.ReplaceType(42, type number)`)
	declared, ok := value.DeclaredType()
	if !ok {
		t.Fatal("ReplaceType did not attach declared type metadata")
	}
	if declared.String() != "number" {
		t.Fatalf("declared type = %s, want number", declared.String())
	}
	if value.String() != "42" {
		t.Fatalf("metadata changed value representation: %s", value.String())
	}
	if number, ok := value.Number(); !ok || number.RatString() != "42" {
		t.Fatal("metadata changed underlying number")
	}

	// Metadata is isolated from caller mutation and survives ordinary Value copies.
	declared.Name = "text"
	copy := value
	copiedType, ok := copy.DeclaredType()
	if !ok || copiedType.String() != "number" {
		t.Fatalf("metadata was mutable or lost in copy: %v %v", copiedType, ok)
	}
}

func TestValueReplaceTypeRejectsNonconformingValues(t *testing.T) {
	program, diagnostics := parser.Parse(`Value.ReplaceType("42", type number)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected incompatible replacement type to fail")
	}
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

func TestNativeArgumentAdmissionAllowsUnconstrainedLazySchemaFields(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{
		{Name: "id", TypeName: "any"},
		{Name: "amount", Type: &numberType},
	}, func() (TableRowIterator, error) {
		factoryCalls++
		return &p10481TypeCheckLifecycleIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tableType := semantic.Type{
		Kind: semantic.TypeTable,
		Row: &semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
			{Name: "id", Type: semantic.AnyType()},
			{Name: "amount", Type: numberType},
		}},
	}
	function := &NativeFunction{
		Name:       "AcceptPartiallyTypedLazyTable",
		Parameters: []NativeParameter{{Name: "table", Type: &tableType}},
		Implementation: func([]Value) (Value, error) {
			return LogicalValue(true), nil
		},
	}
	if _, err := function.Invoke([]Value{TableValue(table)}, NewEvaluationContext()); err != nil {
		t.Fatalf("native argument validation: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("native argument validation opened partially typed source %d times, want 0", factoryCalls)
	}
}

func TestLazyNativeArgumentValidationDoesNotConsumeTypedLazyTable(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id", Type: &numberType}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &p10481TypeCheckLifecycleIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tableType := semantic.Type{
		Kind: semantic.TypeTable,
		Row: &semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
			Name: "id", Type: numberType,
		}}},
	}
	function := &NativeFunction{
		Name:       "AcceptTypedLazyTable",
		Parameters: []NativeParameter{{Name: "table", Type: &tableType}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			if _, err := arguments[0].Force(context); err != nil {
				return Value{}, err
			}
			return LogicalValue(true), nil
		},
	}
	argument := NewThunk(func(*EvaluationContext) (Value, error) {
		return TableValue(table), nil
	})
	if _, err := function.InvokeWithThunks([]*Thunk{argument}, NewEvaluationContext()); err != nil {
		t.Fatalf("lazy native invocation: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("lazy native argument validation opened source %d times, want 0", factoryCalls)
	}
}

func TestValueMatchesTableRowTypeIncrementally(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	expectedRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &expectedRow}, NewEvaluationContext())
	if err != nil || !matches {
		t.Fatalf("matching table type = %v, %v; want true, nil", matches, err)
	}

	wrongRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}}}}
	matches, err = valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &wrongRow}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("number table unexpectedly matched text row type")
	}
}

func TestNativeArgumentValidationDoesNotConsumeTypedLazyTable(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	wrongRow := mustRecord(t, RecordField{Name: "id", Value: TextValue("not a number")})
	source := &p10481TypeCheckLifecycleIterator{row: wrongRow}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id", Type: &numberType}}, func() (TableRowIterator, error) {
		factoryCalls++
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	tableType := semantic.Type{
		Kind: semantic.TypeTable,
		Row: &semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
			Name: "id", Type: numberType,
		}}},
	}
	function := &NativeFunction{
		Name:       "AcceptTypedLazyTable",
		Parameters: []NativeParameter{{Name: "table", Type: &tableType}},
		Implementation: func([]Value) (Value, error) {
			return LogicalValue(true), nil
		},
	}
	if _, err := function.Invoke([]Value{TableValue(table)}, NewEvaluationContext()); err != nil {
		t.Fatalf("native argument validation: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("native argument validation opened lazy source %d times, want 0", factoryCalls)
	}

	// The schema-only admission is not permission to publish invalid rows.
	// The ordinary validating iterator must still enforce the concrete value.
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, _, nextErr := iterator.Next(NewEvaluationContext())
	if !errors.Is(nextErr, ErrTypeMismatch) {
		t.Fatalf("typed lazy row Next error = %v, want ErrTypeMismatch", nextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("typed lazy iterator Close: %v", err)
	}
}

func TestValueMatchesTableRowCountsTowardTypeCheckDepth(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	expectedRow := semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{{
			Name: "id",
			Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
		}},
	}
	_, err = valueMatchesTableTypeAtDepth(TableValue(table), expectedRow, NewEvaluationContext(), maxValueTypeCheckDepth, false)
	if !errors.Is(err, ErrValueTypeCheckDepthLimit) {
		t.Fatalf("table row depth error = %v, want ErrValueTypeCheckDepthLimit", err)
	}
}

func TestTypeReflectionStandardLibrary(t *testing.T) {
	if got, ok := evalTypeLibrary(t, `Type.IsNullable(type nullable number)`).Logical(); !ok || !got {
		t.Fatal("Type.IsNullable did not recognize nullable number")
	}
	nonNullable := evalTypeLibrary(t, `Type.NonNullable(type nullable number)`)
	if info, ok := nonNullable.TypeInfo(); !ok || info.String() != "number" {
		t.Fatalf("Type.NonNullable = %v, want type number", nonNullable)
	}
	listItem := evalTypeLibrary(t, `Type.ListItem(type {number})`)
	if info, ok := listItem.TypeInfo(); !ok || info.String() != "number" {
		t.Fatalf("Type.ListItem = %v, want type number", listItem)
	}
	tableRow := evalTypeLibrary(t, `Type.TableRow(type table [id = number])`)
	if info, ok := tableRow.TypeInfo(); !ok || info.String() != "record{id: number}" {
		t.Fatalf("Type.TableRow = %v", tableRow)
	}
	fields := evalTypeLibrary(t, `Type.RecordFields(type [Name = text, optional Age = number])`)
	nameDescriptor, found := fields.Field("Name")
	if !found {
		t.Fatal("Type.RecordFields omitted Name")
	}
	nameType, found := nameDescriptor.Field("Type")
	if !found {
		t.Fatal("Name descriptor omitted Type")
	}
	if info, ok := nameType.TypeInfo(); !ok || info.String() != "text" {
		t.Fatalf("Name.Type = %v", nameType)
	}
	ageDescriptor, found := fields.Field("Age")
	if !found {
		t.Fatal("Type.RecordFields omitted Age")
	}
	optional, found := ageDescriptor.Field("Optional")
	if !found {
		t.Fatal("Age descriptor omitted Optional")
	}
	if value, ok := optional.Logical(); !ok || !value {
		t.Fatal("Age.Optional should be true")
	}

	parameters := evalTypeLibrary(t, `Type.FunctionParameters(type function (x as number, optional y as text) as logical)`)
	yDescriptor, found := parameters.Field("y")
	if !found {
		t.Fatal("Type.FunctionParameters omitted y")
	}
	yOptional, found := yDescriptor.Field("Optional")
	if value, ok := yOptional.Logical(); !ok || !value {
		t.Fatal("y.Optional should be true")
	}
	functionReturn := evalTypeLibrary(t, `Type.FunctionReturn(type function (x as number) as logical)`)
	if info, ok := functionReturn.TypeInfo(); !ok || info.String() != "logical" {
		t.Fatalf("Type.FunctionReturn = %v", functionReturn)
	}
}

func TestTypeReflectionRejectsWrongTypeKinds(t *testing.T) {
	for _, source := range []string{
		`Type.ListItem(type number)`,
		`Type.TableRow(type number)`,
		`Type.RecordFields(type number)`,
		`Type.FunctionParameters(type number)`,
		`Type.FunctionReturn(type number)`,
		`Type.IsNullable(1)`,
		`Type.NonNullable(1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected type-kind error", source)
		}
	}
}

func TestTypeConstructionRoundTrips(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"nullable", `Type.ForNullable(type number)`, "number?"},
		{"list", `Type.ForList(type number)`, "list<number>"},
		{"table", `Type.ForTable(type [id = number, optional note = text])`, "table<record{id: number, optional note: text}>"},
		{"record", `Type.ForRecord([Name = type text, Age = [Type = type number, Optional = true]])`, "record{Name: text, optional Age: number}"},
		// P37: optional function parameter types render through their
		// effective (implicitly nullable) domain, so `optional y as text`
		// prints as `optional y: text?`.
		{"function", `Type.ForFunction([x = type number, y = [Type = type text, Optional = true]], type logical)`, "function(x: number, optional y: text?) as logical"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := evalTypeLibrary(t, tc.source)
			info, ok := got.TypeInfo()
			if !ok || info.String() != tc.want {
				t.Fatalf("%s = %v, want type %s", tc.source, got, tc.want)
			}
		})
	}
}

func TestTypeConstructionReflectionRoundTrip(t *testing.T) {
	record := evalTypeLibrary(t, `Type.ForRecord(Type.RecordFields(type [Name = text, optional Age = number]))`)
	recordInfo, ok := record.TypeInfo()
	if !ok || recordInfo.String() != "record{Name: text, optional Age: number}" {
		t.Fatalf("record round trip = %v", record)
	}

	function := evalTypeLibrary(t, `Type.ForFunction(Type.FunctionParameters(type function (x as number, optional y as text) as logical), Type.FunctionReturn(type function (x as number, optional y as text) as logical))`)
	functionInfo, ok := function.TypeInfo()
	if !ok || functionInfo.String() != "function(x: number, optional y: text?) as logical" {
		t.Fatalf("function round trip = %v", function)
	}

	list := evalTypeLibrary(t, `Type.ForList(Type.ListItem(type {number}))`)
	listInfo, ok := list.TypeInfo()
	if !ok || listInfo.String() != "list<number>" {
		t.Fatalf("list round trip = %v", list)
	}
}

func TestTypeForValueInfersNestedAndDeclaredTypes(t *testing.T) {
	cases := []struct{ source, want string }{
		{`Type.ForValue(42)`, "number"},
		{`Type.ForValue("hello")`, "text"},
		{`Type.ForValue({1, 2, 3})`, "list<number>"},
		{`Type.ForValue([Name = "Ada", Age = 37])`, "record{Name: text, Age: number}"},
		{`Type.ForValue({1, null})`, "list<number?>"},
		{`Type.ForValue(Value.ReplaceType(42, type nullable number))`, "number?"},
	}
	for _, tc := range cases {
		got := evalTypeLibrary(t, tc.source)
		info, ok := got.TypeInfo()
		if !ok || info.String() != tc.want {
			t.Errorf("%s = %v, want type %s", tc.source, got, tc.want)
		}
	}
}

func TestTypeForValueCoversOpaqueAndAnnotatedRuntimeKinds(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	exports := lazyRecordValue([]LazyRecordField{
		{Name: "Answer", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(42), nil
		})},
	})
	embedded, err := EmbeddedDocumentValue(&EmbeddedDocument{document: &LinkedDocument{exports: exports}})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		value Value
		want  string
	}{
		{"function", FunctionValue(metadataTestCallable{}), "function"},
		{"type", TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}), "type"},
		{"error", ErrorValue("failure", TextValue("reason")), "any"},
		{"table", TableValue(table), "table<record{id: number}>"},
		{"embedded document", embedded, "record{Answer: number}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inferred, err := inferRuntimeValueType(test.value, NewEvaluationContext(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := inferred.String(); got != test.want {
				t.Fatalf("inferred type = %s, want %s", got, test.want)
			}
		})
	}

	annotated, err := NumberFromInt64(7).WithMetadata(mustMetadataRecord(t, "annotation"))
	if err != nil {
		t.Fatal(err)
	}
	inferred, err := inferRuntimeValueType(annotated, NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if inferred.String() != "number" {
		t.Fatalf("ordinary metadata changed inferred type to %s", inferred.String())
	}

	declared := annotated.WithDeclaredType(semantic.NullableType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}))
	inferred, err = inferRuntimeValueType(declared, NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if inferred.String() != "number?" {
		t.Fatalf("declared type annotation was ignored: %s", inferred.String())
	}
}

func TestTypeConstructorsRejectInvalidDescriptors(t *testing.T) {
	for _, source := range []string{
		`Type.ForList(1)`,
		`Type.ForNullable(1)`,
		`Type.ForTable(type number)`,
		`Type.ForRecord([x = 1])`,
		`Type.ForRecord([x = [Type = type number, Optional = "yes"]])`,
		`Type.ForFunction([x = type number], 1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected validation error", source)
		}
	}
}

func TestTypeForValueHandlesHeterogeneousAndEmptyLists(t *testing.T) {
	heterogeneous := evalTypeLibrary(t, `Type.ForValue({1, "x"})`)
	if info, ok := heterogeneous.TypeInfo(); !ok || info.String() != "list<any>" {
		t.Fatalf("heterogeneous list inference = %v, want type list<any>", heterogeneous)
	}
	empty := evalTypeLibrary(t, `Type.ForValue({})`)
	if info, ok := empty.TypeInfo(); !ok || info.String() != "list<unknown>" {
		t.Fatalf("empty list inference = %v, want type list<unknown>", empty)
	}
}

func TestTypeForValueInfersTableSchemaWithoutReadingRows(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "note", TypeName: "text", Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	inferred, err := inferRuntimeValueType(TableValue(table), NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if inferred.String() != "table<record{id: number, optional note: text}>" {
		t.Fatalf("table schema inference = %s", inferred.String())
	}
}

func TestTypeForRecordSupportsOpenRecords(t *testing.T) {
	got := evalTypeLibrary(t, `Type.ForRecord([Name = type text], true)`)
	info, ok := got.TypeInfo()
	if !ok || info.String() != "record{Name: text, ...}" {
		t.Fatalf("open record constructor = %v", got)
	}
	closed := evalTypeLibrary(t, `Type.ForRecord([Name = type text], false)`)
	closedInfo, ok := closed.TypeInfo()
	if !ok || closedInfo.String() != "record{Name: text}" {
		t.Fatalf("closed record constructor = %v", closed)
	}
}

func TestTypeForValueUsesTableSchemaTypeNames(t *testing.T) {
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
		{Name: "active", TypeName: "logical"},
		{Name: "optionalValue", TypeName: "nullable number", Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	inferred, err := inferRuntimeValueType(TableValue(table), NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "table<record{id: number, label: text, active: logical, optional optionalValue: number?}>"
	if inferred.String() != want {
		t.Fatalf("table type = %s, want %s", inferred.String(), want)
	}
}

func TestValueIsChecksTableSchemaTypeNames(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "text"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	row := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &row}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("text schema unexpectedly matched numeric table row type")
	}
}

func TestTypeForRecordOpenArgumentMustBeLogicalOrNull(t *testing.T) {
	for _, source := range []string{
		`Type.ForRecord([Name = type text], "yes")`,
		`Type.ForRecord([Name = type text], 1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected logical argument validation error", source)
		}
	}
}

func TestRuntimeTypeInferenceUsesContextForDynamicLists(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 2 {
			return Value{}, false, nil
		}
		if err := ctx.consumeBytes(64); err != nil {
			return Value{}, false, err
		}
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	limited := NewEvaluationContextWithLimits(nil, 10, 64)
	if _, err := inferRuntimeValueType(list, limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("low-budget type inference error = %v, want byte limit", err)
	}
	retry := NewEvaluationContextWithLimits(nil, 10, 192)
	inferred, err := inferRuntimeValueType(list, retry, 0)
	if err != nil {
		t.Fatalf("type inference retry: %v", err)
	}
	if inferred.String() != "list<number>" {
		t.Fatalf("inferred type = %s, want list<number>", inferred.String())
	}
	if calls != 4 {
		t.Fatalf("generator calls = %d, want 4 including failed attempt and completion probe", calls)
	}
}

func TestValueCompareUsesSharedSortableOrdering(t *testing.T) {
	cases := []struct {
		source string
		want   int64
	}{
		{`Value.Compare(null, 1)`, -1}, {`Value.Compare(1, null)`, 1}, {`Value.Compare(null, null)`, 0},
		{`Value.Compare(2, 10)`, -1}, {`Value.Compare("alpha", "beta")`, -1},
		{`Value.Compare(false, true)`, -1}, {`Value.Compare(true, false)`, 1},
	}
	for _, tc := range cases {
		got := evalTypeLibrary(t, tc.source)
		number, ok := got.Number()
		if !ok || !number.IsInt() || !number.Num().IsInt64() || number.Num().Int64() != tc.want {
			t.Errorf("%s = %v, want %d", tc.source, got, tc.want)
		}
	}
}

func TestValueCompareRejectsUnsupportedAndHeterogeneousValues(t *testing.T) {
	for _, source := range []string{`Value.Compare(1, "1")`, `Value.Compare({}, {})`, `Value.Compare([a = 1], [a = 1])`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected comparison error", source)
		}
	}
}

func TestValueFromTextParsesAndEvaluatesMExpressions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Value.FromText("1 + 2")`, `3`},
		{`Value.FromText("let x = 4, y = 5 in x * y")`, `20`},
		{`Value.FromText("[Name = ""Ada"", Age = 37]")`, `[Name = "Ada", Age = 37]`},
		{`Value.FromText("Number.Abs(-12)", "en-US")`, `12`},
		{`Value.FromText("{1, 2, 3}")`, `{1, 2, 3}`},
	}
	for _, test := range tests {
		got := evalTypeLibrary(t, test.source)
		if rendered := materializedDiagnostic(t, got); rendered != test.want {
			t.Errorf("%s = %s, want %s", test.source, rendered, test.want)
		}
	}
}

func TestValueFromTextRejectsInvalidSourceAndArguments(t *testing.T) {
	for _, source := range []string{
		`Value.FromText(1)`,
		`Value.FromText("1", 42)`,
		`Value.FromText("1", "fr-FR")`,
		`Value.FromText("let x = in x")`,
		`Value.FromText("section Test; shared x = 1;")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected parse/argument error", source)
		}
	}
}

func TestValueFromTextChargesSharedByteBudget(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 4)
	_, err := valueFromText([]Value{TextValue("1 + 2")}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Value.FromText low byte budget error = %v, want ErrEvaluationByteLimit", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed byte charge consumed %d bytes, want 0", got)
	}
}

func TestValueFromTextRejectsOversizedSourceBeforeParsing(t *testing.T) {
	source := strings.Repeat(" ", MaxValueFromTextSourceBytes+1)
	_, err := valueFromText([]Value{TextValue(source)}, NewEvaluationContext())
	if !errors.Is(err, ErrValueFromTextSourceTooLarge) {
		t.Fatalf("oversized source error = %v, want ErrValueFromTextSourceTooLarge", err)
	}
}

func TestValueFromTextHonorsCallerCancellationBeforeParsing(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithContext(host)
	_, err := valueFromText([]Value{TextValue("1 + 2")}, evaluation)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Value.FromText error = %v, want context.Canceled", err)
	}
}

func TestTypeForValueCanonicalizesNullableHeterogeneousElements(t *testing.T) {
	cases := []struct {
		name, source, want string
	}{
		{
			name:   "different nullable primitives",
			source: `Type.ForValue({Value.ReplaceType(1, type nullable number), Value.ReplaceType("x", type nullable text)})`,
			want:   "list<any>",
		},
		{
			name:   "nullable any and concrete",
			source: `Type.ForValue({Value.ReplaceType(1, type nullable any), 2})`,
			want:   "list<any>",
		},
		{
			name:   "null with nullable primitive",
			source: `Type.ForValue({Value.ReplaceType(1, type nullable number), null})`,
			want:   "list<number?>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := evalTypeLibrary(t, tc.source)
			info, ok := got.TypeInfo()
			if !ok || info.String() != tc.want {
				t.Fatalf("%s = %v, want type %s", tc.source, got, tc.want)
			}
		})
	}
}

func TestMergeInferredTypesMatchesCanonicalSchemaJoin(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(number)}
	nullableText := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(text)}
	cases := []struct {
		name        string
		left, right semantic.Type
		want        string
	}{
		{name: "nullable incompatible primitives", left: nullableNumber, right: nullableText, want: "any"},
		{name: "nullable any absorbs concrete", left: semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.AnyType())}, right: number, want: "any"},
		{name: "null and nullable", left: semantic.Type{Kind: semantic.TypeNull}, right: nullableNumber, want: "number?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeInferredTypes(tc.left, tc.right)
			if got.String() != tc.want {
				t.Fatalf("mergeInferredTypes = %s, want %s", got.String(), tc.want)
			}
		})
	}
}

func TestSemanticTypeFromNameParsesCanonicalNullableSuffix(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{name: "number?", want: "number?"},
		{name: "nullable number", want: "number?"},
		{name: "number??", want: "number?"},
		{name: "any?", want: "any"},
		{name: "unknown?", want: "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := semanticTypeFromName(tc.name).String(); got != tc.want {
				t.Fatalf("semanticTypeFromName(%q) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestTypeForValueAndSchemaChecksLegacyNullableTypeName(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "score", TypeName: "number?"}}, []Value{
		mustRecord(t, RecordField{Name: "score", Value: NullValue()}),
	})
	if err != nil {
		t.Fatal(err)
	}
	inferred, err := inferRuntimeValueType(TableValue(table), NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := inferred.String(), "table<record{score: number?}>"; got != want {
		t.Fatalf("inferred table type = %q, want %q", got, want)
	}

	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "score",
		Type: semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})},
	}}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &rowType}, NewEvaluationContext())
	if err != nil || !matches {
		t.Fatalf("nullable legacy schema conformance = %v, %v; want true, nil", matches, err)
	}
}

func TestTypeForNullableCanonicalizesAnyNullUnknownAndNestedTypes(t *testing.T) {
	cases := []struct{ source, want string }{
		{`Type.ForNullable(type any)`, "any"},
		{`Type.ForNullable(type null)`, "null"},
		{`Type.ForNullable(type unknown)`, "unknown"},
		{`Type.ForNullable(type nullable number)`, "number?"},
		{`Type.ForNullable(type number)`, "number?"},
	}
	for _, tc := range cases {
		t.Run(tc.want+"_"+tc.source, func(t *testing.T) {
			got := evalTypeLibrary(t, tc.source)
			info, ok := got.TypeInfo()
			if !ok || info.String() != tc.want {
				t.Fatalf("%s = %v, want type %s", tc.source, got, tc.want)
			}
		})
	}
}

func TestSemanticTypeFromNameCanonicalizesNullableTopTypes(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"any?", "any"}, {"unknown?", "unknown"}, {"null?", "null"},
		{"nullable any", "any"}, {"nullable null", "null"},
		{"nullable number", "number?"}, {"number??", "number?"},
	} {
		if got := semanticTypeFromName(tc.input).String(); got != tc.want {
			t.Errorf("semanticTypeFromName(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestValueIsChecksInterpretedFunctionSignatures(t *testing.T) {
	tests := []struct {
		source string
		want   bool
	}{
		{`let f = (x as number) as number => x in Value.Is(f, type function (x as number) as number)`, true},
		{`let f = (x as number) as number => x in Value.Is(f, type function (x as text) as number)`, false},
		{`let f = (x as number) as text => "ok" in Value.Is(f, type function (x as number) as number)`, false},
		{`let f = (optional x as number) as number => 1 in Value.Is(f, type function (optional x as number) as number)`, true},
		{`let f = (x as number) as number => x in Value.Is(f, type function (optional x as number) as number)`, false},
	}
	for _, test := range tests {
		got, ok := evalTypeLibrary(t, test.source).Logical()
		if !ok || got != test.want {
			t.Errorf("%s = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestValueIsFunctionTypeAcceptsNativeCallableShape(t *testing.T) {
	fn := &NativeFunction{
		Name:           "native",
		Parameters:     []NativeParameter{{Name: "value"}, {Name: "fallback", Optional: true}},
		Implementation: func([]Value) (Value, error) { return NullValue(), nil },
	}
	actual := fn.FunctionType()
	if actual.Kind != semantic.TypeFunction || len(actual.Parameters) != 2 ||
		actual.Parameters[0].Optional || !actual.Parameters[1].Optional {
		t.Fatalf("native function signature = %#v", actual)
	}
	expected := semantic.Type{
		Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{
			{Name: "value", Type: semantic.UnknownType()},
			{Name: "fallback", Type: semantic.UnknownType(), Optional: true},
		},
		Return: typePointer(semantic.UnknownType()),
	}
	if !semantic.IsAssignable(actual, expected) {
		t.Fatalf("native signature %s should satisfy %s", actual.String(), expected.String())
	}
}

func TestValueIsRejectsIncompatibleNamedFunctionParameters(t *testing.T) {
	// P9-01: formal parameter names are not part of the function-type
	// conformance relation, so only arity/optionality/domain/return mismatches
	// reject an interpreted closure.
	tests := []struct {
		source string
		want   bool
	}{
		{`let f = (value as number) as number => value in Value.Is(f, type function (value as number) as number)`, true},
		{`let f = (value as number) as number => value in Value.Is(f, type function (input as number) as number)`, true},
		{`let f = (optional value as number) as number => 1 in Value.Is(f, type function (optional input as number) as number)`, true},
		{`let f = (value as number) as number => value in Value.Is(f, type function (value as number, optional extra as number) as number)`, false},
		{`let f = (value as number) as number => value in Value.Is(f, type function (input as text) as number)`, false},
	}
	for _, test := range tests {
		got, ok := evalTypeLibrary(t, test.source).Logical()
		if !ok || got != test.want {
			t.Errorf("%s = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestFunctionTypeReflectionReportsDeclaredParameterAndReturnTypes(t *testing.T) {
	context := NewEvaluationContext()
	parameters := evalTypeLibrary(t, `Type.FunctionParameters(type function (value as number, optional fallback as text) as logical)`)
	valueParameter, found, err := parameters.FieldWithContext("value", context)
	if err != nil || !found {
		t.Fatalf("value parameter reflection = %v, %v, %v", valueParameter, found, err)
	}
	valueType, found, err := valueParameter.FieldWithContext("Type", context)
	if err != nil || !found {
		t.Fatalf("value parameter type reflection = %v, %v, %v", valueType, found, err)
	}
	valueTypeInfo, ok := valueType.TypeInfo()
	if !ok || valueTypeInfo.String() != "number" {
		t.Fatalf("value parameter type = %v, want number", valueType)
	}
	fallback, found, err := parameters.FieldWithContext("fallback", context)
	if err != nil || !found {
		t.Fatalf("fallback parameter reflection = %v, %v, %v", fallback, found, err)
	}
	optional, found, err := fallback.FieldWithContext("Optional", context)
	if err != nil || !found {
		t.Fatalf("fallback optional reflection = %v, %v, %v", optional, found, err)
	}
	isOptional, valid := optional.Logical()
	if !valid || !isOptional {
		t.Fatalf("fallback optional = %v, want true", optional)
	}
	result := evalTypeLibrary(t, `Type.FunctionReturn(type function (value as number, optional fallback as text) as logical)`)
	resultInfo, ok := result.TypeInfo()
	if !ok || resultInfo.String() != "logical" {
		t.Fatalf("function return reflection = %v, want type logical", result)
	}
}

func standardLibraryNativeForTest(t *testing.T, moduleName, functionName string) *NativeFunction {
	t.Helper()
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	module, ok := modules[moduleName]
	if !ok {
		t.Fatalf("standard library module %q missing", moduleName)
	}
	value, found, err := module.FieldWithContext(functionName, NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("%s.%s lookup = %v, %v, %v", moduleName, functionName, value, found, err)
	}
	callable, ok := value.Function()
	if !ok {
		t.Fatalf("%s.%s is not callable", moduleName, functionName)
	}
	native, ok := callable.(*NativeFunction)
	if !ok {
		t.Fatalf("%s.%s is not a native function", moduleName, functionName)
	}
	return native
}

func TestStandardLibraryTypedSignaturesMatchNativeDescriptors(t *testing.T) {
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatal(err)
	}
	typedCount := 0
	for moduleName, module := range modules {
		fields, ok := module.Fields()
		if !ok {
			continue
		}
		for _, field := range fields {
			value := field.Value
			callable, ok := value.Function()
			if !ok {
				continue
			}
			function, ok := callable.(*NativeFunction)
			if !ok || function == nil {
				continue
			}
			typed := function.ReturnType != nil
			for _, parameter := range function.Parameters {
				if parameter.Type != nil {
					typed = true
				}
			}
			if !typed {
				continue
			}
			typedCount++
			if function.ReturnType == nil {
				t.Errorf("%s.%s has parameter types but no return type", moduleName, field.Name)
				continue
			}
			signature := function.FunctionType()
			if len(signature.Parameters) != len(function.Parameters) {
				t.Errorf("%s.%s reflected %d parameters, native descriptor has %d", moduleName, field.Name, len(signature.Parameters), len(function.Parameters))
				continue
			}
			for index, parameter := range function.Parameters {
				reflected := signature.Parameters[index]
				if parameter.Type == nil {
					t.Errorf("%s.%s parameter %q has no declared type", moduleName, field.Name, parameter.Name)
				}
				if reflected.Name != parameter.Name {
					t.Errorf("%s.%s parameter %d name = %q, want %q", moduleName, field.Name, index, reflected.Name, parameter.Name)
				}
				if reflected.Optional != parameter.Optional {
					t.Errorf("%s.%s parameter %q optional flag drifted", moduleName, field.Name, parameter.Name)
				}
				if reflected.Type.Kind == semantic.TypeUnknown {
					t.Errorf("%s.%s parameter %q has unknown reflected type", moduleName, field.Name, parameter.Name)
				}
			}
			if signature.Return == nil || signature.Return.Kind == semantic.TypeUnknown {
				t.Errorf("%s.%s has no concrete reflected return type", moduleName, field.Name)
			}
		}
	}
	if typedCount < 95 {
		t.Fatalf("typed standard-library functions = %d, want at least 95", typedCount)
	}
}

func declarativeTestTypeMatches(actual semantic.Type, expected string) bool {
	if strings.HasSuffix(expected, "?") {
		if actual.Kind != semantic.TypeNullable || actual.Item == nil {
			return false
		}
		return declarativeTestTypeMatches(*actual.Item, strings.TrimSuffix(expected, "?"))
	}
	switch expected {
	case "any":
		return actual.Kind == semantic.TypeAny || actual.Kind == semantic.TypeVariable || (actual.Kind == semantic.TypePrimitive && actual.Name == "any")
	case "list":
		return actual.Kind == semantic.TypeList
	case "table":
		return actual.Kind == semantic.TypeTable
	case "record":
		return actual.Kind == semantic.TypeRecord
	case "function":
		return actual.Kind == semantic.TypeFunction || (actual.Kind == semantic.TypePrimitive && actual.Name == "function")
	}
	if actual.Kind == semantic.TypeNullable && actual.Item != nil {
		return declarativeTestTypeMatches(*actual.Item, expected)
	}
	return actual.Kind == semantic.TypePrimitive && actual.Name == expected
}

func TestCoreStandardLibraryFunctionsExposeDeclarativeSignatures(t *testing.T) {
	cases := []struct {
		module, name string
		parameters   []string
		result       string
	}{
		{"Number", "Abs", []string{"number"}, "number"},
		{"Text", "Length", []string{"text"}, "number"},
		{"List", "Count", []string{"list"}, "number"},
		{"List", "Transform", []string{"list", "function"}, "list"},
		{"List", "Select", []string{"list", "function"}, "list"},
		{"Number", "Sign", []string{"number"}, "number"},
		{"Number", "Min", []string{"number", "number"}, "number"},
		{"Number", "Max", []string{"number", "number"}, "number"},
		{"Logical", "Not", []string{"logical"}, "logical"},
		{"Logical", "ToText", []string{"logical"}, "text"},
		{"Text", "Upper", []string{"text"}, "text"},
		{"Text", "Lower", []string{"text"}, "text"},
		{"Text", "Trim", []string{"text"}, "text"},
		{"List", "IsEmpty", []string{"list"}, "logical"},
		{"List", "Reverse", []string{"list"}, "list"},
		{"List", "AllTrue", []string{"list"}, "logical"},
		{"List", "AnyTrue", []string{"list"}, "logical"},
		{"List", "Accumulate", []string{"list", "any", "function"}, "any"},
		{"List", "TransformMany", []string{"list", "function", "function"}, "list"},
		{"List", "Generate", []string{"function", "function", "function", "function"}, "list"},
		{"Record", "FieldCount", []string{"record"}, "number"},
		{"Record", "FieldValues", []string{"record"}, "list"},
		{"Record", "ToList", []string{"record"}, "list"},
		{"Record", "FromList", []string{"list", "any"}, "record"},
		{"Record", "ToTable", []string{"record"}, "table"},
		{"Record", "FromTable", []string{"table"}, "record"},
		{"Number", "FromText", []string{"text", "any"}, "number"},
		{"Number", "From", []string{"any", "any"}, "number"},
		{"Number", "ToText", []string{"number", "any", "any"}, "text"},
		{"Text", "Contains", []string{"text", "text"}, "logical"},
		{"Text", "StartsWith", []string{"text", "text"}, "logical"},
		{"Text", "EndsWith", []string{"text", "text"}, "logical"},
		{"Text", "Combine", []string{"list", "any"}, "text"},
		{"Text", "Start", []string{"text", "number"}, "text"},
		{"Text", "End", []string{"text", "number"}, "text"},
		{"Text", "Range", []string{"text", "number", "any"}, "text"},
		{"Text", "Insert", []string{"text", "number", "text"}, "text"},
		{"Text", "Remove", []string{"text", "any"}, "text"},
		{"Text", "Replace", []string{"text", "text", "text"}, "text"},
		{"Text", "PadStart", []string{"text", "number", "any"}, "text"},
		{"Text", "PadEnd", []string{"text", "number", "any"}, "text"},
		{"Text", "Split", []string{"text", "text"}, "list"},
		{"Text", "BeforeDelimiter", []string{"text", "text", "any"}, "text"},
		{"Text", "AfterDelimiter", []string{"text", "text", "any"}, "text"},
		{"Text", "BetweenDelimiters", []string{"text", "text", "text", "any", "any"}, "text"},
		{"Text", "ToList", []string{"text"}, "list"},
		{"Text", "Reverse", []string{"text"}, "text"},
		{"Text", "From", []string{"any", "any"}, "text"},
		{"Record", "Field", []string{"record", "text"}, "any"},
		{"Record", "HasFields", []string{"record", "any"}, "logical"},
		{"Record", "FieldNames", []string{"record"}, "list"},
		{"Record", "AddField", []string{"record", "text", "any"}, "record"},
		{"Record", "RemoveFields", []string{"record", "any", "any"}, "record"},
		{"Record", "SelectFields", []string{"record", "any", "any"}, "record"},
		{"Record", "RenameFields", []string{"record", "list", "any"}, "record"},
		{"Record", "Combine", []string{"list"}, "record"},
		{"Number", "IntegerDivide", []string{"number", "number"}, "number"},
		{"Number", "IsEven", []string{"number"}, "logical"},
		{"Number", "IsOdd", []string{"number"}, "logical"},
		{"Number", "Factorial", []string{"number"}, "number"},
		{"Number", "Combinations", []string{"number", "number"}, "number"},
		{"Number", "Permutations", []string{"number", "number"}, "number"},
		{"Error", "Record", []string{"text", "text", "any"}, "record"},
		{"Error", "Reason", []string{"record"}, "text"},
		{"Error", "Message", []string{"record"}, "text"},
		{"Error", "Detail", []string{"record"}, "any"},
		{"Table", "ColumnCount", []string{"table"}, "number"},
		{"Table", "RowCount", []string{"table"}, "number"},
		{"Table", "IsEmpty", []string{"table"}, "logical"},
		{"Table", "ColumnNames", []string{"table"}, "list"},
		{"Table", "Column", []string{"table", "text"}, "list"},
		{"Table", "ToRows", []string{"table"}, "list"},
		{"Table", "ToColumns", []string{"table"}, "list"},
		{"Table", "ToRecords", []string{"table"}, "list"},
		{"Table", "Schema", []string{"table"}, "table"},
		{"Table", "Buffer", []string{"table", "any"}, "table"},
		{"Table", "SelectRows", []string{"table", "function"}, "table"},
		{"Table", "AddColumn", []string{"table", "text", "function", "type"}, "table"},
		{"Table", "Group", []string{"table", "any", "list", "any", "any"}, "table"},
		{"Table", "NestedJoin", []string{"table", "any", "table", "any", "text", "any", "any"}, "table"},
		{"Table", "Contains", []string{"table", "any", "any"}, "logical"},
		{"Table", "ContainsAny", []string{"table", "list", "any"}, "logical"},
		{"Table", "ContainsAll", []string{"table", "list", "any"}, "logical"},
		{"Table", "Sort", []string{"table", "any", "any"}, "table"},
		{"Table", "Range", []string{"table", "number", "any"}, "table"},
		{"Table", "AlternateRows", []string{"table", "number", "number", "number"}, "table"},
		{"Table", "FirstN", []string{"table", "any"}, "table"},
		{"Table", "Skip", []string{"table", "any"}, "table"},
		{"Table", "LastN", []string{"table", "number"}, "table"},
		{"Table", "RemoveFirstN", []string{"table", "any"}, "table"},
		{"Table", "RemoveLastN", []string{"table", "number"}, "table"},
		{"Table", "AddIndexColumn", []string{"table", "text", "number", "number", "type"}, "table"},
		{"Table", "SelectColumns", []string{"table", "list", "any"}, "table"},
		{"Table", "RemoveColumns", []string{"table", "list", "any"}, "table"},
		{"Table", "RenameColumns", []string{"table", "list", "any"}, "table"},
		{"Table", "Distinct", []string{"table", "any"}, "table"},
	}
	for _, test := range cases {
		t.Run(test.module+"."+test.name, func(t *testing.T) {
			fn := standardLibraryNativeForTest(t, test.module, test.name)
			signature := fn.FunctionType()
			if len(signature.Parameters) != len(test.parameters) {
				t.Fatalf("parameter count = %d, want %d", len(signature.Parameters), len(test.parameters))
			}
			for index, parameter := range signature.Parameters {
				if !declarativeTestTypeMatches(parameter.Type, test.parameters[index]) {
					t.Errorf("parameter %q type = %s, want %s", parameter.Name, parameter.Type.String(), test.parameters[index])
				}
			}
			if signature.Return == nil || !declarativeTestTypeMatches(*signature.Return, test.result) {
				t.Fatalf("return type = %v, want %s", signature.Return, test.result)
			}
		})
	}
}

func TestCoreStandardLibraryDeclarativeSignaturesRejectWrongKinds(t *testing.T) {
	cases := []struct {
		module, name string
		arguments    []Value
	}{
		{"Number", "Abs", []Value{TextValue("not a number")}},
		{"Text", "Length", []Value{NumberFromInt64(1)}},
		{"List", "Count", []Value{TextValue("not a list")}},
		{"List", "Transform", []Value{ListValue(NumberFromInt64(1)), NumberFromInt64(2)}},
		{"List", "Select", []Value{ListValue(NumberFromInt64(1)), LogicalValue(true)}},
		{"Logical", "Not", []Value{TextValue("true")}},
		{"List", "Accumulate", []Value{ListValue(NumberFromInt64(1)), NumberFromInt64(0), NumberFromInt64(2)}},
		{"Record", "FieldCount", []Value{TextValue("not a record")}},
		{"Record", "ToTable", []Value{ListValue()}},
		{"Record", "FromTable", []Value{ListValue()}},
		{"Number", "Factorial", []Value{TextValue("not a number")}},
		{"Error", "Record", []Value{NumberFromInt64(1), TextValue("message")}},
		{"Error", "Reason", []Value{ListValue()}},
		{"Table", "ColumnCount", []Value{ListValue()}},
		{"Table", "Column", []Value{ListValue(), TextValue("A")}},
		{"Table", "SelectRows", []Value{ListValue(), LogicalValue(true)}},
	}
	for _, test := range cases {
		t.Run(test.module+"."+test.name, func(t *testing.T) {
			fn := standardLibraryNativeForTest(t, test.module, test.name)
			if _, err := fn.Invoke(test.arguments, NewEvaluationContext()); !errors.Is(err, ErrNativeArgumentType) {
				t.Fatalf("invalid argument error = %v, want ErrNativeArgumentType", err)
			}
		})
	}
}

func TestListGenerateSignatureMarksSelectorOptional(t *testing.T) {
	fn := standardLibraryNativeForTest(t, "List", "Generate")
	signature := fn.FunctionType()
	if len(signature.Parameters) != 4 {
		t.Fatalf("List.Generate parameter count = %d, want 4", len(signature.Parameters))
	}
	if !signature.Parameters[3].Optional {
		t.Fatal("List.Generate selector parameter must be optional")
	}
	if signature.Parameters[0].Optional || signature.Parameters[1].Optional || signature.Parameters[2].Optional {
		t.Fatal("List.Generate initial, condition, and next parameters must be required")
	}
}

func TestTableFunctionSignaturesPreserveOptionalParameters(t *testing.T) {
	cases := []struct {
		name     string
		optional []bool
	}{
		{"FromList", []bool{false, true, true, true, true}},
		{"AddColumn", []bool{false, false, false, true}},
		{"Group", []bool{false, false, false, true, true}},
		{"NestedJoin", []bool{false, false, false, false, false, true, true}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			signature := standardLibraryNativeForTest(t, "Table", test.name).FunctionType()
			if len(signature.Parameters) != len(test.optional) {
				t.Fatalf("parameter count = %d, want %d", len(signature.Parameters), len(test.optional))
			}
			for index, want := range test.optional {
				if signature.Parameters[index].Optional != want {
					t.Errorf("parameter %q optional = %v, want %v", signature.Parameters[index].Name, signature.Parameters[index].Optional, want)
				}
			}
		})
	}
}

func TestAdditionalTableSignaturesPreserveOptionalParameters(t *testing.T) {
	cases := []struct {
		name     string
		optional []bool
	}{
		{"Contains", []bool{false, false, true}},
		{"Range", []bool{false, false, true}},
		{"AddIndexColumn", []bool{false, false, true, true, true}},
		{"SelectColumns", []bool{false, false, true}},
		{"Distinct", []bool{false, true}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			signature := standardLibraryNativeForTest(t, "Table", test.name).FunctionType()
			if len(signature.Parameters) != len(test.optional) {
				t.Fatalf("parameter count = %d, want %d", len(signature.Parameters), len(test.optional))
			}
			for index, want := range test.optional {
				if signature.Parameters[index].Optional != want {
					t.Errorf("parameter %q optional = %v, want %v", signature.Parameters[index].Name, signature.Parameters[index].Optional, want)
				}
			}
		})
	}
}

func TestValueMetadataStandardLibraryFunctions(t *testing.T) {
	cases := []struct{ source, want string }{
		{`Value.Metadata(42)`, `[]`},
		{`Value.Metadata(42 meta [Source = "first"])`, `[Source = "first"]`},
		{`Value.Metadata(Value.ReplaceMetadata(42, [Source = "replacement", Rank = 2]))`, `[Source = "replacement", Rank = 2]`},
		{`Value.Metadata(Value.ReplaceMetadata(42 meta [Source = "old"], [Source = "new"]))`, `[Source = "new"]`},
	}
	for _, test := range cases {
		t.Run(test.source, func(t *testing.T) {
			got := evalTypeLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("%s = %s, want %s", test.source, rendered, test.want)
			}
		})
	}
}

func TestValueReplaceMetadataRejectsNonRecord(t *testing.T) {
	for _, source := range []string{"Value.ReplaceMetadata(42, 1)", "Value.ReplaceMetadata(42, null)"} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatal("expected metadata type error")
			}
		})
	}
}

func TestMetadataAndDeclaredTypeCoexistAcrossReplacement(t *testing.T) {
	cases := []string{
		`Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Origin = "host"])`,
		`Value.ReplaceType(Value.ReplaceMetadata(42, [Origin = "host"]), type number)`,
	}
	for _, source := range cases {
		t.Run(source, func(t *testing.T) {
			value := evalTypeLibrary(t, source)
			metadata, found := value.Metadata()
			if !found || materializedDiagnostic(t, metadata) != `[Origin = "host"]` {
				t.Fatalf("metadata = %v, found=%v", materializedDiagnostic(t, metadata), found)
			}
			declared, found := value.DeclaredType()
			if !found || declared.String() != "number" {
				t.Fatalf("declared type = %v, found=%v", declared, found)
			}
			if value.Kind() != KindNumber || value.String() != "42" {
				t.Fatalf("wrapped value changed: kind=%v value=%s", value.Kind(), value)
			}
		})
	}
}

func TestValueAsPreservesMetadataAndDeclaredType(t *testing.T) {
	source := `Value.As(Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Origin = "identity"]), type number)`
	value := evalTypeLibrary(t, source)
	metadata, found := value.Metadata()
	if !found || materializedDiagnostic(t, metadata) != `[Origin = "identity"]` {
		t.Fatalf("metadata = %v, found=%v", materializedDiagnostic(t, metadata), found)
	}
	declared, found := value.DeclaredType()
	if !found || declared.String() != "number" {
		t.Fatalf("declared type = %v, found=%v", declared, found)
	}
	if value.Kind() != KindNumber || value.String() != "42" {
		t.Fatalf("underlying value changed: kind=%v value=%s", value.Kind(), value)
	}
}

func TestConstructingListAndRecordConversionsDropSourceMetadata(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "List.Buffer",
			source: `Value.Metadata(List.Buffer(Value.ReplaceMetadata({1, 2}, [Origin = "source"])))`,
		},
		{
			name:   "Record.ToList",
			source: `Value.Metadata(Record.ToList(Value.ReplaceMetadata([A = 1, B = 2], [Origin = "source"])))`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := evalTypeLibrary(t, test.source)
			if metadata.Kind() != KindRecord || metadata.String() != "[]" {
				t.Fatalf("metadata after constructing a new value = %s, want empty record []", metadata.String())
			}
		})
	}
}

func TestValueRemoveMetadataClearsOnlyMetadata(t *testing.T) {
	value := evalTypeLibrary(t, `Value.RemoveMetadata(Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Origin = "host"]))`)
	if metadata, found := value.Metadata(); found {
		t.Fatalf("metadata = %s, found=%v; want no attached metadata", metadata.String(), found)
	}
	declared, found := value.DeclaredType()
	if !found || declared.String() != "number" {
		t.Fatalf("declared type = %v, found=%v; RemoveMetadata must not remove the declared type", declared, found)
	}
	if value.Kind() != KindNumber || value.String() != "42" {
		t.Fatalf("underlying value changed: kind=%v value=%s", value.Kind(), value.String())
	}
	if got := evalTypeLibrary(t, `Value.Metadata(Value.RemoveMetadata(Value.ReplaceMetadata("x", [Origin = "host"])))`); got.Kind() != KindRecord || got.String() != "[]" {
		t.Fatalf("Value.Metadata after removal = %s, want []", got.String())
	}
}

func TestConstructingTableOperationsDropSourceMetadata(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "Table.Buffer",
			source: `Value.Metadata(Table.Buffer(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "source"])))`,
		},
		{
			name:   "Table.ToRecords",
			source: `Value.Metadata(Table.ToRecords(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "source"])))`,
		},
		{
			name:   "Table.ToRows",
			source: `Value.Metadata(Table.ToRows(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "source"])))`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata := evalTypeLibrary(t, test.source)
			if metadata.Kind() != KindRecord || metadata.String() != "[]" {
				t.Fatalf("metadata after constructing a table value = %s, want empty record []", metadata.String())
			}
		})
	}
}

func TestMetadataIsScopedToTheAnnotatedValue(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "outer metadata does not flow into a field",
			source: `Value.Metadata(Value.ReplaceMetadata([A = 1], [Origin = "outer"]).A)`,
			want:   "[]",
		},
		{
			name:   "removing outer metadata preserves nested metadata",
			source: `Value.Metadata(Value.RemoveMetadata(Value.ReplaceMetadata([A = Value.ReplaceMetadata(1, [Origin = "inner"])], [Origin = "outer"])).A)`,
			want:   `[Origin = "inner"]`,
		},
		{
			name:   "replacing outer metadata does not replace nested metadata",
			source: `Value.Metadata(Value.ReplaceMetadata([A = Value.ReplaceMetadata(1, [Origin = "inner"])], [Origin = "outer"]).A)`,
			want:   `[Origin = "inner"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalTypeLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataIsScopedAcrossListIndexing(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "outer list metadata does not flow into an indexed item",
			source: `Value.Metadata(Value.ReplaceMetadata({1}, [Origin = "outer"]){0})`,
			want:   "[]",
		},
		{
			name:   "removing list metadata preserves item metadata",
			source: `Value.Metadata(Value.RemoveMetadata(Value.ReplaceMetadata({Value.ReplaceMetadata(1, [Origin = "inner"])}, [Origin = "outer"])){0})`,
			want:   `[Origin = "inner"]`,
		},
		{
			name:   "replacing list metadata does not overwrite item metadata",
			source: `Value.Metadata(Value.ReplaceMetadata({Value.ReplaceMetadata(1, [Origin = "inner"])}, [Origin = "outer"]){0})`,
			want:   `[Origin = "inner"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalTypeLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossListTransforms(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "reverse preserves metadata on existing elements",
			source: `Value.Metadata(List.Reverse({Value.ReplaceMetadata(1, [Origin = "first"]), Value.ReplaceMetadata(2, [Origin = "second"])}){0})`,
			want:   `[Origin = "second"]`,
		},
		{
			name:   "transform identity preserves returned element metadata",
			source: `Value.Metadata(List.Transform({Value.ReplaceMetadata(1, [Origin = "item"])}, each _){0})`,
			want:   `[Origin = "item"]`,
		},
		{
			name:   "combine preserves metadata on flattened elements",
			source: `Value.Metadata(List.Combine({{Value.ReplaceMetadata(1, [Origin = "inner"])}}){0})`,
			want:   `[Origin = "inner"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalTypeLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestOuterListMetadataDoesNotFlowThroughTransforms(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "reverse",
			source: `Value.Metadata(List.Reverse(Value.ReplaceMetadata({1}, [Origin = "outer"])){0})`,
		},
		{
			name:   "transform",
			source: `Value.Metadata(List.Transform(Value.ReplaceMetadata({1}, [Origin = "outer"]), each _){0})`,
		},
		{
			name:   "combine",
			source: `Value.Metadata(List.Combine({Value.ReplaceMetadata({1}, [Origin = "outer"])}){0})`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalTypeLibrary(t, test.source)
			if got.Kind() != KindRecord || got.String() != "[]" {
				t.Fatalf("metadata = %s, want []", got.String())
			}
		})
	}
}

func TestEmbeddedDocumentParticipatesInValueAndRecordStandardLibrary(t *testing.T) {
	program, diagnostics := parser.Parse(`section StdlibSource; shared Answer = 42; shared Label = "ok"; Private = 7;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil {
		t.Fatal(err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Source", embedded); err != nil {
		t.Fatal(err)
	}
	evaluate := func(source string) Value {
		t.Helper()
		expression, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		value, err := NewEvaluator().Evaluate(expression.Expression, environment)
		if err != nil {
			t.Fatalf("evaluate %q: %v", source, err)
		}
		return value
	}
	for _, source := range []string{
		`Value.Is(Source, type record)`,
		`Value.Is(Source, type [Answer = number, Label = text])`,
		`Value.As(Source, type [Answer = number, ...])`,
		`Type.ForValue(Source)`,
	} {
		if source == "Type.ForValue(Source)" {
			if info, ok := evaluate(source).TypeInfo(); !ok || info.String() != "[Answer = number, Label = text]" {
				t.Errorf("%s type = %v, %v", source, info, ok)
			}
			continue
		}
		gotValue := evaluate(source)
		if got, ok := gotValue.Logical(); !ok || !got {
			t.Errorf("%s = %v, want true", source, gotValue)
		}
	}
	if got := evaluate(`Record.FieldCount(Source)`); got.String() != "2" {
		t.Fatalf("Record.FieldCount = %s, want 2", got.String())
	}
	if got := evaluate(`Record.FieldOrDefault(Source, "Answer", 0)`); got.String() != "42" {
		t.Fatalf("Record.FieldOrDefault = %s, want 42", got.String())
	}
	values, err := evaluate(`Record.FieldValues(Source)`).ListWithContext(NewEvaluationContext())
	if err != nil || len(values) != 2 || values[0].String() != "42" || values[1].String() != "\"ok\"" {
		t.Fatalf("Record.FieldValues = %#v, err %v", values, err)
	}
	if got := evaluate(`Record.AddField(Source, "Extra", true)`); !got.IsRecordLike() {
		t.Fatalf("Record.AddField result kind = %v, want record-like", got.Kind())
	}
}

func TestEmbeddedDocumentPreservesMetadataAndDeclaredType(t *testing.T) {
	program, diagnostics := parser.Parse(`section AnnotatedSource; shared Answer = 42; shared Label = "ok"; Private = 7;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil {
		t.Fatal(err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Source", embedded); err != nil {
		t.Fatal(err)
	}
	evaluate := func(source string) Value {
		t.Helper()
		expression, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		value, err := NewEvaluator().Evaluate(expression.Expression, environment)
		if err != nil {
			t.Fatalf("evaluate %q: %v", source, err)
		}
		return value
	}

	annotated := evaluate(`Value.ReplaceMetadata(Value.ReplaceType(Source, type [Answer = number, Label = text, ...]), [Origin = "host"])`)
	if annotated.Kind() != KindEmbeddedDocument {
		t.Fatalf("annotation changed embedded kind to %v", annotated.Kind())
	}
	if got, ok := annotated.EmbeddedDocument(); !ok || got != handle {
		t.Fatal("metadata/type annotations changed embedded document identity")
	}
	metadata, found := annotated.Metadata()
	if !found {
		t.Fatal("metadata was not retained")
	}
	origin, found, err := metadata.FieldWithContext("Origin", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("metadata Origin lookup: found=%v err=%v", found, err)
	}
	if value, ok := origin.Text(); !ok || value != "host" {
		t.Fatalf("metadata Origin = %v, want host", origin)
	}
	declared, found := annotated.DeclaredType()
	declaredTypeMatches := found &&
		declared.Kind == semantic.TypeRecord &&
		declared.Open &&
		len(declared.Fields) == 2
	if declaredTypeMatches {
		declaredTypeMatches =
			declared.Fields[0].Name == "Answer" &&
			declared.Fields[0].Type.Kind == semantic.TypePrimitive &&
			declared.Fields[0].Type.Name == "number" &&
			declared.Fields[1].Name == "Label" &&
			declared.Fields[1].Type.Kind == semantic.TypePrimitive &&
			declared.Fields[1].Type.Name == "text"
	}
	if !declaredTypeMatches {
		t.Fatalf("declared type = %v, found=%v; want open record with Answer:number and Label:text", declared, found)
	}

	removed := evaluate(`Value.RemoveMetadata(Value.ReplaceMetadata(Value.ReplaceType(Source, type [Answer = number, Label = text, ...]), [Origin = "host"]))`)
	if _, found := removed.Metadata(); found {
		t.Fatal("RemoveMetadata retained metadata")
	}
	if _, found := removed.DeclaredType(); !found {
		t.Fatal("RemoveMetadata unexpectedly cleared declared type")
	}
	if got, ok := removed.EmbeddedDocument(); !ok || got != handle {
		t.Fatal("RemoveMetadata changed embedded document identity")
	}

	roundTripInput := annotated
	if _, err := NewValueCodec().Encode(roundTripInput, nil); !errors.Is(err, ErrUnsupportedHostValue) {
		t.Fatalf("encoding embedded document = %v, want ErrUnsupportedHostValue", err)
	}
}

func TestEmbeddedDocumentWorksAsTypeDescriptorAndErrorRecord(t *testing.T) {
	program, diagnostics := parser.Parse(`section DescriptorSource; shared Name = type text; shared Age = [Type = type number, Optional = true]; shared Answer = 42; shared Reason = "reason"; shared Message = "message"; shared Detail = 9;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil {
		t.Fatal(err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("Source", embedded); err != nil {
		t.Fatal(err)
	}
	evaluate := func(source string) Value {
		t.Helper()
		expression, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		value, err := NewEvaluator().Evaluate(expression.Expression, environment)
		if err != nil {
			t.Fatalf("evaluate %q: %v", source, err)
		}
		return value
	}

	if got := evaluate(`Error.Message(Source)`); got.String() != `"message"` {
		t.Fatalf("Error.Message(Source) = %s, want message", got.String())
	}
	if got := evaluate(`Error.Reason(Source)`); got.String() != `"reason"` {
		t.Fatalf("Error.Reason(Source) = %s, want reason", got.String())
	}

	if got := evaluate(`Error.Detail(Source)`); got.String() != "9" {
		t.Fatalf("Error.Detail(Source) = %s, want 9", got.String())
	}

	constructed := evaluate(`Type.ForRecord(Source)`)
	typeInfo, ok := constructed.TypeInfo()
	if !ok || typeInfo.String() != "record{Name: text, optional Age: number, Answer: number, Reason: text, Message: text, Detail: number}" {
		t.Fatalf("Type.ForRecord(Source) = %v, want record{Name: text, optional Age: number, Answer: number, Reason: text, Message: text, Detail: number}", constructed)
	}

	tried := evaluate(`try error Source`)
	hasError, ok := tried.Field("HasError")
	if !ok {
		t.Fatal("try result has no HasError field")
	}
	if value, valid := hasError.Logical(); !valid || !value {
		t.Fatalf("HasError = %v, want true", hasError)
	}
	errorValue, ok := tried.Field("Error")
	if !ok || !errorValue.IsRecordLike() {
		t.Fatalf("try error payload = %v, want record-like embedded error record", errorValue)
	}
	answer, found, err := errorValue.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("embedded error field lookup: found=%v err=%v", found, err)
	}
	if value, valid := answer.Number(); !valid || value.RatString() != "42" {
		t.Fatalf("error Answer = %v, want 42", answer)
	}
}

func TestValueMetadataStandardLibraryRoundTrip(t *testing.T) {
	attached := evalTypeLibrary(t, `Value.Metadata(42 meta [Source = "import", Version = 3])`)
	if got, want := materializedDiagnostic(t, attached), `[Source = "import", Version = 3]`; got != want {
		t.Fatalf("Value.Metadata = %s, want %s", got, want)
	}

	empty := evalTypeLibrary(t, `Value.Metadata(42)`)
	if got := empty.String(); got != "[]" {
		t.Fatalf("Value.Metadata without metadata = %s, want []", got)
	}

	replaced := evalTypeLibrary(t, `Value.Metadata(Value.ReplaceMetadata(42, [Source = "replacement"]))`)
	if got, want := materializedDiagnostic(t, replaced), `[Source = "replacement"]`; got != want {
		t.Fatalf("Value.ReplaceMetadata result = %s, want %s", got, want)
	}

	removed := evalTypeLibrary(t, `Value.Metadata(Value.RemoveMetadata(42 meta [Source = "temporary"]))`)
	if got := removed.String(); got != "[]" {
		t.Fatalf("Value.RemoveMetadata result = %s, want []", got)
	}
}

func TestMetadataAndDeclaredTypeRemainIndependent(t *testing.T) {
	publicReplacement := evalTypeLibrary(t, `Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Tag = "public"])`)
	if declared, ok := publicReplacement.DeclaredType(); !ok || declared.String() != "number" {
		t.Fatalf("Value.ReplaceMetadata discarded declared type: %v, %v", declared, ok)
	}
	publicRemoval := evalTypeLibrary(t, `Value.RemoveMetadata(Value.ReplaceMetadata(Value.ReplaceType(42, type number), [Tag = "temporary"]))`)
	if declared, ok := publicRemoval.DeclaredType(); !ok || declared.String() != "number" {
		t.Fatalf("Value.RemoveMetadata discarded declared type: %v, %v", declared, ok)
	}

	value := evalTypeLibrary(t, `Value.ReplaceType(42, type number) meta [Tag = "attached"]`)
	declared, ok := value.DeclaredType()
	if !ok || declared.String() != "number" {
		t.Fatalf("declared type after meta operator = %v, %v", declared, ok)
	}
	metadata, ok := value.Metadata()
	if !ok || materializedDiagnostic(t, metadata) != `[Tag = "attached"]` {
		t.Fatalf("metadata after meta operator = %v, %v", metadata, ok)
	}

	replaced, err := value.WithMetadata(mustMetadataRecord(t, "Replacement"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := replaced.DeclaredType(); !ok {
		t.Fatal("WithMetadata discarded declared type")
	}
	if got, ok := replaced.Metadata(); !ok || got.String() != `[Tag = "Replacement"]` {
		t.Fatalf("replacement metadata = %v, %v", got, ok)
	}

	removed := replaced.WithoutMetadata()
	if _, ok := removed.Metadata(); ok {
		t.Fatal("WithoutMetadata retained metadata")
	}
	if declared, ok := removed.DeclaredType(); !ok || declared.String() != "number" {
		t.Fatalf("WithoutMetadata discarded declared type: %v, %v", declared, ok)
	}
	if _, ok := value.Metadata(); !ok {
		t.Fatal("metadata removal mutated the original value snapshot")
	}
}

func mustMetadataRecord(t *testing.T, tag string) Value {
	t.Helper()
	record, err := RecordValue(RecordField{Name: "Tag", Value: TextValue(tag)})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestValueReplaceMetadataRejectsNonRecordMetadata(t *testing.T) {
	for _, source := range []string{
		`Value.ReplaceMetadata(1, "not a record")`,
		`Value.ReplaceMetadata(1, null)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected metadata type error", source)
		}
	}
}

func TestValueCompareStandardLibraryUsesSharedOrdering(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `Value.Compare(null, 1)`, want: "-1"},
		{source: `Value.Compare(1, null)`, want: "1"},
		{source: `Value.Compare(false, true)`, want: "-1"},
		{source: `Value.Compare(2, 10)`, want: "-1"},
		{source: `Value.Compare("A", "a")`, want: "-1"},
	}
	for _, test := range tests {
		if got := evalTypeLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
	program, diagnostics := parser.Parse(`Value.Compare(1, "1")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse mixed-kind comparison: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("Value.Compare should reject mixed non-null scalar kinds")
	}
}

func TestValueMatchesTypeRejectsExcessiveNestedValues(t *testing.T) {
	value := NumberFromInt64(1)
	expected := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	for i := 0; i < maxValueTypeCheckDepth+2; i++ {
		value = ListValue(value)
		item := expected
		expected = semantic.Type{Kind: semantic.TypeList, Item: &item}
	}
	matches, err := valueMatchesType(value, expected, NewEvaluationContext())
	if matches || !errors.Is(err, ErrValueTypeCheckDepthLimit) {
		t.Fatalf("deep value type check = (%v, %v), want depth-limit error", matches, err)
	}
}

func TestValueMatchesTypeStopsRecursiveTypeAndValueGraphs(t *testing.T) {
	var value Value
	value = lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return value, nil }),
	})
	expected := &semantic.Type{Kind: semantic.TypeList}
	expected.Item = expected

	matches, err := valueMatchesType(value, *expected, NewEvaluationContext())
	if matches || !errors.Is(err, ErrValueTypeCheckDepthLimit) {
		t.Fatalf("recursive type check = (%v, %v), want depth-limit error", matches, err)
	}
}

func TestValueMatchesTypeRejectsDuplicateExpectedRecordFields(t *testing.T) {
	value, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
		{Name: "id", Type: number},
	}}
	matches, err := valueMatchesType(value, expected, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("record unexpectedly matched a type with duplicate field declarations")
	}
}

func TestValueMatchesTableTypeRejectsDuplicateExpectedRowFields(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	expectedRow := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
		{Name: "id", Type: number},
	}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &expectedRow}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("table unexpectedly matched a row type with duplicate field declarations")
	}
}

func TestValueMatchesTypeRejectsDuplicateActualRecordFields(t *testing.T) {
	// RecordValue rejects duplicate field names at construction, so assemble
	// the malformed record directly, the same way the table duplicate-column
	// test bypasses NewTable's schema validation.
	value := Value{
		kind: KindRecord,
		record: []RecordField{
			{Name: "id", Value: NumberFromInt64(1)},
			{Name: "id", Value: NumberFromInt64(2)},
		},
	}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	expected := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
	}}
	matches, err := valueMatchesType(value, expected, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("record with duplicate actual field names unexpectedly matched an open record type")
	}
}

func TestValueMatchesTableTypeRejectsDuplicateActualColumns(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a malformed table assembled by an internal producer that bypassed
	// NewTable's public schema validation.
	table.columns = append(table.columns, TableColumn{Name: "id", TypeName: "number"})
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	expectedRow := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
	}}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &expectedRow}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("table with duplicate actual columns unexpectedly matched an open row type")
	}
}

func TestTypeForValueRejectsDuplicateRecordFields(t *testing.T) {
	// RecordValue rejects duplicate names at construction, so assemble the
	// malformed record directly to exercise the inference duplicate check.
	value := Value{
		kind: KindRecord,
		record: []RecordField{
			{Name: "id", Value: NumberFromInt64(1)},
			{Name: "id", Value: NumberFromInt64(2)},
		},
	}
	if _, err := inferRuntimeValueType(value, NewEvaluationContext(), 0); err == nil || !strings.Contains(err.Error(), "duplicate field") {
		t.Fatalf("expected duplicate record field error, got %v", err)
	}
}

func TestTypeForValueRejectsDuplicateTableColumns(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate malformed internal schema bypassing NewTable validation.
	table.columns = append(table.columns, TableColumn{Name: "id", TypeName: "number"})
	if _, err := inferRuntimeValueType(TableValue(table), NewEvaluationContext(), 0); err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Fatalf("expected duplicate table column error, got %v", err)
	}
}

func TestTypeForValueRejectsExcessiveNesting(t *testing.T) {
	value := NumberFromInt64(1)
	for i := 0; i < maxValueTypeInferenceDepth+2; i++ {
		value = ListValue(value)
	}
	_, err := inferRuntimeValueType(value, NewEvaluationContext(), 0)
	if !errors.Is(err, ErrValueTypeInferenceDepthLimit) {
		t.Fatalf("deep value inference error = %v, want depth-limit error", err)
	}
}

func TestTypeForValueHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := inferRuntimeValueType(ListValue(NumberFromInt64(1)), NewEvaluationContextWithContext(ctx), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled value inference error = %v, want context.Canceled", err)
	}
}

func TestTypeReflectionRejectsDuplicateRecordFieldNames(t *testing.T) {
	err := validateUniqueTypeFieldNames([]semantic.TypeField{
		{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
		{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
	}, "Type.RecordFields")
	if err == nil || !strings.Contains(err.Error(), "duplicate field name") {
		t.Fatalf("duplicate reflected record fields error = %v", err)
	}
}

func TestTypeFunctionParametersRejectsSynthesizedNameCollision(t *testing.T) {
	parameters := []semantic.FunctionTypeParameter{
		{Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
		{Name: "arg1", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
	}
	if _, err := functionParameterNames(parameters); err == nil || !strings.Contains(err.Error(), "duplicate parameter name") {
		t.Fatalf("parameter name collision error = %v", err)
	}
}

func TestTypeDescriptorRecordsRejectUnknownAndMissingFields(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{name: "record unknown descriptor field", source: `Type.ForRecord([Name = [Type = type text, Extra = true]])`},
		{name: "record missing descriptor type", source: `Type.ForRecord([Name = [Optional = true]])`},
		{name: "function unknown descriptor field", source: `Type.ForFunction([value = [Type = type number, Extra = 1]], type text)`},
		{name: "function missing descriptor type", source: `Type.ForFunction([value = [Optional = true]], type text)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(tc.source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", tc.source, diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatalf("%s: expected descriptor validation error", tc.source)
			}
		})
	}
}

func TestTypeDescriptorRecordsAcceptExactDescriptorShape(t *testing.T) {
	got := evalTypeLibrary(t, `Type.ForRecord([Name = [Type = type text, Optional = true]])`)
	info, ok := got.TypeInfo()
	if !ok || info.String() != "record{optional Name: text}" {
		t.Fatalf("record descriptor result = %v, want optional Name text", got)
	}
	function := evalTypeLibrary(t, `Type.ForFunction([value = [Type = type number, Optional = true]], type text)`)
	functionInfo, ok := function.TypeInfo()
	if !ok || functionInfo.String() != "function(optional value: number?) as text" {
		t.Fatalf("function descriptor result = %v", function)
	}
}

func TestTypeDescriptorFieldsRejectEmptyNames(t *testing.T) {
	typeValue := TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "text"})
	fields, err := RecordValue(RecordField{Name: "", Value: typeValue})
	if err != nil {
		t.Fatalf("construct empty-name record: %v", err)
	}
	for _, function := range []string{"Type.ForRecord", "Type.ForFunction"} {
		t.Run(function, func(t *testing.T) {
			if _, err := typeDescriptorFields(fields, NewEvaluationContext(), function); err == nil ||
				!strings.Contains(err.Error(), "field name must not be empty") {
				t.Fatalf("empty field name error = %v, want explicit validation error", err)
			}
		})
	}
}

func TestTypeReflectionRoundTripsNestedRecordAndFunctionTypes(t *testing.T) {
	record := evalTypeLibrary(t, `Type.ForRecord(Type.RecordFields(type [Id = number, optional Tags = {text}, Payload = table [Value = nullable logical]]))`)
	recordInfo, ok := record.TypeInfo()
	if !ok {
		t.Fatal("record round-trip did not return a type value")
	}
	wantRecord := "record{Id: number, optional Tags: list<text>, Payload: table<record{Value: logical?}>}"
	if got := recordInfo.String(); got != wantRecord {
		t.Fatalf("nested record round-trip = %q, want %q", got, wantRecord)
	}

	function := evalTypeLibrary(t, `Type.ForFunction(Type.FunctionParameters(type function (value as number, optional fallback as text) as logical), Type.FunctionReturn(type function (value as number, optional fallback as text) as logical))`)
	functionInfo, ok := function.TypeInfo()
	if !ok {
		t.Fatal("function round-trip did not return a type value")
	}
	wantFunction := "function(value: number, optional fallback: text?) as logical"
	if got := functionInfo.String(); got != wantFunction {
		t.Fatalf("function round-trip = %q, want %q", got, wantFunction)
	}
}

func TestTypeRecordReflectionRoundTripPreservesOpenShape(t *testing.T) {
	original := evalTypeLibrary(t, `Type.ForRecord(Type.RecordFields(type [Id = number, optional Label = text, ...]), true)`)
	info, ok := original.TypeInfo()
	if !ok {
		t.Fatal("open record round-trip did not return a type value")
	}
	want := "record{Id: number, optional Label: text, ...}"
	if got := info.String(); got != want {
		t.Fatalf("open record round-trip = %q, want %q", got, want)
	}
}

func TestValueMatchesTableTypeAcceptsNilContext(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}}
	matches, err := valueMatchesTableType(TableValue(table), expected, nil)
	if err != nil || !matches {
		t.Fatalf("nil-context table type check = %v, %v; want true, nil", matches, err)
	}
}

func TestValueMatchesTableTypeChecksCancellationBeforeOpeningIterator(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		calls++
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}}
	_, err = valueMatchesTableType(TableValue(table), expected, NewEvaluationContextWithContext(ctx))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled table type check error = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("iterator factory calls = %d, want 0 after pre-cancelled context", calls)
	}
}

type p10481TypeCheckLifecycleIterator struct {
	row        Value
	nextErr    error
	closeErr   error
	closeCalls int
}

func (it *p10481TypeCheckLifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.nextErr != nil {
		return Value{}, false, it.nextErr
	}
	if it.row.IsValid() {
		row := it.row
		it.row = Value{}
		return row, true, nil
	}
	return Value{}, false, nil
}

func (it *p10481TypeCheckLifecycleIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p10481TypeCheckLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func TestValueMatchesTableTypeJoinsTraversalAndCloseErrors(t *testing.T) {
	traversalFailure := errors.New("type-check source traversal failed")
	closeFailure := errors.New("type-check source cleanup failed")
	source := &p10481TypeCheckLifecycleIterator{nextErr: traversalFailure, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}}}
	matches, checkErr := valueMatchesTableType(TableValue(table), expected, NewEvaluationContext())
	if matches || !errors.Is(checkErr, traversalFailure) || !errors.Is(checkErr, closeFailure) {
		t.Fatalf("type check = (%v, %v), want false with traversal and cleanup causes", matches, checkErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
}

func TestValueMatchesTableTypeReturnsCloseErrorWhenRowDoesNotMatch(t *testing.T) {
	closeFailure := errors.New("type-check mismatch cleanup failed")
	row, err := RecordValue(RecordField{Name: "id", Value: TextValue("wrong")})
	if err != nil {
		t.Fatal(err)
	}
	source := &p10481TypeCheckLifecycleIterator{row: row, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}}}
	matches, checkErr := valueMatchesTableType(TableValue(table), expected, NewEvaluationContext())
	if matches || !errors.Is(checkErr, closeFailure) {
		t.Fatalf("type check = (%v, %v), want false with cleanup cause", matches, checkErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
}

func TestValueMatchesListTypeChargesMaterializedRows(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	ctx := NewEvaluationContextWithLimits(nil, 2, 1024)
	matches, err := valueMatchesType(list, semantic.Type{Kind: semantic.TypeList, Item: &number}, ctx)
	if matches || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited list type check = (%v, %v), want row-budget failure", matches, err)
	}
	if got := ctx.RowsConsumed(); got != 2 {
		t.Fatalf("rows consumed = %d, want 2", got)
	}
}

func TestValueMatchesNestedListTypesShareRowBudget(t *testing.T) {
	list := ListValue(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		ListValue(NumberFromInt64(3)),
	)
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	inner := semantic.Type{Kind: semantic.TypeList, Item: &number}
	outer := semantic.Type{Kind: semantic.TypeList, Item: &inner}
	ctx := NewEvaluationContextWithLimits(nil, 5, 1024)
	matches, err := valueMatchesType(list, outer, ctx)
	if err != nil || !matches {
		t.Fatalf("nested list type check = (%v, %v), want true", matches, err)
	}
	if got := ctx.RowsConsumed(); got != 5 {
		t.Fatalf("nested rows consumed = %d, want 5 (2 outer + 3 inner)", got)
	}
}

func TestValueMatchesGeneratedListDoesNotDoubleChargeLengthPass(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	// A generated list memoizes each item into its cache slice, and cache
	// growth is charged against the byte budget. P10-482's regression only
	// intends to prove the row budget is charged exactly once per item, so give
	// the context enough headroom for the generator cache plus its growth
	// reallocation.
	ctx := NewEvaluationContextWithLimits(nil, 3, 4096)
	matches, err := valueMatchesType(list, semantic.Type{Kind: semantic.TypeList, Item: &number}, ctx)
	if err != nil || !matches {
		t.Fatalf("generated list type check = (%v, %v), want true", matches, err)
	}
	if got := ctx.RowsConsumed(); got != 3 {
		t.Fatalf("generated rows consumed = %d, want exactly 3", got)
	}
	if calls != 4 {
		t.Fatalf("generator calls = %d, want 4 (three values and one EOF probe)", calls)
	}
}

func TestValueMatchesRecordTypeChargesScratchBeforeAllocation(t *testing.T) {
	value := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("Ada")})
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
		{Name: "name", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
	}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 191)
	matches, err := valueMatchesType(value, expected, ctx)
	if matches || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("record type check = (%v, %v), want scratch byte-limit failure", matches, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected record scratch consumed %d bytes, want 0", got)
	}
}

func TestValueMatchesNestedRecordTypesShareScratchBudget(t *testing.T) {
	inner := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	outer := mustRecord(t, RecordField{Name: "child", Value: inner})
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	innerType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "value", Type: number}}}
	outerType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "child", Type: innerType}}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 191)
	matches, err := valueMatchesType(outer, outerType, ctx)
	if matches || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("nested record type check = (%v, %v), want shared scratch budget failure", matches, err)
	}
	if got := ctx.BytesConsumed(); got != 96 {
		t.Fatalf("nested record scratch consumed %d bytes, want outer reservation 96", got)
	}
}

func TestValueMatchesTableTypeChargesSchemaScratchBeforeAllocation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeTable, Row: &semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}}}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 47)
	matches, checkErr := valueMatchesType(TableValue(table), expected, ctx)
	if matches || !errors.Is(checkErr, ErrEvaluationByteLimit) {
		t.Fatalf("table type check = (%v, %v), want schema scratch byte-limit failure", matches, checkErr)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected table scratch consumed %d bytes, want 0", got)
	}
}

func TestValueTypeTableScratchBytesOverflowAndBoundary(t *testing.T) {
	if got, err := valueTypeTableScratchBytes(1, 2); err != nil || got != 72 {
		t.Fatalf("scratch bytes = (%d, %v), want (72, nil)", got, err)
	}
	if _, err := valueTypeTableScratchBytes(-1, 0); err == nil {
		t.Fatal("negative expected-field count was accepted")
	}
	if _, err := valueTypeTableScratchBytes(0, -1); err == nil {
		t.Fatal("negative column count was accepted")
	}
	maxInt := int(^uint(0) >> 1)
	if int64(maxInt) > (int64(1<<63-1)/24)/2 {
		if _, err := valueTypeTableScratchBytes(maxInt, maxInt); err == nil {
			t.Fatal("overflowing schema scratch size was accepted")
		}
	}
}

func TestValueMatchesWideTableTypeUsesCompleteSchemaIndex(t *testing.T) {
	const width = 256
	columns := make([]TableColumn, width)
	fields := make([]RecordField, width)
	typeFields := make([]semantic.TypeField, width)
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	for i := 0; i < width; i++ {
		name := fmt.Sprintf("column_%03d", i)
		columns[i] = TableColumn{Name: name, TypeName: "number"}
		fields[i] = RecordField{Name: name, Value: NumberFromInt64(int64(i))}
		typeFields[i] = semantic.TypeField{Name: name, Type: number}
	}
	row, err := RecordValue(fields...)
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable(columns, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: typeFields}
	matches, err := valueMatchesType(TableValue(table), semantic.Type{Kind: semantic.TypeTable, Row: &expected}, NewEvaluationContext())
	if err != nil || !matches {
		t.Fatalf("wide table type check = (%v, %v), want true, nil", matches, err)
	}
}

type p10485CancelAfterChecksContext struct {
	context.Context
	cancel   context.CancelFunc
	checks   int
	cancelAt int
}

func (ctx *p10485CancelAfterChecksContext) Err() error {
	ctx.checks++
	if ctx.checks >= ctx.cancelAt {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

func TestValueMatchesRecordTypeObservesCancellationDuringFieldIndexing(t *testing.T) {
	const width = 128
	actualFields := make([]RecordField, width)
	for i := range actualFields {
		actualFields[i] = RecordField{Name: fmt.Sprintf("field_%03d", i), Value: NumberFromInt64(int64(i))}
	}
	value, err := RecordValue(actualFields...)
	if err != nil {
		t.Fatal(err)
	}
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	hostContext := &p10485CancelAfterChecksContext{Context: base, cancel: cancel, cancelAt: 8}
	ctx := NewEvaluationContextWithContext(hostContext)
	expected := semantic.Type{Kind: semantic.TypeRecord, Open: true}
	_, err = valueMatchesType(value, expected, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("record type check error = %v, want cancellation during field indexing", err)
	}
	if hostContext.checks != hostContext.cancelAt {
		t.Fatalf("context checks = %d, want stop at cancellation check %d", hostContext.checks, hostContext.cancelAt)
	}
}

type p10487CancelDuringTableIterator struct {
	cancel     context.CancelFunc
	row        Value
	nextCalls  int
	closeCalls int
	closeErr   error
}

func (it *p10487CancelDuringTableIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p10487CancelDuringTableIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p10487CancelDuringTableIterator) tableIteratorCleanupPending() bool { return false }

func TestValueMatchesTableTypeCancellationClosesActiveIterator(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeFailure := errors.New("cancelled table iterator cleanup failed")
	source := &p10487CancelDuringTableIterator{cancel: cancel, row: row, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{
		Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}}}
	matches, checkErr := valueMatchesTableType(TableValue(table), expected, NewEvaluationContextWithContext(host))
	if matches || !errors.Is(checkErr, context.Canceled) || !errors.Is(checkErr, closeFailure) {
		t.Fatalf("cancelled table type check = (%v, %v), want cancellation and cleanup causes", matches, checkErr)
	}
	if source.nextCalls != 1 {
		t.Fatalf("iterator Next calls = %d, want 1 after cancellation", source.nextCalls)
	}
	if source.closeCalls != 1 {
		t.Fatalf("iterator Close calls = %d, want exactly 1", source.closeCalls)
	}
}

func TestListIteratorDoesNotPublishItemWhenGeneratorCancelsConsumer(t *testing.T) {
	host1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 {
			return Value{}, false, nil
		}
		cancel1()
		return NumberFromInt64(42), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	firstContext := NewEvaluationContextWithLimits(host1, 2, 1024)
	iterator, err := NewListIterator(list, firstContext)
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.NextWithContext(firstContext); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation without publishing item", ok, nextErr)
	}
	if got := firstContext.RowsConsumed(); got != 0 {
		t.Fatalf("cancelled context consumed %d rows, want 0", got)
	}

	secondContext := NewEvaluationContextWithLimits(context.Background(), 2, 1024)
	value, ok, err := iterator.NextWithContext(secondContext)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want cached item", ok, err)
	}
	number, isNumber := value.Number()
	if !isNumber || number.RatString() != "42" {
		t.Fatalf("retried item = %v, want 42", value)
	}
	if got := secondContext.RowsConsumed(); got != 1 {
		t.Fatalf("retry context consumed %d rows, want 1", got)
	}
}
