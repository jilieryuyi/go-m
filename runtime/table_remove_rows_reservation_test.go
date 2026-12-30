package runtime

import (
	"errors"
	"testing"
)

func TestRemoveRowsLazyRollsBackStagingWhenOutputSchemaReservationFails(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, 60)
	_, err = source.RemoveRowsLazyWithContext(ctx, 0, 1)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("RemoveRowsLazyWithContext error = %v, want output schema budget failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after failed RemoveRows = %d, want 0", got)
	}
}

func TestRemoveRowsLazyReleasesInputSchemaStagingAfterSuccess(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	result, err := source.RemoveRowsLazyWithContext(ctx, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("RemoveRows returned nil table")
	}
	if got := ctx.BytesConsumed(); got <= 0 {
		t.Fatalf("retained bytes after successful RemoveRows = %d, want output schema ownership", got)
	}
}
