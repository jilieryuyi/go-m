package runtime

import (
	"errors"
	"testing"
)

func TestTableGroupAccountsRetainedRowsForCompositeKeys(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 170)
	_, err = source.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("expected retained group state to hit byte budget, got %v", err)
	}
	if ctx.BytesConsumed() <= 0 { t.Fatal("group retained state was not charged") }
}
