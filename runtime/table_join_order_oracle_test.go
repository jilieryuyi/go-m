package runtime

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

type joinOrderOracleState struct {
	rows uint64
	work uint64
	order []int
	distinct map[string]uint64
}

// exhaustiveJoinOrderOracle enumerates every connected left-deep order for
// the deliberately narrow oracle domain: one single-column equality edge per
// relation pair, no residual filters, no feedback, and no frequency maps.
// It independently carries per-relation key NDV through each transition.
func exhaustiveJoinOrderOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (joinOrderOracleState, uint64) {
	best := joinOrderOracleState{work: math.MaxUint64}
	var expanded uint64
	var visit func(joinOrderOracleState)
	visit = func(state joinOrderOracleState) {
		if len(state.order) == len(relations) {
			expanded++
			if state.work < best.work || (state.work == best.work && oracleOrderLess(state.order, best.order, relations)) {
				best = state
			}
			return
		}
		included := make([]bool, len(relations))
		for _, relation := range state.order {
			included[relation] = true
		}
		for candidate := range relations {
			if included[candidate] {
				continue
			}
			var connecting *JoinOrderPredicate
			for i := range predicates {
				p := &predicates[i]
				if (p.LeftRelation == candidate && included[p.RightRelation]) ||
					(p.RightRelation == candidate && included[p.LeftRelation]) {
					if connecting != nil {
						// This oracle intentionally excludes multi-edge transitions.
						connecting = nil
						break
					}
					connecting = p
				}
			}
			if connecting == nil {
				continue
			}
			p := *connecting
			existing, existingKey, candidateKey := p.LeftRelation, p.LeftKey, p.RightKey
			if existing == candidate {
				existing, existingKey, candidateKey = p.RightRelation, p.RightKey, p.LeftKey
			}
			existingID := oracleJoinKeyID(existing, existingKey)
			candidateID := oracleJoinKeyID(candidate, candidateKey)
			existingNDV := joinOrderEstimatedDistinct(state.rows, state.distinct[existingID])
			candidateNDV := minUint64(relations[candidate].DistinctKeys[candidateKey], relations[candidate].Rows)
			estimate, err := EstimateJoinCardinality(JoinCardinalityInput{
				Kind: JoinKindInner, LeftRows: state.rows, RightRows: relations[candidate].Rows,
				LeftDistinctKeys: existingNDV, RightDistinctKeys: candidateNDV,
			})
			if err != nil {
				continue
			}
			nextRows := estimate.Rows
			next := joinOrderOracleState{
				rows: nextRows,
				work: saturatingAdd(state.work, saturatingMul(state.rows, relations[candidate].Rows)),
				order: append(append([]int(nil), state.order...), candidate),
				distinct: make(map[string]uint64, len(state.distinct)+len(relations[candidate].DistinctKeys)),
			}
			next.work = saturatingAdd(next.work, nextRows)
			for key, ndv := range state.distinct {
				next.distinct[key] = minUint64(ndv, nextRows)
			}
			for key, ndv := range relations[candidate].DistinctKeys {
				next.distinct[oracleJoinKeyID(candidate, key)] = minUint64(ndv, nextRows)
			}
			joinedNDV := minUint64(existingNDV, joinOrderEstimatedDistinct(relations[candidate].Rows, candidateNDV))
			joinedNDV = minUint64(joinedNDV, nextRows)
			next.distinct[existingID] = joinedNDV
			next.distinct[candidateID] = joinedNDV
			visit(next)
		}
	}
	for start, relation := range relations {
		initial := joinOrderOracleState{
			rows: relation.Rows,
			order: []int{start},
			distinct: make(map[string]uint64, len(relation.DistinctKeys)),
		}
		for key, ndv := range relation.DistinctKeys {
			initial.distinct[oracleJoinKeyID(start, key)] = minUint64(ndv, relation.Rows)
		}
		visit(initial)
	}
	return best, expanded
}

func oracleJoinKeyID(relation int, key string) string {
	// Match the optimizer's internal identity format without using its state.
	return fmt.Sprintf("%d:%s", relation, key)
}

func oracleOrderLess(left, right []int, relations []JoinOrderRelation) bool {
	if right == nil {
		return true
	}
	for i := 0; i < len(left) && i < len(right); i++ {
		if relations[left[i]].Name != relations[right[i]].Name {
			return relations[left[i]].Name < relations[right[i]].Name
		}
	}
	return len(left) < len(right)
}

func TestOptimizeInnerJoinOrderAgainstExhaustiveOracle(t *testing.T) {
	// A star produces many legal leaf permutations while remaining inside the
	// oracle's one-edge-per-transition statistical model.
	const relationCount = 9
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("r%d", i),
			Rows: uint64(700 + i*113),
			DistinctKeys: map[string]uint64{"id": uint64(55 + i*17)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := 1; i < relationCount; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: i, LeftKey: "id", RightKey: "id",
		})
	}

	oracle, expanded := exhaustiveJoinOrderOracle(relations, predicates)
	const wantCompleteOrders = uint64(80640) // 8! orders from the center, plus 8*7! from a leaf.
	if expanded != wantCompleteOrders {
		t.Fatalf("oracle explored %d complete orders, want %d for the nine-node star", expanded, wantCompleteOrders)
	}
	got, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("bounded optimizer: %v", err)
	}
	if got.EstimatedWork != oracle.work {
		t.Fatalf("bounded optimizer work=%d, exhaustive optimum=%d (gap=%d); got order=%v, oracle order=%v",
			got.EstimatedWork, oracle.work, got.EstimatedWork-oracle.work, got.RelationOrder, oracle.order)
	}
	if !reflect.DeepEqual(got.RelationOrder, oracle.order) {
		t.Fatalf("bounded optimizer order=%v, exhaustive optimum=%v", got.RelationOrder, oracle.order)
	}
	t.Logf("oracle complete_orders=%d optimal_work=%d", expanded, oracle.work)
}
