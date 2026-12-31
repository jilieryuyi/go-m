package runtime

import (
	"errors"
	"testing"
)

func TestTableColumnsWithContextChargesDetachedSchema(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }

	limited := NewEvaluationContextWithLimits(nil, 10, 63)
	if _, err := table.ColumnsWithContext(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ColumnsWithContext error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected schema snapshot consumed %d bytes, want 0", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 64)
	columns, err := table.ColumnsWithContext(allowed)
	if err != nil { t.Fatalf("ColumnsWithContext exact budget: %v", err) }
	if len(columns) != 1 || columns[0].Name != "id" {
		t.Fatalf("columns snapshot = %#v", columns)
	}
	columns[0].Name = "changed"
	if table.columns[0].Name != "id" {
		t.Fatal("mutating schema snapshot changed source table")
	}
	if got := allowed.BytesConsumed(); got != 64 {
		t.Fatalf("schema snapshot consumed %d bytes, want 64", got)
	}
}

func TestTableRowsWithContextChargesDetachedRowSlots(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil { t.Fatal(err) }

	limited := NewEvaluationContextWithLimits(nil, 10, 23)
	if _, err := table.RowsWithContext(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("RowsWithContext error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected row snapshot consumed %d bytes, want 0", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 24)
	rows, err := table.RowsWithContext(allowed)
	if err != nil { t.Fatalf("RowsWithContext exact budget: %v", err) }
	if len(rows) != 1 {
		t.Fatalf("rows snapshot length = %d, want 1", len(rows))
	}
	rows[0] = NullValue()
	if table.rows[0].Kind() != KindRecord {
		t.Fatal("mutating row snapshot changed source table")
	}
	if got := allowed.BytesConsumed(); got != 24 {
		t.Fatalf("row snapshot consumed %d bytes, want 24", got)
	}
}


func TestTableSnapshotsUseExactBackingCapacity(t *testing.T) {
	columns := []TableColumn{{Name:"a"}, {Name:"b"}, {Name:"c"}}
	rows := []Value{
		mustRecord(t,
			RecordField{Name:"a", Value:NumberFromInt64(1)},
			RecordField{Name:"b", Value:NumberFromInt64(2)},
			RecordField{Name:"c", Value:NumberFromInt64(3)},
		),
		mustRecord(t,
			RecordField{Name:"a", Value:NumberFromInt64(4)},
			RecordField{Name:"b", Value:NumberFromInt64(5)},
			RecordField{Name:"c", Value:NumberFromInt64(6)},
		),
	}
	table, err := NewTable(columns, rows)
	if err != nil { t.Fatal(err) }

	columnSnapshot, err := table.ColumnsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if cap(columnSnapshot) != len(columnSnapshot) {
		t.Fatalf("schema snapshot capacity = %d, length = %d; want exact capacity", cap(columnSnapshot), len(columnSnapshot))
	}

	rowSnapshot, err := table.RowsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if cap(rowSnapshot) != len(rowSnapshot) {
		t.Fatalf("row snapshot capacity = %d, length = %d; want exact capacity", cap(rowSnapshot), len(rowSnapshot))
	}
}
