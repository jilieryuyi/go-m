package runtime

import "testing"

func TestPlanJoinStatisticsCatalogEvictionsSortsOnceAndPreservesReplacement(t *testing.T) {
	entries := map[string]joinStatisticsCatalogEntry{
		"old": {order: 1, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 40}},
		"replace": {order: 2, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 30}},
		"middle": {order: 3, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 20}},
		"new": {order: 4, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 10}},
	}
	evictions, remaining, err := planJoinStatisticsCatalogEvictions(entries, "replace", true, 70, 35, 3, 80)
	if err != nil { t.Fatal(err) }
	if len(evictions) != 1 || evictions[0] != "old" { t.Fatalf("eviction plan = %v, want [old]", evictions) }
	if remaining != 30 { t.Fatalf("remaining bytes = %d, want 30", remaining) }
	if len(entries) != 4 { t.Fatalf("planner mutated entries: %d remain", len(entries)) }
}

func TestPlanJoinStatisticsCatalogEvictionsSatisfiesByteBudgetFIFO(t *testing.T) {
	entries := map[string]joinStatisticsCatalogEntry{
		"a": {order: 3, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 25}},
		"b": {order: 1, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 40}},
		"c": {order: 2, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 35}},
	}
	evictions, remaining, err := planJoinStatisticsCatalogEvictions(entries, "", false, 100, 20, 10, 60)
	if err != nil { t.Fatal(err) }
	if len(evictions) != 2 || evictions[0] != "b" || evictions[1] != "c" { t.Fatalf("eviction plan = %v, want [b c]", evictions) }
	if remaining != 25 { t.Fatalf("remaining bytes = %d, want 25", remaining) }
}

func TestPlanJoinStatisticsCatalogEvictionsRejectsImpossibleCapacity(t *testing.T) {
	entries := map[string]joinStatisticsCatalogEntry{
		"only": {order: 1, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 10}},
	}
	if _, _, err := planJoinStatisticsCatalogEvictions(entries, "only", true, 0, 11, 1, 10); err == nil {
		t.Fatal("expected oversized replacement to be rejected")
	}
}

func TestPlanJoinStatisticsCatalogEvictionsFastPathDoesNotAllocate(t *testing.T) {
	entries := map[string]joinStatisticsCatalogEntry{
		"a": {order: 1, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 20}},
		"b": {order: 2, snapshot: JoinStatisticsSnapshot{EstimatedBytes: 30}},
	}
	allocs := testing.AllocsPerRun(100, func() {
		evictions, remaining, err := planJoinStatisticsCatalogEvictions(entries, "", false, 50, 10, 4, 100)
		if err != nil || len(evictions) != 0 || remaining != 50 {
			panic("unexpected no-eviction plan")
		}
	})
	if allocs != 0 {
		t.Fatalf("no-eviction planning allocated %.2f objects, want 0", allocs)
	}
}
