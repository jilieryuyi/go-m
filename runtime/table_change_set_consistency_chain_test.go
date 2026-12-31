package runtime

import "testing"

func TestValidateComposedTableChangeSetAgainstEndpointSnapshots(t *testing.T) {
	row := func(id int64) Value {
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(id)})
	}
	base, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row(1), row(2)})
	if err != nil { t.Fatal(err) }
	inserted, err := base.InsertRows(NewEvaluationContext(), 1, []Value{row(3)})
	if err != nil { t.Fatal(err) }
	replaced, err := inserted.ReplaceRows(NewEvaluationContext(), 0, 1, []Value{row(4)})
	if err != nil { t.Fatal(err) }
	composed, err := ComposeTableChangeSets(inserted.ChangeSet(), replaced.ChangeSet())
	if err != nil { t.Fatal(err) }
	if err := ValidateTableChangeSetAgainstTables(composed, base, replaced, nil); err != nil {
		t.Fatalf("valid composed chain rejected: %v", err)
	}
}
