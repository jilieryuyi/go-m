package runtime

import (
	"testing"
	"errors"
	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableTransformColumnNames(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ColumnNames(Table.TransformColumnNames(Table.FromRows({{1, "Ada"}}, {"id", "name"}), each Text.Upper(_)))`, `{"ID", "NAME"}`},
		{`Table.ToRows(Table.TransformColumnNames(Table.FromRows({{1, "Ada"}}, {"id", "name"}), each "x_" & _))`, `{{1, "Ada"}}`},
		{`Table.ColumnNames(Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each _))`, `{"id"}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}

func TestTableTransformColumnNamesIsLazyRepeatableAndPreservesTypes(t *testing.T) {
	opens := 0
	row, rowErr := RecordValue(RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"label", Value:TextValue("one")})
	if rowErr != nil { t.Fatal(rowErr) }
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"label", TypeName:"text"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.TransformColumnNames(source, each Text.Upper(_))`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	transformed, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v, want table", value.Kind()) }
	if opens != 0 { t.Fatalf("source opened during schema transformation: %d", opens) }
	if transformed.Plan().Operation != "TransformColumnNames" { t.Fatalf("plan operation = %q", transformed.Plan().Operation) }
	columns := transformed.Columns()
	if len(columns) != 2 || columns[0].Name != "ID" || columns[1].Name != "LABEL" { t.Fatalf("transformed columns = %#v", columns) }
	if columns[0].TypeName != "number" || columns[1].TypeName != "text" { t.Fatalf("column types not preserved: %#v", columns) }
	for pass := 0; pass < 2; pass++ {
		rows, readErr := transformed.ToRecords().ListWithContext(NewEvaluationContext())
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if len(rows) != 1 || rows[0].String() != `[ID = 1, LABEL = "one"]` { t.Fatalf("pass %d rows = %s", pass, ListValue(rows...).String()) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want one independent open per traversal", opens) }
}

func TestTableTransformColumnNamesRejectsInvalidNamesAndOptions(t *testing.T) {
	for _, source := range []string{
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), 1)`,
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each 1)`,
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each "")`,
		`Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"id", "name"}), each "same")`,
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each _, [MaxLength = 0])`,
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each _, [Comparer = 1])`,
		`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each _, [Unknown = 1])`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected validation error", source) }
	}
}

func TestTableTransformColumnNamesOptions(t *testing.T) {
	tests := []struct{ source, want string }{
		{ `Table.ColumnNames(Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"Name", "name"}), each _, [Comparer = Comparer.Ordinal]))`, `{"Name", "name"}` },
		{ `Table.ColumnNames(Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"猫咪", "狗狗"}), each _, [MaxLength = 1]))`, `{"猫", "狗"}` },
		{ `Table.ColumnNames(Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"Name", "name"}), each _, [MaxLength = 4]))`, `{"Name", "name"}` },
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
	for _, source := range []string{
		`Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"Name", "name"}), each _, [Comparer = Comparer.OrdinalIgnoreCase])`,
		`Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"Σ", "ς"}), each _, [Comparer = Comparer.OrdinalIgnoreCase])`,
		`Table.TransformColumnNames(Table.FromRows({{1, 2}}, {"猫咪", "猫头"}), each _, [MaxLength = 1])`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected duplicate-name error", source) }
	}
}

func TestTableTransformColumnNamesClosureCallbackPromotesMError(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("CallbackResult", ErrorValue("column name generation failed", NullValue())); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.TransformColumnNames(Table.FromRows({{1}}, {"id"}), each CallbackResult)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, env)
	if err == nil {
		t.Fatal("expected name-generator M error")
	}
	var mErr *MError
	if !errors.As(err, &mErr) {
		t.Fatalf("error = %T %v, want *MError", err, err)
	}
}

func TestTransformColumnNamesRejectsUnbudgetedNestedSchemaSnapshot(t *testing.T) {
	source := newExtendedSchemaSnapshotTable(t, nil)
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.TransformColumnNames(source, each _)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 127)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnNames error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("TransformColumnNames retained %d bytes after rejected schema snapshot, want 0", got)
	}
}
