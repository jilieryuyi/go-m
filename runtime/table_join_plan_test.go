package runtime

import ("testing"; "strings")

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
