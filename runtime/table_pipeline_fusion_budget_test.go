package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestFusedProjectionOperatorsChargeTemporaryWorkingSetAndResume(t *testing.T) {
	callbackArgumentBytes := int64(unsafe.Sizeof(Value{}))
	tests := []struct {
		name string
		build func(TableRowIterator, Value) TableRowIterator
		wantPredicateCallsAfterBudgetFailure int
		wantBytesAfterBudgetFailure int64
		byteLimit int64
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
			wantBytesAfterBudgetFailure: callbackArgumentBytes,
			byteLimit: callbackArgumentBytes + 63,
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

			// Use a limit that fails at the first unaffordable stage for each order:
			// Project→Filter cannot reserve its working set; Filter→Project can enter
			// the predicate but cannot reserve the later projection working set.
			tooSmall := NewEvaluationContextWithLimits(nil, 100, test.byteLimit)
			if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first Next = (ok=%v, err=%v), want working-set budget error", ok, err)
			}
			if got := tooSmall.BytesConsumed(); got != test.wantBytesAfterBudgetFailure {
				t.Fatalf("bytes after failed reservation = %d, want %d", got, test.wantBytesAfterBudgetFailure)
			}
			if predicateCalls != test.wantPredicateCallsAfterBudgetFailure {
				t.Fatalf("predicate calls after failed reservation = %d, want %d", predicateCalls, test.wantPredicateCallsAfterBudgetFailure)
			}

			ctx := NewEvaluationContextWithLimits(nil, 100, 128)
			row, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%v, err=%v), want projected row", ok, err)
			}
			id, found := row.Field("id")
			if !found || id.String() != "73" {
				t.Fatalf("retry row id=%v found=%v, want 73", id, found)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after successful projection = %d, want 0 temporary bytes", got)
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
