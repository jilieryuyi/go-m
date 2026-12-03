package runtime

import (
	"errors"
	"testing"
)

func TestFusedProjectionResumesLazyFieldsWithoutReevaluatingCompletedFields(t *testing.T) {
	tests := []struct {
		name string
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
			firstCalls, secondCalls, predicateCalls := 0, 0, 0
			row := lazyRecordValue([]LazyRecordField{
				{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					firstCalls++
					return NumberFromInt64(73), nil
				})},
				{Name: "payload", Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
					secondCalls++
					if err := ctx.consumeBytes(1); err != nil {
						return Value{}, err
					}
					return TextValue("ready"), nil
				})},
			})
			predicate := FunctionValue(&NativeFunction{
				Name: "keep",
				Implementation: func(args []Value) (Value, error) {
					predicateCalls++
					return LogicalValue(true), nil
				},
			})
			iterator := test.build(&sliceTableIterator{rows: []Value{row}}, predicate)
			defer iterator.Close()

			limited := NewEvaluationContextWithLimits(nil, 100, 64)
			if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("limited Next = (ok=%v, err=%v), want lazy-field byte limit", ok, err)
			}
			if got := limited.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after failed lazy-field evaluation = %d, want 0 temporary bytes", got)
			}
			if firstCalls != 1 || secondCalls != 1 {
				t.Fatalf("lazy calls after failure = (%d,%d), want (1,1)", firstCalls, secondCalls)
			}

			ctx := NewEvaluationContextWithLimits(nil, 100, 128)
			projected, ok, err := iterator.Next(ctx)
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%v, err=%v), want projected row", ok, err)
			}
			id, found, fieldErr := projected.FieldWithContext("id", ctx)
			if fieldErr != nil || !found || id.String() != "73" {
				t.Fatalf("projected id = (%v, %v, %v), want 73", id, found, fieldErr)
			}
			payload, found, fieldErr := projected.FieldWithContext("payload", ctx)
			if fieldErr != nil || !found || payload.String() != "\"ready\"" {
				t.Fatalf("projected payload = (%v, %v, %v), want ready", payload, found, fieldErr)
			}
			if firstCalls != 1 || secondCalls != 2 {
				t.Fatalf("lazy calls after retry = (%d,%d), want (1,2)", firstCalls, secondCalls)
			}
			wantPredicateCalls := 1
			if test.name == "filter-project" { wantPredicateCalls = 2 }
			if predicateCalls != wantPredicateCalls {
				t.Fatalf("predicate calls = %d, want %d", predicateCalls, wantPredicateCalls)
			}
			if got := ctx.BytesConsumed(); got != 1 {
				t.Fatalf("bytes after successful retry = %d, want 1 retained thunk charge", got)
			}
			if _, ok, err := iterator.Next(ctx); err != nil || ok {
				t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err)
			}
		})
	}
}
