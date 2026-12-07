package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestTableRemoveColumnsMissingFieldModes(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Table.ColumnNames(Table.RemoveColumns(Table.FromRows({{1, "a", true}}, {"id", "name", "active"}), {"name"}))`, `{"id", "active"}`},
		{`Table.ColumnNames(Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"missing"}, MissingField.Ignore))`, `{"id"}`},
		{`Table.ToRows(Table.RemoveColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {"missing", "name"}, MissingField.UseNull))`, `{{1}}`},
		{`Table.ColumnNames(Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"id"}))`, `{}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestTableRenameColumnsMissingFieldModesAndSimultaneousMapping(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {{"id", "key"}, {"name", "label"}}))`, `{"key", "label"}`},
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {{"id", "name"}, {"name", "id"}}))`, `{"name", "id"}`},
		{`Table.ToRows(Table.RenameColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {{"id", "name"}, {"name", "id"}}))`, `{{1, "a"}}`},
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"missing", "key"}}, MissingField.Ignore))`, `{"id"}`},
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"missing", "key"}}, MissingField.UseNull))`, `{"id"}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestTableColumnOperationsRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"missing"})`, `column "missing" not found`},
		{`Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"id", "id"})`, `duplicate column "id"`},
		{`Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"missing", "key"}})`, `column "missing" not found`},
		{`Table.RenameColumns(Table.FromRows({{1, 2}}, {"id", "key"}), {{"id", "key"}})`, `output name "key" conflicts`},
		{`Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"id", "key"}, {"id", "value"}})`, `duplicate source "id"`},
		{`Table.RenameColumns(Table.FromRows({{1, 2}}, {"id", "key"}), {{"id", "value"}, {"key", "value"}})`, `target the same name "value"`},
	}
	for _, test := range tests {
		program, diagnostics := parser.Parse(test.source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", test.source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		_, err := NewEvaluator().Evaluate(program.Expression, env)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error = %v, want substring %q", test.source, err, test.want)
		}
	}
}

func TestTableRemoveAndRenameColumnsRemainLazyAndRepeatable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RenameColumns(Table.RemoveColumns(Table.FromRows({{1, "a", true}, {2, "b", false}}, {"id", "name", "active"}), {"active"}), {{"name", "label"}})`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", value.Kind())
	}
	if got := table.Plan().Operation; got != "RenameColumns" {
		t.Fatalf("plan operation = %q, want RenameColumns", got)
	}
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		if len(rows) != 2 {
			t.Fatalf("pass %d row count = %d, want 2", pass, len(rows))
		}
		if got := rows[0].String(); got != `[id = 1, label = "a"]` {
			t.Fatalf("pass %d first row = %s", pass, got)
		}
	}
}

func TestTableRenameColumnsReportsFirstMissingSourceInInputOrder(t *testing.T) {
	source := `Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"z_missing", "z"}, {"a_missing", "a"}})`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, env)
	if err == nil || !strings.Contains(err.Error(), `column "z_missing" not found`) {
		t.Fatalf("error = %v, want first input column z_missing", err)
	}
}


func TestTableColumnNamesArgumentReservesBeforeSnapshot(t *testing.T) {
	input := ListValue(TextValue("id"), TextValue("name"))
	context := NewEvaluationContextWithLimits(nil, 10, 95)
	if _, err := tableColumnNamesArgument(input, context, "test"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("column-name snapshot error = %v, want byte limit", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("failed atomic name snapshot retained %d bytes, want 0", got)
	}
}

func TestTableColumnNamesArgumentValidatesScalarAndListItems(t *testing.T) {
	if _, err := tableColumnNamesArgument(NumberFromInt64(1), NewEvaluationContext(), "test"); err == nil {
		t.Fatal("expected non-text/non-list argument to fail")
	}
	if _, err := tableColumnNamesArgument(ListValue(TextValue("id"), NumberFromInt64(2)), NewEvaluationContext(), "test"); err == nil {
		t.Fatal("expected non-text list item to fail")
	}
	names, err := tableColumnNamesArgument(TextValue("id"), NewEvaluationContext(), "test")
	if err != nil || len(names) != 1 || names[0] != "id" {
		t.Fatalf("scalar names = %v, err = %v", names, err)
	}
}


func TestReserveTableColumnWorkspaceChecksOverflowAndExactBudget(t *testing.T) {
	maxInt64 := int64(^uint64(0) >> 1)
	if err := reserveTableColumnWorkspace(NewEvaluationContext(), "overflow", maxInt64, 2); err == nil {
		t.Fatal("expected multiplication overflow")
	}
	if err := reserveTableColumnWorkspace(NewEvaluationContext(), "overflow", maxInt64, 1, 1, 1); err == nil {
		t.Fatal("expected total workspace overflow")
	}
	context := NewEvaluationContextWithLimits(nil, 10, 48)
	if err := reserveTableColumnWorkspace(context, "exact", 2, 24); err != nil {
		t.Fatalf("exact workspace reservation failed: %v", err)
	}
	if got := context.BytesConsumed(); got != 48 {
		t.Fatalf("exact workspace consumed %d bytes, want 48", got)
	}
}
