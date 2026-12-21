package runtime

import ("testing"; "strings"; "fmt"; "reflect"; "sort")

func TestPlanJoinPhysicalSupportsEveryJoinKindWithoutReversingInputs(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 1000, ProbeRows: 1000,
		JoinHashDistinctKeys: 1000, JoinMaxHashBucketRows: 1,
		JoinHashIndexBytes: 4096,
	}
	kinds := []JoinKind{
		JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi,
	}
	for _, kind := range kinds {
		t.Run(joinKindName(kind), func(t *testing.T) {
			plan, err := PlanJoinPhysical(kind, stats, 1<<20)
			if err != nil { t.Fatal(err) }
			if !plan.Executable || plan.ExecutableStrategy != JoinStrategyHash {
				t.Fatalf("expected executable hash plan: %+v", plan)
			}
			if plan.Kind != kind || plan.BuildSide != JoinBuildSideRight {
				t.Fatalf("logical join orientation changed: %+v", plan)
			}
		})
	}
}

func TestPlanJoinPhysicalAdmitsNestedLoopExecutor(t *testing.T) {
	stats := TableOperatorStats{BuildRows: 2, ProbeRows: 2, CandidatePairs: 2}
	plan, err := PlanJoinPhysical(JoinKindInner, stats, 1<<20)
	if err != nil { t.Fatal(err) }
	if plan.PreferredStrategy != JoinStrategyNestedLoop {
		t.Fatalf("expected cost model to prefer nested loop: %+v", plan)
	}
	if !plan.Executable || plan.ExecutableStrategy != JoinStrategyNestedLoop {
		t.Fatalf("planner did not admit implemented nested-loop execution: %+v", plan)
	}
	if plan.Reason != "nested-loop join is executable with the current right-side materialization" {
		t.Fatalf("unexpected plan reason: %q", plan.Reason)
	}
}

func TestPlanJoinPhysicalRejectsHashWhenMemoryBudgetIsExceeded(t *testing.T) {
	stats := TableOperatorStats{
		BuildRows: 10000, ProbeRows: 10000,
		JoinHashDistinctKeys: 10000, JoinHashIndexBytes: 4096,
	}
	plan, err := PlanJoinPhysical(JoinKindLeftOuter, stats, 1024)
	if err != nil { t.Fatal(err) }
	if !plan.Executable || plan.PreferredStrategy != JoinStrategyNestedLoop || plan.ExecutableStrategy != JoinStrategyNestedLoop {
		t.Fatalf("over-budget hash plan did not select executable nested loop: %+v", plan)
	}
	if plan.MemoryBudgetBytes != 1024 {
		t.Fatalf("memory budget not retained in plan: %+v", plan)
	}
}

func TestPlanJoinPhysicalRejectsUnknownKind(t *testing.T) {
	if _, err := PlanJoinPhysical(JoinKind(255), TableOperatorStats{}, 0); err == nil {
		t.Fatal("expected unsupported join kind error")
	}
}

func TestNestedLoopJoinStatsDoNotImplyHashIndexDistribution(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	plan, err := PlanJoinPhysical(JoinKindInner, TableOperatorStats{
		BuildRows: 3, ProbeRows: 2, CandidatePairs: 6,
		CandidatePairsObserved: true,
	}, 1<<20)
	if err != nil { t.Fatal(err) }
	if plan.ExecutableStrategy != JoinStrategyNestedLoop {
		t.Fatalf("expected nested-loop plan: %+v", plan)
	}
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, plan)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := joined.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	rows := 0
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
		rows++
	}
	if rows != 2 { t.Fatalf("joined rows=%d, want 2", rows) }

	got := stats.Snapshot().Operators["Join"]
	if got.BuildRows != 3 || got.ProbeRows != 2 || got.CandidatePairs != 6 ||
		!got.CandidatePairsObserved || got.JoinHashIndexBytes != 0 ||
		got.JoinHashDistinctKeys != 0 || got.JoinHashDuplicateRows != 0 {
		t.Fatalf("nested-loop telemetry incorrectly resembles hash-index telemetry: %#v", got)
	}
	cost := EstimateJoinCostFromOperatorStats(got)
	if !cost.HasObservedCandidates || cost.ObservedCandidatePairs != 6 ||
		cost.ObservedCandidateCost != 24 || cost.CandidateCost != 24 {
		t.Fatalf("observed nested-loop comparisons were not retained: %+v", cost)
	}
	if cost.HasObservedBuildDistribution || !cost.UsedHeuristicCardinality {
		t.Fatalf("nested-loop execution was misreported as an observed hash distribution: %+v", cost)
	}
	if cost.EstimatedMemoryBytes != 0 {
		t.Fatalf("nested-loop execution reported hash-index memory without an index: %+v", cost)
	}
}

func TestJoinBuildSideString(t *testing.T) {
	if JoinBuildSideRight.String() != "right" || JoinBuildSideLeft.String() != "left" {
		t.Fatal("known build sides have unstable names")
	}
	if JoinBuildSide(255).String() != "unknown(255)" {
		t.Fatal("unknown build side should remain diagnosable")
	}
}


func TestJoinLazyWithPhysicalPlanExecutesAdmittedHashPlan(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	plan, err := PlanJoinPhysical(JoinKindLeftOuter, TableOperatorStats{
		BuildRows: 100, ProbeRows: 100,
		JoinHashDistinctKeys: 100, JoinHashIndexBytes: 512,
	}, 4096)
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, plan)
	if err != nil { t.Fatal(err) }
	if !strings.Contains(joined.Plan().Details, "physical=hash, build=right") {
		t.Fatalf("physical plan not exposed in explain details: %+v", joined.Plan())
	}
	materialized, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 2 {
		t.Fatalf("left outer rows = %d, want 2", materialized.RowCount())
	}
}

func TestJoinLazyWithPhysicalPlanRejectsNonExecutablePlan(t *testing.T) {
	left, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	right, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})})
	plan, err := PlanJoinPhysical(JoinKindInner, TableOperatorStats{
		BuildRows: 2, ProbeRows: 2, CandidatePairs: 2,
	}, 1024)
	if err != nil { t.Fatal(err) }
	plan.Executable = false
	if _, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, plan); err == nil {
		t.Fatal("expected non-executable plan to be rejected")
	}
}


func TestJoinLazyWithPhysicalPlanExecutesNestedLoopForAllKinds(t *testing.T) {
	kinds := []JoinKind{
		JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi,
	}
	for _, kind := range kinds {
		t.Run(joinKindName(kind), func(t *testing.T) {
			left, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
			})
			if err != nil { t.Fatal(err) }
			right, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}),
			})
			if err != nil { t.Fatal(err) }
			plan, err := PlanJoinPhysical(kind, TableOperatorStats{
				BuildRows: 2, ProbeRows: 2, CandidatePairs: 2,
			}, 1<<20)
			if err != nil { t.Fatal(err) }
			if !plan.Executable || plan.ExecutableStrategy != JoinStrategyNestedLoop {
				t.Fatalf("expected nested-loop plan: %+v", plan)
			}
			joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, plan)
			if err != nil { t.Fatal(err) }
			materialized, err := joined.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			want := map[JoinKind]int{
				JoinKindInner: 1, JoinKindLeftOuter: 2, JoinKindRightOuter: 2, JoinKindFullOuter: 3,
				JoinKindLeftAnti: 1, JoinKindRightAnti: 1, JoinKindLeftSemi: 1, JoinKindRightSemi: 1,
			}[kind]
			if materialized.RowCount() != want {
				t.Fatalf("nested-loop %s rows = %d, want %d", joinKindName(kind), materialized.RowCount(), want)
			}
			if !strings.Contains(joined.Plan().Details, "physical=nested-loop") {
				t.Fatalf("physical nested-loop choice missing from plan: %+v", joined.Plan())
			}
		})
	}
}


func TestNestedLoopJoinPreservesDuplicateKeyMultiplicityAndOrder(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	plan, err := PlanJoinPhysical(JoinKindInner, TableOperatorStats{
		BuildRows: 2, ProbeRows: 2, CandidatePairs: 2,
	}, 1<<20)
	if err != nil { t.Fatal(err) }
	if plan.ExecutableStrategy != JoinStrategyNestedLoop { t.Fatalf("expected nested-loop strategy: %+v", plan) }
	joined, err := left.JoinLazyWithPhysicalPlan(right, []string{"id"}, []string{"key"}, plan)
	if err != nil { t.Fatal(err) }
	result, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 4 {
		t.Fatalf("duplicate-key join produced %d rows, want cartesian multiplicity 4", result.RowCount())
	}
}


func TestHashAndNestedLoopJoinProduceIdenticalRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "left_ordinal", Value: NumberFromInt64(0)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "left_ordinal", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "left_ordinal", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)}, RecordField{Name: "left_ordinal", Value: NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "right_ordinal", Value: NumberFromInt64(0)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "right_ordinal", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "right_ordinal", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "right_ordinal", Value: NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }

	kinds := []JoinKind{
		JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi,
	}
	serialize := func(table *Table) ([]string, error) {
		rows := make([]string, len(table.rows))
		for i, row := range table.rows {
			fields := make([]string, 0, len(table.columns))
			for _, column := range table.columns {
				value, found, fieldErr := row.FieldWithContext(column.Name, NewEvaluationContext())
				if fieldErr != nil { return nil, fieldErr }
				if !found { return nil, fmt.Errorf("row %d missing output field %q", i, column.Name) }
				fields = append(fields, column.Name+"="+value.String())
			}
			rows[i] = strings.Join(fields, "|")
		}
		return rows, nil
	}

	for _, kind := range kinds {
		t.Run(joinKindName(kind), func(t *testing.T) {
			hashJoin, err := left.joinLazyWithStrategy(right, []string{"id"}, []string{"key"}, kind, JoinStrategyHash)
			if err != nil { t.Fatal(err) }
			nestedJoin, err := left.joinLazyWithStrategy(right, []string{"id"}, []string{"key"}, kind, JoinStrategyNestedLoop)
			if err != nil { t.Fatal(err) }
			hashRows, err := hashJoin.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			nestedRows, err := nestedJoin.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			hashSerialized, err := serialize(hashRows)
			if err != nil { t.Fatal(err) }
			nestedSerialized, err := serialize(nestedRows)
			if err != nil { t.Fatal(err) }
			if len(hashSerialized) != len(nestedSerialized) {
				t.Fatalf("row count differs: hash=%d nested-loop=%d", len(hashSerialized), len(nestedSerialized))
			}
			for i := range hashSerialized {
				if hashSerialized[i] != nestedSerialized[i] {
					t.Fatalf("row %d differs: hash=%q nested-loop=%q", i, hashSerialized[i], nestedSerialized[i])
				}
			}
		})
	}
}



func TestJoinOrderValueFrequencyForJoinedKeysSharesImmutableBuckets(t *testing.T) {
	distribution := map[string]uint64{"a": 3, "b": 2}
	got := joinOrderValueFrequencyForJoinedKeys("left:key", "right:key", distribution)
	if len(got) != 2 {
		t.Fatalf("key distribution map size = %d, want 2", len(got))
	}
	left, leftOK := got["left:key"]
	right, rightOK := got["right:key"]
	if !leftOK || !rightOK {
		t.Fatalf("missing equivalent key distributions: %#v", got)
	}
	// The exact result is immutable after publication; both identities share
	// the same bucket map rather than cloning every value-frequency entry.
	left["c"] = 1
	if right["c"] != 1 {
		t.Fatalf("equivalent keys do not share the immutable bucket map: %#v", got)
	}
	if distribution["c"] != 1 {
		t.Fatalf("derived distribution unexpectedly copied caller-owned data")
	}
}



func TestJoinOrderStatsNeedRowCap(t *testing.T) {
	tests := []struct {
		name string
		state joinOrderDPState
		nextRows uint64
		want bool
	}{
		{name: "initial state must establish bound", state: joinOrderDPState{rows: 100}, nextRows: 100, want: false},
		{name: "bounded state with same rows", state: joinOrderDPState{rows: 100, statisticsBoundedByRows: true}, nextRows: 100, want: false},
		{name: "bounded state with more rows", state: joinOrderDPState{rows: 100, statisticsBoundedByRows: true}, nextRows: 150, want: false},
		{name: "bounded state with fewer rows", state: joinOrderDPState{rows: 100, statisticsBoundedByRows: true, distinct: map[string]uint64{"customer": 80}}, nextRows: 99, want: true},
		{name: "empty output still caps inherited statistics", state: joinOrderDPState{rows: 100, statisticsBoundedByRows: true, maxFrequency: map[string]uint64{"customer": 1}}, nextRows: 0, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderStatsNeedRowCap(test.state, test.nextRows); got != test.want {
				t.Fatalf("joinOrderStatsNeedRowCap() = %v, want %v", got, test.want)
			}
		})
	}
}


func TestJoinOrderStatsCopyOnWritePreservesParentState(t *testing.T) {
	parent := map[string]uint64{"unchanged": 7, "changed": 11}
	var current map[string]uint64

	if got := joinOrderStatsValue(current, parent, "unchanged"); got != 7 {
		t.Fatalf("parent fallback lookup = %d, want 7", got)
	}
	if !joinOrderStatsHas(current, parent, "unchanged") || joinOrderStatsHas(current, parent, "missing") {
		t.Fatal("parent fallback presence check is incorrect")
	}

	// Writing the same value must preserve sharing and avoid a private copy.
	setJoinOrderStatsValue(&current, parent, "unchanged", 7, 0)
	if current != nil {
		t.Fatal("unchanged value unexpectedly allocated a branch map")
	}

	// The first real mutation copies the parent; later writes stay branch-local.
	setJoinOrderStatsValue(&current, parent, "changed", 3, 0)
	setJoinOrderStatsValue(&current, parent, "added", 5, 0)
	if parent["changed"] != 11 {
		t.Fatalf("parent map was mutated: changed=%d", parent["changed"])
	}
	if current["changed"] != 3 || current["added"] != 5 || current["unchanged"] != 7 {
		t.Fatalf("branch map lost values after copy-on-write: %#v", current)
	}
	if got := joinOrderStatsValue(current, parent, "added"); got != 5 {
		t.Fatalf("branch lookup = %d, want 5", got)
	}
}


func TestJoinOrderStatsCopyOnWritePreservesZeroValuePresence(t *testing.T) {
	parent := map[string]uint64{"present-zero": 0}
	var branch map[string]uint64

	if !joinOrderStatsHas(branch, parent, "present-zero") {
		t.Fatal("present zero-valued parent key was reported absent")
	}
	if joinOrderStatsHas(branch, parent, "missing") {
		t.Fatal("missing parent key was reported present")
	}
	setJoinOrderStatsValue(&branch, parent, "present-zero", 0, 0)
	if branch != nil {
		t.Fatal("writing an unchanged zero value unexpectedly copied the parent")
	}
	setJoinOrderStatsValue(&branch, parent, "new-zero", 0, 0)
	if branch == nil || !joinOrderStatsHas(branch, parent, "new-zero") {
		t.Fatal("new zero-valued key was not retained in the branch")
	}
	if _, exists := parent["new-zero"]; exists {
		t.Fatal("new zero-valued key leaked into the parent")
	}
	if !joinOrderStatsHas(branch, parent, "present-zero") || joinOrderStatsValue(branch, parent, "present-zero") != 0 {
		t.Fatal("branch copy lost inherited zero-valued key")
	}
}

func TestJoinOrderStatsCopyOnWriteSiblingBranchesRemainIsolated(t *testing.T) {
	parent := map[string]uint64{"shared": 9, "left": 4, "right": 6}
	var leftBranch, rightBranch map[string]uint64

	setJoinOrderStatsValue(&leftBranch, parent, "left", 2, 0)
	setJoinOrderStatsValue(&leftBranch, parent, "left-only", 3, 0)
	setJoinOrderStatsValue(&rightBranch, parent, "right", 1, 0)
	setJoinOrderStatsValue(&rightBranch, parent, "right-only", 5, 0)

	if parent["left"] != 4 || parent["right"] != 6 {
		t.Fatalf("parent mutated by child branch: %#v", parent)
	}
	if leftBranch["left"] != 2 || leftBranch["left-only"] != 3 {
		t.Fatalf("left branch has unexpected values: %#v", leftBranch)
	}
	if _, exists := leftBranch["right-only"]; exists {
		t.Fatalf("right branch leaked into left branch: %#v", leftBranch)
	}
	if rightBranch["right"] != 1 || rightBranch["right-only"] != 5 {
		t.Fatalf("right branch has unexpected values: %#v", rightBranch)
	}
	if _, exists := rightBranch["left-only"]; exists {
		t.Fatalf("left branch leaked into right branch: %#v", rightBranch)
	}
	if leftBranch["shared"] != 9 || rightBranch["shared"] != 9 {
		t.Fatal("unchanged parent values were not preserved in both branches")
	}
}


func TestOptimizeInnerJoinOrderReducesIntermediateWork(t *testing.T) {
	// Joining medium and small first is exactly as expensive as joining small
	// and medium first, so the plan is decided by the stable relation-name
	// tie-break rather than by caller slice indexes. Name the relations so the
	// name ordering agrees with the intended size ordering.
	relations := []JoinOrderRelation{
		{Name: "zeta_large", Rows: 1000, DistinctKeys: map[string]uint64{"k": 1000}},
		{Name: "mu_medium", Rows: 100, DistinctKeys: map[string]uint64{"k": 100}},
		{Name: "alpha_small", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	}
	got, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(got.RelationOrder) != 3 || got.RelationOrder[0] != 2 || got.RelationOrder[1] != 1 || got.RelationOrder[2] != 0 {
		t.Fatalf("optimizer order=%v, want [2 1 0]", got.RelationOrder)
	}
	if len(got.EstimatedRowsAfterStep) != 2 || got.EstimatedRowsAfterStep[0] != 10 || got.EstimatedRowsAfterStep[1] != 10 {
		t.Fatalf("unexpected intermediate cardinalities: %+v", got)
	}
	if len(got.EstimatedJoinKeyDistinctAfterStep) != 2 ||
		got.EstimatedJoinKeyDistinctAfterStep[0] != 10 ||
		got.EstimatedJoinKeyDistinctAfterStep[1] != 10 {
		t.Fatalf("join-key NDV was not propagated across intermediate results: %+v", got)
	}
	if got.EstimatedWork == 0 || !got.UsedHeuristic {
		t.Fatalf("plan omitted estimated work/heuristic marker: %+v", got)
	}
}

func TestOptimizeInnerJoinOrderRejectsUnsafeOrInvalidGraphs(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}},
		{Name: "b", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}},
		{Name: "c", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}},
	}
	if _, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
	}); err == nil {
		t.Fatal("expected disconnected graph to be rejected")
	}
	if plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 2, RightRelation: 0, LeftKey: "k", RightKey: "k"},
	}); err != nil {
		t.Fatalf("connected cyclic predicate graph should be optimized: %v", err)
	} else if len(plan.RelationOrder) != 3 || !plan.UsedHeuristic {
		t.Fatalf("unexpected cyclic graph plan: %+v", plan)
	}
	if _, err := OptimizeInnerJoinOrder(relations[:2], []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 0, LeftKey: "k", RightKey: "k"},
	}); err == nil {
		t.Fatal("expected self-join predicate to be rejected")
	}
	if _, err := OptimizeInnerJoinOrder(make([]JoinOrderRelation, 13), nil); err == nil {
		t.Fatal("expected components larger than twelve relations to be rejected")
	}
}


func TestOptimizeInnerJoinOrderSupportsCompositeEqualityKeys(t *testing.T) {
	const leftCompositeKey = "country\x1fcustomer_id"
	const rightCompositeKey = "country_code\x1fid"
	relations := []JoinOrderRelation{
		{Name: "orders", Rows: 1000, DistinctKeys: map[string]uint64{leftCompositeKey: 100}},
		{Name: "customers", Rows: 100, DistinctKeys: map[string]uint64{rightCompositeKey: 20}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"country", "customer_id"},
		RightKeys: []string{"country_code", "id"},
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.RelationOrder) != 2 || len(plan.EstimatedRowsAfterStep) != 1 {
		t.Fatalf("unexpected composite-key plan: %+v", plan)
	}
	if plan.EstimatedRowsAfterStep[0] != 1000 || plan.EstimatedJoinKeyDistinctAfterStep[0] != 20 {
		t.Fatalf("composite NDV was not used/propagated: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderRejectsMalformedCompositeKeys(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 10}, {Name: "b", Rows: 10},
	}
	_, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"country", "id"}, RightKeys: []string{"country_code"},
	}})
	if err == nil { t.Fatal("expected mismatched composite key arity to be rejected") }
	_, err = OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"country", ""}, RightKeys: []string{"country_code", "id"},
	}})
	if err == nil { t.Fatal("expected empty composite key column to be rejected") }
}


func TestOptimizeInnerJoinOrderAppliesResidualSelectivity(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "events", Rows: 1000, DistinctKeys: map[string]uint64{"tenant_id": 100}},
		{Name: "tenants", Rows: 100, DistinctKeys: map[string]uint64{"id": 20}},
	}
	predicate := JoinOrderPredicate{
		LeftRelation: 0, RightRelation: 1, LeftKey: "tenant_id", RightKey: "id",
		ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 10,
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{predicate})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 100 {
		t.Fatalf("residual selectivity was not applied: %+v", plan)
	}
	if !plan.UsedHeuristic { t.Fatal("residual selectivity must be marked as heuristic") }

	predicate.ResidualSelectivityNumerator = 0
	plan, err = OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{predicate})
	if err != nil { t.Fatal(err) }
	if plan.EstimatedRowsAfterStep[0] != 0 {
		t.Fatalf("zero selectivity should produce zero rows: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderRejectsInvalidResidualSelectivity(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "a", Rows: 10}, {Name: "b", Rows: 10}}
	_, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualSelectivityNumerator: 11, ResidualSelectivityDenominator: 10,
	}})
	if err == nil { t.Fatal("expected selectivity greater than one to be rejected") }
}


func TestOptimizeInnerJoinOrderRejectsResidualNumeratorWithoutDenominator(t *testing.T) {
	relations := []JoinOrderRelation{{Name: "a", Rows: 10}, {Name: "b", Rows: 10}}
	_, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualSelectivityNumerator: 1,
	}})
	if err == nil { t.Fatal("expected numerator without denominator to be rejected") }
}


func TestApplyJoinResidualSelectivityAvoidsIntermediateOverflow(t *testing.T) {
	const max = ^uint64(0)
	got := applyJoinResidualSelectivity(max, 1, 2)
	if got != max/2 {
		t.Fatalf("overflow-safe ratio=%d, want %d", got, max/2)
	}
	if got := applyJoinResidualSelectivity(max, 2, 2); got != max {
		t.Fatalf("identity ratio=%d, want %d", got, max)
	}
}


func TestOptimizeInnerJoinOrderUsesAllPredicatesBetweenRelations(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 1000, DistinctKeys: map[string]uint64{
			"tenant": 100, "region": 10,
		}},
		{Name: "right", Rows: 1000, DistinctKeys: map[string]uint64{
			"tenant_id": 100, "region_code": 10,
		}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "tenant", RightKey: "tenant_id"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region_code"},
	})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 1000 {
		t.Fatalf("second equality predicate was not applied to cardinality: %+v", plan)
	}
	if !plan.UsedHeuristic { t.Fatal("multiple equality constraints must be marked heuristic") }
}

func TestOptimizeInnerJoinOrderSupportsTwelveRelations(t *testing.T) {
	const count = 12
	relations := make([]JoinOrderRelation, count)
	predicates := make([]JoinOrderPredicate, 0, count-1)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("r%d", i), Rows: uint64(100 + i),
			DistinctKeys: map[string]uint64{"k": uint64(10 + i)}}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i-1, RightRelation: i, LeftKey: "k", RightKey: "k",
			})
		}
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(plan.RelationOrder) != count || len(plan.EstimatedRowsAfterStep) != count-1 {
		t.Fatalf("unexpected 12-relation plan: %+v", plan)
	}
}



func TestJoinOrderStateSignatureDistinguishesPathDependentStatistics(t *testing.T) {
	left := joinOrderDPState{rows: 100, distinct: map[string]uint64{"0:id": 10, "1:key": 20}}
	same := joinOrderDPState{rows: 100, distinct: map[string]uint64{"1:key": 20, "0:id": 10}}
	differentNDV := joinOrderDPState{rows: 100, distinct: map[string]uint64{"0:id": 9, "1:key": 20}}
	differentRows := joinOrderDPState{rows: 99, distinct: map[string]uint64{"0:id": 10, "1:key": 20}}
	if joinOrderStateSignature(left) != joinOrderStateSignature(same) {
		t.Fatal("state signature must not depend on Go map iteration order")
	}
	if joinOrderStateSignature(left) == joinOrderStateSignature(differentNDV) {
		t.Fatal("state signature must include propagated NDV values")
	}
	if joinOrderStateSignature(left) == joinOrderStateSignature(differentRows) {
		t.Fatal("state signature must include intermediate row count")
	}
}


func TestJoinOrderStateSignatureIncludesAllPathDependentStatistics(t *testing.T) {
	base := joinOrderDPState{
		rows: 100,
		distinct: map[string]uint64{"0:id": 10},
		maxFrequency: map[string]uint64{"0:id": 20, "1:untracked": 7},
		valueFrequency: map[string]map[string]uint64{
			"0:id": {"a": 6, "b": 4},
		},
	}
	baseSignature := joinOrderStateSignature(base)
	cases := []struct {
		name string
		mutate func(*joinOrderDPState)
	}{
		{name: "tracked maximum frequency", mutate: func(state *joinOrderDPState) {
			state.maxFrequency["0:id"] = 19
		}},
		{name: "untracked maximum frequency", mutate: func(state *joinOrderDPState) {
			state.maxFrequency["1:untracked"] = 6
		}},
		{name: "value frequency", mutate: func(state *joinOrderDPState) {
			state.valueFrequency["0:id"]["a"] = 5
		}},
		{name: "feedback lineage", mutate: func(state *joinOrderDPState) {
			state.feedbackApplied = true
		}},
		{name: "heuristic lineage", mutate: func(state *joinOrderDPState) {
			state.heuristic = true
		}},
		{name: "confidence lineage", mutate: func(state *joinOrderDPState) {
			state.confidenceLineage = 1
		}},
		{name: "evidence lineage", mutate: func(state *joinOrderDPState) {
			state.evidenceLineage = 1
		}},
		{name: "coverage lineage", mutate: func(state *joinOrderDPState) {
			state.coverageLineage = "01"
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			state := joinOrderDPState{
				rows: base.rows,
				heuristic: base.heuristic,
				confidenceLineage: base.confidenceLineage,
				evidenceLineage: base.evidenceLineage,
				coverageLineage: base.coverageLineage,
				feedbackApplied: base.feedbackApplied,
				distinct: map[string]uint64{"0:id": 10},
				maxFrequency: map[string]uint64{"0:id": 20, "1:untracked": 7},
				valueFrequency: map[string]map[string]uint64{"0:id": {"a": 6, "b": 4}},
			}
			test.mutate(&state)
			if got := joinOrderStateSignature(state); got == baseSignature {
				t.Fatalf("state signature did not distinguish changed %s", test.name)
			}
		})
	}
}

func TestOptimizeInnerJoinOrderIsIndependentOfPredicateInputOrder(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "orders", Rows: 10000, DistinctKeys: map[string]uint64{
			"tenant": 1000, "region": 20, // status NDV intentionally unknown
		}},
		{Name: "tenants", Rows: 1000, DistinctKeys: map[string]uint64{
			"id": 1000, "region_code": 20, // state NDV intentionally unknown
		}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "tenant", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "region", RightKey: "region_code",
			ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "status", RightKey: "state"},
	}
	want, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}

	// Exercise every ordering, not only the forward/reverse pair. Equal-rank
	// predicates must be resolved by their canonical identity, not input order.
	permutations := [][]int{
		{0, 1, 2}, {0, 2, 1}, {1, 0, 2},
		{1, 2, 0}, {2, 0, 1}, {2, 1, 0},
	}
	for _, permutation := range permutations {
		reordered := make([]JoinOrderPredicate, len(permutation))
		for i, index := range permutation {
			reordered[i] = predicates[index]
		}
		got, err := OptimizeInnerJoinOrder(relations, reordered)
		if err != nil {
			t.Fatalf("permutation %v: %v", permutation, err)
		}
		// Predicate indexes are positional, so permuting the input necessarily
		// renumbers them. Compare the two plans without that positional field
		// and with the per-predicate evidence in identity order, which is what
		// "same plan regardless of input order" actually claims.
		if !reflect.DeepEqual(normalizeJoinOrderPlanForTest(want), normalizeJoinOrderPlanForTest(got)) {
			t.Fatalf("permutation %v changed the plan:\nwant: %+v\n got: %+v", permutation, want, got)
		}
	}
}

// normalizeJoinOrderPlanForTest clears positional predicate indexes and orders
// the per-predicate evidence by its identity so plans produced from permuted
// predicate slices compare equal.
func normalizeJoinOrderPlanForTest(plan JoinOrderPlan) JoinOrderPlan {
	evidence := make([]JoinPredicateStatisticsEvidence, len(plan.StatisticsEvidence))
	copy(evidence, plan.StatisticsEvidence)
	for i := range evidence { evidence[i].PredicateIndex = 0 }
	sort.Slice(evidence, func(i, j int) bool {
		left, right := evidence[i], evidence[j]
		if left.LeftRelation != right.LeftRelation { return left.LeftRelation < right.LeftRelation }
		if left.RightRelation != right.RightRelation { return left.RightRelation < right.RightRelation }
		if left.LeftKey != right.LeftKey { return left.LeftKey < right.LeftKey }
		return left.RightKey < right.RightKey
	})
	plan.StatisticsEvidence = evidence
	return plan
}


func TestOptimizeInnerJoinOrderMatchesExhaustiveUniqueKeyWorkOracle(t *testing.T) {
	// Eight relations own nested prefixes of the same unique-key domain.
	// Consequently, joining any connected prefix has exactly the minimum
	// row count among its members, independent of execution order. Exhaustive
	// enumeration checks every connected left-deep order in this search space.
	rowCounts := []uint64{83, 7, 41, 19, 3, 57, 11, 29}
	relations := make([]JoinOrderRelation, len(rowCounts))
	predicates := make([]JoinOrderPredicate, 0, len(rowCounts)-1)
	for i, rows := range rowCounts {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("r%d", i), Rows: rows,
			DistinctKeys: map[string]uint64{"k": rows},
		}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1, RightRelation: i,
				LeftKey: "k", RightKey: "k",
			})
		}
	}

	var bestWork uint64
	bestSet := false
	var bestOrder []int
	var enumerate func([]int, []bool, uint64, uint64)
	enumerate = func(order []int, used []bool, currentRows, work uint64) {
		if len(order) == len(relations) {
			if !bestSet || work < bestWork ||
				(work == bestWork && joinOrderLexicographicallyLess(order, bestOrder)) {
				bestSet, bestWork = true, work
				bestOrder = append([]int(nil), order...)
			}
			return
		}
		candidates := make([]int, 0, 2)
		if len(order) == 0 {
			for i := range relations {
				candidates = append(candidates, i)
			}
		} else {
			// A connected prefix can be extended from any selected vertex,
			// not merely from the relation appended in the previous step.
			frontier := make([]bool, len(relations))
			for _, selected := range order {
				for _, predicate := range predicates {
					other := -1
					if predicate.LeftRelation == selected {
						other = predicate.RightRelation
					} else if predicate.RightRelation == selected {
						other = predicate.LeftRelation
					}
					if other >= 0 && !used[other] {
						frontier[other] = true
					}
				}
			}
			for candidate, available := range frontier {
				if available {
					candidates = append(candidates, candidate)
				}
			}

		}
		for _, candidate := range candidates {
			nextRows := rowCounts[candidate]
			if len(order) > 0 && currentRows < nextRows {
				nextRows = currentRows
			}
			nextWork := work
			if len(order) > 0 {
				nextWork = saturatingAdd(nextWork, saturatingMul(currentRows, rowCounts[candidate]))
				nextWork = saturatingAdd(nextWork, nextRows)
			}
			used[candidate] = true
			enumerate(append(order, candidate), used, nextRows, nextWork)
			used[candidate] = false
		}
	}
	enumerate(nil, make([]bool, len(relations)), 0, 0)

	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if !bestSet {
		t.Fatal("oracle did not enumerate a connected order")
	}
	if plan.EstimatedWork != bestWork {
		t.Fatalf("optimizer estimated work=%d, exhaustive oracle minimum=%d; optimizer order=%v oracle order=%v",
			plan.EstimatedWork, bestWork, plan.RelationOrder, bestOrder)
	}
	if !reflect.DeepEqual(plan.RelationOrder, bestOrder) {
		t.Fatalf("optimizer order=%v, exhaustive lexicographic optimum=%v",
			plan.RelationOrder, bestOrder)
	}
}


func TestOptimizeInnerJoinOrderReportsUniformEstimateUnderHotKeySkew(t *testing.T) {
	leftKeys := make([]int64, 0, 100)
	rightKeys := make([]int64, 0, 100)
	for i := 0; i < 91; i++ {
		leftKeys = append(leftKeys, 1)
		rightKeys = append(rightKeys, 1)
	}
	for key := int64(2); key <= 10; key++ {
		leftKeys = append(leftKeys, key)
		rightKeys = append(rightKeys, key)
	}
	exactRows := exactJoinCardinalityFromFrequencies(
		frequencyMapForJoinOracle(leftKeys),
		frequencyMapForJoinOracle(rightKeys),
	)
	if exactRows != 8290 {
		t.Fatalf("skew oracle rows=%d, want 8290", exactRows)
	}

	plan, err := OptimizeInnerJoinOrder(
		[]JoinOrderRelation{
			{Name: "left", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}},
			{Name: "right", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}},
		},
		[]JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 1000 {
		t.Fatalf("uniform NDV estimate=%v, want 1000", plan.EstimatedRowsAfterStep)
	}
	if !plan.UsedHeuristic {
		t.Fatal("uniform NDV estimate must be marked heuristic when frequency distribution is unavailable")
	}
	if plan.EstimatedRowsAfterStep[0] == exactRows {
		t.Fatal("fixture must expose the error caused by ignoring hot-key frequency")
	}
}


func TestOptimizeInnerJoinOrderPropagatesHotKeySkewRisk(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100,
			DistinctKeys: map[string]uint64{"k": 10},
			MaxKeyFrequency: map[string]uint64{"k": 91}},
		{Name: "right", Rows: 100,
			DistinctKeys: map[string]uint64{"k": 10},
			MaxKeyFrequency: map[string]uint64{"k": 91}},
	}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 1000 {
		t.Fatalf("expected cardinality estimate to remain the uniform NDV estimate: %+v", plan)
	}
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 {
		t.Fatalf("missing per-step skew diagnostic: %+v", plan)
	}
	if got := plan.EstimatedJoinSkewRatioAfterStep[0]; got != 10 {
		t.Fatalf("hot-key skew risk ratio=%v, want 10 after bounding the bucket by output rows", got)
	}
	if !plan.UsedHeuristic {
		t.Fatal("frequency-aware risk must retain heuristic cardinality status")
	}
}

func TestOptimizeInnerJoinOrderUsesUniformFrequencyFallbackWhenSkewIsUnknown(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}},
		{Name: "right", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 ||
		plan.EstimatedJoinSkewRatioAfterStep[0] != 1 {
		t.Fatalf("unknown distribution should use a neutral uniform risk prior: %+v", plan)
	}
}

func TestJoinOrderStateSignatureIncludesMaximumKeyFrequency(t *testing.T) {
	base := joinOrderDPState{
		rows: 100,
		distinct: map[string]uint64{"0:k": 10},
		maxFrequency: map[string]uint64{"0:k": 10},
	}
	skewed := joinOrderDPState{
		rows: 100,
		distinct: map[string]uint64{"0:k": 10},
		maxFrequency: map[string]uint64{"0:k": 91},
	}
	if joinOrderStateSignature(base) == joinOrderStateSignature(skewed) {
		t.Fatal("DP signature must distinguish states with different maximum key frequencies")
	}
}


func TestOptimizeInnerJoinOrderPropagatesSkewAcrossMultipleStages(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 91}},
		{Name: "b", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 91}},
		{Name: "c", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 91}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 2 {
		t.Fatalf("expected two propagated skew diagnostics: %+v", plan)
	}
	if plan.EstimatedJoinSkewRatioAfterStep[0] != 10 ||
		plan.EstimatedJoinSkewRatioAfterStep[1] != 10 {
		t.Fatalf("hot-key risk must remain bounded by each intermediate result: %v", plan.EstimatedJoinSkewRatioAfterStep)
	}
}


func TestOptimizeInnerJoinOrderCanUseFrequencyMetadataWithoutExplicitNDV(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100, MaxKeyFrequency: map[string]uint64{"k": 91}},
		{Name: "right", Rows: 100, MaxKeyFrequency: map[string]uint64{"k": 91}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	// The hot-bucket proxy is 91*91 bounded by the 1,000-row output, and the
	// joined-key NDV prior is ceil(sqrt(100))=10. Skew compares that bucket with
	// the fractional average 1,000/10, so the ratio is 1,000/(1,000/10)=10.
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 ||
		plan.EstimatedJoinSkewRatioAfterStep[0] != 10 {
		t.Fatalf("frequency-only metadata must be used and bounded by estimated output rows: %+v", plan)
	}
}


// P10-1097: frequency metadata is bounded by the relation's row count and
// missing/zero frequency observations retain the deterministic uniform prior.
func TestOptimizeInnerJoinOrderBoundsAndFallsBackForFrequencyMetadata(t *testing.T) {
	t.Run("clamps frequencies to input rows", func(t *testing.T) {
		relations := []JoinOrderRelation{
			{Name: "left", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 99}},
			{Name: "right", Rows: 10, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 99}},
		}
		plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
			LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		}})
		if err != nil { t.Fatal(err) }
		if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 || plan.EstimatedJoinSkewRatioAfterStep[0] != 10 {
			t.Fatalf("input frequencies and the joined bucket must be bounded by their respective row counts: %+v", plan)
		}
		if relations[0].MaxKeyFrequency["k"] != 99 || relations[1].MaxKeyFrequency["k"] != 99 {
			t.Fatal("optimizer must not mutate caller-owned frequency metadata")
		}
	})

	t.Run("zero frequency uses uniform prior", func(t *testing.T) {
		relations := []JoinOrderRelation{
			{Name: "left", Rows: 10, DistinctKeys: map[string]uint64{"k": 0}, MaxKeyFrequency: map[string]uint64{"k": 0}},
			{Name: "right", Rows: 10, DistinctKeys: map[string]uint64{"k": 0}, MaxKeyFrequency: map[string]uint64{"k": 0}},
		}
		plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
			LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		}})
		if err != nil { t.Fatal(err) }
		if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 {
			t.Fatalf("missing skew diagnostic: %+v", plan)
		}
		// ceil(sqrt(10)) = 4, so the fallback maximum bucket is ceil(10/4)=3.
		// The propagated hot-bucket proxy is 3*3=9; output rows are 25 and
		// the joined-key NDV prior is four. Skew compares the bucket with the
		// fractional average 25/4, so the ratio is 9/(25/4) = 36/25.
		want := 9.0 / (25.0 / 4.0)
		if got := plan.EstimatedJoinSkewRatioAfterStep[0]; got < want-1e-12 || got > want+1e-12 {
			t.Fatalf("zero frequency must use the deterministic uniform prior: got %v, want %v", got, want)
		}
		if !plan.UsedHeuristic {
			t.Fatal("zero/unknown frequency metadata must remain explicitly heuristic")
		}
	})
}


func TestOptimizeInnerJoinOrderBoundsPropagatedFrequencyByFilteredRows(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 91}},
		{Name: "right", Rows: 100, DistinctKeys: map[string]uint64{"k": 10}, MaxKeyFrequency: map[string]uint64{"k": 91}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualSelectivityNumerator: 0, ResidualSelectivityDenominator: 1,
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 0 {
		t.Fatalf("zero-selectivity join must produce zero rows: %+v", plan)
	}
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 || plan.EstimatedJoinSkewRatioAfterStep[0] != 0 {
		t.Fatalf("empty intermediate result must not report a nonzero skew ratio: %+v", plan)
	}
}


func TestOptimizeInnerJoinOrderUsesKeyFrequencyHistogram(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100, DistinctKeys: map[string]uint64{"k": 10},
			KeyFrequencyHistogram: map[string][]uint64{"k": {70, 20, 10}}},
		{Name: "right", Rows: 100, DistinctKeys: map[string]uint64{"k": 10},
			KeyFrequencyHistogram: map[string][]uint64{"k": {70, 20, 10}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedJoinSkewRatioAfterStep) != 1 {
		t.Fatalf("missing histogram-derived skew diagnostic: %+v", plan)
	}
	// The largest observed input bucket is 70 on each side. The propagated
	// proxy is bounded by the 1,000-row output and compared with 100-row mean.
	if got := plan.EstimatedJoinSkewRatioAfterStep[0]; got != 10 {
		t.Fatalf("histogram maximum bucket was not used and bounded: got %v, want 10", got)
	}
	if !plan.UsedHeuristic {
		t.Fatal("histogram-based cardinality remains heuristic")
	}
}

func TestJoinOrderObservedMaxFrequencyPrefersExplicitMaximum(t *testing.T) {
	relation := JoinOrderRelation{
		Rows: 100,
		MaxKeyFrequency: map[string]uint64{"k": 25},
		KeyFrequencyHistogram: map[string][]uint64{"k": {90, 80}},
	}
	if got := joinOrderObservedMaxFrequency(relation, "k"); got != 25 {
		t.Fatalf("explicit maximum should take precedence: got %d, want 25", got)
	}
}


func TestJoinOrderExactHistogramMatches(t *testing.T) {
	left := JoinOrderRelation{Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": 8, "B": 2},
	}}
	right := JoinOrderRelation{Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": 3, "C": 7},
	}}
	matches, complete := joinOrderExactHistogramMatches(left, right, "k", "k")
	if !complete || matches != 24 {
		t.Fatalf("exact histogram matches=(%d,%v), want (24,true)", matches, complete)
	}
}

func TestOptimizeInnerJoinOrderDoesNotMutateSharedInputHistograms(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 4, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 1}}},
		{Name: "b", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2, "B": 3}}},
		{Name: "c", Rows: 6, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 4, "B": 2}}},
	}
	before := make([]map[string]map[string]uint64, len(relations))
	for i, relation := range relations {
		before[i] = make(map[string]map[string]uint64, len(relation.KeyFrequencyByValue))
		for key, buckets := range relation.KeyFrequencyByValue {
			copyBuckets := make(map[string]uint64, len(buckets))
			for value, count := range buckets { copyBuckets[value] = count }
			before[i][key] = copyBuckets
		}
	}
	_, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	})
	if err != nil { t.Fatal(err) }
	for i := range relations {
		if !reflect.DeepEqual(relations[i].KeyFrequencyByValue, before[i]) {
			t.Fatalf("optimizer mutated input histogram for relation %q: got=%v want=%v",
				relations[i].Name, relations[i].KeyFrequencyByValue, before[i])
		}
	}
}

func TestOptimizeInnerJoinOrderUsesExactValueHistogramOverlap(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 10, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 8, "B": 2}}},
		{Name: "right", Rows: 10, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "C": 7}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 24 {
		t.Fatalf("exact overlap should produce 8*3=24 matches, got %+v", plan)
	}
	if plan.UsedHeuristic {
		t.Fatal("complete value-frequency maps should provide exact first-stage cardinality")
	}
}

func TestJoinOrderMaxFrequencyStatsCapacityCountsUniqueKeys(t *testing.T) {
	relation := JoinOrderRelation{
		MaxKeyFrequency: map[string]uint64{
			"shared": 9, "max-only": 4,
		},
		KeyFrequencyHistogram: map[string][]uint64{
			"shared": {9, 1}, "hist-only": {3, 2},
		},
	}
	if got, want := joinOrderMaxFrequencyStatsCapacity(relation), 3; got != want {
		t.Fatalf("unique max-frequency stats capacity = %d, want %d", got, want)
	}
	if got := joinOrderMaxFrequencyStatsCapacity(JoinOrderRelation{}); got != 0 {
		t.Fatalf("empty frequency metadata capacity = %d, want 0", got)
	}
}

func TestJoinOrderExactHistogramRequiresCompleteCoverage(t *testing.T) {
	left := JoinOrderRelation{Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": 8},
	}}
	right := JoinOrderRelation{Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": 3, "B": 7},
	}}
	if _, complete := joinOrderExactHistogramMatches(left, right, "k", "k"); complete {
		t.Fatal("partial value-frequency maps must not be treated as exact")
	}
}

func TestJoinOrderExactHistogramDetectsDisjointKeys(t *testing.T) {
	left := JoinOrderRelation{Rows: 2, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2}}}
	right := JoinOrderRelation{Rows: 3, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"B": 3}}}
	matches, complete := joinOrderExactHistogramMatches(left, right, "k", "k")
	if !complete || matches != 0 {
		t.Fatalf("disjoint complete histograms=(%d,%v), want (0,true)", matches, complete)
	}
}


func TestJoinOrderExactHistogramRejectsOverflowingBucketTotals(t *testing.T) {
	left := JoinOrderRelation{Rows: ^uint64(0), KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": ^uint64(0), "B": 1},
	}}
	right := JoinOrderRelation{Rows: 1, KeyFrequencyByValue: map[string]map[string]uint64{
		"k": {"A": 1},
	}}
	if _, complete := joinOrderExactHistogramMatches(left, right, "k", "k"); complete {
		t.Fatal("overflowing bucket totals must not be accepted as complete statistics")
	}
}

func TestOptimizeInnerJoinOrderAppliesResidualAfterExactHistogram(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 8, "B": 2}}},
		{Name: "right", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "C": 7}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2,
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 12 {
		t.Fatalf("residual selectivity should scale exact 24 matches to 12: %+v", plan)
	}
	if !plan.UsedHeuristic {
		t.Fatal("residual selectivity estimate must be marked heuristic")
	}
}


func TestOptimizeInnerJoinOrderPropagatesExactKeyDistributionAcrossStages(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 3, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2, "B": 1}}},
		{Name: "b", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 2}}},
		{Name: "c", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 1, "B": 4}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 2 || plan.EstimatedRowsAfterStep[1] != 14 {
		t.Fatalf("three-way exact frequency join should produce 2*3*1 + 1*2*4 = 14 rows: %+v", plan)
	}
	if plan.EstimatedJoinKeyDistinctAfterStep[1] != 2 {
		t.Fatalf("propagated exact distribution should retain two distinct values: %+v", plan)
	}
	if got, want := plan.EstimatedJoinSkewRatioAfterStep[1], 8.0/7.0; got < want-0.000001 || got > want+0.000001 {
		t.Fatalf("propagated exact skew ratio=%v, want %v", got, want)
	}
	if plan.UsedHeuristic {
		t.Fatalf("complete single-key distributions should remain exact through the chain: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderExactDistributionAcrossPermutedThreeWayPaths(t *testing.T) {
	makeRelation := func(name string, rows uint64, buckets map[string]uint64) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name, Rows: rows,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": buckets},
		}
	}
	base := []JoinOrderRelation{
		makeRelation("a", 3, map[string]uint64{"A": 2, "B": 1}),
		makeRelation("b", 5, map[string]uint64{"A": 3, "B": 2}),
		makeRelation("c", 5, map[string]uint64{"A": 1, "B": 4}),
	}
	cases := []struct {
		name string
		order []int
		reverse bool
	}{
		{name: "forward", order: []int{0, 1, 2}},
		{name: "reverse relations", order: []int{2, 1, 0}},
		{name: "middle first", order: []int{1, 0, 2}, reverse: true},
		{name: "ends first", order: []int{0, 2, 1}, reverse: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, len(test.order))
			oldToNew := make([]int, len(test.order))
			for newIndex, oldIndex := range test.order {
				relations[newIndex] = base[oldIndex]
				oldToNew[oldIndex] = newIndex
			}
			predicates := []JoinOrderPredicate{
				{LeftRelation: oldToNew[0], RightRelation: oldToNew[1], LeftKey: "k", RightKey: "k"},
				{LeftRelation: oldToNew[1], RightRelation: oldToNew[2], LeftKey: "k", RightKey: "k"},
			}
			if test.reverse {
				for i := range predicates {
					predicates[i].LeftRelation, predicates[i].RightRelation =
						predicates[i].RightRelation, predicates[i].LeftRelation
				}
			}
			plan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.EstimatedRowsAfterStep) != 2 || plan.EstimatedRowsAfterStep[1] != 14 {
				t.Fatalf("exact three-way distribution should yield 14 rows; order=%v rows=%v", plan.RelationOrder, plan.EstimatedRowsAfterStep)
			}
			if plan.EstimatedJoinKeyDistinctAfterStep[1] != 2 {
				t.Fatalf("exact propagated NDV should remain 2; plan=%+v", plan)
			}
			if plan.UsedHeuristic {
				t.Fatalf("complete histograms must remain exact across the selected prefix path; plan=%+v", plan)
			}
		})
	}
}

func TestJoinOrderExactFrequencyJoinRejectsIncompleteInput(t *testing.T) {
	left := map[string]uint64{"A": 4}
	right := map[string]uint64{"A": 2, "B": 3}
	if _, _, ok := joinOrderExactFrequencyJoin(left, 5, right, 5); ok {
		t.Fatal("incomplete left distribution must not be propagated")
	}
}

func TestJoinOrderStateSignatureIncludesExactValueDistribution(t *testing.T) {
	base := joinOrderDPState{rows: 4, distinct: map[string]uint64{"0:k": 2},
		maxFrequency: map[string]uint64{"0:k": 3},
		valueFrequency: map[string]map[string]uint64{"0:k": {"A": 3, "B": 1}}}
	changed := joinOrderDPState{rows: 4, distinct: map[string]uint64{"0:k": 2},
		maxFrequency: map[string]uint64{"0:k": 3},
		valueFrequency: map[string]map[string]uint64{"0:k": {"A": 2, "B": 2}}}
	if joinOrderStateSignature(base) == joinOrderStateSignature(changed) {
		t.Fatal("DP signatures must distinguish different exact value distributions")
	}
}


func TestOptimizeInnerJoinOrderPropagatesExactDistributionWithReversedPredicate(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 3, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2, "B": 1}}},
		{Name: "right", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 2}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 1, RightRelation: 0, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	if plan.EstimatedRowsAfterStep[0] != 8 || plan.EstimatedJoinKeyDistinctAfterStep[0] != 2 {
		t.Fatalf("reversed predicate orientation lost exact rows/NDV: %+v", plan)
	}
	if got, want := plan.EstimatedJoinSkewRatioAfterStep[0], 6.0/4.0; got < want-0.000001 || got > want+0.000001 {
		t.Fatalf("exact bucket skew ratio=%v, want %v", got, want)
	}
}


func TestOptimizeInnerJoinOrderUsesExactCompositeKeyHistogram(t *testing.T) {
	composite := joinOrderKeyName([]string{"tenant", "account"})
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 5, DistinctKeys: map[string]uint64{composite: 3},
			KeyFrequencyByValue: map[string]map[string]uint64{composite: {
				"t1/a1": 2, "t1/a2": 1, "t2/a1": 2,
			}}},
		{Name: "right", Rows: 8, DistinctKeys: map[string]uint64{composite: 3},
			KeyFrequencyByValue: map[string]map[string]uint64{composite: {
				"t1/a1": 3, "t2/a1": 1, "t3/a9": 4,
			}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1,
		LeftKeys: []string{"tenant", "account"},
		RightKeys: []string{"tenant", "account"},
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 8 {
		t.Fatalf("composite-key exact overlap should be 2*3 + 2*1 = 8: %+v", plan)
	}
	if plan.UsedHeuristic { t.Fatalf("complete composite-key distributions should be exact: %+v", plan) }
}

func TestOptimizeInnerJoinOrderUsesExactResidualKeyDistribution(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 2}}},
		{Name: "right", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 4, "B": 1}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		// The exact post-filter distribution is A:5, B:1 (six rows).
		ResidualKeyFrequencyByValue: map[string]uint64{"A": 5, "B": 1},
	}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 6 {
		t.Fatalf("exact residual distribution should produce six rows: %+v", plan)
	}
	if plan.EstimatedJoinKeyDistinctAfterStep[0] != 2 {
		t.Fatalf("filtered exact distribution should retain two keys: %+v", plan)
	}
	if got, want := plan.EstimatedJoinSkewRatioAfterStep[0], 5.0/3.0; got < want-0.000001 || got > want+0.000001 {
		t.Fatalf("filtered exact skew=%v, want %v", got, want)
	}
	if plan.UsedHeuristic {
		t.Fatalf("complete exact input and residual distributions should remain exact: %+v", plan)
	}
}

func TestJoinOrderExactResidualDistributionRejectsImpossibleBuckets(t *testing.T) {
	raw := map[string]uint64{"A": 4, "B": 2}
	for _, filtered := range []map[string]uint64{
		{"A": 5}, // exceeds the unfiltered A bucket
		{"C": 1}, // introduces a value absent from the join output
		{"A": ^uint64(0), "B": 1}, // overflow and impossible bucket
	} {
		if _, _, ok := joinOrderApplyExactResidualDistribution(raw, filtered); ok {
			t.Fatalf("invalid filtered distribution accepted: %#v", filtered)
		}
	}
}

func TestOptimizeInnerJoinOrderRejectsMixedExactAndRationalResiduals(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 1}, {Name: "right", Rows: 1},
	}
	_, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2,
		ResidualKeyFrequencyByValue: map[string]uint64{"A": 1},
	}})
	if err == nil { t.Fatal("exact residual buckets and rational residual selectivity must be mutually exclusive") }
}


func TestJoinOrderExactFrequencyJoinRejectsOutputOverflow(t *testing.T) {
	max := ^uint64(0)
	if _, _, ok := joinOrderExactFrequencyJoin(
		map[string]uint64{"A": max}, max,
		map[string]uint64{"A": 2}, 2,
	); ok {
		t.Fatal("overflowing exact bucket product must not be reported as exact")
	}
	if _, _, ok := joinOrderExactFrequencyJoin(
		map[string]uint64{"A": max / 2, "B": max / 2}, max-1,
		map[string]uint64{"A": 2, "B": 2}, 4,
	); ok {
		t.Fatal("overflowing exact output sum must not be reported as exact")
	}
}

func TestOptimizeInnerJoinOrderUsesEmptyExactResidualDistribution(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 2, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2}}},
		{Name: "right", Rows: 3, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		ResidualKeyFrequencyByValue: map[string]uint64{},
	}})
	if err != nil { t.Fatal(err) }
	if plan.EstimatedRowsAfterStep[0] != 0 || plan.EstimatedJoinKeyDistinctAfterStep[0] != 0 ||
		plan.EstimatedJoinSkewRatioAfterStep[0] != 0 {
		t.Fatalf("empty exact residual distribution must describe an empty result: %+v", plan)
	}
	if plan.UsedHeuristic { t.Fatalf("empty exact residual distribution is still exact: %+v", plan) }
}


func TestOptimizeInnerJoinOrderMarksOverflowingExactHistogramHeuristic(t *testing.T) {
	max := ^uint64(0)
	relations := []JoinOrderRelation{
		{Name: "left", Rows: max, DistinctKeys: map[string]uint64{"k": 1},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": max}}},
		{Name: "right", Rows: 2, DistinctKeys: map[string]uint64{"k": 1},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
	}})
	if err != nil { t.Fatal(err) }
	if !plan.UsedHeuristic {
		t.Fatalf("overflowing exact arithmetic must downgrade the plan to heuristic: %+v", plan)
	}
}

func TestOptimizeInnerJoinOrderMarksInvalidExactResidualHeuristic(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 2, DistinctKeys: map[string]uint64{"k": 1},
			MaxKeyFrequency: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2}}},
		{Name: "right", Rows: 3, DistinctKeys: map[string]uint64{"k": 1},
			MaxKeyFrequency: map[string]uint64{"k": 3},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3}}},
	}
	plan, err := OptimizeInnerJoinOrder(relations, []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k",
		// The exact join output holds 2*3 = 6 A rows, so seven is unreachable.
		ResidualKeyFrequencyByValue: map[string]uint64{"A": 7},
	}})
	if err != nil { t.Fatal(err) }
	if !plan.UsedHeuristic {
		t.Fatalf("invalid exact residual metadata must downgrade the plan to heuristic: %+v", plan)
	}
	if len(plan.EstimatedRowsAfterStep) != 1 || plan.EstimatedRowsAfterStep[0] != 6 {
		t.Fatalf("rejected residual metadata must leave the exact equality estimate: %+v", plan)
	}
}


func TestOptimizeInnerJoinOrderHandlesTwelveRelationChain(t *testing.T) {
	const relationCount = 12
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("r%02d", i),
			Rows: uint64(1000 + i*137),
			DistinctKeys: map[string]uint64{"k": uint64(100 + i*17)},
			MaxKeyFrequency: map[string]uint64{"k": uint64(10 + i)},
		}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1,
				RightRelation: i,
				LeftKey: "k",
				RightKey: "k",
			})
		}
	}

	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.RelationOrder) != relationCount {
		t.Fatalf("planned %d relations, want %d: %v", len(plan.RelationOrder), relationCount, plan.RelationOrder)
	}
	seen := make([]bool, relationCount)
	for _, relation := range plan.RelationOrder {
		if relation < 0 || relation >= relationCount {
			t.Fatalf("planner returned out-of-range relation index %d", relation)
		}
		if seen[relation] {
			t.Fatalf("planner repeated relation index %d in %v", relation, plan.RelationOrder)
		}
		seen[relation] = true
	}
	if len(plan.EstimatedRowsAfterStep) != relationCount-1 {
		t.Fatalf("intermediate row estimates=%d, want %d", len(plan.EstimatedRowsAfterStep), relationCount-1)
	}
	if len(plan.EstimatedJoinKeyDistinctAfterStep) != relationCount-1 {
		t.Fatalf("intermediate NDV estimates=%d, want %d", len(plan.EstimatedJoinKeyDistinctAfterStep), relationCount-1)
	}
}

func BenchmarkOptimizeInnerJoinOrderTwelveRelationChain(b *testing.B) {
	const relationCount = 12
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("r%02d", i),
			Rows: uint64(1000 + i*137),
			DistinctKeys: map[string]uint64{"k": uint64(100 + i*17)},
			MaxKeyFrequency: map[string]uint64{"k": uint64(10 + i)},
		}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1,
				RightRelation: i,
				LeftKey: "k",
				RightKey: "k",
			})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
			b.Fatal(err)
		}
	}
}


func BenchmarkOptimizeInnerJoinOrderChainScales(b *testing.B) {
	for _, relationCount := range []int{8, 10, 12} {
		b.Run(fmt.Sprintf("relations_%d", relationCount), func(b *testing.B) {
			relations := make([]JoinOrderRelation, relationCount)
			predicates := make([]JoinOrderPredicate, 0, relationCount-1)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("scale_%02d", i),
					Rows: uint64(900 + i*113),
					DistinctKeys: map[string]uint64{"k": uint64(80 + i*13)},
					MaxKeyFrequency: map[string]uint64{"k": uint64(7 + i)},
				}
				if i > 0 {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: i - 1,
						RightRelation: i,
						LeftKey: "k",
						RightKey: "k",
					})
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}



func BenchmarkOptimizeInnerJoinOrderStatisticsCardinality(b *testing.B) {
	for _, statisticCount := range []int{1, 64, 256} {
		b.Run(fmt.Sprintf("statistics_%d", statisticCount), func(b *testing.B) {
			const relationCount = 8
			relations := make([]JoinOrderRelation, relationCount)
			predicates := make([]JoinOrderPredicate, 0, relationCount-1)
			for relationIndex := range relations {
				distinct := make(map[string]uint64, statisticCount+1)
				maxFrequency := make(map[string]uint64, statisticCount+1)
				distinct["join_key"] = 100
				maxFrequency["join_key"] = 8
				for statisticIndex := 0; statisticIndex < statisticCount; statisticIndex++ {
					key := fmt.Sprintf("column_%03d", statisticIndex)
					distinct[key] = uint64(40 + statisticIndex%31)
					maxFrequency[key] = uint64(2 + statisticIndex%7)
				}
				relations[relationIndex] = JoinOrderRelation{
					Name: fmt.Sprintf("stats_%02d", relationIndex),
					Rows: 10000,
					DistinctKeys: distinct,
					MaxKeyFrequency: maxFrequency,
				}
				if relationIndex > 0 {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: relationIndex - 1,
						RightRelation: relationIndex,
						LeftKey: "join_key",
						RightKey: "join_key",
					})
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func TestJoinOrderStateSignatureSingletonAndEmptyMaps(t *testing.T) {
	states := []joinOrderDPState{
		{rows: 7},
		{rows: 7, distinct: map[string]uint64{}, maxFrequency: map[string]uint64{}, valueFrequency: map[string]map[string]uint64{}},
		{rows: 7, distinct: map[string]uint64{"k": 3}, maxFrequency: map[string]uint64{"k": 4},
			valueFrequency: map[string]map[string]uint64{"k": {"only": 4}}},
		{rows: 7, distinct: map[string]uint64{"k": 3}, maxFrequency: map[string]uint64{"k": 4},
			valueFrequency: map[string]map[string]uint64{"k": {"only": 4}}},
	}
	if joinOrderStateSignature(states[0]) != joinOrderStateSignature(states[1]) {
		t.Fatal("nil and allocated-empty statistics maps must have the same canonical signature")
	}
	if joinOrderStateSignature(states[2]) != joinOrderStateSignature(states[3]) {
		t.Fatal("singleton statistics maps must produce stable canonical signatures")
	}
}


func TestJoinOrderStateSignatureWorkspaceReuseMatchesFreshEncoding(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	states := []joinOrderDPState{
		{
			rows: 91,
			distinct: map[string]uint64{"z": 3, "a": 7, "m": 5},
			maxFrequency: map[string]uint64{"z": 11, "extra": 2, "a": 13},
			valueFrequency: map[string]map[string]uint64{
				"z": {"b": 4, "a": 7}, "a": {"x": 3, "w": 4}, "m": {"only": 5},
			},
		},
		{
			rows: 17,
			distinct: map[string]uint64{"single": 2},
			maxFrequency: map[string]uint64{"single": 9},
			valueFrequency: map[string]map[string]uint64{"single": {"one": 17}},
		},
		{rows: 0},
		{
			rows: 33,
			distinct: map[string]uint64{"b": 4, "a": 6},
			maxFrequency: map[string]uint64{"orphan": 3},
			valueFrequency: map[string]map[string]uint64{"q": {"v2": 8, "v1": 9}, "p": {"v3": 16}},
		},
	}
	for index, state := range states {
		want := joinOrderStateSignature(state)
		for repeat := 0; repeat < 3; repeat++ {
			if got := workspace.signature(state); got != want {
				t.Fatalf("state %d repeat %d workspace signature differs from fresh encoding", index, repeat)
			}
		}
	}
	if len(workspace.keys) != 0 || len(workspace.values) != 0 {
		t.Fatalf("workspace retained live string references: keys=%v values=%v", workspace.keys, workspace.values)
	}
}

func TestJoinOrderStateSignatureIndependentOfMapInsertionOrder(t *testing.T) {
	left := joinOrderDPState{
		rows: 1234,
		distinct: make(map[string]uint64),
		maxFrequency: make(map[string]uint64),
		valueFrequency: make(map[string]map[string]uint64),
	}
	right := joinOrderDPState{
		rows: 1234,
		distinct: make(map[string]uint64),
		maxFrequency: make(map[string]uint64),
		valueFrequency: make(map[string]map[string]uint64),
	}
	for _, key := range []string{"alpha", "beta", "gamma"} {
		left.distinct[key] = uint64(len(key))
		left.maxFrequency[key] = uint64(len(key) + 3)
		left.valueFrequency[key] = make(map[string]uint64)
	}
	for _, key := range []string{"gamma", "beta", "alpha"} {
		right.distinct[key] = uint64(len(key))
		right.maxFrequency[key] = uint64(len(key) + 3)
		right.valueFrequency[key] = make(map[string]uint64)
	}
	for _, value := range []string{"red", "green", "blue"} {
		left.valueFrequency["alpha"][value] = uint64(len(value))
	}
	for _, value := range []string{"blue", "green", "red"} {
		right.valueFrequency["alpha"][value] = uint64(len(value))
	}
	left.maxFrequency["orphan"] = 5
	right.maxFrequency["orphan"] = 5
	left.valueFrequency["beta"]["singleton"] = 1
	right.valueFrequency["beta"]["singleton"] = 1

	leftSignature := joinOrderStateSignature(left)
	rightSignature := joinOrderStateSignature(right)
	if leftSignature != rightSignature {
		t.Fatalf("equivalent maps with different insertion orders produced different signatures")
	}
}

func BenchmarkOptimizeInnerJoinOrderTopologyScales(b *testing.B) {
	for _, topology := range []string{"star", "sparse"} {
		for _, relationCount := range []int{8, 10, 12} {
			b.Run(fmt.Sprintf("%s/relations_%d", topology, relationCount), func(b *testing.B) {
				relations := make([]JoinOrderRelation, relationCount)
				for i := range relations {
					relations[i] = JoinOrderRelation{
						Name: fmt.Sprintf("%s_%02d", topology, i),
						Rows: uint64(1100 + i*97),
						DistinctKeys: map[string]uint64{"k": uint64(90 + i*11)},
						MaxKeyFrequency: map[string]uint64{"k": uint64(8 + i)},
					}
				}
				predicates := make([]JoinOrderPredicate, 0, relationCount*2)
				addEdge := func(left, right int) {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: left, RightRelation: right,
						LeftKey: "k", RightKey: "k",
					})
				}
				switch topology {
				case "star":
					for i := 1; i < relationCount; i++ {
						addEdge(0, i)
					}
				case "sparse":
					for i := 1; i < relationCount; i++ {
						addEdge(i-1, i)
						if i >= 2 && i%2 == 0 {
							addEdge(i-2, i)
						}
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestJoinOrderSkewRatioUsesPerKeyNDV(t *testing.T) {
	// The first key has NDV 2 and maximum bucket 10; the second has NDV 100
	// and maximum bucket 20. Their ratios are 0.2 and 20 respectively.
	// Combining max frequency 20 with min NDV 2 would incorrectly report 0.4.
	first := joinOrderSkewRatio(100, 2, 10)
	second := joinOrderSkewRatio(100, 100, 20)
	if first != 0.2 { t.Fatalf("first-key skew = %v, want 0.2", first) }
	if second != 20 { t.Fatalf("second-key skew = %v, want 20", second) }
	if second < first { t.Fatalf("combined per-key skew = %v, want 20", second) }
}

func TestJoinOrderSkewRatioBoundsAndEmptyInputs(t *testing.T) {
	cases := []struct { name string; rows, ndv, maxFrequency uint64; want float64 }{
		{name: "zero rows", rows: 0, ndv: 4, maxFrequency: 3},
		{name: "zero ndv", rows: 10, ndv: 0, maxFrequency: 3},
		{name: "ndv exceeds rows", rows: 5, ndv: 10, maxFrequency: 5, want: 5},
		{name: "frequency exceeds rows", rows: 5, ndv: 1, maxFrequency: 9, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := joinOrderSkewRatio(tc.rows, tc.ndv, tc.maxFrequency); got != tc.want {
				t.Fatalf("joinOrderSkewRatio(%d, %d, %d) = %v, want %v", tc.rows, tc.ndv, tc.maxFrequency, got, tc.want)
			}
		})
	}
}

func TestJoinOrderSkewRatioUsesFractionalAverageBucket(t *testing.T) {
	// Ten rows spread over six distinct keys have an average bucket size of
	// 10/6, not ceil(10/6)=2. A largest bucket of two is therefore 1.2x
	// average, not 1.0x.
	if got := joinOrderSkewRatio(10, 6, 2); got != 1.2 {
		t.Fatalf("fractional-average skew = %v, want 1.2", got)
	}
}

func TestJoinOrderSkewRatioIsMonotonicAndOverflowSafe(t *testing.T) {
	const max = ^uint64(0)
	lowerFrequency := joinOrderSkewRatio(10, 6, 2)
	higherFrequency := joinOrderSkewRatio(10, 6, 3)
	if higherFrequency <= lowerFrequency {
		t.Fatalf("skew must increase with max frequency: lower=%v higher=%v", lowerFrequency, higherFrequency)
	}

	// The product NDV*frequency exceeds uint64 here. The diagnostic must
	// remain finite and equal the frequency/average-bucket ratio.
	got := joinOrderSkewRatio(max, max, max)
	want := float64(max)
	if got != want {
		t.Fatalf("overflow-boundary skew = %v, want %v", got, want)
	}
}

func TestOptimizeInnerJoinOrderReportsSkewEvidenceConfidence(t *testing.T) {
	complete := []JoinOrderRelation{
		{Name: "left", Rows: 4, DistinctKeys: map[string]uint64{"k": 2}, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 3, "b": 1}}},
		{Name: "right", Rows: 2, DistinctKeys: map[string]uint64{"k": 2}, KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 1, "b": 1}}},
	}
	plan, err := OptimizeInnerJoinOrder(complete, []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedJoinSkewIsExactAfterStep) != 1 || !plan.EstimatedJoinSkewIsExactAfterStep[0] {
		t.Fatalf("complete exact distributions should mark skew as exact: %+v", plan.EstimatedJoinSkewIsExactAfterStep)
	}

	incomplete := []JoinOrderRelation{
		{Name: "left", Rows: 4, DistinctKeys: map[string]uint64{"k": 2}},
		{Name: "right", Rows: 2, DistinctKeys: map[string]uint64{"k": 2}},
	}
	plan, err = OptimizeInnerJoinOrder(incomplete, []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"}})
	if err != nil { t.Fatal(err) }
	if len(plan.EstimatedJoinSkewIsExactAfterStep) != 1 || plan.EstimatedJoinSkewIsExactAfterStep[0] {
		t.Fatalf("NDV-only estimates must not claim exact skew evidence: %+v", plan.EstimatedJoinSkewIsExactAfterStep)
	}
}

func TestJoinOrderDPHistoryMaterializesSkewExactness(t *testing.T) {
	history := appendJoinOrderDPHistory(nil, 10, 4, 1.5, true, false)
	history = appendJoinOrderDPHistory(history, 8, 3, 2.0, false, true)
	_, _, ratios, exact, heuristic := materializeJoinOrderDPHistory(history)
	if !reflect.DeepEqual(ratios, []float64{1.5, 2.0}) || !reflect.DeepEqual(exact, []bool{true, false}) || !reflect.DeepEqual(heuristic, []bool{false, true}) {
		t.Fatalf("history metrics mismatch: ratios=%v exact=%v heuristic=%v", ratios, exact, heuristic)
	}
}


// The same provenance rule must hold when the later equality predicates are
// written with the candidate relation on the left. Predicate orientation is
// syntax, not evidence that the original source joint distribution survived.
func TestOptimizeInnerJoinOrderDoesNotReuseSourceJointNDVAfterPrefixJoinReversed(t *testing.T) {
	makeRelation := func(name string, keys map[string]uint64) JoinOrderRelation {
		return JoinOrderRelation{Name: name, Rows: 100, DistinctKeys: keys}
	}
	const joint = "region\x1fsegment"
	relations := []JoinOrderRelation{
		makeRelation("a", map[string]uint64{"id": 100}),
		makeRelation("b", map[string]uint64{"id": 100, "region": 10, "segment": 10, joint: 50}),
		makeRelation("c", map[string]uint64{"region": 10, "segment": 10, joint: 50}),
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "segment", RightKey: "segment"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.EstimatedRowsAfterStep) != 2 {
		t.Fatalf("expected two join steps, got %v", plan.EstimatedRowsAfterStep)
	}
	if got, want := plan.EstimatedRowsAfterStep[1], uint64(100); got != want {
		t.Fatalf("reversed multi-stage predicates reused stale joint NDV: got %d, want %d (order %v)", got, want, plan.RelationOrder)
	}
}


// Composite NDV lookup must be invariant under both predicate permutation
// and swapping the written left/right relation orientation.
func TestOptimizeInnerJoinOrderJointNDVIsInvariantToPredicatePermutationAndOrientation(t *testing.T) {
	makeRelation := func(name string) JoinOrderRelation {
		return JoinOrderRelation{
			Name: name,
			Rows: 100,
			DistinctKeys: map[string]uint64{
				"x": 10, "y": 10, "x" + string([]byte{31}) + "y": 50,
			},
		}
	}
	relations := []JoinOrderRelation{makeRelation("a"), makeRelation("b")}
	type predicateCase struct {
		name string
		predicates []JoinOrderPredicate
	}
	cases := []predicateCase{
		{
			name: "forward",
			predicates: []JoinOrderPredicate{
				{LeftRelation: 0, RightRelation: 1, LeftKey: "x", RightKey: "x"},
				{LeftRelation: 0, RightRelation: 1, LeftKey: "y", RightKey: "y"},
			},
		},
		{
			name: "forward_reversed_order",
			predicates: []JoinOrderPredicate{
				{LeftRelation: 0, RightRelation: 1, LeftKey: "y", RightKey: "y"},
				{LeftRelation: 0, RightRelation: 1, LeftKey: "x", RightKey: "x"},
			},
		},
		{
			name: "reverse_orientation",
			predicates: []JoinOrderPredicate{
				{LeftRelation: 1, RightRelation: 0, LeftKey: "x", RightKey: "x"},
				{LeftRelation: 1, RightRelation: 0, LeftKey: "y", RightKey: "y"},
			},
		},
		{
			name: "reverse_orientation_reversed_order",
			predicates: []JoinOrderPredicate{
				{LeftRelation: 1, RightRelation: 0, LeftKey: "y", RightKey: "y"},
				{LeftRelation: 1, RightRelation: 0, LeftKey: "x", RightKey: "x"},
			},
		},
	}
	var baseline uint64
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := OptimizeInnerJoinOrder(relations, tc.predicates)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.EstimatedRowsAfterStep) != 1 {
				t.Fatalf("expected one join transition, got %v", plan.EstimatedRowsAfterStep)
			}
			got := plan.EstimatedRowsAfterStep[0]
			if got != 200 {
				t.Fatalf("composite NDV should estimate 200 rows, got %d; order=%v", got, plan.RelationOrder)
			}
			if i == 0 {
				baseline = got
			} else if got != baseline {
				t.Fatalf("joint-NDV estimate changed with predicate syntax: got %d, baseline %d; order=%v", got, baseline, plan.RelationOrder)
			}
		})
	}
}


func TestOptimizeInnerJoinOrderIsInvariantToInputRelationPermutation(t *testing.T) {
	baseRelations := []JoinOrderRelation{
		{Name: "alpha", Rows: 17, DistinctKeys: map[string]uint64{"k": 17}},
		{Name: "bravo", Rows: 5, DistinctKeys: map[string]uint64{"k": 5}},
		{Name: "charlie", Rows: 29, DistinctKeys: map[string]uint64{"k": 29}},
		{Name: "delta", Rows: 11, DistinctKeys: map[string]uint64{"k": 11}},
		{Name: "echo", Rows: 3, DistinctKeys: map[string]uint64{"k": 3}},
	}
	basePredicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 3, RightRelation: 4, LeftKey: "k", RightKey: "k"},
	}
	planNames := func(relations []JoinOrderRelation, predicates []JoinOrderPredicate) ([]string, uint64) {
		t.Helper()
		plan, err := OptimizeInnerJoinOrder(relations, predicates)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(plan.RelationOrder))
		for i, relationIndex := range plan.RelationOrder {
			names[i] = relations[relationIndex].Name
		}
		return names, plan.EstimatedWork
	}

	wantNames, wantWork := planNames(baseRelations, basePredicates)
	permutations := [][]int{
		{2, 4, 0, 3, 1},
		{4, 3, 2, 1, 0},
		{1, 3, 0, 4, 2},
	}
	for _, permutation := range permutations {
		t.Run(fmt.Sprint(permutation), func(t *testing.T) {
			relations := make([]JoinOrderRelation, len(permutation))
			oldToNew := make([]int, len(permutation))
			for newIndex, oldIndex := range permutation {
				relations[newIndex] = baseRelations[oldIndex]
				oldToNew[oldIndex] = newIndex
			}
			predicates := make([]JoinOrderPredicate, len(basePredicates))
			for i, predicate := range basePredicates {
				predicate.LeftRelation = oldToNew[predicate.LeftRelation]
				predicate.RightRelation = oldToNew[predicate.RightRelation]
				predicates[i] = predicate
			}
			gotNames, gotWork := planNames(relations, predicates)
			if gotWork != wantWork {
				t.Fatalf("estimated work changed after input permutation: got %d, want %d", gotWork, wantWork)
			}
			if !reflect.DeepEqual(gotNames, wantNames) {
				t.Fatalf("relation-name order changed after input permutation: got %v, want %v", gotNames, wantNames)
			}
		})
	}
}

func TestOptimizeInnerJoinOrderMatchesExhaustiveOracleAcrossGraphShapes(t *testing.T) {
	rowCounts := []uint64{83, 7, 41, 19, 3, 57}
	graphs := []struct {
		name  string
		edges [][2]int
	}{
		{name: "chain", edges: [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}}},
		{name: "star", edges: [][2]int{{0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}}},
		{name: "cycle", edges: [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 0}}},
		{name: "branched", edges: [][2]int{{0, 1}, {0, 2}, {1, 3}, {1, 4}, {4, 5}}},
	}
	for _, graph := range graphs {
		t.Run(graph.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, len(rowCounts))
			for i, rows := range rowCounts {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("r%d", i), Rows: rows,
					DistinctKeys: map[string]uint64{"k": rows},
				}
			}
			predicates := make([]JoinOrderPredicate, 0, len(graph.edges))
			for _, edge := range graph.edges {
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: edge[0], RightRelation: edge[1],
					LeftKey: "k", RightKey: "k",
				})
			}

			var bestWork uint64
			var bestOrder []int
			bestSet := false
			used := make([]bool, len(relations))
			var enumerate func([]int, uint64, uint64)
			enumerate = func(order []int, currentRows, work uint64) {
				if len(order) == len(relations) {
					if !bestSet || work < bestWork ||
						(work == bestWork && joinOrderLexicographicallyLess(order, bestOrder)) {
						bestSet, bestWork = true, work
						bestOrder = append([]int(nil), order...)
					}
					return
				}
				frontier := make([]bool, len(relations))
				if len(order) == 0 {
					for i := range frontier {
						frontier[i] = true
					}
				} else {
					for _, selected := range order {
						for _, edge := range graph.edges {
							other := -1
							if edge[0] == selected {
								other = edge[1]
							} else if edge[1] == selected {
								other = edge[0]
							}
							if other >= 0 && !used[other] {
								frontier[other] = true
							}
						}
					}
				}
				for candidate, available := range frontier {
					if !available || used[candidate] {
						continue
					}
					nextRows := rowCounts[candidate]
					nextWork := work
					if len(order) > 0 {
						if currentRows < nextRows {
							nextRows = currentRows
						}
						nextWork = saturatingAdd(nextWork, saturatingMul(currentRows, rowCounts[candidate]))
						nextWork = saturatingAdd(nextWork, nextRows)
					}
					used[candidate] = true
					enumerate(append(order, candidate), nextRows, nextWork)
					used[candidate] = false
				}
			}
			enumerate(nil, 0, 0)

			plan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatal(err)
			}
			if !bestSet {
				t.Fatal("exhaustive oracle found no connected order")
			}
			if plan.EstimatedWork != bestWork {
				t.Fatalf("estimated work=%d, oracle minimum=%d; order=%v oracle=%v",
					plan.EstimatedWork, bestWork, plan.RelationOrder, bestOrder)
			}
			if !reflect.DeepEqual(plan.RelationOrder, bestOrder) {
				t.Fatalf("optimizer order=%v, exhaustive optimum=%v",
					plan.RelationOrder, bestOrder)
			}
		})
	}
}


func TestOptimizeInnerJoinOrderExactHistogramAcrossConnectedGraphShapes(t *testing.T) {
	// The final exact cardinality is the sum of the per-value frequency
	// products: 3*2*5*4 + 2*4*2*4 = 184. Every connected left-deep order
	// must preserve the same value distribution, regardless of graph shape.
	base := []JoinOrderRelation{
		{Name: "alpha", Rows: 5, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 3, "B": 2}}},
		{Name: "bravo", Rows: 6, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 2, "B": 4}}},
		{Name: "charlie", Rows: 7, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 5, "B": 2}}},
		{Name: "delta", Rows: 8, DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"A": 4, "B": 4}}},
	}
	graphs := []struct {
		name  string
		edges [][2]int
	}{
		{name: "chain", edges: [][2]int{{0, 1}, {1, 2}, {2, 3}}},
		{name: "star", edges: [][2]int{{0, 1}, {0, 2}, {0, 3}}},
		{name: "cycle", edges: [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}}},
		{name: "branched", edges: [][2]int{{0, 1}, {0, 2}, {2, 3}}},
	}
	permutations := [][]int{
		{0, 1, 2, 3}, {0, 1, 3, 2}, {0, 2, 1, 3}, {0, 2, 3, 1},
		{0, 3, 1, 2}, {0, 3, 2, 1}, {1, 0, 2, 3}, {1, 0, 3, 2},
		{1, 2, 0, 3}, {1, 2, 3, 0}, {1, 3, 0, 2}, {1, 3, 2, 0},
		{2, 0, 1, 3}, {2, 0, 3, 1}, {2, 1, 0, 3}, {2, 1, 3, 0},
		{2, 3, 0, 1}, {2, 3, 1, 0}, {3, 0, 1, 2}, {3, 0, 2, 1},
		{3, 1, 0, 2}, {3, 1, 2, 0}, {3, 2, 0, 1}, {3, 2, 1, 0},
	}
	for graphIndex, graph := range graphs {
		t.Run(graph.name, func(t *testing.T) {
			for permutationIndex, permutation := range permutations {
				t.Run(fmt.Sprint(permutation), func(t *testing.T) {
					relations := make([]JoinOrderRelation, len(permutation))
					oldToNew := make([]int, len(permutation))
					for newIndex, oldIndex := range permutation {
						relations[newIndex] = base[oldIndex]
						oldToNew[oldIndex] = newIndex
					}
					predicates := make([]JoinOrderPredicate, len(graph.edges))
					for i, edge := range graph.edges {
						left, right := oldToNew[edge[0]], oldToNew[edge[1]]
						if (graphIndex+permutationIndex+i)%2 == 1 {
							left, right = right, left
						}
						predicates[i] = JoinOrderPredicate{
							LeftRelation: left, RightRelation: right,
							LeftKey: "k", RightKey: "k",
						}
					}
					if permutationIndex%2 == 1 {
						for left, right := 0, len(predicates)-1; left < right; left, right = left+1, right-1 {
							predicates[left], predicates[right] = predicates[right], predicates[left]
						}
					}
					plan, err := OptimizeInnerJoinOrder(relations, predicates)
					if err != nil {
						t.Fatal(err)
					}
					if got := plan.EstimatedRowsAfterStep[len(plan.EstimatedRowsAfterStep)-1]; got != 184 {
						t.Fatalf("exact four-way histogram result=%d, want 184; order=%v estimates=%v",
							got, plan.RelationOrder, plan.EstimatedRowsAfterStep)
					}
					if plan.UsedHeuristic {
						t.Fatalf("complete exact histograms became heuristic; order=%v evidence=%v",
							plan.RelationOrder, plan.CardinalityEvidenceAfterStep)
					}
					for step, evidence := range plan.CardinalityEvidenceAfterStep {
						if evidence != JoinCardinalityEvidenceExact {
							t.Fatalf("step %d evidence=%s, want exact; plan=%+v", step, evidence, plan)
						}
					}
					for step, exact := range plan.EstimatedJoinSkewIsExactAfterStep {
						if !exact {
							t.Fatalf("step %d lost exact skew provenance; plan=%+v", step, plan)
						}
					}
				})
			}
		})
	}
}

func TestOptimizeInnerJoinOrderIsStableAcrossPredicatePermutations(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "alpha", Rows: 1200, DistinctKeys: map[string]uint64{"k": 120}, MaxKeyFrequency: map[string]uint64{"k": 12}},
		{Name: "bravo", Rows: 900, DistinctKeys: map[string]uint64{"k": 90}, MaxKeyFrequency: map[string]uint64{"k": 9}},
		{Name: "charlie", Rows: 1500, DistinctKeys: map[string]uint64{"k": 150}, MaxKeyFrequency: map[string]uint64{"k": 15}},
		{Name: "delta", Rows: 700, DistinctKeys: map[string]uint64{"k": 70}, MaxKeyFrequency: map[string]uint64{"k": 7}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 3, RightRelation: 0, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "k", RightKey: "k"},
	}
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	if !shouldUseJoinOrderPredicatePairIndex(len(relations), predicates) {
		t.Fatal("fixture must exercise the CSR predicate-pair index")
	}

	for permutation := 0; permutation < len(predicates); permutation++ {
		reordered := append([]JoinOrderPredicate(nil), predicates...)
		// Rotate predicate order and alternate endpoint direction. Predicate
		// semantics remain unchanged while the CSR buckets see a different
		// insertion sequence.
		rotated := append([]JoinOrderPredicate(nil), reordered[permutation:]...)
		rotated = append(rotated, reordered[:permutation]...)
		for i := range rotated {
			if (i+permutation)%2 == 0 {
				rotated[i].LeftRelation, rotated[i].RightRelation = rotated[i].RightRelation, rotated[i].LeftRelation
				rotated[i].LeftKey, rotated[i].RightKey = rotated[i].RightKey, rotated[i].LeftKey
			}
		}
		got, err := OptimizeInnerJoinOrder(relations, rotated)
		if err != nil {
			t.Fatalf("permutation %d: %v", permutation, err)
		}
		if !reflect.DeepEqual(got.RelationOrder, baseline.RelationOrder) {
			t.Fatalf("permutation %d changed relation order: got=%v want=%v", permutation, got.RelationOrder, baseline.RelationOrder)
		}
		if got.EstimatedWork != baseline.EstimatedWork {
			t.Fatalf("permutation %d changed estimated work: got=%d want=%d", permutation, got.EstimatedWork, baseline.EstimatedWork)
		}
		if !reflect.DeepEqual(got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
			t.Fatalf("permutation %d changed row estimates: got=%v want=%v", permutation, got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
		}
	}
}

func TestOptimizeInnerJoinOrderSparseAdjacencyIsStableAcrossPredicatePermutations(t *testing.T) {
	const relationCount = 6
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("sparse_%02d", i),
			Rows: uint64(800 + i*137),
			DistinctKeys: map[string]uint64{"k": uint64(80 + i*11), "k2": uint64(60 + i*7)},
			MaxKeyFrequency: map[string]uint64{"k": uint64(6 + i), "k2": uint64(4 + i)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for relation := 1; relation < relationCount; relation++ {
		predicates = append(predicates,
			JoinOrderPredicate{
				LeftRelation: relation - 1, RightRelation: relation,
				LeftKey: "k", RightKey: "k",
			},
			JoinOrderPredicate{
				LeftRelation: relation - 1, RightRelation: relation,
				LeftKey: "k2", RightKey: "k2",
			},
		)
	}
	if shouldUseJoinOrderPredicatePairIndex(relationCount, predicates) {
		t.Fatal("sparse chain fixture must exercise the adjacency fallback")
	}

	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	for permutation := 0; permutation < len(predicates); permutation++ {
		rotated := append([]JoinOrderPredicate(nil), predicates[permutation:]...)
		rotated = append(rotated, predicates[:permutation]...)
		for i := range rotated {
			if (i+permutation)%2 == 0 {
				rotated[i].LeftRelation, rotated[i].RightRelation = rotated[i].RightRelation, rotated[i].LeftRelation
				rotated[i].LeftKey, rotated[i].RightKey = rotated[i].RightKey, rotated[i].LeftKey
			}
		}
		got, err := OptimizeInnerJoinOrder(relations, rotated)
		if err != nil {
			t.Fatalf("permutation %d: %v", permutation, err)
		}
		if !reflect.DeepEqual(got.RelationOrder, baseline.RelationOrder) {
			t.Fatalf("permutation %d changed adjacency plan order: got=%v want=%v",
				permutation, got.RelationOrder, baseline.RelationOrder)
		}
		if got.EstimatedWork != baseline.EstimatedWork {
			t.Fatalf("permutation %d changed adjacency estimated work: got=%d want=%d",
				permutation, got.EstimatedWork, baseline.EstimatedWork)
		}
		if !reflect.DeepEqual(got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
			t.Fatalf("permutation %d changed adjacency row estimates: got=%v want=%v",
				permutation, got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
		}
	}
}

func TestOptimizeInnerJoinOrderIsStableAcrossSparseGraphTopologies(t *testing.T) {
	edgesByTopology := map[string][][2]int{
		"chain":    {{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}},
		"star":     {{0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}},
		"branched": {{0, 1}, {0, 2}, {1, 3}, {1, 4}, {2, 5}},
	}

	for topology, edges := range edgesByTopology {
		t.Run(topology, func(t *testing.T) {
			const relationCount = 6
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("%s_%02d", topology, i),
					Rows: uint64(700 + i*173),
					DistinctKeys: map[string]uint64{
						"k": uint64(70 + i*13), "k2": uint64(45 + i*9),
					},
					MaxKeyFrequency: map[string]uint64{
						"k": uint64(5 + i), "k2": uint64(3 + i),
					},
				}
			}

			predicates := make([]JoinOrderPredicate, 0, len(edges)*2)
			for _, edge := range edges {
				for _, key := range []string{"k", "k2"} {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: edge[0], RightRelation: edge[1],
						LeftKey: key, RightKey: key,
					})
				}
			}
			if shouldUseJoinOrderPredicatePairIndex(relationCount, predicates) {
				t.Fatal("sparse topology fixture must exercise the adjacency fallback")
			}

			baseline, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("optimize baseline: %v", err)
			}
			for shift := 0; shift < len(predicates); shift++ {
				permuted := append([]JoinOrderPredicate(nil), predicates[shift:]...)
				permuted = append(permuted, predicates[:shift]...)
				for i := range permuted {
					if (i+shift)%2 == 0 {
						permuted[i].LeftRelation, permuted[i].RightRelation =
							permuted[i].RightRelation, permuted[i].LeftRelation
						permuted[i].LeftKey, permuted[i].RightKey =
							permuted[i].RightKey, permuted[i].LeftKey
					}
				}

				got, err := OptimizeInnerJoinOrder(relations, permuted)
				if err != nil {
					t.Fatalf("shift %d: optimize permuted predicates: %v", shift, err)
				}
				if !reflect.DeepEqual(got.RelationOrder, baseline.RelationOrder) {
					t.Fatalf("shift %d changed relation order: got=%v want=%v",
						shift, got.RelationOrder, baseline.RelationOrder)
				}
				if got.EstimatedWork != baseline.EstimatedWork {
					t.Fatalf("shift %d changed estimated work: got=%d want=%d",
						shift, got.EstimatedWork, baseline.EstimatedWork)
				}
				if !reflect.DeepEqual(got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
					t.Fatalf("shift %d changed row estimates: got=%v want=%v",
						shift, got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
				}
				if !reflect.DeepEqual(got.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep) {
					t.Fatalf("shift %d changed join-key NDV estimates: got=%v want=%v",
						shift, got.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep)
				}
			}
		})
	}
}


func TestOptimizeInnerJoinOrderIsStableAcrossDenseCSRGraphTopologies(t *testing.T) {
	edgesByTopology := map[string][][2]int{
		"dense-chain": {
			{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5},
			{0, 2}, {1, 3}, {2, 4}, {3, 5},
		},
		"dense-star": {
			{0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5},
			{1, 2}, {2, 3}, {3, 4}, {4, 5},
		},
		"dense-branched": {
			{0, 1}, {0, 2}, {1, 3}, {1, 4}, {2, 5},
			{0, 3}, {1, 2}, {3, 4}, {4, 5},
		},
	}

	for topology, edges := range edgesByTopology {
		t.Run(topology, func(t *testing.T) {
			const relationCount = 6
			relations := make([]JoinOrderRelation, relationCount)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name: fmt.Sprintf("%s_%02d", topology, i),
					Rows: uint64(700 + i*173),
					DistinctKeys: map[string]uint64{
						"k": uint64(70 + i*13), "k2": uint64(45 + i*9),
					},
					MaxKeyFrequency: map[string]uint64{
						"k": uint64(5 + i), "k2": uint64(3 + i),
					},
				}
			}

			predicates := make([]JoinOrderPredicate, 0, len(edges)*2)
			for _, edge := range edges {
				for _, key := range []string{"k", "k2"} {
					predicates = append(predicates, JoinOrderPredicate{
						LeftRelation: edge[0], RightRelation: edge[1],
						LeftKey: key, RightKey: key,
					})
				}
			}
			if !shouldUseJoinOrderPredicatePairIndex(relationCount, predicates) {
				t.Fatal("dense topology fixture must exercise the CSR predicate-pair index")
			}

			diagnostics := &joinOrderFrontierDiagnostics{}
			baseline, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, diagnostics, 0,
			)
			if err != nil {
				t.Fatalf("optimize baseline: %v", err)
			}
			if diagnostics.PredicatePairIndexBuilds != 1 ||
				diagnostics.PairIndexCollectionTransitions == 0 ||
				diagnostics.AdjacencyCollectionTransitions != 0 {
				t.Fatalf("dense fixture did not exclusively exercise CSR collection: %+v", diagnostics)
			}

			for shift := 0; shift < len(predicates); shift++ {
				permuted := append([]JoinOrderPredicate(nil), predicates[shift:]...)
				permuted = append(permuted, predicates[:shift]...)
				for i := range permuted {
					if (i+shift)%2 == 0 {
						permuted[i].LeftRelation, permuted[i].RightRelation =
							permuted[i].RightRelation, permuted[i].LeftRelation
						permuted[i].LeftKey, permuted[i].RightKey =
							permuted[i].RightKey, permuted[i].LeftKey
					}
				}

				got, err := OptimizeInnerJoinOrder(relations, permuted)
				if err != nil {
					t.Fatalf("shift %d: optimize permuted predicates: %v", shift, err)
				}
				if !reflect.DeepEqual(got.RelationOrder, baseline.RelationOrder) {
					t.Fatalf("shift %d changed relation order: got=%v want=%v",
						shift, got.RelationOrder, baseline.RelationOrder)
				}
				if got.EstimatedWork != baseline.EstimatedWork {
					t.Fatalf("shift %d changed estimated work: got=%d want=%d",
						shift, got.EstimatedWork, baseline.EstimatedWork)
				}
				if !reflect.DeepEqual(got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
					t.Fatalf("shift %d changed row estimates: got=%v want=%v",
						shift, got.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
				}
				if !reflect.DeepEqual(got.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep) {
					t.Fatalf("shift %d changed join-key NDV estimates: got=%v want=%v",
						shift, got.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep)
				}
			}
		})
	}
}
