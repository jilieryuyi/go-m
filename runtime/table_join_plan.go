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
		ExecutableStrategy: decision.Strategy,
		Cost: decision.Hash,
		NestedLoopCost: decision.NestedLoopCost,
		MemoryBudgetBytes: memoryBudgetBytes,
		Executable: decision.Strategy == JoinStrategyHash || decision.Strategy == JoinStrategyNestedLoop,
		Reason: decision.Reason,
	}
	if !plan.Executable {
		return plan, nil
	}
	if decision.Strategy == JoinStrategyNestedLoop {
		plan.Reason = "nested-loop join is executable with the current right-side materialization"
	} else {
		plan.Reason = "hash join is executable with the current right-build iterator"
	}
	return plan, nil
}


// JoinLazyWithPhysicalPlan executes an admitted physical plan through the
// current streaming iterator. Plans that require an unavailable algorithm or
// reverse the logical inputs are rejected instead of silently changing join
// semantics or exceeding the caller's memory policy.
func (t *Table) JoinLazyWithPhysicalPlan(right *Table, leftKeys, rightKeys []string, plan JoinPhysicalPlan) (*Table, error) {
	if plan.Kind < JoinKindInner || plan.Kind > JoinKindRightSemi {
		return nil, fmt.Errorf("unsupported physical join kind %d", plan.Kind)
	}
	if !plan.Executable {
		return nil, fmt.Errorf("physical join plan is not executable: %s", plan.Reason)
	}
	if plan.ExecutableStrategy != JoinStrategyHash && plan.ExecutableStrategy != JoinStrategyNestedLoop {
		return nil, fmt.Errorf("physical join algorithm %d is not implemented", plan.ExecutableStrategy)
	}
	if plan.BuildSide != JoinBuildSideRight {
		return nil, fmt.Errorf("physical join build side %s is not supported by the streaming iterator", plan.BuildSide)
	}
	joined, err := t.joinLazyWithStrategy(right, leftKeys, rightKeys, plan.Kind, plan.ExecutableStrategy)
	if err != nil {
		return nil, err
	}
	joined.planDetails = fmt.Sprintf("%s, physical=%s, build=%s", joined.planDetails, plan.ExecutableStrategy, plan.BuildSide)
	return joined, nil
}
