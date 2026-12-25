package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestFusedProjectionOperatorsChargeTemporaryWorkingSetAndResume(t *testing.T) {
	tests := []struct {
		name string
		build func(TableRowIterator, Value) TableRowIterator
		wantPredicateCallsAfterBudgetFailure int
		wantBytesAfterBudgetFailure int64
		byteLimit int64
		measurePredicateBudget bool
		wantBytesAfterSuccessfulRetry int64
		measureRetryBudget func(*testing.T) int64
	}{
		{
			name: "project-filter",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &projectFilterTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
			wantPredicateCallsAfterBudgetFailure: 0,
			wantBytesAfterBudgetFailure: 0,
			byteLimit: 63,
			wantBytesAfterSuccessfulRetry: 0, // callback and projection working-set reservations are released after commit
			measureRetryBudget: measureFusedProjectFilterBudget,
		},
		{
			name: "filter-project",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
			wantPredicateCallsAfterBudgetFailure: 1,
			measurePredicateBudget: true,
			wantBytesAfterSuccessfulRetry: 0, // callback and projection working-set reservations are released after commit
			measureRetryBudget: measureFusedFilterProjectCallbackBudget,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			predicateCalls := 0
			predicate := retryTestFunction("budget-keep", func(args []Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			iterator := test.build(&sliceTableIterator{rows: []Value{retryTestRow(73)}}, predicate)
			defer iterator.Close()

			byteLimit := test.byteLimit
			wantBytes := test.wantBytesAfterBudgetFailure
			if test.measurePredicateBudget {
				// Measure retained source/callback charges after a successful predicate
				// invocation, then leave only 63 bytes for the 64-byte projection set.
				wantBytes = measureFusedFilterProjectCallbackBudget(t)
				byteLimit = wantBytes + 63
			}
			tooSmall := NewEvaluationContextWithLimits(nil, 100, byteLimit)
			if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first Next = (ok=%v, err=%v), want working-set budget error", ok, err)
			}
			if got := tooSmall.BytesConsumed(); got != wantBytes {
				t.Fatalf("bytes after failed reservation = %d, want %d", got, wantBytes)
			}
			if predicateCalls != test.wantPredicateCallsAfterBudgetFailure {
				t.Fatalf("predicate calls after failed reservation = %d, want %d", predicateCalls, test.wantPredicateCallsAfterBudgetFailure)
			}

			measuredRetryBudget := test.measureRetryBudget(t)
			retryByteLimit := int64(128)
			if required := measuredRetryBudget + 64; required > retryByteLimit {
				retryByteLimit = required
			}
			ctx := NewEvaluationContextWithLimits(nil, 100, retryByteLimit)
			row, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%v, err=%v), want projected row", ok, err)
			}
			id, found := row.Field("id")
			if !found || id.String() != "73" {
				t.Fatalf("retry row id=%v found=%v, want 73", id, found)
			}
			wantBytesAfterRetry := test.wantBytesAfterSuccessfulRetry
			if wantBytesAfterRetry < 0 {
				wantBytesAfterRetry = measuredRetryBudget
			}
			if got := ctx.BytesConsumed(); got != wantBytesAfterRetry {
				t.Fatalf("bytes after successful projection = %d, want %d", got, wantBytesAfterRetry)
			}
			if predicateCalls != 1 {
				t.Fatalf("predicate calls after retry = %d, want exactly once", predicateCalls)
			}
			if _, ok, err := iterator.Next(ctx); err != nil || ok {
				t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err)
			}
		})
	}
}


func measureFusedFilterProjectCallbackBudget(t *testing.T) int64 {
	t.Helper()
	predicateCalls := 0
	predicate := retryTestFunction("measure-filter-project-budget", func([]Value) (Value, error) {
		predicateCalls++
		return LogicalValue(true), nil
	})
	iterator := &filterProjectTableIterator{
		inner: &sliceTableIterator{rows: []Value{retryTestRow(73)}},
		names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
	}
	defer iterator.Close()
	context := NewEvaluationContext()
	_, ok, err := iterator.Next(context)
	if err != nil || !ok {
		t.Fatalf("measure predicate budget Next = (ok=%v, err=%v), want projected row", ok, err)
	}
	if predicateCalls != 1 {
		t.Fatalf("measure predicate calls = %d, want 1", predicateCalls)
	}
	// Callback reservations are temporary and are refunded before a successful
	// Next returns. Measure the actual Value tuple slot size directly rather
	// than inspecting the now-empty retained-token slice.
	return int64(unsafe.Sizeof(Value{}))
}

func measureFusedProjectFilterBudget(t *testing.T) int64 {
	t.Helper()
	predicateCalls := 0
	predicate := retryTestFunction("measure-project-filter-budget", func([]Value) (Value, error) {
		predicateCalls++
		return LogicalValue(true), nil
	})
	iterator := &projectFilterTableIterator{
		inner: &sliceTableIterator{rows: []Value{retryTestRow(73)}},
		names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
	}
	defer iterator.Close()
	context := NewEvaluationContext()
	_, ok, err := iterator.Next(context)
	if err != nil || !ok {
		t.Fatalf("measure Project→Filter budget Next = (ok=%v, err=%v), want projected row", ok, err)
	}
	if predicateCalls != 1 {
		t.Fatalf("measure Project→Filter predicate calls = %d, want 1", predicateCalls)
	}
	// Project→Filter needs its 64-byte projection working set and one
	// callback Value slot. The callback token is released before successful
	// publication, so measure the slot size rather than post-commit tokens.
	return 64 + int64(unsafe.Sizeof(Value{}))
}

func retainedCallbackReservationBytes(reservations []*retainedByteReservation) int64 {
	var total int64
	for _, reservation := range reservations {
		if reservation != nil {
			total += reservation.Bytes()
		}
	}
	return total
}

