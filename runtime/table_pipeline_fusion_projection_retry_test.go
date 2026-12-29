package runtime

import (
	"context"
	"errors"
	"testing"
)

// P7-191 protects the projection cursor when a later lazy record field fails
// transiently. Earlier fields must not be forced a second time on retry.
func TestFusedPipelinesResumeAtFailingLazyProjectionField(t *testing.T) {
	factories := []struct {
		name string
		build func(TableRowIterator, Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner,
					names: []string{"id", "payload"},
					predicates: []Value{predicate},
					indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner,
					predicates: []Value{predicate},
					indexes: []int{0},
					names: []string{"id", "payload"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			firstFieldCalls, secondFieldCalls := 0, 0
			row := lazyRecordValue([]LazyRecordField{
				{
					Name: "id",
					Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
						firstFieldCalls++
						return NumberFromInt64(91), nil
					}),
				},
				{
					Name: "payload",
					Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
						secondFieldCalls++
						if secondFieldCalls == 1 {
							return Value{}, context.Canceled
						}
						return TextValue("ready"), nil
					}),
				},
			})
			predicate := retryTestFunction("projection-retry-keep", func([]Value) (Value, error) {
				return LogicalValue(true), nil
			})
			consumed := 0
			iterator := factory.build(&countingDistinctIterator{
				rows: []Value{row},
				consumed: &consumed,
			}, predicate)
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next: ok=%t err=%v, want cancellation from second field", ok, err)
			}
			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want projected row", ok, err)
			}
			id, found := got.Field("id")
			payload, payloadFound := got.Field("payload")
			if !found || id.String() != "91" || !payloadFound || payload.String() != "\"ready\"" {
				t.Fatalf("projected fields id=%v/%t payload=%v/%t", id, found, payload, payloadFound)
			}
			if firstFieldCalls != 1 || secondFieldCalls != 2 {
				t.Fatalf("field evaluator calls id=%d payload=%d, want 1 and 2", firstFieldCalls, secondFieldCalls)
			}
			if consumed != 1 {
				t.Fatalf("source consumed=%d, want exactly 1", consumed)
			}
		})
	}
}
