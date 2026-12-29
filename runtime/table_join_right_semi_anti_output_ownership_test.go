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


func TestStreamRightSemiAndAntiTransferTailReservationAcrossContexts(t *testing.T) {
	const outputBytes int64 = 24 + 2*24
	tests := []struct {
		name    string
		kind    JoinKind
		matched bool
	}{
		{name: "right semi", kind: JoinKindRightSemi, matched: true},
		{name: "right anti", kind: JoinKindRightAnti, matched: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			buildRow := joinTestNumberRow(t,
				RecordField{Name: "key", Value: NumberFromInt64(17)},
				RecordField{Name: "tag", Value: TextValue(test.name)},
			)
			iterator := &streamJoinIterator{
				kind:        test.kind,
				initialized: true,
				leftDone:    true,
				trackRight:  true,
				rightRows: &Table{
					columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
					rows:    []Value{buildRow},
				},
				rightMatched: []bool{test.matched},
			}

			original := NewEvaluationContextWithLimits(nil, 100, outputBytes)
			if err := iterator.reserveOutput(original, 2); err != nil {
				t.Fatalf("initial reservation: %v", err)
			}
			tooSmall := NewEvaluationContextWithLimits(nil, 100, outputBytes-1)
			if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized transfer = (ok=%t, err=%v), want byte-limit error", ok, err)
			}
			if got := original.BytesConsumed(); got != outputBytes {
				t.Fatalf("original owner after failed transfer = %d, want %d", got, outputBytes)
			}
			if got := tooSmall.BytesConsumed(); got != 0 {
				t.Fatalf("undersized context retained %d bytes, want 0", got)
			}
			if iterator.rightTailIndex != 0 || iterator.rightRows == nil {
				t.Fatalf("failed transfer advanced tail or released snapshot: index=%d rowsNil=%t",
					iterator.rightTailIndex, iterator.rightRows == nil)
			}

			consumer := NewEvaluationContextWithLimits(nil, 100, outputBytes)
			row, ok, err := iterator.Next(consumer)
			if err != nil || !ok {
				t.Fatalf("healthy transfer = (ok=%t, err=%v), want tail row", ok, err)
			}
			tag, found, fieldErr := row.FieldWithContext("tag", consumer)
			if fieldErr != nil || !found {
				t.Fatalf("tail tag lookup: found=%t err=%v", found, fieldErr)
			}
			if value, _ := tag.Text(); value != test.name {
				t.Fatalf("tail tag = %q, want %q", value, test.name)
			}
			if got := original.BytesConsumed(); got != 0 {
				t.Fatalf("original owner retained %d bytes after transfer, want 0", got)
			}
			if got := consumer.BytesConsumed(); got != outputBytes {
				t.Fatalf("consumer charge = %d, want %d", got, outputBytes)
			}
			if iterator.rightTailIndex != 1 || iterator.rightRows != nil {
				t.Fatalf("published tail state: index=%d rowsNil=%t, want 1/true",
					iterator.rightTailIndex, iterator.rightRows == nil)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if got := consumer.BytesConsumed(); got != outputBytes {
				t.Fatalf("Close refunded emitted row charge: got %d, want %d", got, outputBytes)
			}
		})
	}
}
