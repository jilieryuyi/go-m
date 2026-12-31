package runtime

import "testing"

func TestTableToRecordsSharingPreservesPublicSnapshotIsolation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	records := table.ToRecords()
	if records.Kind() != KindList || len(records.list) != 1 {
		t.Fatalf("ToRecords = %v, want one materialized row", records)
	}
	if &records.list[0] != &table.rows[0] {
		t.Fatal("ToRecords must share the immutable table row slice")
	}

	// Every public slice-returning boundary must remain detached even though
	// the internal ToRecords representation shares the table's row storage.
	items, ok := records.List()
	if !ok || len(items) != 1 {
		t.Fatalf("List() = %v, %v; want one detached row", items, ok)
	}
	if &items[0] == &table.rows[0] {
		t.Fatal("Value.List exposed the shared table backing array")
	}
	items[0] = TextValue("caller mutation")
	assertTableRowID(t, table, "7")

	rows := table.Rows()
	rows[0] = TextValue("caller mutation")
	assertTableRowID(t, table, "7")

	// Public constructors/accessors retain their defensive snapshot contract.
	publicList := ListValue(table.rows...)
	if &publicList.list[0] == &table.rows[0] {
		t.Fatal("ListValue exposed its caller's backing array")
	}
	wrapped := TableValue(table)
	if wrapped.table == table || &wrapped.table.rows[0] == &table.rows[0] {
		t.Fatal("TableValue did not create an independent table snapshot")
	}
	snapshot, ok := wrapped.Table()
	if !ok {
		t.Fatal("Table() did not return a table snapshot")
	}
	snapshot.rows[0] = TextValue("snapshot mutation")
	assertTableRowID(t, table, "7")
}

func TestTableToRecordsEmptyMaterializedAndNilTables(t *testing.T) {
	empty, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, records := range map[string]Value{
		"empty table": empty.ToRecords(),
		"nil table":   (*Table)(nil).ToRecords(),
	} {
		items, ok := records.List()
		if !ok || len(items) != 0 {
			t.Fatalf("%s ToRecords = %v, %v; want an empty materialized list", name, items, ok)
		}
	}
}

func assertTableRowID(t *testing.T, table *Table, want string) {
	t.Helper()
	if table == nil || len(table.rows) != 1 {
		t.Fatalf("table rows = %v, want one row", table)
	}
	id, found := table.rows[0].Field("id")
	if !found || id.String() != want {
		t.Fatalf("table row id = %v, found=%v; want %s", id, found, want)
	}
}
