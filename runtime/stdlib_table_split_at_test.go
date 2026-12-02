package runtime

import (
	"testing"
	"github.com/jilieryuyi/go-m/parser"
)
import "testing"

func TestStandardLibraryTableSplitAt(t *testing.T) {
	source := `let split = Table.SplitAt(Table.FromRecords({[id = 1], [id = 2], [id = 3]}), 2) in [before = Table.ToRecords(split[Before]), after = Table.ToRecords(split[After])]`
	got := evalWithStandardLibrary(t, source).String()
	want := `[before = {[id = 1], [id = 2]}, after = {[id = 3]}]`
	if got != want { t.Fatalf("split = %s, want %s", got, want) }
}

func TestStandardLibraryTableSplitAtBoundaries(t *testing.T) {
	tests := []struct{ source, want string }{
		{`let s = Table.SplitAt(Table.FromRecords({[id = 1], [id = 2]}), 0) in [before = Table.ToRecords(s[Before]), after = Table.ToRecords(s[After])]`, `[before = {}, after = {[id = 1], [id = 2]}]`},
		{`let s = Table.SplitAt(Table.FromRecords({[id = 1], [id = 2]}), 9) in [before = Table.ToRecords(s[Before]), after = Table.ToRecords(s[After])]`, `[before = {[id = 1], [id = 2]}, after = {}]`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}

func TestStandardLibraryTableSplitAtRejectsInvalidCount(t *testing.T) {
	source := `Table.SplitAt(Table.FromRecords({[id = 1]}), -1)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Fatal("expected negative count error") }
}
