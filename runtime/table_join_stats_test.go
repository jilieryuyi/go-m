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
}

func tableRowKeyForTest(t *testing.T, row Value, keys []string) string {
	t.Helper()
	key, hashable, err := tableRowKey(row, keys, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("tableRowKey: hashable=%t err=%v", hashable, err) }
	return key
}
