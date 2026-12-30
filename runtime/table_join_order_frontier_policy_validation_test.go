package runtime

import (
	"fmt"
	"strings"
	"testing"
)

func TestJoinOrderFrontierPolicyRejectsInvalidStageLimits(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 100, DistinctKeys: map[string]uint64{"ab": 10}},
		{Name: "b", Rows: 80, DistinctKeys: map[string]uint64{"ab": 8, "bc": 8}},
		{Name: "c", Rows: 60, DistinctKeys: map[string]uint64{"bc": 6}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "ab", RightKey: "ab"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "bc", RightKey: "bc"},
	}

	for _, stage := range []int{0, 1, 4, 12} {
		t.Run(fmt.Sprintf("stage_%d", stage), func(t *testing.T) {
			_, err := optimizeInnerJoinOrderWithStageFrontierLimits(
				relations, predicates, nil, 0, map[int]int{stage: 16}, nil)
			if err == nil || !strings.Contains(err.Error(), "outside the valid range") {
				t.Fatalf("invalid stage %d error=%v", stage, err)
			}
		})
	}
}

func TestJoinOrderFrontierPolicyAcceptsValidStageLimits(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 100, DistinctKeys: map[string]uint64{"ab": 10}},
		{Name: "b", Rows: 80, DistinctKeys: map[string]uint64{"ab": 8, "bc": 8}},
		{Name: "c", Rows: 60, DistinctKeys: map[string]uint64{"bc": 6}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "ab", RightKey: "ab"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "bc", RightKey: "bc"},
	}
	plan, err := optimizeInnerJoinOrderWithStageFrontierLimits(
		relations, predicates, nil, 0, map[int]int{2: 16, 3: 32}, nil)
	if err != nil {
		t.Fatalf("valid stage limits rejected: %v", err)
	}
	if len(plan.RelationOrder) != len(relations) {
		t.Fatalf("incomplete plan: %+v", plan)
	}
}

func TestJoinOrderFrontierPolicyRejectsNegativeLimits(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 100, DistinctKeys: map[string]uint64{"ab": 10}},
		{Name: "b", Rows: 80, DistinctKeys: map[string]uint64{"ab": 8}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "ab", RightKey: "ab"}}
	if _, err := optimizeInnerJoinOrderWithStageFrontierLimits(relations, predicates, nil, -1, nil, nil); err == nil {
		t.Fatal("negative global frontier limit was accepted")
	}
	if _, err := optimizeInnerJoinOrderWithStageFrontierLimits(relations, predicates, nil, 0, map[int]int{2: -1}, nil); err == nil {
		t.Fatal("negative stage frontier limit was accepted")
	}
}
