package runtime

import (
	"testing"
	"errors"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableTransformColumnsMissingFieldModes(t *testing.T) {
	cases := []struct{ source, want string }{
		{`Table.ToRows(Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"id", each _ + 1}}))`, `{{2}}`},
		{`Table.ColumnNames(Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"missing", each _ + 1}}, null, MissingField.Ignore))`, `{"id"}`},
		{`Table.ToRows(Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"missing", each if _ = null then 7 else _}}, null, MissingField.UseNull))`, `{{1, 7}}`},
		{`Table.ToRows(Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"id", each _ + 1, type number}}, each _ * 2))`, `{{2}}`},
	}
	for _, tc := range cases {
		if got := evalWithStandardLibrary(t, tc.source).String(); got != tc.want { t.Errorf("%s = %s, want %s", tc.source, got, tc.want) }
	}
}

func TestStandardLibraryTableTransformColumnsLazyRepeatableAndPlan(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.TransformColumns(Table.FromRows({{1}, {2}}, {"id"}), {{"id", each _ + 1}})`)
	table, ok := value.Table(); if !ok { t.Fatalf("expected table, got %v", value.Kind()) }
	if got := table.Plan().Operation; got != "TransformColumns" { t.Fatalf("plan operation = %q", got) }
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext()); if err != nil { t.Fatal(err) }
		if len(rows) != 2 { t.Fatalf("pass %d rows=%d", pass, len(rows)) }
		v, _ := rows[0].Field("id"); if v.String() != "2" { t.Fatalf("pass %d first value=%s", pass, v.String()) }
	}
}

func TestStandardLibraryTableTransformColumnsRejectsInvalidRequests(t *testing.T) {
	for _, source := range []string{
		`Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"missing", each _}})`,
		`Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"id", each _}, {"id", each _}})`,
		`Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"id", each _}}, null, 99)`,
	} {
		program, diagnostics := parser.Parse(source); if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil); if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}


func TestTransformColumnsTypedOutputIsValidatedOnConsumption(t *testing.T) {
	for _, source := range []string{
		`Table.ToRows(Table.TransformColumns(Table.FromRows({{"1"}}, {"id"}), {{"id", each "not a number", type number}}))`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Fatalf("%s: expected output type validation error", source)
		}
	}
}

func TestTransformColumnsUnannotatedCallbacksWidenSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable(
		[]TableColumn{{Name:"id", TypeName:"number", Type:&number}, {Name:"amount", TypeName:"number", Type:&number}},
		[]Value{mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"amount", Value:NumberFromInt64(2)})},
	)
	if err != nil { t.Fatal(err) }
	toText := FunctionValue(&NativeFunction{
		Name:"toText",
		Parameters:[]NativeParameter{{Name:"value"}},
		Contextual:func([]Value, *EvaluationContext)(Value,error){ return TextValue("changed"), nil },
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column:"amount", Function:toText}}, Value{})
	if err != nil { t.Fatal(err) }
	columns := result.Columns()
	if columns[0].Type == nil || columns[0].Type.String() != "number" { t.Fatalf("untouched column type = %#v", columns[0]) }
	if columns[1].Type == nil || columns[1].Type.Kind != semantic.TypeAny || columns[1].TypeName != "any" {
		t.Fatalf("unannotated transformed column schema = %#v", columns[1])
	}
	rows, err := result.ToRecords().ListWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	value, _ := rows[0].Field("amount")
	if value.String() != "\"changed\"" { t.Fatalf("transformed value = %s", value.String()) }
}

func TestTransformColumnsDefaultCallbackWidensEveryAffectedColumn(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable(
		[]TableColumn{{Name:"a", TypeName:"number", Type:&number}, {Name:"b", TypeName:"number", Type:&number}},
		[]Value{mustRecord(t, RecordField{Name:"a", Value:NumberFromInt64(1)}, RecordField{Name:"b", Value:NumberFromInt64(2)})},
	)
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"identity",
		Parameters:[]NativeParameter{{Name:"value"}},
		Contextual:func(args []Value, _ *EvaluationContext)(Value,error){ return args[0], nil },
	})
	result, err := source.TransformColumnsLazy(nil, identity)
	if err != nil { t.Fatal(err) }
	for _, column := range result.Columns() {
		if column.Type == nil || column.Type.Kind != semantic.TypeAny || column.TypeName != "any" {
			t.Fatalf("default-transformed column %q schema = %#v", column.Name, column)
		}
	}
}

func TestTransformColumnsTypeNameIsNormalizedToStructuralType(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"value"}}, []Value{mustRecord(t, RecordField{Name:"value", Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"identity",
		Parameters:[]NativeParameter{{Name:"value"}},
		Contextual:func(args []Value, _ *EvaluationContext)(Value,error){ return args[0], nil },
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column:"value", Function:identity, TypeName:"number"}}, Value{})
	if err != nil { t.Fatal(err) }
	column := result.Columns()[0]
	if column.TypeName != "number" || column.Type == nil || column.Type.String() != "number" {
		t.Fatalf("normalized output type = %#v", column)
	}
}


func TestTransformColumnsUseNullTypedOutputReceivesNullAndKeepsOptionalSchema(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &numberType},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	seenNull := false
	toNumber := FunctionValue(&NativeFunction{
		Name: "NullToNumber",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			if len(args) != 1 || args[0].Kind() != KindNull {
				t.Fatalf("transform input = %#v; want explicit null", args)
			}
			seenNull = true
			return NumberFromInt64(7), nil
		},
	})
	result, err := source.TransformColumnsWithMissingFieldLazy([]TableColumnTransform{
		{Column: "score", Function: toNumber, Type: &numberType},
	}, Value{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	if len(columns) != 2 || columns[1].Name != "score" {
		t.Fatalf("output columns = %#v", columns)
	}
	if !columns[1].Optional || columns[1].Type == nil || columns[1].Type.String() != "number" || columns[1].TypeName != "number" {
		t.Fatalf("score schema = %#v; want Optional number", columns[1])
	}
	rows, err := result.ToRecords().ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !seenNull {
		t.Fatal("transform was not invoked with the inserted null value")
	}
	if len(rows) != 1 {
		t.Fatalf("row count = %d, want 1", len(rows))
	}
	score, found, err := rows[0].FieldWithContext("score", NewEvaluationContext())
	if err != nil || !found || score.String() != "7" {
		t.Fatalf("score = %v, found=%t, err=%v; want 7", score, found, err)
	}
}

func TestTransformColumnsUseNullTypedOutputIsValidatedOnConsumption(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[0], nil
		},
	})
	result, err := source.TransformColumnsWithMissingFieldLazy([]TableColumnTransform{
		{Column: "score", Function: identity, Type: &numberType},
	}, Value{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected inserted null to fail non-nullable number output validation")
	}
}

func TestStandardLibraryTransformColumnsExposesIdentityLineage(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.TransformColumns(Table.FromRows({{1, "one"}}, {"id", "label"}), {{"id", each _ + 1}})`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expected table, got %v", value.Kind())
	}
	plan := table.Plan()
	if plan.Operation != "TransformColumns" {
		t.Fatalf("plan operation = %q", plan.Operation)
	}
	if len(plan.ColumnLineage) != 2 {
		t.Fatalf("column lineage = %#v; want both original columns", plan.ColumnLineage)
	}
	for i, name := range []string{"id", "label"} {
		lineage := plan.ColumnLineage[i]
		if lineage.OutputName != name || lineage.SourceName != name {
			t.Errorf("lineage[%d] = %#v; want identity mapping for %q", i, lineage, name)
		}
	}
}

func TestStandardLibraryTransformColumnsUseNullAddedColumnHasNoSourceLineage(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"missing", each _}}, null, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expected table, got %v", value.Kind())
	}
	columns := table.Columns()
	if len(columns) != 2 || columns[1].Name != "missing" {
		t.Fatalf("output schema = %#v", columns)
	}
	lineage := table.Plan().ColumnLineage
	if len(lineage) != 1 || lineage[0].OutputName != "id" || lineage[0].SourceName != "id" {
		t.Fatalf("column lineage = %#v; want only the original id mapping", lineage)
	}
}


func TestStandardLibraryTableTransformColumnsExplicitOperationOverridesDefault(t *testing.T) {
	got := evalWithStandardLibrary(t, `Table.ToRows(Table.TransformColumns(Table.FromRows({{3, 5}}, {"a", "b"}), {{"a", each _ + 1}}, each _ * 2))`).String()
	if got != `{{4, 10}}` {
		t.Fatalf("explicit operation/default transformation result = %s, want {{4, 10}}", got)
	}
}

func TestTableTransformColumnsClosureCallbackPromotesMError(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("CallbackResult", ErrorValue("column transform failed", NullValue())); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.TransformColumns(Table.FromRows({{1}}, {"id"}), {{"id", each CallbackResult}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate lazy transform: %v", err)
	}
	table, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", value.Kind())
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("Next = (ok=%v, err=%v), want propagated M callback error", ok, err)
	} else {
		var mErr *MError
		if !errors.As(err, &mErr) {
			t.Fatalf("error = %T %v, want *MError", err, err)
		}
	}
}
