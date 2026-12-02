package runtime

import "testing"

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
	if _, err := evalMWithStandardLibraryError(t, source); err == nil {
		t.Fatal("expected unknown criteria column error")
	}
}
