package runtime

import (
	"fmt"
	"testing"
)

func TestTableCombineLineageSourceSlicesHaveIndependentCapacity(t *testing.T) {
	columns := []TableColumn{{Name: "first"}, {Name: "second"}}
	left, err := NewTable(columns, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable(columns, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableCombine([]Value{ListValue(TableValue(left), TableValue(right))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	combined, ok := value.Table()
	if !ok {
		t.Fatal("Table.Combine did not return a table")
	}
	if len(combined.columnLineage) != 2 {
		t.Fatalf("lineage count = %d, want 2", len(combined.columnLineage))
	}
	first := combined.columnLineage[0].Sources
	second := combined.columnLineage[1].Sources
	if cap(first) != len(first) || cap(second) != len(second) {
		t.Fatalf("source slices are not capacity-clipped: first len/cap=%d/%d second=%d/%d", len(first), cap(first), len(second), cap(second))
	}
	first[0].ColumnName = "mutated"
	first = append(first, ColumnLineageSource{ColumnName: "appended"})
	if second[0].ColumnName != "second" || second[1].ColumnName != "second" {
		t.Fatalf("appending/mutating first output lineage changed second: %#v", second)
	}
	if combined.columnLineage[1].Sources[0].ColumnName != "second" {
		t.Fatal("source backing storage is shared across output columns")
	}
}

func BenchmarkTableCombineLineageWide(b *testing.B) {
	const (
		width = 128
		inputCount = 4
	)
	columns := make([]TableColumn, width)
	for i := range columns {
		columns[i] = TableColumn{Name: fmt.Sprintf("column_%03d", i)}
	}
	values := make([]Value, inputCount)
	for input := range values {
		table, err := NewTable(columns, nil)
		if err != nil {
			b.Fatal(err)
		}
		values[input] = TableValue(table)
	}
	args := []Value{ListValue(values...)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		value, err := tableCombine(args, NewEvaluationContext())
		if err != nil {
			b.Fatal(err)
		}
		table, ok := value.Table()
		if !ok || len(table.columnLineage) != width {
			b.Fatalf("Combine result lineage width mismatch")
		}
	}
}
