package runtime

import (
	"context"
	"fmt"
	"errors"
	"testing"
)

func TestTransformColumnsWorkingSetSurvivesBudgetFailureAndContextSwitches(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "left", Value: NumberFromInt64(10)},
		RecordField{Name: "right", Value: NumberFromInt64(20)},
	)
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "left"}, {Name: "right"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{
			rows:    []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	leftCalls, rightCalls := 0, 0
	callbackBytesAtReturn := int64(0)
	leftTransform := FunctionValue(&NativeFunction{
		Name:       "TransformLeftThenCancel",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, callbackContext *EvaluationContext) (Value, error) {
			leftCalls++
			number, ok := args[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			cancel()
			callbackBytesAtReturn = callbackContext.BytesConsumed()
			return NumberFromInt64(number.Num().Int64() + 1), nil
		},
	})
	rightTransform := FunctionValue(&NativeFunction{
		Name:       "TransformRightOnRetry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			rightCalls++
			number, ok := args[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return NumberFromInt64(number.Num().Int64() + 2), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{
		{Column: "left", Function: leftTransform},
		{Column: "right", Function: rightTransform},
	}, Value{})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	validating, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type = %T, want validating wrapper", iterator)
	}
	transform, ok := validating.inner.(*transformColumnsTableIterator)
	if !ok {
		t.Fatalf("inner iterator type = %T, want transform columns iterator", validating.inner)
	}

	undersized := NewEvaluationContextWithLimits(nil, 100, 32)
	if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized Next: ok=%t err=%v, want retryable byte-limit error", ok, err)
	}
	if opens != 1 || closes != 0 || leftCalls != 0 || rightCalls != 0 {
		t.Fatalf("after rejected working set: opens=%d closes=%d callbacks=%d/%d, want 1/0/0/0",
			opens, closes, leftCalls, rightCalls)
	}
	if got := undersized.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes, want 0", got)
	}
	if transform.workingSet != nil {
		t.Fatal("rejected working set remained attached after byte-limit failure")
	}

	canceledOwner := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(canceledOwner); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceling Next: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if leftCalls != 1 || rightCalls != 0 {
		t.Fatalf("callbacks after cancellation: left=%d right=%d, want 1/0", leftCalls, rightCalls)
	}
	if transform.workingSet != nil {
		t.Fatal("temporary working set remained attached after cancellation")
	}
	// Both validators' schema indexes are transient across this callback
	// cancellation. The normalized source row itself remains charged to the
	// canceled owner, but neither cache may be stranded there.
	if validating.indexReservation != nil || validating.columnIndexes != nil {
		t.Fatal("outer validating iterator retained its schema index after callback cancellation")
	}
	sourceValidator, sourceOK := transform.inner.(*validatingTableIterator)
	if !sourceOK {
		t.Fatalf("source iterator type = %T, want validating wrapper", transform.inner)
	}
	if sourceValidator.indexReservation != nil || sourceValidator.columnIndexes != nil {
		t.Fatal("source validating iterator retained its schema index after callback cancellation")
	}
	// The source row was normalized before the callback canceled its caller.
	// Its retained constructor charge stays with the context that validated
	// the row. Both the 64-byte TransformColumns working set and the scoped
	// callback argument slot are temporary and must be refunded.
	// Eager normalization retains a 112-byte record header, 9 bytes of
	// column names, a 64-byte row wrapper, and two 24-byte field slots.
	// The exact retained source row is therefore 233 bytes.
	const normalizedSourceRowBytes int64 = 233
	if got := canceledOwner.BytesConsumed(); got != normalizedSourceRowBytes {
		t.Fatalf("canceled context retained %d bytes, want %d for the normalized source row only (callback bytes at return=%d, callback delta=%d)",
			got, normalizedSourceRowBytes, callbackBytesAtReturn, callbackBytesAtReturn-normalizedSourceRowBytes)
	}
	if got := canceledOwner.RowsConsumed(); got != 1 {
		t.Fatalf("canceled context consumed %d rows, want 1 published source row", got)
	}

	retryOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	got, ok, err := iterator.Next(retryOwner)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want transformed row", ok, err)
	}
	for column, want := range map[string]string{"left": "11", "right": "22"} {
		value, found, fieldErr := got.FieldWithContext(column, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("column %q = %v found=%t err=%v, want %s", column, value, found, fieldErr, want)
		}
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("callbacks after retry: left=%d right=%d, want exactly 1 each", leftCalls, rightCalls)
	}
	if transform.workingSet != nil {
		t.Fatal("temporary working set remained attached after successful row")
	}
	// The transformed output row is normalized under the retry context
	// after the TransformColumns working set has been refunded. This source is
	// a counting iterator (not a second validating iterator), so only the
	// public outer validator retains a two-column schema index. The normalized
	// two-field output record costs 233 bytes, matching the source row layout.
	const normalizedOutputRowBytes int64 = 233
	const validatorSchemaIndexBytes int64 = 2 * 64
	const retainedValidatorSchemaIndexes int64 = validatorSchemaIndexBytes
	if got := retryOwner.BytesConsumed(); got != normalizedOutputRowBytes+retainedValidatorSchemaIndexes {
		outerIndexBytes := reservationBytes(validating.indexReservation)
		sourceIndexBytes, sourcePublishedBytes := int64(0), int64(0)
		sourceChildType := "<not a validating iterator>"
		if sourceValidator, sourceOK := transform.inner.(*validatingTableIterator); sourceOK {
			sourceIndexBytes = reservationBytes(sourceValidator.indexReservation)
			sourcePublishedBytes = reservationBytes(sourceValidator.publishedRowReservation)
			sourceChildType = fmt.Sprintf("%T", sourceValidator.inner)
		}
		workingSetBytes := int64(0)
		if transform.workingSet != nil { workingSetBytes = reservationBytes(transform.workingSet.reservation) }
		t.Fatalf("retry context retains %d bytes, want output row plus the outer validator schema index %d; owner snapshot: outer-index=%d source-index=%d source-published-row=%d source-child=%s working-set=%d pending-result=%d canceled-context=%d",
			got, normalizedOutputRowBytes+retainedValidatorSchemaIndexes, outerIndexBytes, sourceIndexBytes,
			sourcePublishedBytes, sourceChildType, workingSetBytes,
			reservationBytes(transform.pendingResultReservation), canceledOwner.BytesConsumed())
	}

	finalOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(finalOwner); err != nil || ok {
		t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
	}
	if opens != 1 || closes != 1 {
		t.Fatalf("source lifecycle after EOF: opens=%d closes=%d, want 1/1", opens, closes)
	}
	// Both schema indexes were already refunded when the callback canceled
	// the first attempt; the canceled owner retains only the detached,
	// normalized source row. EOF closes the public validator under retryOwner,
	// so its schema index is refunded there, not retroactively from canceledOwner.
	const sourceSchemaIndexBytes int64 = 2 * 64
	for name, tc := range map[string]struct {
		ctx  *EvaluationContext
		want int64
	}{
		"undersized": {undersized, 0},
		"canceled":   {canceledOwner, normalizedSourceRowBytes},
		// EOF closes the one public validating iterator, releasing its schema
		// index. Only the normalized output row remains with the caller.
		"retry":      {retryOwner, normalizedOutputRowBytes},
		"final":      {finalOwner, 0},
	} {
		if got := tc.ctx.BytesConsumed(); got != tc.want {
			t.Fatalf("%s context retains %d bytes after EOF, want %d", name, got, tc.want)
		}
	}
}
