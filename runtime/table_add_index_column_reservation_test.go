package runtime

import (
	"strings"
	"testing"
)

func TestAddIndexColumnRollsBackStagingWhenOutputSchemaReservationFails(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	context := NewEvaluationContextWithLimits(nil, 10, 100)
	_, err = source.AddIndexColumn(context, "row_id", 0, 1)
	if err == nil || !strings.Contains(err.Error(), "Table.AddIndexColumn") {
		t.Fatalf("AddIndexColumn error = %v, want output schema reservation failure", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after failed AddIndexColumn = %d, want 0", got)
	}
}

func TestAddIndexColumnReleasesStagingAfterSuccess(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	result, err := source.AddIndexColumn(context, "row_id", 0, 1)
	if err != nil { t.Fatal(err) }
	if result == nil || len(result.Columns()) != 2 {
		t.Fatalf("AddIndexColumn result = %#v, want two-column table", result)
	}
	if got := context.BytesConsumed(); got != 96 {
		t.Fatalf("retained bytes after AddIndexColumn = %d, want 96", got)
	}
}
