package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableFromListHandlesGeneratedLists(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRows(Table.FromList(List.Select({"a,b", "c,d"}, each true)))`, `{{"a", "b"}, {"c", "d"}}`},
		{`Table.ToRows(Table.FromList({1, 2}, each List.Select({_, _}, each true), {"left", "right"}))`, `{{1, 1}, {2, 2}}`},
		{`Table.ToRows(Table.FromList({"a,b,c"}, null, {"first", "rest"}, null, ExtraValues.List))`, `{{"a", {"b", "c"}}}`},
		{`Table.ToRows(Table.FromList({"a,b,c"}, null, {"first", "second"}, null, ExtraValues.Ignore))`, `{{"a", "b"}}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableRowsAndColumnsRoundTrip(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Table.ToRows(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToColumns(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}))`, `{{1, 2}, {"a", "b"}}`},
		{`Table.ToRows(Table.FromColumns({{1, 2}, {"a", "b"}}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToColumns(Table.FromColumns({{1, 2}, {"a", "b"}}, {"id", "name"}))`, `{{1, 2}, {"a", "b"}}`},
		{`Table.ToRows(Table.FromColumns({List.Select({1, 2}, each true), {"a", "b"}}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToRows(Table.FromColumns(List.Select({{1, 2}, {"a", "b"}}, each true), {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToRows(Table.FromRows({{1}, {2}}))`, `{{1}, {2}}`},
		{`Table.ToRows(Table.FromRows(List.Select({{1, "a"}, {2, "b"}}, each true), {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToRows(Table.FromRows({List.Select({1, "a"}, each true), List.Select({2, "b"}, each true)}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}`},
		{`Table.ToColumns(Table.FromRows({{1}, {2}}))`, `{{1, 2}}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableFromColumnsPadsUnequalLists(t *testing.T) {
	got := evalWithStandardLibrary(t, `Table.ToRows(Table.FromColumns({{1, 2, 3}, {"a"}}, {"id", "name"}))`).String()
	want := `{{1, "a"}, {2, null}, {3, null}}`
	if got != want {
		t.Fatalf("ragged columns = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableRowColumnConversionsEmptyShapes(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRows(Table.FromRows({}))`, `{}`},
		{`Table.ToColumns(Table.FromRows({}))`, `{}`},
		{`Table.ToRows(Table.FromColumns({}))`, `{}`},
		{`Table.ToColumns(Table.FromColumns({}))`, `{}`},
		{`Table.ToRows(Table.FromColumns({{}, {}}))`, `{}`},
		{`Table.ToColumns(Table.FromColumns({{}, {}}))`, `{{}, {}}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableRowsAndColumnsRejectInvalidShapes(t *testing.T) {
	for _, source := range []string{
		`Table.FromRows("not rows")`,
		`Table.FromRows({1})`,
		`Table.FromRows({{1}, {1, 2}})`,
		`Table.FromRows({{1, 2}}, {"onlyOne"})`,
		`Table.FromRows({{1}}, {"x", "x"})`,
		`Table.FromColumns({{1}, 2})`,
		`Table.FromColumns({{1}, {"a"}}, {"x"})`,
		`Table.FromColumns({{1}}, "not a schema")`,
		`Table.ToRows({})`,
		`Table.ToColumns({})`,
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
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTableConstructorsApplyTableType(t *testing.T) {
	valid := evalWithStandardLibrary(t, `Table.FromRows({{1, "Ada"}}, type table [id = number, name = text])`)
	table, ok := valid.Table()
	if !ok {
		t.Fatalf("FromRows result kind = %v", valid.Kind())
	}
	columns := table.Columns()
	if len(columns) != 2 || columns[0].Type == nil || columns[0].Type.String() != "number" || columns[1].Type == nil || columns[1].Type.String() != "text" {
		t.Fatalf("typed FromRows schema = %#v", columns)
	}

	validColumns := evalWithStandardLibrary(t, `Table.FromColumns({{1, 2}, {"a"}}, type table [id = number, optional name = text])`)
	typedColumns, ok := validColumns.Table()
	if !ok {
		t.Fatalf("typed FromColumns result kind = %v", validColumns.Kind())
	}
	if got := typedColumns.Columns()[1].Optional; !got {
		t.Fatal("optional table field was not retained")
	}
	if got := evalWithStandardLibrary(t, `Table.ToRows(Table.FromColumns({{1, 2}, {"a"}}, type table [id = number, optional name = text]))`).String(); got != `{{1, "a"}, {2, null}}` {
		t.Fatalf("typed FromColumns rows = %s", got)
	}
}

func TestTableFromRowsAndColumnsRollbackTypedSchemaSnapshots(t *testing.T) {
	schema := evalWithStandardLibrary(t, `type table [id = number]`)
	tests := []struct {
		name string
		call func(*EvaluationContext) (Value, error)
	}{
		{
			name: "FromRows late width mismatch",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromRows([]Value{ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2)), schema)}, ctx)
			},
		},
		{
			name: "FromColumns schema width mismatch",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromColumns([]Value{ListValue(ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2)), schema)}, ctx)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			if _, err := test.call(ctx); err == nil {
				t.Fatal("constructor unexpectedly accepted schema mismatch")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("constructor retained %d schema bytes after rollback, want 0", got)
			}
		})
	}
}

func TestTableRowsAndColumnsReleaseSuccessfulSchemaStaging(t *testing.T) {
	rows := ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2)), ListValue(NumberFromInt64(3), NumberFromInt64(4)))
	names := ListValue(TextValue("id"), TextValue("value"))
	tests := []struct {
		name string
		call func(*EvaluationContext) (Value, error)
	}{
		{
			name: "FromRows",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromRows([]Value{rows, names}, ctx)
			},
		},
		{
			name: "FromColumns",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromColumns([]Value{ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(3)), ListValue(NumberFromInt64(2), NumberFromInt64(4))), names}, ctx)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			value, err := test.call(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := value.Table(); !ok {
				t.Fatalf("result kind = %v, want table", value.Kind())
			}
			if got := ctx.BytesConsumed(); got != 528 {
				t.Fatalf("retained bytes = %d, want 528 after schema staging release", got)
			}
		})
	}
}

func TestTableRowsAndColumnsRollbackMalformedNameListStaging(t *testing.T) {
	tests := []struct {
		name string
		call func(*EvaluationContext) (Value, error)
	}{
		{
			name: "FromRows",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromRows([]Value{
					ListValue(ListValue(NumberFromInt64(1))),
					ListValue(TextValue("id"), NumberFromInt64(2)),
				}, ctx)
			},
		},
		{
			name: "FromColumns",
			call: func(ctx *EvaluationContext) (Value, error) {
				return tableFromColumns([]Value{
					ListValue(ListValue(NumberFromInt64(1))),
					ListValue(TextValue("id"), NumberFromInt64(2)),
				}, ctx)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			if _, err := test.call(ctx); err == nil {
				t.Fatal("constructor unexpectedly accepted a non-text schema name")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("constructor retained %d bytes after malformed schema rollback, want 0", got)
			}
		})
	}
}

func TestTableRowsAndColumnsCanRetryAfterSchemaRollbackOnSameContext(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	rows := ListValue(ListValue(NumberFromInt64(1)))
	columns := ListValue(ListValue(NumberFromInt64(1)))
	badNames := ListValue(TextValue("id"), NumberFromInt64(2))
	goodNames := ListValue(TextValue("id"))

	if _, err := tableFromRows([]Value{rows, badNames}, ctx); err == nil {
		t.Fatal("FromRows unexpectedly accepted malformed schema")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("FromRows rollback retained %d bytes, want 0", got)
	}
	if _, err := tableFromRows([]Value{rows, goodNames}, ctx); err != nil {
		t.Fatalf("FromRows retry on same context: %v", err)
	}

	ctx = NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := tableFromColumns([]Value{columns, badNames}, ctx); err == nil {
		t.Fatal("FromColumns unexpectedly accepted malformed schema")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("FromColumns rollback retained %d bytes, want 0", got)
	}
	if _, err := tableFromColumns([]Value{columns, goodNames}, ctx); err != nil {
		t.Fatalf("FromColumns retry on same context: %v", err)
	}
}

func TestStandardLibraryTableConstructorsRejectTypedSchemaViolations(t *testing.T) {
	for _, source := range []string{
		`Table.FromRows({{"not-number"}}, type table [id = number])`,
		`Table.FromRows({{1, "extra"}}, type table [id = number])`,
		`Table.FromColumns({{"not-number"}}, type table [id = number])`,
		`Table.FromColumns({{1}, {"x"}}, type table [id = number])`,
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
			t.Errorf("%s: expected typed schema validation error", source)
		}
	}
}

func TestStandardLibraryTableFromRowsRetainsTypedSchemaForEmptyInput(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.FromRows({}, type table [id = number, name = text])`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("empty typed FromRows result kind = %v", value.Kind())
	}
	columns := table.Columns()
	if len(columns) != 2 || columns[0].Type == nil || columns[1].Type == nil {
		t.Fatalf("empty typed schema was lost: %#v", columns)
	}
}

func TestStandardLibraryTableFromColumnsMarksOnlyPaddedColumnsOptional(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []bool
	}{
		{
			name:   "second column padded",
			source: `Table.FromColumns({{1, 2, 3}, {"a"}}, {"id", "name"})`,
			want:   []bool{false, true},
		},
		{
			name:   "first column padded",
			source: `Table.FromColumns({{1}, {"a", "b", "c"}}, {"id", "name"})`,
			want:   []bool{true, false},
		},
		{
			name:   "no padding",
			source: `Table.FromColumns({{1, 2}, {"a", "b"}}, {"id", "name"})`,
			want:   []bool{false, false},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := evalWithStandardLibrary(t, test.source)
			table, ok := value.Table()
			if !ok {
				t.Fatalf("result kind = %v, want table", value.Kind())
			}
			columns := table.Columns()
			if len(columns) != len(test.want) {
				t.Fatalf("schema width = %d, want %d: %#v", len(columns), len(test.want), columns)
			}
			for i, want := range test.want {
				if columns[i].Optional != want {
					t.Errorf("column %q Optional = %t, want %t", columns[i].Name, columns[i].Optional, want)
				}
			}
		})
	}
}

func TestStandardLibraryTableFromColumnsInfersOptionalityPerColumn(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []bool
	}{
		{
			name:   "equal length inferred columns are required",
			source: `Table.FromColumns({{1, 2}, {"a", "b"}})`,
			want:   []bool{false, false},
		},
		{
			name:   "only shorter inferred column is optional",
			source: `Table.FromColumns({{1, 2, 3}, {"a"}})`,
			want:   []bool{false, true},
		},
		{
			name:   "both empty columns are not padded",
			source: `Table.FromColumns({{}, {}})`,
			want:   []bool{false, false},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := evalWithStandardLibrary(t, test.source)
			table, ok := value.Table()
			if !ok {
				t.Fatalf("result kind = %v, want table", value.Kind())
			}
			columns := table.Columns()
			if len(columns) != len(test.want) {
				t.Fatalf("schema width = %d, want %d: %#v", len(columns), len(test.want), columns)
			}
			for i, want := range test.want {
				if columns[i].Optional != want {
					t.Errorf("column %q Optional = %t, want %t", columns[i].Name, columns[i].Optional, want)
				}
			}
		})
	}
}

type conversionErrorIterator struct {
	rows       []Value
	index      int
	readErr    error
	closeErr   error
	closeCalls int
}

func (it *conversionErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.readErr != nil {
		return Value{}, false, it.readErr
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *conversionErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// tableIteratorCleanupPending reports that a failed Close leaves nothing to
// retry: the double released every resource it owns, so the owning wrapper must
// not replay Close on later attempts.
func (it *conversionErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableEagerConversionsPreserveReadAndCloseErrors(t *testing.T) {
	tests := []struct {
		name    string
		convert func(Value) (Value, error)
	}{
		{name: "ToRows", convert: func(table Value) (Value, error) { return tableToRows([]Value{table}, NewEvaluationContext()) }},
		{name: "ToColumns", convert: func(table Value) (Value, error) { return tableToColumns([]Value{table}, NewEvaluationContext()) }},
		{name: "ToList", convert: func(table Value) (Value, error) { return tableToList([]Value{table}, NewEvaluationContext()) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			readErr := errors.New("source read failed")
			closeErr := errors.New("source close failed")
			iterator := &conversionErrorIterator{readErr: readErr, closeErr: closeErr}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = test.convert(TableValue(table))
			if !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
				t.Fatalf("conversion error = %v, want both read and close errors", err)
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", iterator.closeCalls)
			}
		})
	}
}

// Read and Close may both fail after conversion staging has been charged.
// The combined error must not publish a partial result or retain any charge.
func TestTableEagerConversionsRollbackBudgetWhenReadAndCloseFail(t *testing.T) {
	tests := []struct {
		name    string
		convert func(Value, *EvaluationContext) (Value, error)
	}{
		{name: "ToRows", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToRows([]Value{table}, ctx)
		}},
		{name: "ToColumns", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToColumns([]Value{table}, ctx)
		}},
		{name: "ToList", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToList([]Value{table}, ctx)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			readErr := errors.New("conversion source read failed")
			closeErr := errors.New("conversion source close failed")
			iterator := &conversionErrorIterator{readErr: readErr, closeErr: closeErr}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			result, err := test.convert(TableValue(table), ctx)
			if !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
				t.Fatalf("conversion error = %v, want both read and close errors", err)
			}
			if result.IsValid() {
				t.Fatalf("conversion published partial result %v alongside errors", result)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("failed conversion retained %d bytes, want complete rollback", got)
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", iterator.closeCalls)
			}
		})
	}
}

func TestTableEagerConversionsReturnCloseErrorAfterSuccessfulRead(t *testing.T) {
	tests := []struct {
		name    string
		convert func(Value) (Value, error)
	}{
		{name: "ToRows", convert: func(table Value) (Value, error) { return tableToRows([]Value{table}, NewEvaluationContext()) }},
		{name: "ToColumns", convert: func(table Value) (Value, error) { return tableToColumns([]Value{table}, NewEvaluationContext()) }},
		{name: "ToList", convert: func(table Value) (Value, error) { return tableToList([]Value{table}, NewEvaluationContext()) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			closeErr := errors.New("close after successful conversion")
			row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(23)})
			iterator := &conversionErrorIterator{rows: []Value{row}, closeErr: closeErr}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := test.convert(TableValue(table))
			if !errors.Is(err, closeErr) {
				t.Fatalf("conversion error = %v, want close error", err)
			}
			if result.IsValid() {
				t.Fatalf("conversion returned a publishable value %v alongside close error", result)
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", iterator.closeCalls)
			}
		})
	}
}

func TestStandardLibraryTableFromColumnsRaggedOptionalColumnsConvertToNull(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "ToRows",
			source: `Table.ToRows(Table.FromColumns({{1, 2, 3}, {"a"}}, {"id", "name"}))`,
			want:   `{{1, "a"}, {2, null}, {3, null}}`,
		},
		{
			name:   "ToColumns",
			source: `Table.ToColumns(Table.FromColumns({{1, 2, 3}, {"a"}}, {"id", "name"}))`,
			want:   `{{1, 2, 3}, {"a", null, null}}`,
		},
		{
			name:   "typed optional column",
			source: `Table.ToRows(Table.FromColumns({{1, 2}, {"a"}}, type table [id = number, optional name = text]))`,
			want:   `{{1, "a"}, {2, null}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalToString(t, test.source); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryTableFromRowsPreservesNamedSchemaForZeroRows(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.FromRows({}, {"id", "name"})`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("empty FromRows result kind = %v", value.Kind())
	}
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "id" || got[1] != "name" {
		t.Fatalf("zero-row schema = %v, want [id name]", got)
	}
	if got := evalWithStandardLibrary(t, `Table.ToColumns(Table.FromRows({}, {"id", "name"}))`).String(); got != `{{}, {}}` {
		t.Fatalf("zero-row columns = %s, want {{}, {}}", got)
	}
}

func TestEagerTableConversionsReleaseOwnedOutputBudgetOnFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(1)})
	tests := []struct {
		name    string
		convert func(Value, *EvaluationContext) (Value, error)
	}{
		{name: "ToRows", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToRows([]Value{table}, ctx)
		}},
		{name: "ToColumns", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToColumns([]Value{table}, ctx)
		}},
		{name: "ToList", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToList([]Value{table}, ctx)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			iterator := &conversionErrorIterator{rows: []Value{row}}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if _, err := test.convert(TableValue(table), ctx); err == nil {
				t.Fatal("conversion unexpectedly succeeded with a missing required field")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("failed conversion retained %d owned output bytes, want 0", got)
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", iterator.closeCalls)
			}
		})
	}
}

func TestEagerTableConversionsDetachOutputBudgetOnSuccess(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: TextValue("7")})
	tests := []struct {
		name    string
		convert func(Value, *EvaluationContext) (Value, error)
	}{
		{name: "ToRows", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToRows([]Value{table}, ctx)
		}},
		{name: "ToColumns", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToColumns([]Value{table}, ctx)
		}},
		{name: "ToList", convert: func(table Value, ctx *EvaluationContext) (Value, error) {
			return tableToList([]Value{table}, ctx)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			iterator := &conversionErrorIterator{rows: []Value{row}}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			result, err := test.convert(TableValue(table), ctx)
			if err != nil {
				t.Fatalf("conversion failed: %v", err)
			}
			if !result.IsValid() {
				t.Fatal("successful conversion returned invalid Value")
			}
			if got := ctx.BytesConsumed(); got == 0 {
				t.Fatal("successful conversion did not retain its output budget charge")
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("source Close calls = %d, want exactly one", iterator.closeCalls)
			}
		})
	}
}

// Eager table projections allocate their output containers, but nested M
// values are immutable snapshots and are retained by Value copy, not deep-cloned.
// Their backing storage must therefore not be charged a second time.
// Table constructors allocate new row/record containers while retaining
// nested immutable Value payloads by reference. Budget only the new containers.
func TestTableConstructorsDoNotDoubleChargeNestedValues(t *testing.T) {
	nestedText := TextValue("shared-nested-payload")
	nestedRecord, err := RecordValue(RecordField{Name: "payload", Value: nestedText})
	if err != nil {
		t.Fatal(err)
	}
	nestedList := ListValue(nestedRecord, ListValue(nestedText))

	tests := []struct {
		name      string
		construct func(*EvaluationContext) (Value, error)
	}{
		{name: "FromRows", construct: func(ctx *EvaluationContext) (Value, error) {
			row := ListValue(NumberFromInt64(7), nestedList)
			return tableFromRows([]Value{ListValue(row)}, ctx)
		}},
		{name: "FromColumns", construct: func(ctx *EvaluationContext) (Value, error) {
			return tableFromColumns([]Value{ListValue(ListValue(NumberFromInt64(7)), ListValue(nestedList))}, ctx)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			value, err := test.construct(ctx)
			if err != nil {
				t.Fatalf("constructor failed: %v", err)
			}
			table, ok := value.Table()
			if !ok {
				t.Fatal("constructor did not return a table")
			}
			rows := table.Rows()
			if len(rows) != 1 {
				t.Fatalf("row count = %d, want 1", len(rows))
			}
			projected, found, err := rows[0].FieldWithContext("Column2", ctx)
			if err != nil || !found {
				t.Fatalf("nested field: found=%v err=%v", found, err)
			}
			items, ok := projected.List()
			if !ok || len(items) != 2 || items[0].Kind() != KindRecord || items[1].Kind() != KindList {
				t.Fatalf("nested value was not preserved: %v", projected)
			}
			// Retain one table row slot and one two-field record. The
			// pre-existing nested list/record/text graph is not cloned. The
			// constructor also retains both its schema lookup and detached
			// two-column schema snapshot (64 bytes per column each).
			const wantBytes int64 = 24 + 64 + 2*24 + 2*2*64
			if got := ctx.BytesConsumed(); got != wantBytes {
				t.Fatalf("retained bytes = %d, want table containers plus owned schema (%d)", got, wantBytes)
			}
		})
	}
}

func TestTableEagerConversionsDoNotDoubleChargeNestedValues(t *testing.T) {
	nestedText := TextValue("nested-payload-that-is-already-owned")
	nestedRecord, err := RecordValue(RecordField{Name: "payload", Value: nestedText})
	if err != nil {
		t.Fatal(err)
	}
	nestedList := ListValue(nestedRecord, ListValue(nestedText))
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "nested", Value: nestedList})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		convert   func(Value, *EvaluationContext) (Value, error)
		wantBytes int64
	}{
		{name: "ToRows", convert: func(value Value, ctx *EvaluationContext) (Value, error) {
			return tableToRows([]Value{value}, ctx)
		}, wantBytes: 1*(64+2*24) + 24},
		{name: "ToColumns", convert: func(value Value, ctx *EvaluationContext) (Value, error) {
			return tableToColumns([]Value{value}, ctx)
		}, wantBytes: 2 * (64 + 2*24)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			result, err := test.convert(TableValue(table), ctx)
			if err != nil {
				t.Fatalf("conversion failed: %v", err)
			}
			if !result.IsValid() {
				t.Fatal("conversion returned invalid Value")
			}
			if got := ctx.BytesConsumed(); got != test.wantBytes {
				t.Fatalf("retained bytes = %d, want only newly allocated output containers %d", got, test.wantBytes)
			}
			// The nested list/record/text graph remains available in the output.
			var projected Value
			if test.name == "ToRows" {
				rows, ok := result.List()
				if !ok || len(rows) != 1 {
					t.Fatalf("ToRows result = %v", result)
				}
				rowValues, rowOK := rows[0].List()
				if !rowOK || len(rowValues) != 2 {
					t.Fatalf("ToRows row = %v, want two values", rows[0])
				}
				projected = rowValues[1]
			} else {
				columns, ok := result.List()
				if !ok || len(columns) != 2 {
					t.Fatalf("ToColumns result = %v", result)
				}
				items, ok := columns[1].List()
				if !ok || len(items) != 1 {
					t.Fatalf("nested column = %v", columns[1])
				}
				projected = items[0]
			}
			items, ok := projected.List()
			if !ok || len(items) != 2 || items[0].Kind() != KindRecord || items[1].Kind() != KindList {
				t.Fatalf("nested immutable value was not preserved: %v", projected)
			}
		})
	}
}

func TestTableToListDefaultCombinerReleasesScratchBudget(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "first", Value: TextValue("Ada")},
		RecordField{Name: "last", Value: TextValue("Lovelace")},
	)
	tests := []struct {
		name     string
		closeErr error
		wantErr  bool
	}{
		{name: "success"},
		{name: "close failure releases retained and scratch charges", closeErr: errors.New("close failed"), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			iterator := &conversionErrorIterator{rows: []Value{row}, closeErr: test.closeErr}
			table, err := NewLazyTable([]TableColumn{{Name: "first"}, {Name: "last"}}, func() (TableRowIterator, error) {
				return iterator, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			result, err := tableToList([]Value{TableValue(table)}, ctx)
			if test.wantErr {
				if !errors.Is(err, test.closeErr) {
					t.Fatalf("error = %v, want close error", err)
				}
				if result.IsValid() {
					t.Fatal("failed conversion published a result")
				}
				if got := ctx.BytesConsumed(); got != 0 {
					t.Fatalf("failed conversion retained %d bytes, want 0", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, want := result.String(), `{"Ada,Lovelace"}`; got != want {
				t.Fatalf("result = %s, want %s", got, want)
			}
			// 12 bytes for the joined string and 24 for the result-list slot.
			// The Value slice, parts slice, and quoted intermediates are scratch.
			if got, want := ctx.BytesConsumed(), int64(36); got != want {
				t.Fatalf("bytes consumed = %d, want retained output charge %d", got, want)
			}
			if iterator.closeCalls != 1 {
				t.Fatalf("Close calls = %d, want 1", iterator.closeCalls)
			}
		})
	}
}

func TestTableToListTextSizesAccountsForCSVQuoting(t *testing.T) {
	values := []Value{TextValue(`a,"b"`), TextValue("c")}
	scratch, output, err := tableToListTextSizes(values, ",", 1)
	if err != nil {
		t.Fatal(err)
	}
	// One parts-slice header pair and the temporary quoted copy of the
	// first value (length 9 after quote escaping).
	if got, want := scratch, int64(2*16+7+9); got != want {
		t.Fatalf("scratch estimate = %d, want %d (parts headers plus escaped and quoted strings)", got, want)
	}
	// "a,""b""" is 9 bytes; plus comma and "c".
	if got, want := output, int64(11); got != want {
		t.Fatalf("output estimate = %d, want %d", got, want)
	}
}

type tableToColumnsBudgetCaptureIterator struct {
	row                  Value
	observedBeforeAppend int64
	closeCalls           int
}

func (it *tableToColumnsBudgetCaptureIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.row.IsValid() {
		row := it.row
		it.row = Value{}
		it.observedBeforeAppend = ctx.BytesConsumed()
		return row, true, nil
	}
	return Value{}, false, nil
}

func (it *tableToColumnsBudgetCaptureIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *tableToColumnsBudgetCaptureIterator) tableIteratorCleanupPending() bool { return false }

func TestTableToColumnsLazyGrowthBudgetFailureRollsBackAndCloses(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("a")},
	)
	newTable := func(iterator *tableToColumnsBudgetCaptureIterator) Value {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
			return iterator, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return TableValue(table)
	}

	// First measure the live budget immediately after the source yields its
	// first row, before ToColumns reserves the first pair of output cell slots.
	probe := &tableToColumnsBudgetCaptureIterator{row: row}
	probeContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := tableToColumns([]Value{newTable(probe)}, probeContext); err != nil {
		t.Fatalf("probe conversion: %v", err)
	}
	if probe.observedBeforeAppend <= 0 {
		t.Fatalf("iterator observed no staged bytes before append: %d", probe.observedBeforeAppend)
	}
	if probe.closeCalls != 1 {
		t.Fatalf("probe iterator Close calls = %d, want 1", probe.closeCalls)
	}

	// The same budget admits schema/iterator staging but cannot reserve the
	// first dynamic backing arrays (one Value slot per each of two columns).
	limited := &tableToColumnsBudgetCaptureIterator{row: row}
	ctx := NewEvaluationContextWithLimits(nil, 100, probe.observedBeforeAppend)
	result, err := tableToColumns([]Value{newTable(limited)}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ToColumns error = %v, want byte-limit error", err)
	}
	if result.IsValid() {
		t.Fatalf("failed conversion published partial result %v", result)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed conversion retained %d bytes, want complete rollback", got)
	}
	if limited.closeCalls != 1 {
		t.Fatalf("iterator Close calls = %d, want exactly 1", limited.closeCalls)
	}
}

func TestTableToColumnsLazySourceBudgetsActualRetainedCapacity(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "name", Value: TextValue("c")}),
	}
	iterator := &conversionErrorIterator{rows: rows}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToColumns([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{{1, 2, 3}, {"a", "b", "c"}}`; got != want {
		t.Fatalf("ToColumns result = %s, want %s", got, want)
	}
	// Outer list estimate: 64 + 2*24. Inner columns retain capacity 4
	// after three appends: 4*2*24 bytes, not merely 3*2*24 logical slots.
	if got, want := ctx.BytesConsumed(), int64(112+4*2*24); got != want {
		t.Fatalf("bytes consumed = %d, want capacity-aware charge %d", got, want)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("Close calls = %d, want 1", iterator.closeCalls)
	}
}

func TestTableToListCSVQuotePeakScratchBudgetBoundary(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: TextValue(`a,"b"`)})
	newTable := func() *Table {
		table, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
			return &conversionErrorIterator{rows: []Value{row}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return table
	}

	// The peak includes the iterator's 64-byte schema-validation staging,
	// the row Value slice (88), parts slice (16), doubled-quote intermediate
	// (7), surrounding quoted string (9), and retained joined output (9):
	// 193 bytes. The iterator keeps its schema staging live while the row is
	// converted, so the quoting peak must include both owners.
	ctx := NewEvaluationContextWithLimits(nil, 100, 192)
	if result, err := tableToList([]Value{TableValue(newTable())}, ctx); err == nil {
		t.Fatalf("192-byte budget unexpectedly succeeded with result %v", result)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed conversion retained %d bytes, want complete rollback", got)
	}

	ctx = NewEvaluationContextWithLimits(nil, 100, 193)
	result, err := tableToList([]Value{TableValue(newTable())}, ctx)
	if err != nil {
		t.Fatalf("193-byte peak budget failed: %v", err)
	}
	items, ok := result.List()
	if !ok || len(items) != 1 {
		t.Fatalf("CSV result list = %s, want one text item", result)
	}
	got, ok := items[0].Text()
	if !ok {
		t.Fatalf("CSV result item = %s, want text", items[0])
	}
	if want := `"a,""b"""`; got != want {
		t.Fatalf("CSV field = %q, want %q", got, want)
	}
	if got, want := ctx.BytesConsumed(), int64(33); got != want {
		t.Fatalf("retained bytes = %d, want joined output plus result slot %d", got, want)
	}
}

func TestTableToListTextSizesDoesNotChargeNoOpQuoteReplacement(t *testing.T) {
	values := []Value{TextValue("a,b")}
	scratch, output, err := tableToListTextSizes(values, ",", 1)
	if err != nil {
		t.Fatal(err)
	}
	// The delimiter requires surrounding quotes, but ReplaceAll finds no
	// embedded quote and returns the original string without allocating a copy.
	if got, want := scratch, int64(16+5); got != want {
		t.Fatalf("scratch estimate = %d, want %d", got, want)
	}
	if got, want := output, int64(5); got != want {
		t.Fatalf("output estimate = %d, want %d", got, want)
	}
}

func TestTableToRowsLazySourceBudgetsActualRetainedCapacity(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	iterator := &conversionErrorIterator{rows: rows}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToRows([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{{1}, {2}, {3}}`; got != want {
		t.Fatalf("ToRows result = %s, want %s", got, want)
	}
	// Three rows leave an outer result slice with capacity four. Account for
	// that retained backing array (4 * 24), not merely three logical slots.
	if got, want := ctx.BytesConsumed(), int64(3*88+4*24); got != want {
		t.Fatalf("bytes consumed = %d, want capacity-aware charge %d", got, want)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("Close calls = %d, want 1", iterator.closeCalls)
	}
}

func TestTableToColumnsMaterializedSourceUsesExactRetainedCapacity(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "name", Value: TextValue("c")}),
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToColumns([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{{1, 2, 3}, {"a", "b", "c"}}`; got != want {
		t.Fatalf("ToColumns result = %s, want %s", got, want)
	}
	if got, want := len(result.list), 2; got != want {
		t.Fatalf("ToColumns outer length = %d, want %d", got, want)
	}
	for i, column := range result.list {
		if column.Kind() != KindList {
			t.Fatalf("column %d kind = %v, want list", i, column.Kind())
		}
		if got, want := cap(column.list), 3; got != want {
			t.Fatalf("column %d capacity = %d, want exact capacity %d", i, got, want)
		}
	}
	// The conversion reserves its outer-column and all three-cell backing
	// arrays as one transaction before allocating any output slice.
	if got, want := ctx.BytesConsumed(), int64(4*(64+2*24)); got != want {
		t.Fatalf("bytes consumed = %d, want atomic output reservation %d", got, want)
	}
}

func TestTableToColumnsMaterializedEmptySourceKeepsZeroCellCapacity(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToColumns([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{{}, {}}`; got != want {
		t.Fatalf("ToColumns empty result = %s, want %s", got, want)
	}
	for i, column := range result.list {
		if got := cap(column.list); got != 0 {
			t.Fatalf("empty column %d capacity = %d, want 0", i, got)
		}
	}
	if got, want := ctx.BytesConsumed(), int64(64+2*24); got != want {
		t.Fatalf("bytes consumed = %d, want outer-only reservation %d", got, want)
	}
}

func TestTableToRowsMaterializedSourceUsesExactRetainedCapacity(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	table, err := NewTable([]TableColumn{{Name: "id"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToRows([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{{1}, {2}, {3}}`; got != want {
		t.Fatalf("ToRows result = %s, want %s", got, want)
	}
	if got, want := cap(result.list), 3; got != want {
		t.Fatalf("ToRows outer capacity = %d, want exact capacity %d", got, want)
	}
	// Three row records each retain one cell plus their row slot; the outer
	// result slice retains exactly three Value slots (not a geometric four).
	if got, want := ctx.BytesConsumed(), int64(3*88+3*24); got != want {
		t.Fatalf("bytes consumed = %d, want exact-capacity charge %d", got, want)
	}
}

func TestTableToListMaterializedSourceUsesExactRetainedCapacity(t *testing.T) {
	// The default ToList combiner consumes text values; this fixture isolates
	// retained capacity for a materialized source, not numeric coercion.
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("1")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("2")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("3")}),
	}
	table, err := NewTable([]TableColumn{{Name: "id"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToList([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{"1", "2", "3"}`; got != want {
		t.Fatalf("ToList result = %s, want %s", got, want)
	}
	if got, want := cap(result.list), 3; got != want {
		t.Fatalf("ToList outer capacity = %d, want exact capacity %d", got, want)
	}
	// The three one-byte output strings and exact three-slot outer slice are
	// retained. Per-row value and combiner scratch reservations are released.
	if got, want := ctx.BytesConsumed(), int64(3+3*24); got != want {
		t.Fatalf("bytes consumed = %d, want exact-capacity charge %d", got, want)
	}
}

func TestTableToListLazySourceBudgetsActualRetainedCapacity(t *testing.T) {
	// The default ToList combiner joins text values; keep this capacity
	// fixture focused on lazy retained storage rather than numeric coercion.
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("1")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("2")}),
		mustRecord(t, RecordField{Name: "id", Value: TextValue("3")}),
	}
	iterator := &conversionErrorIterator{rows: rows}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToList([]Value{TableValue(table)}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), `{"1", "2", "3"}`; got != want {
		t.Fatalf("ToList result = %s, want %s", got, want)
	}
	// Three results leave an outer list with capacity four. The three
	// one-byte strings are retained alongside four 24-byte Value slots.
	if got, want := ctx.BytesConsumed(), int64(3+4*24); got != want {
		t.Fatalf("bytes consumed = %d, want capacity-aware charge %d", got, want)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("Close calls = %d, want 1", iterator.closeCalls)
	}
}

func TestTableFromListUsesExactRetainedResultCapacity(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableFromList([]Value{ListValue(
		TextValue("1"), TextValue("2"), TextValue("3"),
	)}, ctx)
	if err != nil {
		t.Fatalf("Table.FromList: %v", err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatalf("Table.FromList result kind = %v, want table", result.Kind())
	}
	if got, want := len(table.rows), 3; got != want {
		t.Fatalf("retained row count = %d, want %d", got, want)
	}
	if got, want := cap(table.rows), 3; got != want {
		t.Fatalf("retained row capacity = %d, want exact capacity %d", got, want)
	}
}

func TestTableFromRowsUsesExactRetainedResultCapacity(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableFromRows([]Value{ListValue(
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(2)),
		ListValue(NumberFromInt64(3)),
	)}, ctx)
	if err != nil {
		t.Fatalf("Table.FromRows: %v", err)
	}
	table, ok := result.Table()
	if !ok {
		t.Fatalf("Table.FromRows result kind = %v, want table", result.Kind())
	}
	if got, want := len(table.rows), 3; got != want {
		t.Fatalf("retained row count = %d, want %d", got, want)
	}
	if got, want := cap(table.rows), 3; got != want {
		t.Fatalf("retained row capacity = %d, want exact capacity %d", got, want)
	}
}
