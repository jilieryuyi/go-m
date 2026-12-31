package runtime

import "testing"

func TestBuildJoinOrderExecutionStepsFollowsOptimizerOrder(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "orders"}, {Name: "customers"}, {Name: "regions"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "customer_id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "region_id", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "region_id", RightKey: "id"},
	}
	plan := JoinOrderPlan{RelationOrder: []int{2, 1, 0}}
	steps, err := BuildJoinOrderExecutionSteps(relations, predicates, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(steps))
	}
	if steps[0].Ordinal != 1 || steps[0].RelationIndex != 1 ||
		len(steps[0].PredicateIndexes) != 1 || steps[0].PredicateIndexes[0] != 1 {
		t.Fatalf("unexpected first step: %+v", steps[0])
	}
	if steps[1].Ordinal != 2 || steps[1].RelationIndex != 0 ||
		len(steps[1].PredicateIndexes) != 2 ||
		steps[1].PredicateIndexes[0] != 0 || steps[1].PredicateIndexes[1] != 2 {
		t.Fatalf("unexpected second step: %+v", steps[1])
	}
}

func TestBuildJoinOrderExecutionStepsGroupsMultiplePredicatesInSourceOrder(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a_b1", RightKey: "b_a1"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "c_b1", RightKey: "b_c1"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "a_c", RightKey: "c_a"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "c_b2", RightKey: "b_c2"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a_b2", RightKey: "b_a2"},
	}
	steps, err := BuildJoinOrderExecutionSteps(relations, predicates,
		JoinOrderPlan{RelationOrder: []int{2, 0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %d, want 2: %+v", len(steps), steps)
	}
	if steps[0].Ordinal != 1 || steps[0].RelationIndex != 0 ||
		len(steps[0].PredicateIndexes) != 1 || steps[0].PredicateIndexes[0] != 2 {
		t.Fatalf("first step predicates = %+v, want [2]", steps[0])
	}
	wantSecond := []int{0, 1, 3, 4}
	if steps[1].Ordinal != 2 || steps[1].RelationIndex != 1 ||
		len(steps[1].PredicateIndexes) != len(wantSecond) {
		t.Fatalf("unexpected second step: %+v", steps[1])
	}
	for i, want := range wantSecond {
		if steps[1].PredicateIndexes[i] != want {
			t.Fatalf("second step predicate indexes = %v, want %v", steps[1].PredicateIndexes, wantSecond)
		}
	}
}

func TestJoinOrderExecutionDescriptorDetachesNestedSlices(t *testing.T) {
	plan := JoinOrderPlan{RelationOrder: []int{2, 0, 1}}
	steps := []JoinOrderExecutionStep{
		{Ordinal: 1, RelationIndex: 0, PredicateIndexes: []int{3, 1}},
		{Ordinal: 2, RelationIndex: 1, PredicateIndexes: []int{0, 2}},
	}
	nodeIDs := []string{"join-1", "join-2"}
	descriptor, err := newJoinOrderExecutionDescriptor(plan, steps, nodeIDs)
	if err != nil {
		t.Fatal(err)
	}

	plan.RelationOrder[0] = 99
	steps[0].PredicateIndexes[0] = 99
	nodeIDs[0] = "mutated"
	if descriptor.RelationOrder[0] != 2 ||
		descriptor.Steps[0].PredicateIndexes[0] != 3 ||
		descriptor.JoinNodeIDsInExecutionOrder[0] != "join-1" {
		t.Fatalf("descriptor aliases constructor inputs: %+v", descriptor)
	}

	clone := cloneJoinOrderExecutionDescriptor(descriptor)
	clone.RelationOrder[0] = 88
	clone.Steps[1].PredicateIndexes[0] = 88
	clone.JoinNodeIDsInExecutionOrder[0] = "clone-mutated"
	if descriptor.RelationOrder[0] != 2 ||
		descriptor.Steps[1].PredicateIndexes[0] != 0 ||
		descriptor.JoinNodeIDsInExecutionOrder[0] != "join-1" {
		t.Fatalf("cloned descriptor aliases source slices: source=%+v clone=%+v", descriptor, clone)
	}
	if cloneJoinOrderExecutionDescriptor(nil) != nil {
		t.Fatal("cloning a nil descriptor must return nil")
	}
}

func TestBuildJoinOrderExecutionStepsRejectsMalformedOrders(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "id", RightKey: "id"},
	}
	cases := []struct {
		name string
		order []int
	}{
		{name: "short", order: []int{0, 1}},
		{name: "duplicate", order: []int{0, 1, 1}},
		{name: "out of range", order: []int{0, 1, 3}},
		{name: "disconnected stage", order: []int{0, 2, 1}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := BuildJoinOrderExecutionSteps(relations, predicates,
				JoinOrderPlan{RelationOrder: test.order}); err == nil {
				t.Fatal("expected invalid join order to be rejected")
			}
		})
	}
}

func TestBuildJoinOrderExecutionStepsRejectsInvalidRelationAndPredicateEndpoints(t *testing.T) {
	validRelations := []JoinOrderRelation{{Name: "a"}, {Name: "b"}}
	validPredicate := JoinOrderPredicate{
		LeftRelation: 0, RightRelation: 1,
		LeftKey: "a_id", RightKey: "b_id",
	}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}

	tests := []struct {
		name       string
		relations  []JoinOrderRelation
		predicates []JoinOrderPredicate
	}{
		{
			name: "empty relation name",
			relations: []JoinOrderRelation{{Name: ""}, {Name: "b"}},
			predicates: []JoinOrderPredicate{validPredicate},
		},
		{
			name: "negative predicate endpoint",
			relations: validRelations,
			predicates: []JoinOrderPredicate{{
				LeftRelation: -1, RightRelation: 1,
				LeftKey: "a_id", RightKey: "b_id",
			}},
		},
		{
			name: "out of range predicate endpoint",
			relations: validRelations,
			predicates: []JoinOrderPredicate{{
				LeftRelation: 0, RightRelation: 2,
				LeftKey: "a_id", RightKey: "b_id",
			}},
		},
		{
			name: "self relation predicate",
			relations: validRelations,
			predicates: []JoinOrderPredicate{{
				LeftRelation: 0, RightRelation: 0,
				LeftKey: "a_id", RightKey: "b_id",
			}},
		},
		{
			name: "missing connecting predicate",
			relations: validRelations,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := BuildJoinOrderExecutionSteps(test.relations, test.predicates, plan); err == nil {
				t.Fatal("expected invalid relation or predicate metadata to be rejected")
			}
		})
	}
}

func TestBuildJoinOrderExecutionStepsRejectsInvalidPredicate(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "a"}, {Name: "b"}}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "id"}}
	if _, err := BuildJoinOrderExecutionSteps(relations, predicates, plan); err == nil {
		t.Fatal("expected mismatched equality key arity to be rejected")
	}
}
