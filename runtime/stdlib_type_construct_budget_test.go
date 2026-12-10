package runtime

import (
	"errors"
	"testing"
)

func TestTypeForValueRecordInferenceChargesScratchBeforeAllocation(t *testing.T) {
	value, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("Ada")},
	)
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 95)
	_, err = inferRuntimeValueType(value, ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("record inference error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected record inference scratch consumed %d bytes, want 0", got)
	}
}

func TestTypeForValueTableInferenceChargesScratchBeforeAllocation(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, nil)
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 47)
	_, err = inferRuntimeValueType(TableValue(table), ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("table inference error = %v, want byte-limit failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("rejected table inference scratch consumed %d bytes, want 0", got)
	}
}

func TestValueTypeInferenceScratchBytesOverflowAndBoundary(t *testing.T) {
	if got, err := valueTypeInferenceScratchBytes(2); err != nil || got != 96 {
		t.Fatalf("scratch bytes = (%d, %v), want (96, nil)", got, err)
	}
	if _, err := valueTypeInferenceScratchBytes(-1); err == nil {
		t.Fatal("negative field count was accepted")
	}
	maxInt := int(^uint(0) >> 1)
	if int64(maxInt) > (int64(1<<63-1))/48 {
		if _, err := valueTypeInferenceScratchBytes(maxInt); err == nil {
			t.Fatal("overflowing field count was accepted")
		}
	}
}
