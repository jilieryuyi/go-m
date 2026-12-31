package runtime

import (
	"sync"
	"testing"
)

func TestTableChangeSetSnapshotsAreDetachedAcrossReadsAndClones(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	baseVersion := source.Version()

	inserted, err := source.InsertRows(NewEvaluationContext(), 1, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	first := inserted.ChangeSet()
	if first == nil {
		t.Fatal("inserted table has no ChangeSet")
	}
	if first.BaseVersion != baseVersion {
		t.Fatalf("base version = %d, want %d", first.BaseVersion, baseVersion)
	}
	if first.TargetVersion != inserted.Version() || first.TargetVersion <= first.BaseVersion {
		t.Fatalf("invalid version transition: %d -> %d (snapshot %d)", first.BaseVersion, first.TargetVersion, inserted.Version())
	}
	if first.Operation != "InsertRows" || len(first.AddedRows) != 1 || len(first.RemovedRows) != 0 {
		t.Fatalf("unexpected ChangeSet: %#v", first)
	}

	// A caller may freely edit the returned slices; the table's retained
	// mutation record must remain unchanged.
	first.AddedRows[0] = NullValue()
	first.AddedRows = append(first.AddedRows, NullValue())
	second := inserted.ChangeSet()
	if second == nil || len(second.AddedRows) != 1 {
		t.Fatalf("ChangeSet read was affected by caller mutation: %#v", second)
	}
	if got := second.AddedRows[0].String(); got != "[id = 2]" {
		t.Fatalf("retained added row = %s, want [id = 2]", got)
	}

	clone := inserted.clone()
	if clone.Version() != inserted.Version() {
		t.Fatalf("clone version = %d, want shared snapshot identity %d", clone.Version(), inserted.Version())
	}
	if clone.changeSet == inserted.changeSet {
		t.Fatal("clone shares mutable ChangeSet container")
	}
	if &clone.changeSet.AddedRows[0] == &inserted.changeSet.AddedRows[0] {
		t.Fatal("clone shares ChangeSet row slice")
	}
	clone.changeSet.AddedRows[0] = NullValue()
	if got := inserted.ChangeSet().AddedRows[0].String(); got != "[id = 2]" {
		t.Fatalf("mutating clone changed source ChangeSet: %s", got)
	}
}

func TestTableVersionConcurrentFirstReadPublishesOneIdentity(t *testing.T) {
	table, err := NewTable(
		[]TableColumn{{Name: "id"}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}

	const readers = 64
	versions := make(chan uint64, readers)
	var group sync.WaitGroup
	group.Add(readers)
	for i := 0; i < readers; i++ {
		go func() {
			defer group.Done()
			versions <- table.Version()
		}()
	}
	group.Wait()
	close(versions)

	var first uint64
	for version := range versions {
		if version == 0 {
			t.Fatal("Table.Version returned zero for a non-nil Table")
		}
		if first == 0 {
			first = version
			continue
		}
		if version != first {
			t.Fatalf("concurrent first reads observed versions %d and %d", first, version)
		}
	}
	if got := table.Version(); got != first {
		t.Fatalf("version changed after initialization: got %d, want %d", got, first)
	}
}
