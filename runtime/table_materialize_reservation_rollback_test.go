package runtime

import (
	"errors"
	"strings"
	"testing"
)

type materializationRollbackTestCallable struct{}

func (materializationRollbackTestCallable) Call([]Value) Value { return NullValue() }

type materializationRefundInterferenceIterator struct {
	context *EvaluationContext
	closeCalls int
}

func (it *materializationRefundInterferenceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *materializationRefundInterferenceIterator) Close() error {
	it.closeCalls++
	// Simulate an unrelated/stale refund racing the materializer's owned
	// reservation. The iterator contract permits arbitrary cleanup behavior;
	// this deliberately creates an aggregate/token mismatch for regression.
	it.context.releaseBytes(64)
	// The rollback under test only runs for a failed materialization, so the
	// cleanup interference has to surface as a cleanup failure.
	return errors.New("synthetic materialization source close failure")
}

// The interference already happened; this double has nothing left to retry, so
// the diagnostic must not keep the wrapper holding ownership of it.
func (*materializationRefundInterferenceIterator) tableIteratorCleanupPending() bool { return false }

func TestMaterializePreservesReservationWhenRollbackRefundFails(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	var source *materializationRefundInterferenceIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &materializationRefundInterferenceIterator{context: context}
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	result, reservation, err := table.materializeWithReservation(context, 0)
	if result != nil {
		t.Fatal("failed materialization returned a snapshot")
	}
	if err == nil || !strings.Contains(err.Error(), "reservation release") {
		t.Fatalf("materialization error = %v, want surfaced reservation refund failure", err)
	}
	if reservation == nil {
		t.Fatal("failed refund discarded the live reservation token")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("preserved reservation bytes = %d, want 64", got)
	}
	if got := source.closeCalls; got != 1 {
		t.Fatalf("iterator Close calls = %d, want 1", got)
	}

	// Restore the aggregate balance and prove that the returned token is
	// still usable by an internal caller to complete the failed rollback.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("retry reservation Release: %v", err)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after retry = %d, want 0", got)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}


func TestNestedJoinRetainsFailedMaterializationRollbackToken(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	var source *materializationRefundInterferenceIterator
	left, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		source = &materializationRefundInterferenceIterator{context: context}
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable left: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords right: %v", err)
	}

	var failedReleases []retainedByteReservationReleaseObservation
	restore := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		if observation.context == context && observation.err != nil {
			failedReleases = append(failedReleases, observation)
		}
	})
	defer restore()

	_, err = left.NestedJoin(context, right, []string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err == nil || !strings.Contains(err.Error(), "Table.NestedJoin") {
		t.Fatalf("NestedJoin error = %v, want materialization rollback and outer cleanup failures", err)
	}
	if source == nil || source.closeCalls != 1 {
		t.Fatalf("left source Close calls = %v, want 1", source)
	}
	if len(failedReleases) != 2 {
		t.Fatalf("failed reservation release attempts = %d, want initial rollback plus NestedJoin cleanup retry", len(failedReleases))
	}
	if failedReleases[0].reservation == nil || failedReleases[0].reservation != failedReleases[1].reservation {
		t.Fatal("NestedJoin cleanup did not retry the exact rollback token returned by materialization")
	}
	if got := failedReleases[0].bytes; got != 64 {
		t.Fatalf("failed rollback token bytes = %d, want 64", got)
	}
	if got := failedReleases[1].bytes; got != 64 {
		t.Fatalf("retried rollback token bytes = %d, want 64", got)
	}

	var retryable RetryableTableCleanupError
	if !errors.As(err, &retryable) {
		t.Fatalf("NestedJoin error %T does not retain its failed cleanup token", err)
	}
	if retryErr := retryable.RetryCleanup(); retryErr == nil {
		t.Fatal("NestedJoin's retained token unexpectedly refunded without repairing aggregate balance")
	}
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore NestedJoin aggregate balance: %v", err)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("retry NestedJoin retained token after balance repair: %v", retryErr)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after NestedJoin cleanup retry = %d, want 0", got)
	}
}


func TestRetryableTableCleanupErrorRetainsTokenAcrossRepeatedFailures(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("reserve retained bytes: %v", err)
	}
	// Simulate an unrelated refund that invalidates the aggregate balance
	// while the token continues to own its exact 64-byte charge.
	if !context.releaseBytes(64) {
		t.Fatal("failed to create synthetic aggregate-balance mismatch")
	}

	cause := errors.New("original materialization failure")
	err := retainTableReservationCleanup("test rollback", cause, reservation)
	var retryable RetryableTableCleanupError
	if !errors.As(err, &retryable) {
		t.Fatalf("error %T does not expose RetryableTableCleanupError", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("retryable error %v does not preserve original cause", err)
	}

	if retryErr := retryable.RetryCleanup(); retryErr == nil {
		t.Fatal("first cleanup retry succeeded despite missing aggregate balance")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("reservation bytes after failed retry = %d, want 64", got)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("retryable error lost original cause after failed retry: %v", err)
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("second cleanup retry = %v, want success", retryErr)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after successful retry = %d, want 0", got)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after successful retry = %d, want 0", got)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("cleanup retry after completion = %v, want nil", retryErr)
	}
}


func TestRetryableTableCleanupErrorRetainsOnlyFailedTokens(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	first := newRetainedByteReservation(context)
	second := newRetainedByteReservation(context)
	if err := first.Reserve(32); err != nil {
		t.Fatalf("reserve first token: %v", err)
	}
	if err := second.Reserve(32); err != nil {
		t.Fatalf("reserve second token: %v", err)
	}

	// Invalidate only one token's worth of aggregate balance. RetryCleanup
	// visits tokens in reverse order: the second token is refunded, while
	// the first remains pending and must retain its exact identity/balance.
	if !context.releaseBytes(32) {
		t.Fatal("failed to create partial-refund balance mismatch")
	}
	cause := errors.New("original multi-token rollback failure")
	err := retainTableReservationCleanup("multi-token rollback", cause, first, second)
	var retryable RetryableTableCleanupError
	if !errors.As(err, &retryable) {
		t.Fatalf("cleanup error %T does not expose RetryableTableCleanupError", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("cleanup error %v lost original cause", err)
	}

	if retryErr := retryable.RetryCleanup(); retryErr == nil {
		t.Fatal("partial cleanup retry unexpectedly succeeded")
	}
	if first.Bytes() != 32 || second.Bytes() != 0 {
		t.Fatalf("token balances after partial retry: first=%d second=%d, want 32/0", first.Bytes(), second.Bytes())
	}
	if context.BytesConsumed() != 0 {
		t.Fatalf("context balance after partial retry = %d, want 0", context.BytesConsumed())
	}
	if !errors.Is(err, cause) {
		t.Fatalf("partial retry changed original diagnostic: %v", err)
	}

	if err := context.consumeBytes(32); err != nil {
		t.Fatalf("restore first token aggregate balance: %v", err)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("retry remaining token: %v", retryErr)
	}
	if first.Bytes() != 0 || second.Bytes() != 0 {
		t.Fatalf("token balances after final retry: first=%d second=%d, want 0/0", first.Bytes(), second.Bytes())
	}
	if context.BytesConsumed() != 0 {
		t.Fatalf("context balance after final retry = %d, want 0", context.BytesConsumed())
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("retry after all tokens released: %v", retryErr)
	}
}


func TestSynchronousMaterializersRetainFailedRollbackTokens(t *testing.T) {
	tests := []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{
			name: "Materialize",
			call: func(context *EvaluationContext, table *Table) error {
				_, err := table.Materialize(context, 0)
				return err
			},
		},
		{
			name: "Group",
			call: func(context *EvaluationContext, table *Table) error {
				_, err := table.Group(context, nil, nil, GroupKindGlobal)
				return err
			},
		},
		{
			name: "AggregateTableColumn",
			call: func(context *EvaluationContext, table *Table) error {
				aggregations := make([]TableAggregation, 1)
				aggregations[0] = TableAggregation{
					Name: "count",
					Function: FunctionValue(materializationRollbackTestCallable{}),
				}
				if aggregations[0].Function.Kind() != KindFunction {
					return errors.New("AggregateTableColumn rollback test function is not callable")
				}
				_, err := table.AggregateTableColumn(context, "nested", aggregations)
				return err
			},
		},
		{
			name: "SortBy",
			call: func(context *EvaluationContext, table *Table) error {
				_, err := table.SortBy(context, nil, Value{})
				return err
			},
		},
		{
			name: "RemoveColumnsWithContext",
			call: func(context *EvaluationContext, table *Table) error {
				_, err := table.RemoveColumnsWithContext(context, nil)
				return err
			},
		},
		{
			name: "Distinct",
			call: func(context *EvaluationContext, table *Table) error {
				_, err := table.Distinct(context)
				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			context := NewEvaluationContextWithLimits(nil, 10, 256)
			var source *materializationRefundInterferenceIterator
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				source = &materializationRefundInterferenceIterator{context: context}
				return source, nil
			})
			if err != nil {
				t.Fatalf("NewLazyTable: %v", err)
			}

			err = test.call(context, table)
			if err == nil || !strings.Contains(err.Error(), "reservation release") {
				t.Fatalf("operation error = %v, want materialization rollback failure", err)
			}
			var retryable RetryableTableCleanupError
			if !errors.As(err, &retryable) {
				t.Fatalf("operation error %T does not retain its rollback token", err)
			}
			if source == nil || source.closeCalls != 1 {
				t.Fatalf("source Close calls = %v, want 1", source)
			}

			if retryErr := retryable.RetryCleanup(); retryErr == nil {
				t.Fatal("cleanup retry succeeded before aggregate balance was repaired")
			}
			if err := context.consumeBytes(64); err != nil {
				t.Fatalf("restore aggregate balance: %v", err)
			}
			if retryErr := retryable.RetryCleanup(); retryErr != nil {
				t.Fatalf("retry retained materialization token: %v", retryErr)
			}
			if got := context.BytesConsumed(); got != 0 {
				t.Fatalf("context bytes after cleanup retry = %d, want 0", got)
			}
			if retryErr := retryable.RetryCleanup(); retryErr != nil {
				t.Fatalf("cleanup retry after completion = %v, want nil", retryErr)
			}
		})
	}
}
