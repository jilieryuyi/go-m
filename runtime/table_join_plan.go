package runtime

import "fmt"

// JoinBuildSide identifies which logical input is retained by the physical
// join's blocking build phase. The current streaming iterator builds the
// logical right input and probes the logical left input.
type JoinBuildSide uint8

const (
	JoinBuildSideRight JoinBuildSide = iota
	JoinBuildSideLeft
)

func (side JoinBuildSide) String() string {
	switch side {
	case JoinBuildSideRight:
		return "right"
	case JoinBuildSideLeft:
		return "left"
	default:
		return fmt.Sprintf("unknown(%d)", side)
	}
}

// JoinPhysicalPlan is an explainable, conservative physical-plan decision.
// PreferredStrategy is a cost-model recommendation; ExecutableStrategy is
// constrained to algorithms implemented by the current runtime.
type JoinPhysicalPlan struct {
	Kind JoinKind
	BuildSide JoinBuildSide
	PreferredStrategy JoinStrategy
	ExecutableStrategy JoinStrategy
	Cost JoinCostEstimate
	NestedLoopCost uint64
	MemoryBudgetBytes uint64
	Executable bool
	Reason string
}

// PlanJoinPhysical evaluates a Join using the current right-build memory and
// execution statistics. It deliberately does not reverse inputs: the current
// iterator's output ordering, outer-row tracking, and semi/anti projections
// are defined in logical left/right coordinates. A future left-build plan
// must provide an explicit input/output mapping before it can be admitted.
func PlanJoinPhysical(kind JoinKind, stats TableOperatorStats, memoryBudgetBytes uint64) (JoinPhysicalPlan, error) {
	if kind < JoinKindInner || kind > JoinKindRightSemi {
		return JoinPhysicalPlan{}, fmt.Errorf("unsupported join kind %d", kind)
	}
	decision := ChooseJoinStrategyFromOperatorStats(stats, memoryBudgetBytes)
	plan := JoinPhysicalPlan{
		Kind: kind,
		BuildSide: JoinBuildSideRight,
		PreferredStrategy: decision.Strategy,
		ExecutableStrategy: JoinStrategyHash,
		Cost: decision.Hash,
		NestedLoopCost: decision.NestedLoopCost,
		MemoryBudgetBytes: memoryBudgetBytes,
		Executable: decision.Strategy == JoinStrategyHash,
		Reason: decision.Reason,
	}
	if !plan.Executable {
		if decision.Strategy == JoinStrategyNestedLoop {
			plan.Reason = "cost model prefers nested loop, but nested loop execution is not implemented"
		}
		return plan, nil
	}
	plan.Reason = "hash join is executable with the current right-build iterator"
	return plan, nil
}
