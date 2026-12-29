package runtime

import (
	"math/big"
	"reflect"
	"testing"
)

func TestCollectTableJoinStatisticsMatchesJoinKeyEncoding(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "tenant", Value: TextValue("acme")}, RecordField{Name: "account", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "tenant", Value: TextValue("acme")}, RecordField{Name: "account", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "tenant", Value: TextValue("acme")}, RecordField{Name: "account", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "tenant", Value: TextValue("beta")}, RecordField{Name: "account", Value: NumberFromInt64(1)}),
	}
	table, err := NewTable([]TableColumn{{Name: "tenant"}, {Name: "account"}}, rows)
	if err != nil { t.Fatal(err) }
	stats, err := CollectTableJoinStatistics(table, "accounts", [][]string{{"tenant"}, {"tenant", "account"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	relation := stats.Relation
	if relation.Name != "accounts" || relation.Rows != 4 { t.Fatalf("unexpected relation metadata: %+v", relation) }
	single := joinOrderKeyName([]string{"tenant"})
	composite := joinOrderKeyName([]string{"tenant", "account"})
	if relation.DistinctKeys[single] != 2 || relation.DistinctKeys[composite] != 3 {
		t.Fatalf("unexpected NDV statistics: %+v", relation.DistinctKeys)
	}
	if relation.MaxKeyFrequency[single] != 3 || relation.MaxKeyFrequency[composite] != 2 {
		t.Fatalf("unexpected maximum frequencies: %+v", relation.MaxKeyFrequency)
	}
	if got := relation.KeyFrequencyHistogram[single]; !reflect.DeepEqual(got, []uint64{3, 1}) {
		t.Fatalf("single-column histogram must be deterministic and descending: %v", got)
	}
	if got := relation.KeyFrequencyByValue[single]; len(got) != 2 {
		t.Fatalf("single-column exact histogram has %d values: %#v", len(got), got)
	}
	if got := relation.KeyFrequencyByValue[composite]; len(got) != 3 {
		t.Fatalf("composite exact histogram has %d values: %#v", len(got), got)
	}
	if len(stats.CompleteKeyVectors) != 2 {
		t.Fatalf("complete key vectors = %d, want 2", len(stats.CompleteKeyVectors))
	}
}

func TestCollectTableJoinStatisticsUsesJoinCanonicalNumericKeys(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberValue(new(big.Rat).SetFrac64(2, 2))}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }
	stats, err := CollectTableJoinStatistics(table, "numeric", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	key := joinOrderKeyName([]string{"key"})
	if stats.Relation.DistinctKeys[key] != 2 || stats.Relation.KeyFrequencyByValue[key][tableRowKeyForTest(t, rows[0], []string{"key"})] != 2 {
		t.Fatalf("numeric values equivalent under Join must share one statistics bucket: %+v", stats.Relation)
	}
}

func TestCollectTableJoinStatisticsOmitsIncompleteCompositeValues(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("scalar")}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }
	stats, err := CollectTableJoinStatistics(table, "mixed", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	key := joinOrderKeyName([]string{"key"})
	if _, exists := stats.Relation.KeyFrequencyByValue[key]; exists {
		t.Fatalf("partial histogram must not be published: %+v", stats.Relation)
	}
	if _, exists := stats.Relation.DistinctKeys[key]; exists {
		t.Fatalf("partial NDV must not be published: %+v", stats.Relation)
	}
	if len(stats.CompleteKeyVectors) != 0 {
		t.Fatalf("incomplete vector reported complete: %+v", stats.CompleteKeyVectors)
	}
}

func TestCollectTableJoinStatisticsRejectsInvalidKeyVectors(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	for _, vectors := range [][][]string{{{}}, {{"missing"}}, {{"key"}, {"key"}}} {
		if _, err := CollectTableJoinStatistics(table, "invalid", vectors, NewEvaluationContext()); err == nil {
			t.Fatalf("invalid key vectors accepted: %#v", vectors)
		}
	}
}

func TestCollectTableJoinStatisticsPreservesFrequencyMapForOptimizer(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	}
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	}
	left, _ := NewTable([]TableColumn{{Name: "key"}}, leftRows)
	right, _ := NewTable([]TableColumn{{Name: "key"}}, rightRows)
	leftStats, err := CollectTableJoinStatistics(left, "left", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rightStats, err := CollectTableJoinStatistics(right, "right", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	plan, err := OptimizeInnerJoinOrder([]JoinOrderRelation{leftStats.Relation, rightStats.Relation}, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "key", RightKey: "key",
	}})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan.EstimatedRowsAfterStep, []uint64{7}) || plan.UsedHeuristic {
		t.Fatalf("collector output should feed exact optimizer estimates: %+v", plan)
	}
	joined, err := left.Join(NewEvaluationContext(), right, []string{"key"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if uint64(joined.RowCount()) != plan.EstimatedRowsAfterStep[0] {
		t.Fatalf("estimated rows=%d, actual Join rows=%d", plan.EstimatedRowsAfterStep[0], joined.RowCount())
	}
}

func tableRowKeyForTest(t *testing.T, row Value, keys []string) string {
	t.Helper()
	key, hashable, err := tableRowKey(row, keys, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("tableRowKey: hashable=%t err=%v", hashable, err) }
	return key
}


func TestCollectTableJoinStatisticsScansLazyTablesWithoutMaterializingThem(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
	}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	stats, err := CollectTableJoinStatistics(table, "lazy", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if factoryCalls != 1 { t.Fatalf("iterator factory calls=%d, want 1", factoryCalls) }
	if table.RowCount() != 0 { t.Fatalf("statistics collection materialized the source table: rows=%d", table.RowCount()) }
	key := joinOrderKeyName([]string{"key"})
	if stats.Relation.Rows != 3 || stats.Relation.KeyFrequencyByValue[key] == nil ||
		stats.Relation.KeyFrequencyByValue[key][tableRowKeyForTest(t, rows[0], []string{"key"})] != 2 {
		t.Fatalf("unexpected lazy-table statistics: %+v", stats.Relation)
	}
}


func TestCollectTableJoinStatisticsKeepsEmptyDistributionExact(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "key"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
	})
	if err != nil { t.Fatal(err) }
	leftStats, err := CollectTableJoinStatistics(left, "empty", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rightStats, err := CollectTableJoinStatistics(right, "nonempty", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	key := joinOrderKeyName([]string{"key"})
	if leftStats.Relation.Rows != 0 || leftStats.Relation.KeyFrequencyByValue[key] == nil ||
		len(leftStats.Relation.KeyFrequencyByValue[key]) != 0 {
		t.Fatalf("empty relation must publish a complete empty distribution: %+v", leftStats.Relation)
	}
	plan, err := OptimizeInnerJoinOrder([]JoinOrderRelation{leftStats.Relation, rightStats.Relation}, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "key", RightKey: "key",
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 0 || plan.UsedHeuristic {
		t.Fatalf("empty exact input must yield exact zero-row Join: %+v", plan)
	}
}


type statisticsEOFDeferredCleanupIterator struct {
	closeCalls int
	pending    bool
}

func (*statisticsEOFDeferredCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *statisticsEOFDeferredCleanupIterator) Close() error {
	it.closeCalls++
	it.pending = it.closeCalls == 1
	return nil
}

func (it *statisticsEOFDeferredCleanupIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestCollectTableJoinStatisticsRetriesEOFChildCleanup(t *testing.T) {
	source := &statisticsEOFDeferredCleanupIterator{}
	table := &Table{
		columns: []TableColumn{{Name: "key"}},
		iteratorFactory: func() (TableRowIterator, error) {
			return source, nil
		},
	}
	stats, err := CollectTableJoinStatistics(table, "empty-retry", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("collect statistics after retryable EOF cleanup: %v", err)
	}
	key := joinOrderKeyName([]string{"key"})
	if stats.Relation.Rows != 0 || stats.Relation.KeyFrequencyByValue[key] == nil ||
		len(stats.Relation.KeyFrequencyByValue[key]) != 0 {
		t.Fatalf("expected exact empty distribution after cleanup retry: %+v", stats.Relation)
	}
	if source.closeCalls != 2 {
		t.Fatalf("source Close calls=%d, want initial EOF attempt plus one successful retry", source.closeCalls)
	}
}
