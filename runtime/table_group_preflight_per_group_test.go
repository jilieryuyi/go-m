package runtime

import (
	"errors"
	"testing"
)

// A declaration is charged once for every group-local accumulator instance.
// Admission for a later group must fail before its factory is invoked, and
// the operator must release all temporary reservations on return.
func TestGroupIncrementalPreflightsDeclaredBytesForEachGroup(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	factoryCalls := 0
	ctx := NewEvaluationContextWithLimits(nil, 100, 300)
	_, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "custom",
		InitialRetainedBytes: 40,
		NewAccumulator: func() TableAccumulator {
			factoryCalls++
			return &declaredMemoryAccumulator{retained: 40}
		},
	}}, GroupKindLocal)

	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error = %v, want byte-budget error on second group", err)
	}
	if factoryCalls != 1 {
		t.Fatalf("factory calls = %d, want exactly one admitted group", factoryCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed operation = %d, want all working-set reservations released", got)
	}
	if stats.Groups != 1 {
		t.Fatalf("groups admitted = %d, want 1", stats.Groups)
	}
	if stats.GroupAccumulatorBytes != 40 {
		t.Fatalf("accumulator bytes = %d, want one per-group declaration (40)", stats.GroupAccumulatorBytes)
	}
}
