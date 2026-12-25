package runtime

import (
	"errors"
	"testing"
)

// P7-190 verifies that both fused operator orders retain their projected row
// when the composite-key fallback index cannot be charged, then resume without
// rerunning a successfully committed predicate or rereading the source.
func TestFusedPipelinesRetryCompositeDistinctFallbackBudget(t *testing.T) {
	factories := []struct {
		name string
		build func(TableRowIterator, Value, *TableExecutionStats) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner,
					names: []string{"id", "key", "keep"},
					predicates: []Value{predicate},
					indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner,
					predicates: []Value{predicate},
					indexes: []int{0},
					names: []string{"id", "key"},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
	}
	for _, factory := range factories {
		t.Run(factory.name, func(t *testing.T) {
			row := mustRecord(t,
				RecordField{Name: "id", Value: NumberFromInt64(7)},
				RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))},
				RecordField{Name: "keep", Value: LogicalValue(true)},
			)
			consumed, predicateCalls := 0, 0
			predicate := retryTestFunction("keep-composite", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			stats := newTableExecutionStats()
			iterator := factory.build(&countingDistinctIterator{
				rows: []Value{row},
				consumed: &consumed,
			}, predicate, stats)
			defer iterator.Close()

			// 1024 admits the 64-byte index base plus the 384-byte predicate
			// argument slot but not the 832-byte fallback entry, so the budget
			// failure lands on the Distinct fallback reservation after the
			// predicate has already run.
			limited := NewEvaluationContextWithLimits(nil, 200, 1024)
			if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first Next: ok=%t err=%v, consumed=%d, want fallback budget failure (budget=1024)",
					ok, err, limited.BytesConsumed())
			}
			if consumed != 1 || predicateCalls != 1 {
				t.Fatalf("after failed Next consumed=%d predicateCalls=%d, want 1 and 1", consumed, predicateCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want retained projected row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "7" {
				t.Fatalf("retried row id=%v found=%t, want 7", id, found)
			}
			if consumed != 1 || predicateCalls != 1 {
				t.Fatalf("after retry consumed=%d predicateCalls=%d, want 1 and 1", consumed, predicateCalls)
			}
			operators := stats.Snapshot().Operators
			if operators["Distinct"].RowsIn != 1 || operators["Distinct"].RowsOut != 1 || operators["Distinct"].DistinctFallbackBytes != uint64(distinctFallbackEntryBytes) {
				t.Fatalf("distinct stats after retry=%#v, want one %d-byte fallback entry", operators["Distinct"], distinctFallbackEntryBytes)
			}
		})
	}
}
