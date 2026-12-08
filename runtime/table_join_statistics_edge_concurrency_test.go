package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestCollectTableJoinStatisticsMarksNullKeyVectorIncomplete(t *testing.T) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	rows := []Value{
		makeDifferentialStatisticsRow(t, "A", "north", "1"),
		mustRecord(t,
			RecordField{Name: "key", Value: NullValue()},
			RecordField{Name: "tenant", Value: TextValue("south")},
			RecordField{Name: "account", Value: TextValue("2")}),
		makeDifferentialStatisticsRow(t, "B", "west", "3"),
	}
	table := makeDifferentialStatisticsTable(t, columns, rows)
	statistics, err := CollectTableJoinStatistics(table, "nullable", [][]string{{"key"}, {"tenant", "account"}}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if statistics.Relation.Rows != 3 {
		t.Fatalf("row count = %d, want 3", statistics.Relation.Rows)
	}
	if len(statistics.CompleteKeyVectors) != 1 ||
		joinOrderKeyName(statistics.CompleteKeyVectors[0]) != joinOrderKeyName([]string{"tenant", "account"}) {
		t.Fatalf("unexpected complete key vectors: %#v", statistics.CompleteKeyVectors)
	}
	key := joinOrderKeyName([]string{"key"})
	if _, ok := statistics.Relation.KeyFrequencyByValue[key]; ok {
		t.Fatal("null-containing key vector must not publish a partial frequency map")
	}
	if statistics.Relation.Rows != 3 {
		t.Fatal("incomplete key vector must not affect relation row count")
	}
}

func TestCollectTableJoinStatisticsDeltaRejectsNullKeyRows(t *testing.T) {
	columns := []TableColumn{{Name: "key"}}
	added := makeDifferentialStatisticsTable(t, columns, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
	})
	removed := makeDifferentialStatisticsTable(t, columns, nil)
	if _, err := CollectTableJoinStatisticsDelta(added, removed, [][]string{{"key"}}, NewEvaluationContext()); err == nil {
		t.Fatal("delta collection must reject incomplete null-key distributions")
	}
}

func TestJoinStatisticsCatalogConcurrentCASAllowsExactlyOnePublisher(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	initial := deltaFixture()
	revision, err := catalog.Publish("events", 10, initial)
	if err != nil {
		t.Fatal(err)
	}
	const publishers = 24
	var successes atomic.Int32
	var failures atomic.Int32
	var wait sync.WaitGroup
	wait.Add(publishers)
	for i := 0; i < publishers; i++ {
		go func(i int) {
			defer wait.Done()
			statistics := cloneTableJoinStatistics(initial)
			statistics.Relation.Name = "events"
			statistics.Relation.Rows += uint64(i + 1)
			_, published, publishErr := catalog.PublishIfRevision("events", revision, 11, statistics)
			if publishErr != nil {
				failures.Add(1)
				return
			}
			if published {
				successes.Add(1)
			}
		}(i)
	}
	wait.Wait()
	if failures.Load() != 0 {
		t.Fatalf("unexpected publication errors: %d", failures.Load())
	}
	if successes.Load() != 1 {
		t.Fatalf("successful CAS publishers = %d, want exactly 1", successes.Load())
	}
	snapshot, ok := catalog.GetByRevision("events", revision+1)
	if !ok {
		t.Fatal("winning snapshot not retained")
	}
	if snapshot.SourceVersion != 11 {
		t.Fatalf("source version = %d, want 11", snapshot.SourceVersion)
	}
}

func BenchmarkJoinStatisticsFullRecompute(b *testing.B) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	rows := make([]Value, 10000)
	for i := range rows {
		rows[i] = mustRecord(b,
			RecordField{Name: "key", Value: TextValue([]string{"A", "B", "C", "D"}[i%4])},
			RecordField{Name: "tenant", Value: TextValue([]string{"north", "south"}[(i/4)%2])},
			RecordField{Name: "account", Value: TextValue(string(rune('0' + i%10)))),
		)
	}
	table, err := NewTable(columns, rows)
	if err != nil {
		b.Fatal(err)
	}
	vectors := [][]string{{"key"}, {"tenant", "account"}, {"key", "tenant"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CollectTableJoinStatistics(table, "bench", vectors, NewEvaluationContext()); err != nil {
			b.Fatal(err)
		}
	}
}
