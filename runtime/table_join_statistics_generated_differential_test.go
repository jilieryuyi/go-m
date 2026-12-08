package runtime

import (
	"math/rand"
	"reflect"
	"testing"
)

func makeDifferentialStatisticsTable(t *testing.T, columns []TableColumn, rows []Value) *Table {
	t.Helper()
	table, err := NewTable(columns, rows)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func makeDifferentialStatisticsRow(t *testing.T, key, tenant, account string) Value {
	t.Helper()
	return mustRecord(t,
		RecordField{Name: "key", Value: TextValue(key)},
		RecordField{Name: "tenant", Value: TextValue(tenant)},
		RecordField{Name: "account", Value: TextValue(account)},
	)
}

func assertJoinStatisticsEquivalent(t *testing.T, got, want TableJoinStatistics) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("incremental statistics differ from full recompute:\ngot:  %+v\nwant: %+v", got, want)
	}
}

// This deterministic generated test exercises many successive additions and
// removals. Each incremental publication is checked against a fresh scan of
// the exact resulting table, including duplicate and composite-key buckets.
func TestJoinStatisticsIncrementalGeneratedMutationSequenceMatchesFullRecompute(t *testing.T) {
	random := rand.New(rand.NewSource(0x4d535441))
	columns := []TableColumn{{Name: "key"}, {Name: "tenant"}, {Name: "account"}}
	vectors := [][]string{{"key"}, {"tenant", "account"}, {"key", "tenant"}}
	makeRow := func() Value {
		return makeDifferentialStatisticsRow(t,
			[]string{"A", "B", "C", "D"}[random.Intn(4)],
			[]string{"north", "south", "west"}[random.Intn(3)],
			[]string{"1", "2", "3"}[random.Intn(3)],
		)
	}

	rows := make([]Value, 0, 32)
	for i := 0; i < 32; i++ {
		rows = append(rows, makeRow())
	}
	currentTable := makeDifferentialStatisticsTable(t, columns, rows)
	initial, err := CollectTableJoinStatistics(currentTable, "generated", vectors, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := NewJoinStatisticsCatalog(2, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("generated", 1, initial)
	if err != nil {
		t.Fatal(err)
	}

	for step := 0; step < 64; step++ {
		removeCount := 0
		if len(rows) > 0 {
			removeCount = random.Intn(4)
			if removeCount > len(rows) {
				removeCount = len(rows)
			}
		}
		removed := make([]Value, 0, removeCount)
		for i := 0; i < removeCount; i++ {
			index := random.Intn(len(rows))
			removed = append(removed, rows[index])
			rows[index] = rows[len(rows)-1]
			rows = rows[:len(rows)-1]
		}

		addCount := random.Intn(5)
		added := make([]Value, 0, addCount)
		for i := 0; i < addCount; i++ {
			row := makeRow()
			added = append(added, row)
			rows = append(rows, row)
		}

		addedTable := makeDifferentialStatisticsTable(t, columns, added)
		removedTable := makeDifferentialStatisticsTable(t, columns, removed)
		finalTable := makeDifferentialStatisticsTable(t, columns, rows)
		nextRevision, published, err := catalog.CollectDeltaAndPublish(
			"generated", revision, uint64(step+2), addedTable, removedTable, NewEvaluationContext(),
		)
		if err != nil {
			t.Fatalf("step %d incremental publication: %v", step, err)
		}
		if !published || nextRevision <= revision {
			t.Fatalf("step %d publication = (%d, %t), previous revision %d", step, nextRevision, published, revision)
		}
		incremental, ok := catalog.Get("generated", uint64(step+2))
		if !ok {
			t.Fatalf("step %d incremental snapshot missing", step)
		}
		full, err := CollectTableJoinStatistics(finalTable, "generated", vectors, NewEvaluationContext())
		if err != nil {
			t.Fatalf("step %d full recompute: %v", step, err)
		}
		assertJoinStatisticsEquivalent(t, incremental.Statistics, full)
		revision = nextRevision
		currentTable = finalTable
		_ = currentTable
	}
}
