package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableRangeAndAlternateRows(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRecords(Table.Range(Table.FromRows({{1}, {2}, {3}, {4}}), 1, 2))`, `{[Column1 = 2], [Column1 = 3]}`},
		{`Table.ToRecords(Table.Range(Table.FromRows({{1}, {2}, {3}}), 1))`, `{[Column1 = 2], [Column1 = 3]}`},
		{`Table.ToRecords(Table.Range(Table.FromRows({{1}, {2}}), 9, 3))`, `{}`},
		{`Table.ToRecords(Table.AlternateRows(Table.FromRows({{1}, {2}, {3}, {4}, {5}, {6}, {7}, {8}}), 1, 2, 1))`, `{[Column1 = 2], [Column1 = 3], [Column1 = 5], [Column1 = 6], [Column1 = 8]}`},
		{`Table.ToRecords(Table.AlternateRows(Table.FromRows({{1}, {2}, {3}}), 0, 2, 0))`, `{[Column1 = 1], [Column1 = 2], [Column1 = 3]}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableRangeAndAlternateRowsRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Table.Range(Table.FromRows({{1}}), -1)`,
		`Table.Range(Table.FromRows({{1}}), 0, -1)`,
		`Table.Range(Table.FromRows({{1}}), 1.5)`,
		`Table.AlternateRows(Table.FromRows({{1}}), -1, 1, 1)`,
		`Table.AlternateRows(Table.FromRows({{1}}), 0, 0, 1)`,
		`Table.AlternateRows(Table.FromRows({{1}}), 0, 1, -1)`,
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
			t.Errorf("%s: expected argument error", source)
		}
	}
}
