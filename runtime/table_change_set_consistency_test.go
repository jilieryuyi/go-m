package runtime

import (
	"strings"
	"testing"
)

func TestValidateTableChangeSetAgainstTables(t *testing.T) {
	row := func(id int64) Value {
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(id)})
	}
	base, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row(1), row(2), row(2)})
	if err != nil { t.Fatal(err) }
	final, err := base.ReplaceRows(NewEvaluationContext(), 1, 1, []Value{row(3)})
	if err != nil { t.Fatal(err) }
	change := final.ChangeSet()
	if err := ValidateTableChangeSetAgainstTables(change, base, final, nil); err != nil {
		t.Fatalf("valid mutation rejected: %v", err)
	}

	wrongFinal, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row(1), row(2), row(4)})
	if err != nil { t.Fatal(err) }
	// Assign the expected target identity to isolate row-content validation.
	wrongFinal.versionState = &tableVersionState{value: change.TargetVersion}
	if err := ValidateTableChangeSetAgainstTables(change, base, wrongFinal, nil); err == nil {
		t.Fatal("mismatched final rows were accepted")
	}
}

func TestValidateTableChangeSetAgainstTablesChecksMultiplicityAndVersions(t *testing.T) {
	row := func(id int64) Value {
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(id)})
	}
	base, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row(1), row(1)})
	if err != nil { t.Fatal(err) }
	final, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row(1)})
	if err != nil { t.Fatal(err) }
	change := &TableChangeSet{BaseVersion: base.Version(), TargetVersion: final.Version(), Operation: "RemoveRows", RemovedRows: []Value{row(1)}}
	if err := ValidateTableChangeSetAgainstTables(change, base, final, nil); err != nil {
		t.Fatalf("valid duplicate-row removal rejected: %v", err)
	}
	missingRemoval := *change
	missingRemoval.RemovedRows = []Value{row(9)}
	if err := ValidateTableChangeSetAgainstTables(&missingRemoval, base, final, nil); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing-row removal error = %v", err)
	}
	badBase := *base
	badBase.versionState = &tableVersionState{value: base.Version()+100}
	if err := ValidateTableChangeSetAgainstTables(change, &badBase, final, nil); err == nil || !strings.Contains(err.Error(), "base version") {
		t.Fatalf("base version error = %v", err)
	}
}

func TestValidateTableChangeSetAgainstTablesRejectsSchemaMismatch(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	base, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	otherRow := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(1)})
	final, err := NewTable([]TableColumn{{Name: "other"}}, []Value{otherRow})
	if err != nil { t.Fatal(err) }
	change := &TableChangeSet{BaseVersion: base.Version(), TargetVersion: final.Version(), Operation: "ReplaceRows"}
	if err := ValidateTableChangeSetAgainstTables(change, base, final, nil); err == nil {
		t.Fatal("schema mismatch was accepted")
	}
}
