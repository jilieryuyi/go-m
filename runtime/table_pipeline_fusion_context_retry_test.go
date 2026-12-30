package runtime

import (
	"errors"
	"testing"
)

// P10-1051: a projection interrupted by a context-local byte budget must
// resume with a replacement context without consuming the source row twice.
func TestFusedProjectionRetriesWithReplacementEvaluationContext(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{
			Name: "id",
			Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
				fieldCalls++
				if err := ctx.consumeBytes(256); err != nil {
					return Value{}, err
				}
				return NumberFromInt64(1051), nil
			}),
		},
	})
	consumed := 0
	predicateCalls := 0
	iterator := &filterProjectDistinctTableIterator{
		inner: &countingDistinctIterator{
			rows: []Value{row},
			consumed: &consumed,
		},
		names: []string{"id"},
		predicates: []Value{
			retryTestFunction("p10-1051-keep", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			}),
		},
		indexes: []int{0},
		distinct: distinctTableIterator{
			keyNames: []string{"id"},
			seen: make(map[string]struct{}),
		},
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 10, 200)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%t, err=%v), want byte budget failure", ok, err)
	}
	if consumed != 1 {
		t.Fatalf("source rows consumed after limited attempt = %d, want 1", consumed)
	}
	if fieldCalls != 1 {
		t.Fatalf("field evaluations after limited attempt = %d, want 1", fieldCalls)
	}

	replacement := NewEvaluationContextWithLimits(nil, 10, 4096)
	got, ok, err := iterator.Next(replacement)
	if err != nil || !ok {
		t.Fatalf("replacement-context retry = (ok=%t, err=%v), want row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "1051" {
		t.Fatalf("retry output id = %v (found=%t), want 1051", id, found)
	}
	if consumed != 1 {
		t.Fatalf("source rows consumed after retry = %d, want 1", consumed)
	}
	if fieldCalls != 2 {
		t.Fatalf("field evaluations after retry = %d, want 2", fieldCalls)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate evaluations after retry = %d, want 1", predicateCalls)
	}
}
