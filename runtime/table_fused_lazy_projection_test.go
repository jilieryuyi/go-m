package runtime

import (
	"errors"
	"testing"
)

func TestFusedProjectionKeepsLazyFieldsDeferredUntilRead(t *testing.T) {
	tests := []struct {
		name  string
		build func(TableRowIterator, Value) TableRowIterator
	}{
		{
			name: "project-filter",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &projectFilterTableIterator{
					inner: inner, names: []string{"id", "payload"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
		},
		{
			name: "filter-project",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectTableIterator{
					inner: inner, names: []string{"id", "payload"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			idCalls, payloadCalls, predicateCalls := 0, 0, 0
			row := lazyRecordValue([]LazyRecordField{
				{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					idCalls++
					return NumberFromInt64(73), nil
				})},
				{Name: "payload", Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
					payloadCalls++
					if err := ctx.consumeBytes(1); err != nil {
						return Value{}, err
					}
					return TextValue("ready"), nil
				})},
			})
			predicate := retryTestFunction("keep", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			iterator := test.build(&sliceTableIterator{rows: []Value{row}}, predicate)
			defer iterator.Close()

			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			projected, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("Next = (ok=%v, err=%v), want projected row", ok, err)
			}
			if idCalls != 0 || payloadCalls != 0 {
				t.Fatalf("projection or predicate eagerly forced fields: id=%d payload=%d", idCalls, payloadCalls)
			}
			if count, valid := projected.RecordFieldCount(); !valid || count != 2 {
				t.Fatalf("projected field count = (%d, %v), want (2, true)", count, valid)
			}
			if predicateCalls != 1 {
				t.Fatalf("predicate calls = %d, want 1", predicateCalls)
			}

			limited := NewEvaluationContextWithLimits(nil, 100, 0)
			if _, found, fieldErr := projected.FieldWithContext("payload", limited); !found || !errors.Is(fieldErr, ErrEvaluationByteLimit) {
				t.Fatalf("limited payload read = (found=%v, err=%v), want byte limit", found, fieldErr)
			}
			if got := limited.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after failed lazy field read = %d, want 0", got)
			}
			if payloadCalls != 1 || idCalls != 0 {
				t.Fatalf("field calls after failed read = id:%d payload:%d, want id:0 payload:1", idCalls, payloadCalls)
			}

			retry := NewEvaluationContextWithLimits(nil, 100, 128)
			value, found, fieldErr := projected.FieldWithContext("payload", retry)
			if fieldErr != nil || !found || value.String() != "\"ready\"" {
				t.Fatalf("payload retry = (%v, %v, %v), want ready", value, found, fieldErr)
			}
			if payloadCalls != 2 || idCalls != 0 {
				t.Fatalf("field calls after retry = id:%d payload:%d, want id:0 payload:2", idCalls, payloadCalls)
			}
			if got := retry.BytesConsumed(); got != 1 {
				t.Fatalf("bytes after successful retry = %d, want 1", got)
			}
			id, found, fieldErr := projected.FieldWithContext("id", retry)
			if fieldErr != nil || !found || id.String() != "73" {
				t.Fatalf("id read = (%v, %v, %v), want 73", id, found, fieldErr)
			}
			if idCalls != 1 || payloadCalls != 2 {
				t.Fatalf("final field calls = id:%d payload:%d, want 1 and 2", idCalls, payloadCalls)
			}
			if _, ok, err := iterator.Next(retry); err != nil || ok {
				t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err)
			}
		})
	}
}

// The fused Project->Distinct iterations materialize every projected column.
// Distinct has to read the key columns to build the index, and a record value
// is either fully materialized or fully lazy, so the published row cannot mix
// a resolved key with deferred payload. This matches the non-fused reference
// projectDistinctTableIterator, which also materializes its projection.
// Materialization must still be exactly-once: retries and later reads re-use
// the cached value instead of re-running the thunk.
func TestDistinctFusedProjectionsMaterializeEachColumnOnce(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, Value) TableRowIterator
	}{
		{name: "project-filter-distinct", build: func(inner TableRowIterator, predicate Value) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: inner, names: []string{"id", "keep", "payload"}, predicates: []Value{predicate}, indexes: []int{0}, distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})}}
		}},
		{name: "filter-project-distinct", build: func(inner TableRowIterator, predicate Value) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: inner, names: []string{"id", "payload"}, predicates: []Value{predicate}, indexes: []int{0}, distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})}}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			payloadCalls := 0
			row := lazyRecordValue([]LazyRecordField{
				{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(81), nil })},
				{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return LogicalValue(true), nil })},
				{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { payloadCalls++; return TextValue("still lazy"), nil })},
			})
			predicate := retryTestFunction("keep", func([]Value) (Value, error) { return LogicalValue(true), nil })
			iterator := builder.build(&sliceTableIterator{rows: []Value{row}}, predicate)
			defer iterator.Close()
			out, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("Next = (ok=%v, err=%v), want row", ok, err)
			}
			if payloadCalls != 1 {
				t.Fatalf("payload forced %d times by the projection, want 1", payloadCalls)
			}
			value, found := out.Field("payload")
			if !found || value.String() != "\"still lazy\"" {
				t.Fatalf("payload = (%v, %v), want readable still lazy", value, found)
			}
			if payloadCalls != 1 {
				t.Fatalf("payload calls after read = %d, want 1", payloadCalls)
			}
		})
	}
}

func TestDistinctFusedPredicateBudgetFailureDoesNotInvokeCallback(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), initialized: true},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), initialized: true},
				}
			},
		},
		{
			name: "unfused-filter-baseline",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: predicate}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			calls := 0
			predicate := retryTestFunction("budgeted-keep", func([]Value) (Value, error) {
				calls++
				return LogicalValue(true), nil
			})
			iterator := builder.build(&sliceTableIterator{rows: []Value{retryTestRow(91)}}, predicate)
			defer iterator.Close()

			// A non-positive byte limit selects DefaultEvaluationByteLimit, so
			// this must be a small positive budget: large enough to admit the
			// Distinct index base but smaller than one 384-byte argument slot.
			tooSmall := NewEvaluationContextWithLimits(nil, 100, 100)
			if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first Next = (ok=%v, err=%v), want callback argument budget error", ok, err)
			}
			if calls != 0 {
				t.Fatalf("predicate called %d times before argument tuple was admitted, want 0", calls)
			}

			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			row, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err)
			}
			id, found := row.Field("id")
			if !found || id.String() != "91" {
				t.Fatalf("retry row id=%v found=%v, want 91", id, found)
			}
			if calls != 1 {
				t.Fatalf("predicate calls after retry = %d, want exactly 1", calls)
			}
		})
	}
}
