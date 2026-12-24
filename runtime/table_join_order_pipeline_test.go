package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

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

func TestBuildInnerJoinPipelineRejectsNilTablesAndMalformedCompositeKeys(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "left_a"}, {Name: "left_b"}}, []Value{
		mustRecord(t,
			RecordField{Name: "left_a", Value: NumberFromInt64(1)},
			RecordField{Name: "left_b", Value: NumberFromInt64(2)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "right_a"}, {Name: "right_b"}}, []Value{
		mustRecord(t,
			RecordField{Name: "right_a", Value: NumberFromInt64(1)},
			RecordField{Name: "right_b", Value: NumberFromInt64(2)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	relations := []JoinOrderRelation{{Name: "left"}, {Name: "right"}}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}
	valid := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"left_a", "left_b"},
		RightKeys: []string{"right_a", "right_b"},
	}}

	if _, err := BuildInnerJoinPipeline([]*Table{left, nil}, relations, valid, plan); err == nil {
		t.Fatal("expected nil input table to be rejected")
	}

	mismatchedKeyCounts := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"left_a", "left_b"},
		RightKeys: []string{"right_a"},
	}}
	if _, err := BuildInnerJoinPipeline([]*Table{left, right}, relations, mismatchedKeyCounts, plan); err == nil {
		t.Fatal("expected unequal composite key counts to be rejected")
	}

	emptyKeyComponent := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"left_a", ""},
		RightKeys: []string{"right_a", "right_b"},
	}}
	if _, err := BuildInnerJoinPipeline([]*Table{left, right}, relations, emptyKeyComponent, plan); err == nil {
		t.Fatal("expected empty composite key component to be rejected")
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
	plan := JoinOrderPlan{RelationOrder:[]int{0,1}, EstimatedRowsAfterStep:[]uint64{1}}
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
	expectedNodeIDs, err := JoinNodeIDsInExecutionOrder(pipeline.Plan())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(snapshot.JoinOrderJoinNodeIDsInExecutionOrder, expectedNodeIDs) {
		t.Fatalf("snapshot Join node IDs = %v, want %v", snapshot.JoinOrderJoinNodeIDsInExecutionOrder, expectedNodeIDs)
	}
	for _, nodeID := range expectedNodeIDs {
		nodeStats, exists := snapshot.Nodes[nodeID]
		if !exists || !nodeStats.RowsOutObserved {
			t.Fatalf("Join node %q has no directly attributed output observation: %+v", nodeID, nodeStats)
		}
	}
	exactPhysicalJoins := 0
	for _, physical := range snapshot.PhysicalNodes {
		if physical.Iterator == "StreamJoin" && physical.MappingStatus == "exact" && len(physical.LogicalNodeIDsByOperation["Join"]) == 1 {
			exactPhysicalJoins++
		}
	}
	if exactPhysicalJoins != len(expectedNodeIDs) {
		t.Fatalf("exact physical Join mappings = %d, want %d (physical nodes: %+v)", exactPhysicalJoins, len(expectedNodeIDs), snapshot.PhysicalNodes)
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
	report, err := AnalyzeJoinExecutionReportForBuiltPlan(plan, pipeline.Plan(), snapshot)
	if err != nil {
		t.Fatalf("detailed built-plan execution report: %v", err)
	}
	if report.PlanID != planID || report.ExecutionID != snapshot.ExecutionID || len(report.Stages) != 1 {
		t.Fatalf("unexpected execution report identity or stage count: %+v", report)
	}
	stage := report.Stages[0]
	if stage.Ordinal != 1 || stage.RelationIndex != 1 || stage.NodeID != expectedNodeIDs[0] ||
		stage.EstimatedRows != 1 || stage.ActualRows != 1 || !stage.Operator.RowsOutObserved {
		t.Fatalf("unexpected stage feedback: %+v", stage)
	}
	report.RelationOrder[0] = 99
	report.Stages[0].PredicateIndexes[0] = 99
	if snapshot.JoinOrderRelationOrder[0] == 99 || snapshot.JoinOrderExecutionSteps[0].PredicateIndexes[0] == 99 {
		t.Fatal("execution report must not alias snapshot descriptor slices")
	}

	wrongPlan := JoinOrderPlan{RelationOrder:[]int{1,0}}
	if _, _, err := pipeline.IterateWithBuiltJoinPlanStats(wrongPlan); err == nil {
		t.Fatal("expected mismatched optimizer order to be rejected")
	}

	// Each public snapshot must own every descriptor slice, including the
	// nested predicate indexes, rather than sharing storage with later reads.
	baseline := stats.Snapshot()
	firstSnapshot := stats.Snapshot()
	firstSnapshot.JoinOrderRelationOrder[0] = 99
	firstSnapshot.JoinOrderExecutionSteps[0].PredicateIndexes[0] = 99
	firstSnapshot.JoinOrderJoinNodeIDsInExecutionOrder[0] = "forged-node"
	secondSnapshot := stats.Snapshot()
	if !reflect.DeepEqual(secondSnapshot.JoinOrderRelationOrder, baseline.JoinOrderRelationOrder) ||
		!reflect.DeepEqual(secondSnapshot.JoinOrderExecutionSteps, baseline.JoinOrderExecutionSteps) ||
		!reflect.DeepEqual(secondSnapshot.JoinOrderJoinNodeIDsInExecutionOrder, baseline.JoinOrderJoinNodeIDsInExecutionOrder) {
		t.Fatalf("mutating one snapshot changed a later snapshot: baseline=%+v later=%+v", baseline, secondSnapshot)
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
	snapshot = stats.Snapshot()
	if len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder) == 0 {
		t.Fatal("expected builder descriptor to carry logical Join node IDs")
	}
	snapshot.JoinOrderJoinNodeIDsInExecutionOrder[0] = "forged-node"
	if _, _, err := AnalyzeJoinExecutionFeedbackFromBuiltPlan("forged", plan, pipeline.Plan(), snapshot); err == nil {
		t.Fatal("expected forged logical Join node mapping to be rejected")
	}

	tamperCases := []struct {
		name string
		mutate func(*TableExecutionStatsSnapshot)
	}{
		{
			name: "step ordinal",
			mutate: func(snapshot *TableExecutionStatsSnapshot) {
				snapshot.JoinOrderExecutionSteps[0].Ordinal++
			},
		},
		{
			name: "step relation index",
			mutate: func(snapshot *TableExecutionStatsSnapshot) {
				snapshot.JoinOrderExecutionSteps[0].RelationIndex = 0
			},
		},
		{
			name: "predicate index",
			mutate: func(snapshot *TableExecutionStatsSnapshot) {
				snapshot.JoinOrderExecutionSteps[0].PredicateIndexes[0]++
			},
		},
	}
	for _, test := range tamperCases {
		t.Run(test.name, func(t *testing.T) {
			tampered := stats.Snapshot()
			test.mutate(&tampered)
			if err := ValidateJoinOrderExecutionSnapshot(plan, tampered); err == nil {
				t.Fatalf("expected tampered %s to be rejected", test.name)
			}
		})
	}
}

func TestBuildInnerJoinPipelineDifferentOrdersProduceEquivalentRows(t *testing.T) {
	makeTable := func(columns []string, rows [][]int64) *Table {
		t.Helper()
		schema := make([]TableColumn, len(columns))
		values := make([]Value, len(rows))
		for i, name := range columns { schema[i] = TableColumn{Name:name} }
		for rowIndex, row := range rows {
			fields := make([]RecordField, len(columns))
			for columnIndex, name := range columns {
				fields[columnIndex] = RecordField{Name:name, Value:NumberFromInt64(row[columnIndex])}
			}
			value, err := RecordValue(fields...)
			if err != nil { t.Fatal(err) }
			values[rowIndex] = value
		}
		table, err := NewTable(schema, values)
		if err != nil { t.Fatal(err) }
		return table
	}
	tables := []*Table{
		makeTable([]string{"a_b","a_c"}, [][]int64{{1,10},{2,20},{3,30}}),
		makeTable([]string{"b_a","b_c"}, [][]int64{{1,10},{2,99},{3,30},{4,40}}),
		makeTable([]string{"c_a","c_b"}, [][]int64{{10,10},{20,2},{30,30},{40,4}}),
	}
	relations := []JoinOrderRelation{{Name:"A"},{Name:"B"},{Name:"C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation:0,RightRelation:1,LeftKey:"a_b",RightKey:"b_a"},
		{LeftRelation:0,RightRelation:2,LeftKey:"a_c",RightKey:"c_a"},
		{LeftRelation:1,RightRelation:2,LeftKey:"b_c",RightKey:"c_b"},
	}
	// Exercise every optimizer permutation so each predicate can encounter either
	// endpoint as the newly joined relation, including multi-edge accumulated joins.
	orders := [][]int{{0,1,2},{0,2,1},{1,0,2},{1,2,0},{2,0,1},{2,1,0}}
	var canonical [][]string
	var orderMismatches []string
	var executionSnapshots []TableExecutionStatsSnapshot
	for orderIndex, order := range orders {
		pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates, JoinOrderPlan{RelationOrder:order})
		if err != nil { t.Fatalf("order %v: %v", order, err) }
		iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(JoinOrderPlan{RelationOrder: append([]int(nil), order...)})
		if err != nil { t.Fatalf("order %v iterate: %v", order, err) }
		var rows [][]string
		for {
			row, ok, nextErr := iterator.Next(NewEvaluationContext())
			if nextErr != nil { t.Fatalf("order %v next: %v", order, nextErr) }
			if !ok { break }
			fields, fieldsErr := row.FieldsWithContext(NewEvaluationContext())
			if fieldsErr != nil { t.Fatalf("order %v fields: %v", order, fieldsErr) }
			parts := make([]string, len(fields))
			for i, field := range fields { parts[i] = field.Name + "=" + field.Value.String() }
			sort.Strings(parts)
			rows = append(rows, parts)
		}
		if err := iterator.Close(); err != nil { t.Fatalf("order %v close: %v", order, err) }
		sort.Slice(rows, func(i,j int) bool { return strings.Join(rows[i],"|") < strings.Join(rows[j],"|") })
		snapshot := stats.Snapshot()
		executionSnapshots = append(executionSnapshots, snapshot)
		if orderIndex == 0 { canonical = rows } else if !reflect.DeepEqual(canonical, rows) {
			orderMismatches = append(orderMismatches, fmt.Sprintf("order %v: first=%v second=%v", order, canonical, rows))
		}
	}
	if len(orderMismatches) > 0 {
		t.Fatalf("different optimizer orders produced different rows: %v; per-order execution snapshots = %+v", orderMismatches, executionSnapshots)
	}
	if len(canonical) != 2 { t.Fatalf("result rows = %d, want 2: %v; per-order execution snapshots = %+v", len(canonical), canonical, executionSnapshots) }
}

func TestBuiltJoinStatsObserveZeroRowsAtEveryStage(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name:"a_key"}}, []Value{mustRecord(t, RecordField{Name:"a_key",Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	middle, err := NewTable([]TableColumn{{Name:"b_a_key"},{Name:"b_c_key"}}, []Value{mustRecord(t,
		RecordField{Name:"b_a_key",Value:NumberFromInt64(99)},
		RecordField{Name:"b_c_key",Value:NumberFromInt64(7)},
	)})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"c_key"}}, []Value{mustRecord(t, RecordField{Name:"c_key",Value:NumberFromInt64(7)})})
	if err != nil { t.Fatal(err) }
	relations := []JoinOrderRelation{{Name:"A"},{Name:"B"},{Name:"C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation:0,RightRelation:1,LeftKey:"a_key",RightKey:"b_a_key"},
		{LeftRelation:1,RightRelation:2,LeftKey:"b_c_key",RightKey:"c_key"},
	}
	plan := JoinOrderPlan{RelationOrder:[]int{0,1,2}, EstimatedRowsAfterStep:[]uint64{0,0}}
	pipeline, err := BuildInnerJoinPipeline([]*Table{left,middle,right}, relations, predicates, plan)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(plan)
	if err != nil { t.Fatal(err) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("expected empty pipeline result, ok=%v err=%v", ok, nextErr)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	snapshot := stats.Snapshot()
	for _, nodeID := range snapshot.JoinOrderJoinNodeIDsInExecutionOrder {
		nodeStats, exists := snapshot.Nodes[nodeID]
		if !exists || !nodeStats.RowsOutObserved || nodeStats.RowsOut != 0 {
			t.Fatalf("Join node %q must report an observed zero output, exists=%v stats=%+v", nodeID, exists, nodeStats)
		}
	}
	if _, _, err := AnalyzeJoinExecutionFeedbackFromBuiltPlan("empty-result", plan, pipeline.Plan(), snapshot); err != nil {
		t.Fatalf("strict feedback must accept completed zero-row stages: %v", err)
	}
	report, err := AnalyzeJoinExecutionReportForBuiltPlan(plan, pipeline.Plan(), snapshot)
	if err != nil { t.Fatalf("zero-row execution report: %v", err) }
	if len(report.Stages) != 2 || report.Stages[0].ActualRows != 0 || report.Stages[1].ActualRows != 0 {
		t.Fatalf("zero-row stage report lost observed cardinalities: %+v", report.Stages)
	}
}

func TestBuildInnerJoinPipelineDetachesOptimizerPlanSlices(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "left_id"}}, []Value{
		mustRecord(t, RecordField{Name: "left_id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "right_id"}}, []Value{
		mustRecord(t, RecordField{Name: "right_id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	relations := []JoinOrderRelation{{Name: "left"}, {Name: "right"}}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKey: "left_id", RightKey: "right_id",
	}}
	plan := JoinOrderPlan{
		RelationOrder: []int{0, 1},
		EstimatedRowsAfterStep: []uint64{1},
	}
	originalPlan := JoinOrderPlan{
		RelationOrder: append([]int(nil), plan.RelationOrder...),
		EstimatedRowsAfterStep: append([]uint64(nil), plan.EstimatedRowsAfterStep...),
	}
	pipeline, err := BuildInnerJoinPipeline([]*Table{left, right}, relations, predicates, plan)
	if err != nil {
		t.Fatal(err)
	}

	// The builder retains an execution descriptor. Mutating the optimizer's
	// caller-owned slices after construction must not rewrite that descriptor.
	plan.RelationOrder[0] = 1
	plan.EstimatedRowsAfterStep[0] = 99

	iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(originalPlan)
	if err != nil {
		t.Fatalf("iterate with original plan after caller mutation: %v", err)
	}
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		if !ok {
			break
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot := stats.Snapshot()
	if !equalJoinOrderRelationIndexes(snapshot.JoinOrderRelationOrder, originalPlan.RelationOrder) {
		t.Fatalf("retained relation order = %v, want original %v",
			snapshot.JoinOrderRelationOrder, originalPlan.RelationOrder)
	}
	if err := ValidateJoinOrderExecutionSnapshot(originalPlan, snapshot); err != nil {
		t.Fatalf("caller mutation changed retained execution descriptor: %v", err)
	}
}


func TestValidateJoinOrderExecutionSnapshotRejectsMalformedPredicateAssignments(t *testing.T) {
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}
	validSteps := []JoinOrderExecutionStep{{
		Ordinal: 1, RelationIndex: 1, PredicateIndexes: []int{0},
	}}
	for _, tc := range []struct {
		name string
		indexes []int
	}{
		{name: "empty assignment", indexes: nil},
		{name: "negative predicate index", indexes: []int{-1}},
		{name: "duplicate predicate index", indexes: []int{0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []JoinOrderExecutionStep{{
				Ordinal: validSteps[0].Ordinal,
				RelationIndex: validSteps[0].RelationIndex,
				PredicateIndexes: append([]int(nil), tc.indexes...),
			}}
			descriptor, err := newJoinOrderExecutionDescriptor(plan, steps, []string{"join-node"})
			if err != nil {
				t.Fatal(err)
			}
			snapshot := TableExecutionStatsSnapshot{
				JoinOrderExecutionFingerprint: descriptor.Fingerprint,
				JoinOrderRelationOrder: descriptor.RelationOrder,
				JoinOrderExecutionSteps: descriptor.Steps,
				JoinOrderJoinNodeIDsInExecutionOrder: descriptor.JoinNodeIDsInExecutionOrder,
			}
			if err := ValidateJoinOrderExecutionSnapshot(plan, snapshot); err == nil {
				t.Fatalf("expected malformed predicate assignment %v to be rejected", tc.indexes)
			}
		})
	}
}
