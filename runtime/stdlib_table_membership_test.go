package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableMembership(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.Contains(Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"]}), [id = 2])`, "true"},
		{`Table.Contains(Table.FromRecords({[id = 1, name = "a"]}), [id = 1, name = "x"], "id")`, "true"},
		{`Table.ContainsAny(Table.FromRecords({[id = 1], [id = 2]}), {[id = 3], [id = 2]})`, "true"},
		{`Table.ContainsAny(Table.FromRecords({[id = 1]}), {[id = 2], [id = 3]})`, "false"},
		{`Table.ContainsAll(Table.FromRecords({[id = 1], [id = 2]}), {[id = 1], [id = 2]})`, "true"},
		{`Table.ContainsAll(Table.FromRecords({[id = 1]}), {[id = 1], [id = 2]})`, "false"},
		{`Table.ContainsAll(Table.FromRecords({[id = 1]}), {})`, "true"},
		{`Table.ContainsAny(Table.FromRecords({[id = 1]}), {})`, "false"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestTableMembershipRejectsUnknownCriteriaColumn(t *testing.T) {
	source := `Table.Contains(Table.FromRecords({[id = 1]}), [missing = 1], "missing")`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected unknown criteria column error")
	}
}

func TestStandardLibraryTableMembershipWithComparer(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.Contains(Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"]}), [id = 2], (x, y) => x[id] = y[id])`, "true"},
		{`Table.ContainsAny(Table.FromRecords({[id = 1]}), {[id = 2], [id = 1]}, (x, y) => x[id] = y[id])`, "true"},
		{`Table.ContainsAll(Table.FromRecords({[id = 1], [id = 2]}), {[id = 1], [id = 2]}, (x, y) => x[id] = y[id])`, "true"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestTableMembershipComparerMustReturnLogical(t *testing.T) {
	source := `Table.Contains(Table.FromRecords({[id = 1]}), [id = 1], (x, y) => 1)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected comparer return-type error")
	}
}
