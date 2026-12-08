package runtime

import "testing"

func TestBuildInnerJoinPipelineExecutesOptimizerOrder(t *testing.T) {
	mk := func(fields ...RecordField) Value {
		value, err := RecordValue(fields...)
		if err != nil { t.Fatal(err) }
		return value
	}
	orders, err := NewTable([]TableColumn{{Name:"customer_fk"},{Name:"region_fk"}},
		[]Value{mk(RecordField{Name:"customer_fk",Value:NumberFromInt64(7)}, RecordField{Name:"region_fk",Value:NumberFromInt64(3)})})
	if err != nil { t.Fatal(err) }
	customers, err := NewTable([]TableColumn{{Name:"customer_pk"},{Name:"customer_region_fk"}},
		[]Value{mk(RecordField{Name:"customer_pk",Value:NumberFromInt64(7)}, RecordField{Name:"customer_region_fk",Value:NumberFromInt64(3)})})
	if err != nil { t.Fatal(err) }
	regions, err := NewTable([]TableColumn{{Name:"region_pk"}},
		[]Value{mk(RecordField{Name:"region_pk",Value:NumberFromInt64(3)})})
	if err != nil { t.Fatal(err) }

	relations := []JoinOrderRelation{{Name:"orders"},{Name:"customers"},{Name:"regions"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation:0,RightRelation:1,LeftKey:"customer_fk",RightKey:"customer_pk"},
		{LeftRelation:1,RightRelation:2,LeftKey:"customer_region_fk",RightKey:"region_pk"},
		{LeftRelation:0,RightRelation:2,LeftKey:"region_fk",RightKey:"region_pk"},
	}
	pipeline, err := BuildInnerJoinPipeline([]*Table{orders,customers,regions}, relations, predicates,
		JoinOrderPlan{RelationOrder:[]int{2,1,0}})
	if err != nil { t.Fatal(err) }
	count, err := pipeline.CountRows(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if count != 1 { t.Fatalf("pipeline rows = %d, want 1", count) }
}

func TestBuildInnerJoinPipelineRejectsUnsupportedResidualAndAmbiguousColumns(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)})
	left, err := NewTable([]TableColumn{{Name:"id"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}}, []Value{mustRecord(t,RecordField{Name:"right_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	relations := []JoinOrderRelation{{Name:"left"},{Name:"right"}}
	plan := JoinOrderPlan{RelationOrder:[]int{0,1}}
	residual := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"id",RightKey:"right_id",ResidualSelectivityNumerator:1,ResidualSelectivityDenominator:2}}
	if _, err := BuildInnerJoinPipeline([]*Table{left,right},relations,residual,plan); err == nil {
		t.Fatal("expected unsupported residual predicate to be rejected")
	}
	ambiguous, err := NewTable([]TableColumn{{Name:"id"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	equality := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"id",RightKey:"id"}}
	if _, err := BuildInnerJoinPipeline([]*Table{left,ambiguous},relations,equality,plan); err == nil {
		t.Fatal("expected ambiguous input columns to be rejected")
	}
}

func TestBuildInnerJoinPipelineRejectsKeysOwnedByWrongRelation(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"left_id"}}, []Value{mustRecord(t, RecordField{Name:"left_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}}, []Value{mustRecord(t, RecordField{Name:"right_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	relations := []JoinOrderRelation{{Name:"left"},{Name:"right"}}
	// Both names exist, but the predicate metadata assigns them to the opposite
	// relation. The builder must not silently join on swapped ownership.
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"right_id",RightKey:"left_id"}}
	if _, err := BuildInnerJoinPipeline([]*Table{left,right}, relations, predicates,
		JoinOrderPlan{RelationOrder:[]int{0,1}}); err == nil {
		t.Fatal("expected mismatched key ownership to be rejected")
	}
}

func TestBuildInnerJoinPipelineBindsExecutionDescriptorToStats(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"left_id"}}, []Value{mustRecord(t, RecordField{Name:"left_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}}, []Value{mustRecord(t, RecordField{Name:"right_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	relations := []JoinOrderRelation{{Name:"left"},{Name:"right"}}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"left_id",RightKey:"right_id"}}
	plan := JoinOrderPlan{RelationOrder:[]int{0,1}}
	pipeline, err := BuildInnerJoinPipeline([]*Table{left,right}, relations, predicates, plan)
	if err != nil { t.Fatal(err) }

	iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(plan)
	if err != nil { t.Fatal(err) }
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	snapshot := stats.Snapshot()
	if snapshot.JoinOrderExecutionFingerprint == "" {
		t.Fatal("expected builder-produced execution descriptor fingerprint")
	}
	if !equalJoinOrderRelationIndexes(snapshot.JoinOrderRelationOrder, plan.RelationOrder) {
		t.Fatalf("snapshot relation order = %v, want %v", snapshot.JoinOrderRelationOrder, plan.RelationOrder)
	}
	if err := ValidateJoinOrderExecutionSnapshot(plan, snapshot); err != nil {
		t.Fatalf("validate builder descriptor: %v", err)
	}
	if _, _, err := AnalyzeJoinExecutionFeedbackFromBuiltPlan("built-plan", plan, pipeline.Plan(), snapshot); err != nil {
		t.Fatalf("strict feedback analysis: %v", err)
	}
	planID, _, _, err := AnalyzeJoinExecutionFeedbackForBuiltPlan(plan, pipeline.Plan(), snapshot)
	if err != nil || planID == "" {
		t.Fatalf("plan-identified strict feedback analysis: planID=%q err=%v", planID, err)
	}

	wrongPlan := JoinOrderPlan{RelationOrder:[]int{1,0}}
	if _, _, err := pipeline.IterateWithJoinPlanStats(wrongPlan); err == nil {
		t.Fatal("expected mismatched optimizer order to be rejected")
	}
}

func TestBuiltJoinStatsRejectsMissingOrTamperedDescriptor(t *testing.T) {
	plain, err := NewTable([]TableColumn{{Name:"id"}}, []Value{mustRecord(t, RecordField{Name:"id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	plan := JoinOrderPlan{RelationOrder:[]int{0,1}}
	if _, _, err := plain.IterateWithBuiltJoinPlanStats(plan); err == nil {
		t.Fatal("expected a table without a builder descriptor to be rejected")
	}

	left, err := NewTable([]TableColumn{{Name:"left_id"}}, []Value{mustRecord(t, RecordField{Name:"left_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"right_id"}}, []Value{mustRecord(t, RecordField{Name:"right_id",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	relations := []JoinOrderRelation{{Name:"left"},{Name:"right"}}
	predicates := []JoinOrderPredicate{{LeftRelation:0,RightRelation:1,LeftKey:"left_id",RightKey:"right_id"}}
	pipeline, err := BuildInnerJoinPipeline([]*Table{left,right}, relations, predicates, plan)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(plan)
	if err != nil { t.Fatal(err) }
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	snapshot := stats.Snapshot()
	snapshot.JoinOrderExecutionFingerprint = "tampered"
	if err := ValidateJoinOrderExecutionSnapshot(plan, snapshot); err == nil {
		t.Fatal("expected tampered descriptor fingerprint to be rejected")
	}
}
