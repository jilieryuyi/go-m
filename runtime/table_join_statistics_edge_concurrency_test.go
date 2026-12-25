package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestCollectTableJoinStatisticsIncludesNullKeyInExactDistribution(t *testing.T) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	rows := []Value{
		makeDifferentialStatisticsRow(t, "A", "north", "1"),
		mustRecord(t,
			RecordField{Name: "key", Value: NullValue()},
			RecordField{Name: "tenant", Value: TextValue("south")},
			RecordField{Name: "account", Value: TextValue("2")}),
		mustRecord(t,
			RecordField{Name: "key", Value: NullValue()},
			RecordField{Name: "tenant", Value: TextValue("west")},
			RecordField{Name: "account", Value: TextValue("3")}),
	}
	table := makeDifferentialStatisticsTable(t, columns, rows)
	vectors := [][]string{{"key"}, {"tenant", "account"}}
	statistics, err := CollectTableJoinStatistics(table, "nullable", vectors, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if statistics.Relation.Rows != 3 || len(statistics.CompleteKeyVectors) != 2 {
		t.Fatalf("null scalar keys should remain exactly representable: rows=%d vectors=%#v", statistics.Relation.Rows, statistics.CompleteKeyVectors)
	}
	key := joinOrderKeyName([]string{"key"})
	token, hashable, err := tableRowKey(rows[1], []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("null scalar key encoding = (%q, %t, %v)", token, hashable, err)
	}
	if statistics.Relation.KeyFrequencyByValue[key][token] != 2 {
		t.Fatalf("null key frequency = %d, want 2", statistics.Relation.KeyFrequencyByValue[key][token])
	}
}

func TestCollectTableJoinStatisticsDeltaPreservesNullKeyFrequencies(t *testing.T) {
	columns := []TableColumn{{Name: "key"}}
	added := makeDifferentialStatisticsTable(t, columns, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
	})
	removed := makeDifferentialStatisticsTable(t, columns, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
	})
	delta, err := CollectTableJoinStatisticsDelta(added, removed, [][]string{{"key"}}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	key := joinOrderKeyName([]string{"key"})
	if delta.RowsAdded != 2 || delta.RowsRemoved != 1 || len(delta.AddedKeyFrequencyByValue[key]) != 1 ||
		len(delta.RemovedKeyFrequencyByValue[key]) != 1 {
		t.Fatalf("null scalar delta lost exact frequency information: %+v", delta)
	}
}

func TestJoinStatisticsCatalogConcurrentCASAllowsExactlyOnePublisher(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	// Use the smallest canonical, self-consistent snapshot so this test isolates
	// revision CAS behavior rather than the more complex delta fixture contract.
	initial := catalogFixtureStatistics("events", "A", 3)
	if err := ValidateTableJoinStatistics(initial); err != nil {
		t.Fatalf("CAS fixture is invalid: %v", err)
	}
	revision, err := catalog.Publish("events", 10, initial)
	if err != nil {
		t.Fatal(err)
	}
	const publishers = 24
	var successes atomic.Int32
	var wait sync.WaitGroup
	publicationErrors := make(chan error, publishers)
	wait.Add(publishers)
	for i := 0; i < publishers; i++ {
		go func() {
			defer wait.Done()
			statistics := catalogFixtureStatistics("events", "A", 3)
			_, published, publishErr := catalog.PublishIfRevision("events", revision, 11, statistics)
			if publishErr != nil {
				publicationErrors <- publishErr
				return
			}
			if published {
				successes.Add(1)
			}
		}()
	}
	wait.Wait()
	close(publicationErrors)
	for publishErr := range publicationErrors {
		t.Errorf("unexpected publication error: %v", publishErr)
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
func benchmarkRecord(b *testing.B, fields ...RecordField) Value {
	b.Helper()
	value, err := RecordValue(fields...)
	if err != nil { b.Fatal(err) }
	return value
}

func BenchmarkJoinStatisticsFullRecompute(b *testing.B) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	rows := make([]Value, 10000)
	for i := range rows {
		rows[i] = benchmarkRecord(b,
			RecordField{Name: "key", Value: TextValue([]string{"A", "B", "C", "D"}[i%4])},
			RecordField{Name: "tenant", Value: TextValue([]string{"north", "south"}[(i/4)%2])},
			RecordField{Name: "account", Value: TextValue(string(rune('0' + i%10)))},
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

func BenchmarkJoinStatisticsIncrementalDelta(b *testing.B) {
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	makeRows := func(count, offset int) []Value {
		rows := make([]Value, count)
		for i := range rows {
			n := i + offset
			rows[i] = benchmarkRecord(b,
				RecordField{Name: "key", Value: TextValue([]string{"A", "B", "C", "D"}[n%4])},
				RecordField{Name: "tenant", Value: TextValue([]string{"north", "south"}[(n/4)%2])},
				RecordField{Name: "account", Value: TextValue(string(rune('0'+n%10)))},
			)
		}
		return rows
	}
	base, err := NewTable(columns, makeRows(10000, 0))
	if err != nil {
		b.Fatal(err)
	}
	added, err := NewTable(columns, makeRows(100, 10000))
	if err != nil {
		b.Fatal(err)
	}
	removed, err := NewTable(columns, makeRows(100, 0))
	if err != nil {
		b.Fatal(err)
	}
	vectors := [][]string{{"key"}, {"tenant", "account"}, {"key", "tenant"}}
	initial, err := CollectTableJoinStatistics(base, "bench", vectors, NewEvaluationContext())
	if err != nil {
		b.Fatal(err)
	}
	delta, err := CollectTableJoinStatisticsDelta(added, removed, vectors, NewEvaluationContext())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ApplyTableJoinStatisticsDelta(initial, delta); err != nil {
			b.Fatal(err)
		}
	}
}
