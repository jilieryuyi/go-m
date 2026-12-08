package runtime

import (
	"fmt"
	"math/big"
	"strings"
)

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

// JoinOrderRelation is the planning metadata for one relation in an
// inner-join component. DistinctKeys is keyed by a local column name for
// single-column joins, or by local column names joined with \\x1f for composites.
type JoinOrderRelation struct {
	Name string
	Rows uint64
	DistinctKeys map[string]uint64
}

// JoinOrderPredicate connects two relations by equality of the named columns.
// Relation indexes refer to the Relations slice supplied to OptimizeInnerJoinOrder.
type JoinOrderPredicate struct {
	LeftRelation int
	RightRelation int
	// LeftKey/RightKey preserve the single-column form. For composite keys,
	// use LeftKeys/RightKeys with matching positions.
	LeftKey string
	RightKey string
	LeftKeys []string
	RightKeys []string
	// ResidualSelectivityNumerator/Denominator optionally estimate additional
	// non-equality filter selectivity after the equality-key match. A zero
	// denominator means no residual filter (selectivity 1/1).
	ResidualSelectivityNumerator uint64
	ResidualSelectivityDenominator uint64
}

func joinOrderPredicateKeys(predicate JoinOrderPredicate) ([]string, []string, bool) {
	left, right := predicate.LeftKeys, predicate.RightKeys
	if len(left) == 0 && predicate.LeftKey != "" { left = []string{predicate.LeftKey} }
	if len(right) == 0 && predicate.RightKey != "" { right = []string{predicate.RightKey} }
	if len(left) == 0 || len(left) != len(right) { return nil, nil, false }
	for i := range left { if left[i] == "" || right[i] == "" { return nil, nil, false } }
	return left, right, true
}

func joinOrderKeyName(keys []string) string { return strings.Join(keys, "\x1f") }

// applyJoinResidualSelectivity scales an equality-join cardinality by a
// caller-supplied rational selectivity. Big integers keep the operation exact
// even when rows*numerator exceeds uint64; the final result is bounded by rows.
func applyJoinResidualSelectivity(rows, numerator, denominator uint64) uint64 {
	if denominator == 0 { return rows }
	if numerator == 0 || rows == 0 { return 0 }
	n, d := new(big.Int).SetUint64(rows), new(big.Int).SetUint64(denominator)
	n.Mul(n, new(big.Int).SetUint64(numerator))
	n.Quo(n, d)
	if !n.IsUint64() { return ^uint64(0) }
	return n.Uint64()
}

// JoinOrderPlan is a left-deep inner-join order. EstimatedRowsAfterStep and
// EstimatedWork are heuristic planning values, not execution measurements.
type JoinOrderPlan struct {
	RelationOrder []int
	EstimatedRowsAfterStep []uint64
	EstimatedJoinKeyDistinctAfterStep []uint64
	EstimatedWork uint64
	UsedHeuristic bool
}

// OptimizeInnerJoinOrder exhaustively evaluates connected left-deep orders for
// small inner-join components. It intentionally rejects outer/semi/anti joins:
// their null-extension and row-preservation semantics require stronger
// legality analysis before reordering is safe. Components are capped at eight
// relations to bound factorial planning work.
func OptimizeInnerJoinOrder(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (JoinOrderPlan, error) {
	const maxRelations = 8
	if len(relations) < 2 || len(relations) > maxRelations {
		return JoinOrderPlan{}, fmt.Errorf("inner join ordering requires 2 to %d relations", maxRelations)
	}
	for i, relation := range relations {
		if relation.Name == "" { return JoinOrderPlan{}, fmt.Errorf("relation %d has an empty name", i) }
		for j := 0; j < i; j++ {
			if relations[j].Name == relation.Name { return JoinOrderPlan{}, fmt.Errorf("duplicate relation name %q", relation.Name) }
		}
	}
	if len(predicates) != len(relations)-1 {
		return JoinOrderPlan{}, fmt.Errorf("inner join ordering currently requires a connected tree with exactly %d predicates", len(relations)-1)
	}
	adjacent := make([][]JoinOrderPredicate, len(relations))
	for _, predicate := range predicates {
		_, _, validKeys := joinOrderPredicateKeys(predicate)
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
			predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) ||
			predicate.LeftRelation == predicate.RightRelation || !validKeys {
			return JoinOrderPlan{}, fmt.Errorf("invalid inner join predicate: %+v", predicate)
		}
		if (predicate.ResidualSelectivityDenominator == 0 && predicate.ResidualSelectivityNumerator != 0) ||
			(predicate.ResidualSelectivityDenominator > 0 &&
				predicate.ResidualSelectivityNumerator > predicate.ResidualSelectivityDenominator) {
			return JoinOrderPlan{}, fmt.Errorf("invalid residual selectivity in predicate: %+v", predicate)
		}
		adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], predicate)
		adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], predicate)
	}
	for i := range adjacent {
		if len(adjacent[i]) == 0 { return JoinOrderPlan{}, fmt.Errorf("relation %q is disconnected", relations[i].Name) }
	}
	connected := make([]bool, len(relations))
	var markConnected func(int)
	markConnected = func(index int) {
		if connected[index] { return }
		connected[index] = true
		for _, edge := range adjacent[index] {
			next := edge.LeftRelation
			if next == index { next = edge.RightRelation }
			markConnected(next)
		}
	}
	markConnected(0)
	for i, ok := range connected {
		if !ok { return JoinOrderPlan{}, fmt.Errorf("relation %q is disconnected", relations[i].Name) }
	}
	// With n-1 edges, every relation has at least one edge, and no cycles,
	// the graph is a tree. This guarantees exactly one newly introduced
	// equality edge at each left-deep expansion; multi-edge residual selectivity
	// is deliberately not guessed by this first optimizer version.
	best := JoinOrderPlan{EstimatedWork: ^uint64(0)}
	order := make([]int, 0, len(relations))
	used := make([]bool, len(relations))
	joinKeyID := func(relation int, key string) string { return fmt.Sprintf("%d:%s", relation, key) }
	initialDistinct := make(map[string]uint64)
	for relationIndex, relation := range relations {
		for key, ndv := range relation.DistinctKeys { initialDistinct[joinKeyID(relationIndex, key)] = minUint64(ndv, relation.Rows) }
	}
	var visit func(rows, work uint64, heuristic bool, distinct map[string]uint64)
	visit = func(rows, work uint64, heuristic bool, distinct map[string]uint64) {
		if len(order) == len(relations) {
			betterTie := len(best.RelationOrder) > 0 && work == best.EstimatedWork &&
				relations[order[0]].Rows < relations[best.RelationOrder[0]].Rows
			if work < best.EstimatedWork || betterTie {
				best = JoinOrderPlan{
					RelationOrder: append([]int(nil), order...),
					EstimatedRowsAfterStep: make([]uint64, 0, len(order)-1),
					EstimatedJoinKeyDistinctAfterStep: make([]uint64, 0, len(order)-1),
					EstimatedWork: work, UsedHeuristic: heuristic,
				}
				// Recompute the chosen order's intermediate row estimates below.
			}
			return
		}
		for candidate := range relations {
			if used[candidate] { continue }
			var connecting *JoinOrderPredicate
			for _, edge := range adjacent[candidate] {
				other := edge.LeftRelation
				if other == candidate { other = edge.RightRelation }
				if used[other] { connecting = &edge; break }
			}
			if len(order) > 0 && connecting == nil { continue }
			nextRows := relations[candidate].Rows
			nextWork := work
			nextHeuristic := heuristic
			nextDistinct := make(map[string]uint64, len(distinct)+len(relations[candidate].DistinctKeys))
			for key, ndv := range distinct { nextDistinct[key] = ndv }
			if len(order) > 0 {
				edge := *connecting
				existing := edge.LeftRelation
				leftKeys, rightKeys, _ := joinOrderPredicateKeys(edge)
				existingKeys, newKeys := leftKeys, rightKeys
				if edge.LeftRelation == candidate {
					existing = edge.RightRelation
					existingKeys, newKeys = rightKeys, leftKeys
				}
				existingID := joinKeyID(existing, joinOrderKeyName(existingKeys))
				newID := joinKeyID(candidate, joinOrderKeyName(newKeys))
				existingNDV := distinct[existingID]
				newNDV := minUint64(relations[candidate].DistinctKeys[joinOrderKeyName(newKeys)], relations[candidate].Rows)
				estimate, err := EstimateJoinCardinality(JoinCardinalityInput{
					Kind: JoinKindInner, LeftRows: rows, RightRows: relations[candidate].Rows,
					LeftDistinctKeys: minUint64(existingNDV, rows), RightDistinctKeys: newNDV,
				})
				if err != nil { continue }
				nextRows = applyJoinResidualSelectivity(estimate.Rows, edge.ResidualSelectivityNumerator, edge.ResidualSelectivityDenominator)
				if edge.ResidualSelectivityDenominator > 0 { nextHeuristic = true }
				nextWork = saturatingAdd(nextWork, saturatingMul(rows, relations[candidate].Rows))
				nextWork = saturatingAdd(nextWork, nextRows)
				nextHeuristic = nextHeuristic || estimate.UsedHeuristic
				for key, ndv := range nextDistinct { nextDistinct[key] = minUint64(ndv, nextRows) }
				for key, ndv := range relations[candidate].DistinctKeys { nextDistinct[joinKeyID(candidate, key)] = minUint64(ndv, nextRows) }
				joinedNDV := minUint64(existingNDV, newNDV)
				joinedNDV = minUint64(joinedNDV, nextRows)
				nextDistinct[existingID] = joinedNDV
				nextDistinct[newID] = joinedNDV
			}
			used[candidate] = true
			order = append(order, candidate)
			visit(nextRows, nextWork, nextHeuristic, nextDistinct)
			order = order[:len(order)-1]
			used[candidate] = false
		}
	}
	for start := range relations {
		used[start] = true
		order = append(order, start)
		startDistinct := make(map[string]uint64, len(initialDistinct))
		for key, ndv := range initialDistinct { startDistinct[key] = ndv }
		visit(relations[start].Rows, 0, false, startDistinct)
		order = order[:0]
		used[start] = false
	}
	if len(best.RelationOrder) == 0 { return JoinOrderPlan{}, fmt.Errorf("no legal connected inner join order") }
	rows := relations[best.RelationOrder[0]].Rows
	distinct := make(map[string]uint64, len(initialDistinct))
	for key, ndv := range initialDistinct { distinct[key] = ndv }
	for step := 1; step < len(best.RelationOrder); step++ {
		candidate := best.RelationOrder[step]
		for _, edge := range adjacent[candidate] {
			existing := edge.LeftRelation
			leftKeys, rightKeys, _ := joinOrderPredicateKeys(edge)
			existingKeys, newKeys := leftKeys, rightKeys
			if edge.LeftRelation == candidate { existing, existingKeys, newKeys = edge.RightRelation, rightKeys, leftKeys }
			found := false
			for _, prior := range best.RelationOrder[:step] { if prior == existing { found = true; break } }
			if !found { continue }
			existingNDV := distinct[joinKeyID(existing, joinOrderKeyName(existingKeys))]
			newNDV := minUint64(relations[candidate].DistinctKeys[joinOrderKeyName(newKeys)], relations[candidate].Rows)
			estimate, _ := EstimateJoinCardinality(JoinCardinalityInput{Kind: JoinKindInner, LeftRows: rows, RightRows: relations[candidate].Rows, LeftDistinctKeys: existingNDV, RightDistinctKeys: newNDV})
			rows = applyJoinResidualSelectivity(estimate.Rows, edge.ResidualSelectivityNumerator, edge.ResidualSelectivityDenominator)
			for key, ndv := range distinct { distinct[key] = minUint64(ndv, rows) }
			for key, ndv := range relations[candidate].DistinctKeys { distinct[joinKeyID(candidate, key)] = minUint64(ndv, rows) }
			joinedNDV := minUint64(existingNDV, newNDV)
			joinedNDV = minUint64(joinedNDV, rows)
			distinct[joinKeyID(existing, joinOrderKeyName(existingKeys))] = joinedNDV
			distinct[joinKeyID(candidate, joinOrderKeyName(newKeys))] = joinedNDV
			best.EstimatedRowsAfterStep = append(best.EstimatedRowsAfterStep, rows)
			best.EstimatedJoinKeyDistinctAfterStep = append(best.EstimatedJoinKeyDistinctAfterStep, joinedNDV)
			break
		}
	}
	return best, nil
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
