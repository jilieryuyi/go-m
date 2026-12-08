package runtime

import "testing"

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

func TestPlanJoinPhysicalDoesNotClaimMissingNestedLoopExecutor(t *testing.T) {
	stats := TableOperatorStats{BuildRows: 2, ProbeRows: 2, CandidatePairs: 2}
	plan, err := PlanJoinPhysical(JoinKindInner, stats, 1<<20)
	if err != nil { t.Fatal(err) }
	if plan.PreferredStrategy != JoinStrategyNestedLoop {
		t.Fatalf("expected cost model to prefer nested loop: %+v", plan)
	}
	if plan.Executable || plan.ExecutableStrategy != JoinStrategyHash {
		t.Fatalf("planner claimed unsupported nested loop execution: %+v", plan)
	}
	if plan.Reason != "cost model prefers nested loop, but nested loop execution is not implemented" {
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
	if plan.Executable || plan.PreferredStrategy != JoinStrategyNestedLoop {
		t.Fatalf("over-budget hash plan was admitted: %+v", plan)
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
