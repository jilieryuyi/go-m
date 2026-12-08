package runtime

import (
	"errors"
	"testing"
)

// P10-825: RightSemi and RightAnti return records backed by the materialized
// build side. Their output budget must outlive iterator Close just like rows
// constructed by the ordinary outer-join output path.
func TestStreamRightSemiAndAntiDetachEmittedBuildRowCharge(t *testing.T) {
	const outputBytes int64 = 24 + 2*24

	tests := []struct {
		name string
		kind JoinKind
		matched []bool
		wantTag string
	}{
		{name: "right semi", kind: JoinKindRightSemi, matched: []bool{true}, wantTag: "semi"},
		{name: "right anti", kind: JoinKindRightAnti, matched: []bool{false}, wantTag: "anti"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			buildRow := joinTestNumberRow(t,
				RecordField{Name: "key", Value: NumberFromInt64(7)},
				RecordField{Name: "tag", Value: TextValue(test.wantTag)},
			)
			iterator := &streamJoinIterator{
				kind: test.kind,
				initialized: true,
				leftDone: true,
				trackRight: true,
				rightRows: &Table{
					columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
					rows: []Value{buildRow},
				},
				rightMatched: test.matched,
			}

			tooSmall := NewEvaluationContextWithLimits(nil, 10, outputBytes-1)
			if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized Next = (ok=%t, err=%v), want byte-limit error", ok, err)
			}
			if iterator.rightTailIndex != 0 {
				t.Fatalf("tail cursor after rejected output = %d, want 0", iterator.rightTailIndex)
			}
			if got := tooSmall.BytesConsumed(); got != 0 {
				t.Fatalf("undersized context retained %d bytes, want 0", got)
			}

			consumer := NewEvaluationContextWithLimits(nil, 10, outputBytes)
			row, ok, err := iterator.Next(consumer)
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want output row", ok, err)
			}
			tag, found, fieldErr := row.FieldWithContext("tag", consumer)
			if fieldErr != nil || !found {
				t.Fatalf("output tag lookup: found=%t err=%v", found, fieldErr)
			}
			if got, _ := tag.Text(); got != test.wantTag {
				t.Fatalf("output tag=%q, want %q", got, test.wantTag)
			}
			if iterator.rightTailIndex != 1 {
				t.Fatalf("tail cursor after emission = %d, want 1", iterator.rightTailIndex)
			}
			if got := consumer.BytesConsumed(); got != outputBytes {
				t.Fatalf("consumer charge before Close=%d, want %d", got, outputBytes)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if got := consumer.BytesConsumed(); got != outputBytes {
				t.Fatalf("consumer charge after Close=%d, want detached output charge %d", got, outputBytes)
			}
		})
	}
}
