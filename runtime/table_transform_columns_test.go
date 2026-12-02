package runtime

import (
	"testing"
	"github.com/jilieryuyi/go-m/parser"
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
