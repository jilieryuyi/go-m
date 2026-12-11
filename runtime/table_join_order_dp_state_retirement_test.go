package runtime

import (
	"reflect"
	"testing"
)

func TestOptimizeInnerJoinOrderRetiresProcessedSubsetsWithoutChangingPlan(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "orders", Rows: 1000, DistinctKeys: map[string]uint64{"customer_id": 900, "region_id": 20, "id": 1000}},
		{Name: "customers", Rows: 500, DistinctKeys: map[string]uint64{"id": 500, "region_id": 20}},
		{Name: "regions", Rows: 20, DistinctKeys: map[string]uint64{"id": 20}},
		{Name: "payments", Rows: 2000, DistinctKeys: map[string]uint64{"order_id": 1000}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "customer_id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "region_id", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "region_id", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "id", RightKey: "order_id"},
	}
	first, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("first optimization: %v", err)
	}
	second, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("second optimization: %v", err)
	}
	if len(first.RelationOrder) != len(relations) {
		t.Fatalf("relation order has %d entries, want %d: %v", len(first.RelationOrder), len(relations), first.RelationOrder)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("state retirement made plan nondeterministic:\nfirst:  %+v\nsecond: %+v", first, second)
	}
}

func TestResetJoinOrderStateKeysScratchClearsLiveReferencesAndReusesCapacity(t *testing.T) {
	backing := make([]string, 4, 8)
	copy(backing, []string{"old-a", "old-b", "old-c", "old-d"})
	capacity := cap(backing)

	reset := resetJoinOrderStateKeysScratch(backing)
	if len(reset) != 0 || cap(reset) != capacity {
		t.Fatalf("reset scratch len/cap=%d/%d, want 0/%d", len(reset), cap(reset), capacity)
	}
	for index, value := range reset[:4] {
		if value != "" {
			t.Fatalf("scratch slot %d retained %q after reset", index, value)
		}
	}

	// A shorter subsequent subset must not expose references left in the
	// tail of a previously larger logical slice.
	reset = append(reset, "new-a", "new-b")
	reset = resetJoinOrderStateKeysScratch(reset)
	if len(reset) != 0 || reset[:4][2] != "" || reset[:4][3] != "" {
		t.Fatalf("short reset retained stale tail references: %#v", reset[:4])
	}
}
