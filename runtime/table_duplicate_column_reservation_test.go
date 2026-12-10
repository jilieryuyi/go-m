package runtime

import (
	"strings"
	"testing"
)

func TestTableDuplicateColumnRollsBackStagingWhenOutputSchemaReservationFails(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	// The input snapshot costs 48 bytes; the output schema needs 96 more.
	context := NewEvaluationContextWithLimits(nil, 10, 100)
	_, err = tableDuplicateColumn([]Value{TableValue(table), TextValue("value"), TextValue("copy")}, context)
	if err == nil || !strings.Contains(err.Error(), "Table.DuplicateColumn") {
		t.Fatalf("DuplicateColumn error = %v, want output schema reservation failure", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after failed DuplicateColumn = %d, want 0", got)
	}
}

func TestTableDuplicateColumnReleasesStagingAfterSuccess(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	value, err := tableDuplicateColumn([]Value{TableValue(table), TextValue("value"), TextValue("copy")}, context)
	if err != nil { t.Fatal(err) }
	result, ok := value.Table()
	if !ok || len(result.Columns()) != 2 || result.Columns()[1].Name != "copy" {
		t.Fatalf("DuplicateColumn result = %#v", result)
	}
	// The 48-byte staging snapshot is refunded; only the 96-byte output
	// schema reservation remains owned by the lazy result.
	if got := context.BytesConsumed(); got != 96 {
		t.Fatalf("retained bytes after DuplicateColumn = %d, want 96", got)
	}
}
