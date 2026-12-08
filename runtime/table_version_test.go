package runtime

import (
	"reflect"
	"testing"
)

func versionedTestTable(t *testing.T, values ...string) *Table {
	t.Helper()
	rows := make([]Value, 0, len(values))
	for _, value := range values {
		rows = append(rows, mustRecord(t, RecordField{Name: "key", Value: TextValue(value)}))
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }
	return table
}

func TestTableVersionAndChangeSetForInsertReplaceAndRemove(t *testing.T) {
	base := versionedTestTable(t, "A", "B")
	baseVersion := base.Version()
	if base.clone().Version() != baseVersion { t.Fatal("clone should preserve immutable snapshot version") }

	inserted, err := base.InsertRows(NewEvaluationContext(), 1, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("C")}),
	})
	if err != nil { t.Fatal(err) }
	insertChange := inserted.ChangeSet()
	if insertChange == nil || insertChange.BaseVersion != baseVersion || insertChange.TargetVersion != inserted.Version() ||
		insertChange.Operation != "InsertRows" || len(insertChange.AddedRows) != 1 || len(insertChange.RemovedRows) != 0 {
		t.Fatalf("unexpected insert change set: %+v", insertChange)
	}
	if inserted.Version() == baseVersion { t.Fatal("mutation must create a new Table version") }

	replaced, err := inserted.ReplaceRows(NewEvaluationContext(), 0, 2, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("X")}),
	})
	if err != nil { t.Fatal(err) }
	replaceChange := replaced.ChangeSet()
	if replaceChange == nil || replaceChange.BaseVersion != inserted.Version() ||
		len(replaceChange.AddedRows) != 1 || len(replaceChange.RemovedRows) != 2 {
		t.Fatalf("unexpected replace change set: %+v", replaceChange)
	}

	removed, err := replaced.RemoveRows(NewEvaluationContext(), 0, 1)
	if err != nil { t.Fatal(err) }
	removeChange := removed.ChangeSet()
	if removeChange == nil || removeChange.BaseVersion != replaced.Version() ||
		len(removeChange.AddedRows) != 0 || len(removeChange.RemovedRows) != 1 {
		t.Fatalf("unexpected remove change set: %+v", removeChange)
	}
	if removeChange.RemovedRows[0].Kind() != KindRecord { t.Fatal("removed row was not retained as a record") }

	detached := removed.ChangeSet()
	detached.RemovedRows[0] = NullValue()
	if removed.ChangeSet().RemovedRows[0].Kind() != KindRecord {
		t.Fatal("ChangeSet returned an aliased row slice")
	}
	if base.ChangeSet() != nil { t.Fatal("source table must not acquire a mutation change set") }
}

func TestApplyTableMutationAndPublishMatchesFullRescan(t *testing.T) {
	base := versionedTestTable(t, "A", "A", "B")
	vectors := [][]string{{"key"}}
	initial, err := CollectTableJoinStatistics(base, "events", vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("events", base.Version(), initial)
	if err != nil { t.Fatal(err) }

	mutated, err := base.ReplaceRows(NewEvaluationContext(), 0, 1, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("C")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("C")}),
	})
	if err != nil { t.Fatal(err) }
	nextRevision, published, err := ApplyTableMutationAndPublish(catalog, "events", revision, mutated, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !published || nextRevision <= revision { t.Fatalf("mutation publication failed: revision=%d published=%v", nextRevision, published) }

	incremental, ok := catalog.Get("events", mutated.Version())
	if !ok { t.Fatal("published mutation statistics missing") }
	full, err := CollectTableJoinStatistics(mutated, "events", vectors, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(incremental.Statistics, full) {
		t.Fatalf("mutation statistics differ from full rescan: incremental=%+v full=%+v", incremental.Statistics, full)
	}
}

func TestApplyTableMutationAndPublishRejectsWrongBaseVersion(t *testing.T) {
	base := versionedTestTable(t, "A")
	stats, err := CollectTableJoinStatistics(base, "events", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("events", base.Version()+100, stats)
	if err != nil { t.Fatal(err) }
	mutated, err := base.InsertRows(NewEvaluationContext(), 1, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	if _, published, err := ApplyTableMutationAndPublish(catalog, "events", revision, mutated, NewEvaluationContext()); err == nil || published {
		t.Fatalf("mismatched base version accepted: published=%v err=%v", published, err)
	}
	snapshot, ok := catalog.Get("events", base.Version()+100)
	if !ok || snapshot.Revision != revision { t.Fatal("rejected mutation changed catalog") }
}


func TestTableMaterializePreservesSnapshotVersionAndChangeSet(t *testing.T) {
	base := versionedTestTable(t, "A")
	mutated, err := base.InsertRows(NewEvaluationContext(), 1, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }
	materialized, err := mutated.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.Version() != mutated.Version() {
		t.Fatalf("materialization changed snapshot version: got %d want %d", materialized.Version(), mutated.Version())
	}
	if !reflect.DeepEqual(materialized.ChangeSet(), mutated.ChangeSet()) {
		t.Fatalf("materialization lost mutation metadata: got %+v want %+v", materialized.ChangeSet(), mutated.ChangeSet())
	}
}
