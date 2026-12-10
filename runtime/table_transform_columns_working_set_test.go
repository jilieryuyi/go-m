package runtime

import (
	"strings"
	"testing"
)

func TestTransformColumnsIteratorPropagatesWorkingSetReleaseFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	transform := FunctionValue(&NativeFunction{
		Name: "CorruptWorkingSetAccounting",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, callContext *EvaluationContext) (Value, error) {
			// Next reserves 64 bytes for its row working set before invoking
			// this callback. Simulate an accounting inconsistency so Release
			// must report, rather than silently swallow, its failed refund.
			if !callContext.releaseBytes(64) {
				return Value{}, ErrEvaluationByteLimit
			}
			return args[0], nil
		},
	})
	iterator := &transformColumnsTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		operations: map[string]TableColumnTransform{
			"value": {Column: "value", Function: transform},
		},
	}
	value, ok, err := iterator.Next(context)
	if err == nil || !strings.Contains(err.Error(), "working set cleanup") {
		t.Fatalf("Next error = %v, want working-set cleanup failure", err)
	}
	if ok || value.Kind() != KindInvalid {
		t.Fatalf("Next = (%v, %t), want no published row after cleanup failure", value, ok)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("cleanup failure should remain retryable, terminal error = %v", iterator.terminalErr)
	}
}
