package runtime

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"reflect"
	"sort"
	"strconv"
	"testing"
)

type joinOrderOracleState struct {
	rows     uint64
	work     uint64
	order    []int
	distinct map[int]uint64
}

type joinOrderOracleFactor struct {
	numerator   uint64
	denominator uint64
}

type joinOrderOraclePreparedKey struct {
	relation int
	key      string
}

type joinOrderOracleKeyEntry struct {
	id  int
	ndv uint64
}

type joinOrderOraclePreparedPredicate struct {
	leftRelation        int
	rightRelation       int
	leftID              int
	rightID             int
	leftNDV             uint64
	rightNDV            uint64
	identity            string
	residualNumerator   uint64
	residualDenominator uint64
}

type joinOrderOraclePreparedGraph struct {
	predicates   []joinOrderOraclePreparedPredicate
	incident     [][]int
	relationKeys [][]joinOrderOracleKeyEntry
}

func prepareJoinOrderOracleGraph(relations []JoinOrderRelation, predicates []JoinOrderPredicate) *joinOrderOraclePreparedGraph {
	keyIDs := make(map[joinOrderOraclePreparedKey]int)
	nextID := 1
	lookup := func(relation int, key string) int {
		identity := joinOrderOraclePreparedKey{relation: relation, key: key}
		if id, ok := keyIDs[identity]; ok {
			return id
		}
		id := nextID
		nextID++
		keyIDs[identity] = id
		return id
	}
	graph := &joinOrderOraclePreparedGraph{
		predicates:   make([]joinOrderOraclePreparedPredicate, 0, len(predicates)),
		incident:     make([][]int, len(relations)),
		relationKeys: make([][]joinOrderOracleKeyEntry, len(relations)),
	}
	for relationIndex, relation := range relations {
		entries := make([]joinOrderOracleKeyEntry, 0, len(relation.DistinctKeys))
		for key, ndv := range relation.DistinctKeys {
			entries = append(entries, joinOrderOracleKeyEntry{id: lookup(relationIndex, key), ndv: ndv})
		}
		graph.relationKeys[relationIndex] = entries
	}
	for _, predicate := range predicates {
		leftKeys, rightKeys, _ := joinOrderPredicateKeys(predicate)
		leftName, rightName := joinOrderKeyName(leftKeys), joinOrderKeyName(rightKeys)
		left, right := predicate.LeftRelation, predicate.RightRelation
		index := len(graph.predicates)
		graph.predicates = append(graph.predicates, joinOrderOraclePreparedPredicate{
			leftRelation:  left,
			rightRelation: right,
			leftID:        lookup(left, leftName),
			rightID:       lookup(right, rightName),
			leftNDV:       minUint64(relations[left].DistinctKeys[leftName], relations[left].Rows),
			rightNDV:      minUint64(relations[right].DistinctKeys[rightName], relations[right].Rows),
			identity: relations[left].Name + ":" + leftName + "|" +
				relations[right].Name + ":" + rightName + "|" +
				strconv.FormatUint(predicate.ResidualSelectivityNumerator, 10) + "/" +
				strconv.FormatUint(predicate.ResidualSelectivityDenominator, 10),
			residualNumerator:   predicate.ResidualSelectivityNumerator,
			residualDenominator: predicate.ResidualSelectivityDenominator,
		})
		graph.incident[left] = append(graph.incident[left], index)
		if right != left {
			graph.incident[right] = append(graph.incident[right], index)
		}
	}
	return graph
}

type joinOrderOracleRankedPredicate struct {
	index    int
	rank     uint64
	identity string
}

// exhaustiveJoinOrderOracle enumerates every connected left-deep order for
// equality predicates, including transitions that connect the new relation
// to multiple relations already in the prefix. It intentionally excludes
// feedback and exact frequency distributions. Cardinality estimation uses
// the runtime's public estimator; search, predicate ranking, selectivity
// composition, and state enumeration are implemented independently.
func exhaustiveJoinOrderOracle(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (joinOrderOracleState, uint64, uint64, uint64) {
	graph := prepareJoinOrderOracleGraph(relations, predicates)
	best := joinOrderOracleState{work: math.MaxUint64}
	var expanded uint64
	var visitedPrefixes uint64
	var legalTransitions uint64
	path := make([]int, 0, len(relations))
	ranked := make([]joinOrderOracleRankedPredicate, 0, len(predicates))
	connecting := make([]int, 0, len(predicates))
	factors := make([]joinOrderOracleFactor, 0, len(predicates)*2)
	var visit func(mask uint64, rows uint64, work uint64, distinct map[int]uint64)
	visit = func(mask uint64, rows uint64, work uint64, distinct map[int]uint64) {
		visitedPrefixes++
		if len(path) == len(relations) {
			expanded++
			if work < best.work || (work == best.work && oracleOrderLess(path, best.order, relations)) {
				best.work = work
				best.rows = rows
				best.order = append([]int(nil), path...)
				best.distinct = make(map[int]uint64, len(distinct))
				for id, ndv := range distinct {
					best.distinct[id] = ndv
				}
			}
			return
		}
		for candidate := range relations {
			if mask&(uint64(1)<<candidate) != 0 {
				continue
			}
			connecting = connecting[:0]
			for _, predicateIndex := range graph.incident[candidate] {
				predicate := graph.predicates[predicateIndex]
				other := predicate.leftRelation
				if other == candidate {
					other = predicate.rightRelation
				}
				if other != candidate && mask&(uint64(1)<<other) != 0 {
					connecting = append(connecting, predicateIndex)
				}
			}
			if len(connecting) == 0 {
				continue
			}
			legalTransitions++
			ranked = ranked[:0]
			for _, predicateIndex := range connecting {
				predicate := graph.predicates[predicateIndex]
				priorID, candidateNDV := predicate.leftID, predicate.rightNDV
				if predicate.leftRelation == candidate {
					priorID, candidateNDV = predicate.rightID, predicate.leftNDV
				}
				rank := maxUint64(distinct[priorID], candidateNDV)
				if rank == 0 {
					rank = math.MaxUint64
				}
				ranked = append(ranked, joinOrderOracleRankedPredicate{
					index: predicateIndex, rank: rank, identity: predicate.identity,
				})
			}
			sort.Slice(ranked, func(i, j int) bool {
				if ranked[i].rank != ranked[j].rank {
					return ranked[i].rank < ranked[j].rank
				}
				if ranked[i].identity != ranked[j].identity {
					return ranked[i].identity < ranked[j].identity
				}
				return ranked[i].index < ranked[j].index
			})
			connecting = connecting[:0]
			for _, item := range ranked {
				connecting = append(connecting, item.index)
			}

			first := graph.predicates[connecting[0]]
			existingID, newNDV := first.leftID, first.rightNDV
			if first.leftRelation == candidate {
				existingID, newNDV = first.rightID, first.leftNDV
			}
			existingNDV := distinct[existingID]
			estimate, err := EstimateJoinCardinality(JoinCardinalityInput{
				Kind: JoinKindInner, LeftRows: rows, RightRows: relations[candidate].Rows,
				LeftDistinctKeys: minUint64(existingNDV, rows), RightDistinctKeys: newNDV,
			})
			if err != nil {
				continue
			}

			factors = factors[:0]
			if first.residualDenominator > 0 {
				factors = append(factors, joinOrderOracleFactor{
					numerator:   first.residualNumerator,
					denominator: first.residualDenominator,
				})
			}
			for _, predicateIndex := range connecting[1:] {
				predicate := graph.predicates[predicateIndex]
				priorID, candidateNDV := predicate.leftID, predicate.rightNDV
				if predicate.leftRelation == candidate {
					priorID, candidateNDV = predicate.rightID, predicate.leftNDV
				}
				priorNDV := distinct[priorID]
				if priorNDV > 0 && candidateNDV > 0 {
					factors = append(factors, joinOrderOracleFactor{numerator: 1, denominator: maxUint64(priorNDV, candidateNDV)})
				}
				if predicate.residualDenominator > 0 {
					factors = append(factors, joinOrderOracleFactor{
						numerator:   predicate.residualNumerator,
						denominator: predicate.residualDenominator,
					})
				}
			}
			nextRows := oracleApplySelectivity(estimate.Rows, factors)
			next := make(map[int]uint64, len(distinct)+len(graph.relationKeys[candidate]))
			for id, ndv := range distinct {
				next[id] = minUint64(ndv, nextRows)
			}
			for _, entry := range graph.relationKeys[candidate] {
				next[entry.id] = minUint64(entry.ndv, nextRows)
			}
			for _, predicateIndex := range connecting {
				predicate := graph.predicates[predicateIndex]
				joinedNDV := minUint64(next[predicate.leftID], next[predicate.rightID])
				joinedNDV = minUint64(joinedNDV, nextRows)
				next[predicate.leftID] = joinedNDV
				next[predicate.rightID] = joinedNDV
			}
			nextWork := saturatingAdd(work, saturatingMul(rows, relations[candidate].Rows))
			nextWork = saturatingAdd(nextWork, nextRows)
			path = append(path, candidate)
			visit(mask|(uint64(1)<<candidate), nextRows, nextWork, next)
			path = path[:len(path)-1]
		}
	}
	for start, relation := range relations {
		initial := make(map[int]uint64, len(graph.relationKeys[start]))
		for _, entry := range graph.relationKeys[start] {
			initial[entry.id] = minUint64(entry.ndv, relation.Rows)
		}
		path = append(path[:0], start)
		visit(uint64(1)<<start, relation.Rows, 0, initial)
	}
	return best, expanded, visitedPrefixes, legalTransitions
}

func oracleApplySelectivity(rows uint64, factors []joinOrderOracleFactor) uint64 {
	numeratorHi, numeratorLo := uint64(0), rows
	denominatorHi, denominatorLo := uint64(0), uint64(1)
	multiply := func(hi, lo, operand uint64) (uint64, uint64, bool) {
		mulHi, mulLo := bits.Mul64(lo, operand)
		if hi != 0 {
			extraHi, extraLo := bits.Mul64(hi, operand)
			if extraHi != 0 {
				return 0, 0, false
			}
			var carryLo, carryHi1, carryHi2 uint64
			mulLo, carryLo = bits.Add64(mulLo, extraLo, 0)
			mulHi, carryHi1 = bits.Add64(mulHi, extraHi, 0)
			mulHi, carryHi2 = bits.Add64(mulHi, carryLo, 0)
			if carryHi1 != 0 || carryHi2 != 0 {
				return 0, 0, false
			}
		}
		return mulHi, mulLo, true
	}
	for _, factor := range factors {
		if factor.denominator == 0 || factor.numerator == 0 {
			return 0
		}
		var ok bool
		numeratorHi, numeratorLo, ok = multiply(numeratorHi, numeratorLo, factor.numerator)
		if !ok {
			return oracleApplySelectivityBig(rows, factors)
		}
		denominatorHi, denominatorLo, ok = multiply(denominatorHi, denominatorLo, factor.denominator)
		if !ok {
			return oracleApplySelectivityBig(rows, factors)
		}
	}
	if denominatorHi != 0 {
		return oracleApplySelectivityBig(rows, factors)
	}
	if numeratorHi >= denominatorLo {
		return math.MaxUint64
	}
	quotient, _ := bits.Div64(numeratorHi, numeratorLo, denominatorLo)
	return quotient
}

func oracleApplySelectivityBig(rows uint64, factors []joinOrderOracleFactor) uint64 {
	numerator := new(big.Int).SetUint64(rows)
	denominator := big.NewInt(1)
	for _, factor := range factors {
		if factor.denominator == 0 || factor.numerator == 0 {
			return 0
		}
		numerator.Mul(numerator, new(big.Int).SetUint64(factor.numerator))
		denominator.Mul(denominator, new(big.Int).SetUint64(factor.denominator))
	}
	numerator.Quo(numerator, denominator)
	if !numerator.IsUint64() {
		return math.MaxUint64
	}
	return numerator.Uint64()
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

func assertJoinOrderMatchesOracle(t *testing.T, relations []JoinOrderRelation, predicates []JoinOrderPredicate) uint64 {
	t.Helper()
	oracle, expanded, visitedPrefixes, legalTransitions := exhaustiveJoinOrderOracle(relations, predicates)
	got, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("bounded optimizer: %v", err)
	}
	gap := uint64(0)
	if got.EstimatedWork > oracle.work {
		gap = got.EstimatedWork - oracle.work
	}
	gapBasisPoints := uint64(0)
	if oracle.work > 0 {
		scaled := new(big.Int).Mul(new(big.Int).SetUint64(gap), big.NewInt(10000))
		scaled.Quo(scaled, new(big.Int).SetUint64(oracle.work))
		if scaled.IsUint64() {
			gapBasisPoints = scaled.Uint64()
		} else {
			gapBasisPoints = math.MaxUint64
		}
	}
	t.Logf("oracle complete_orders=%d visited_prefixes=%d legal_transitions=%d optimal_work=%d bounded_work=%d absolute_gap=%d gap_basis_points=%d",
		expanded, visitedPrefixes, legalTransitions, oracle.work, got.EstimatedWork, gap, gapBasisPoints)
	if got.EstimatedWork != oracle.work {
		t.Fatalf("bounded optimizer work=%d, exhaustive optimum=%d (gap=%d); got order=%v, oracle order=%v",
			got.EstimatedWork, oracle.work, gap, got.RelationOrder, oracle.order)
	}
	if !reflect.DeepEqual(got.RelationOrder, oracle.order) {
		t.Fatalf("bounded optimizer order=%v, exhaustive optimum=%v", got.RelationOrder, oracle.order)
	}
	return expanded
}

func TestOptimizeInnerJoinOrderAgainstExhaustiveOracle(t *testing.T) {
	const relationCount = 9
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("r%d", i),
			Rows:         uint64(700 + i*113),
			DistinctKeys: map[string]uint64{"id": uint64(55 + i*17)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := 1; i < relationCount; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: i, LeftKey: "id", RightKey: "id",
		})
	}
	const wantCompleteOrders = uint64(80640)
	expanded := assertJoinOrderMatchesOracle(t, relations, predicates)
	if expanded != wantCompleteOrders {
		t.Fatalf("oracle explored %d complete orders, want %d for the nine-node star", expanded, wantCompleteOrders)
	}
}

func TestOptimizeInnerJoinOrderAgainstMultiPredicateOracle(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 1200, DistinctKeys: map[string]uint64{"x": 240, "y": 120}},
		{Name: "b", Rows: 800, DistinctKeys: map[string]uint64{"x": 160, "y": 80}},
		{Name: "c", Rows: 500, DistinctKeys: map[string]uint64{"x": 100, "y": 50}},
		{Name: "d", Rows: 300, DistinctKeys: map[string]uint64{"x": 60, "y": 30}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "x", RightKey: "x"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "x", RightKey: "x"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "y", RightKey: "y"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "x", RightKey: "x"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "y", RightKey: "y"},
	}
	assertJoinOrderMatchesOracle(t, relations, predicates)
}

func TestOptimizeInnerJoinOrderOracleHandlesCompositeKeysAndResidualSelectivity(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "a", Rows: 900, DistinctKeys: map[string]uint64{"tenant\x1fcode": 180, "region": 30}},
		{Name: "b", Rows: 600, DistinctKeys: map[string]uint64{"tenant\x1fcode": 120, "region": 20}},
		{Name: "c", Rows: 400, DistinctKeys: map[string]uint64{"tenant\x1fcode": 80, "region": 10}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKeys: []string{"tenant", "code"}, RightKeys: []string{"tenant", "code"}, ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 2},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "region", RightKey: "region"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "region", RightKey: "region", ResidualSelectivityNumerator: 1, ResidualSelectivityDenominator: 3},
	}
	assertJoinOrderMatchesOracle(t, relations, predicates)
}

func TestOptimizeInnerJoinOrderFrontierPruningIsStableAcrossInputPermutation(t *testing.T) {
	const relationCount = 10
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		stats := make(map[string]uint64, relationCount-1)
		for j := 0; j < relationCount; j++ {
			if i == j {
				continue
			}
			stats[fmt.Sprintf("k%d", j)] = uint64(20 + i*7 + j*3)
		}
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("r%02d", i),
			Rows:         uint64(1000 + i*113),
			DistinctKeys: stats,
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	for i := 0; i < relationCount; i++ {
		for j := i + 1; j < relationCount; j++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i, RightRelation: j,
				LeftKey: fmt.Sprintf("k%d", j), RightKey: fmt.Sprintf("k%d", i),
			})
		}
	}
	first, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize original input: %v", err)
	}
	permuted := make([]JoinOrderRelation, relationCount)
	oldToNew := make([]int, relationCount)
	for old := 0; old < relationCount; old++ {
		newIndex := relationCount - old - 1
		permuted[newIndex] = relations[old]
		oldToNew[old] = newIndex
	}
	permutedPredicates := make([]JoinOrderPredicate, len(predicates))
	for i, predicate := range predicates {
		predicate.LeftRelation = oldToNew[predicate.LeftRelation]
		predicate.RightRelation = oldToNew[predicate.RightRelation]
		permutedPredicates[i] = predicate
	}
	second, err := OptimizeInnerJoinOrder(permuted, permutedPredicates)
	if err != nil {
		t.Fatalf("optimize permuted input: %v", err)
	}
	nameOrder := func(plan JoinOrderPlan, input []JoinOrderRelation) []string {
		names := make([]string, len(plan.RelationOrder))
		for i, relationIndex := range plan.RelationOrder {
			names[i] = input[relationIndex].Name
		}
		return names
	}
	if !reflect.DeepEqual(nameOrder(first, relations), nameOrder(second, permuted)) {
		t.Fatalf("frontier result depends on input order: original=%v permuted=%v",
			nameOrder(first, relations), nameOrder(second, permuted))
	}
	if first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("estimated work differs after input permutation: %d vs %d", first.EstimatedWork, second.EstimatedWork)
	}
	if first.UsedHeuristic != second.UsedHeuristic {
		t.Fatalf("heuristic lineage differs after input permutation: %t vs %t", first.UsedHeuristic, second.UsedHeuristic)
	}
}

func TestOptimizeInnerJoinOrderDenseGraphReportsExhaustiveRegret(t *testing.T) {
	const relationCount = 8
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		stats := make(map[string]uint64, relationCount-1)
		for j := 0; j < relationCount; j++ {
			if i == j {
				continue
			}
			stats[fmt.Sprintf("k%d", j)] = uint64(17 + i*11 + j*5)
		}
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("dense_%02d", i),
			Rows:         uint64(900 + i*137),
			DistinctKeys: stats,
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	for i := 0; i < relationCount; i++ {
		for j := i + 1; j < relationCount; j++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation:  i,
				RightRelation: j,
				LeftKey:       fmt.Sprintf("k%d", j),
				RightKey:      fmt.Sprintf("k%d", i),
			})
		}
	}
	oracle, completeOrders, visitedPrefixes, legalTransitions := exhaustiveJoinOrderOracle(relations, predicates)
	bounded, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("bounded optimizer: %v", err)
	}
	if bounded.EstimatedWork < oracle.work {
		t.Fatalf("bounded optimizer work %d is below exhaustive oracle %d; oracle/model assumptions diverged", bounded.EstimatedWork, oracle.work)
	}
	absoluteRegret := bounded.EstimatedWork - oracle.work
	regretBasisPoints := uint64(0)
	if oracle.work > 0 {
		scaled := new(big.Int).Mul(new(big.Int).SetUint64(absoluteRegret), big.NewInt(10000))
		scaled.Quo(scaled, new(big.Int).SetUint64(oracle.work))
		if scaled.IsUint64() {
			regretBasisPoints = scaled.Uint64()
		} else {
			regretBasisPoints = math.MaxUint64
		}
	}
	t.Logf("dense-graph oracle complete_orders=%d visited_prefixes=%d legal_transitions=%d optimal_work=%d bounded_work=%d absolute_regret=%d regret_basis_points=%d bounded_order=%v oracle_order=%v",
		completeOrders, visitedPrefixes, legalTransitions, oracle.work, bounded.EstimatedWork,
		absoluteRegret, regretBasisPoints, bounded.RelationOrder, oracle.order)
	if completeOrders != 40320 {
		t.Fatalf("oracle complete orders=%d, want 40320 for the eight-relation complete graph", completeOrders)
	}
}

func TestExhaustiveJoinOrderOracleCountsDistinctGraphTopologies(t *testing.T) {
	const n = 7
	type edge struct{ left, right int }
	fixtures := []struct {
		name  string
		edges []edge
		want  uint64
	}{
		{
			name: "complete",
			want: 5040,
		},
		{
			name: "star",
			want: 1440,
		},
		{
			name: "cycle",
			want: 224,
		},
	}
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			fixtures[0].edges = append(fixtures[0].edges, edge{i, j})
		}
		if i > 0 {
			fixtures[1].edges = append(fixtures[1].edges, edge{0, i})
		}
		fixtures[2].edges = append(fixtures[2].edges, edge{i, (i + 1) % n})
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			relations := make([]JoinOrderRelation, n)
			for i := range relations {
				relations[i] = JoinOrderRelation{
					Name:         fmt.Sprintf("%s_%02d", fixture.name, i),
					Rows:         uint64(1000 + i*100),
					DistinctKeys: make(map[string]uint64),
				}
			}
			predicates := make([]JoinOrderPredicate, 0, len(fixture.edges))
			for edgeIndex, e := range fixture.edges {
				key := fmt.Sprintf("edge_%02d", edgeIndex)
				relations[e.left].DistinctKeys[key] = uint64(100 + edgeIndex*3)
				relations[e.right].DistinctKeys[key] = uint64(90 + edgeIndex*2)
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation:  e.left,
					RightRelation: e.right,
					LeftKey:       key,
					RightKey:      key,
				})
			}
			_, completeOrders, prefixes, transitions := exhaustiveJoinOrderOracle(relations, predicates)
			t.Logf("topology=%s complete_orders=%d visited_prefixes=%d legal_transitions=%d",
				fixture.name, completeOrders, prefixes, transitions)
			if completeOrders != fixture.want {
				t.Fatalf("oracle complete orders=%d, want %d", completeOrders, fixture.want)
			}
			plan, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("bounded optimizer: %v", err)
			}
			oracle, _, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
			if plan.EstimatedWork < oracle.work {
				t.Fatalf("bounded work %d below oracle work %d", plan.EstimatedWork, oracle.work)
			}
		})
	}
}

func TestOptimizeInnerJoinOrderDenseGraphStableAcrossPredicatePermutation(t *testing.T) {
	const relationCount = 8
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		stats := make(map[string]uint64, relationCount-1)
		for j := 0; j < relationCount; j++ {
			if i == j {
				continue
			}
			stats[fmt.Sprintf("k%d", j)] = uint64(31 + i*13 + j*7)
		}
		relations[i] = JoinOrderRelation{
			Name:         fmt.Sprintf("perm_%02d", i),
			Rows:         uint64(1100 + i*97),
			DistinctKeys: stats,
		}
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	for i := 0; i < relationCount; i++ {
		for j := i + 1; j < relationCount; j++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i, RightRelation: j,
				LeftKey: fmt.Sprintf("k%d", j), RightKey: fmt.Sprintf("k%d", i),
			})
		}
	}
	first, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize original predicates: %v", err)
	}
	reordered := make([]JoinOrderPredicate, len(predicates))
	for i, predicate := range predicates {
		predicate.LeftRelation, predicate.RightRelation = predicate.RightRelation, predicate.LeftRelation
		predicate.LeftKey, predicate.RightKey = predicate.RightKey, predicate.LeftKey
		reordered[len(predicates)-i-1] = predicate
	}
	second, err := OptimizeInnerJoinOrder(relations, reordered)
	if err != nil {
		t.Fatalf("optimize reordered predicates: %v", err)
	}
	orderNames := func(plan JoinOrderPlan) []string {
		names := make([]string, len(plan.RelationOrder))
		for i, index := range plan.RelationOrder {
			names[i] = relations[index].Name
		}
		return names
	}
	if !reflect.DeepEqual(orderNames(first), orderNames(second)) {
		t.Fatalf("plan order depends on predicate order/orientation: first=%v second=%v",
			orderNames(first), orderNames(second))
	}
	if first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("estimated work depends on predicate order/orientation: %d vs %d",
			first.EstimatedWork, second.EstimatedWork)
	}
}

func TestJoinOrderFrontierPruningReservesBestKeyContinuation(t *testing.T) {
	const candidateCount = 8
	candidates := make([]joinOrderDPState, candidateCount)
	for i := range candidates {
		ndv := uint64(10 + i)
		if i == candidateCount-1 {
			// The continuation with the strongest NDV signal is deliberately
			// the most expensive candidate, so ordinary Top-K would discard it.
			ndv = 1000
		}
		candidates[i] = joinOrderDPState{
			rows:     uint64(100 + i),
			work:     uint64(100 + i),
			order:    []int{i},
			distinct: map[string]uint64{"future_join_key": ndv},
		}
	}
	const frontierLimit = 3
	retained := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{
			states:    candidates,
			workspace: new(joinOrderSignatureWorkspace),
		},
		frontierLimit,
		false,
		nil,
	)
	if len(retained) != frontierLimit {
		t.Fatalf("retained frontier size=%d, want %d", len(retained), frontierLimit)
	}
	foundBestContinuation := false
	foundSmallestCardinality := false
	for _, state := range retained {
		if state.distinct["future_join_key"] == 1000 {
			foundBestContinuation = true
		}
		if state.rows == 100 {
			foundSmallestCardinality = true
		}
	}
	if !foundBestContinuation {
		t.Fatalf("frontier pruning discarded highest-NDV continuation; retained=%+v", retained)
	}
	if !foundSmallestCardinality {
		t.Fatalf("frontier pruning discarded minimum-cardinality state; retained=%+v", retained)
	}
}

func TestJoinOrderFrontierMultiKeyReservationsUseStableCandidatePriority(t *testing.T) {
	const candidateCount = 8
	keys := []string{"key_a", "key_b", "key_c", "key_d"}
	buildCandidates := func(reverseKeyInsertion bool) []joinOrderDPState {
		candidates := make([]joinOrderDPState, candidateCount)
		for i := range candidates {
			candidates[i] = joinOrderDPState{
				rows:     uint64(100 + i),
				work:     uint64(100 + i),
				order:    []int{i},
				distinct: make(map[string]uint64, len(keys)),
			}
			for offset := range keys {
				index := offset
				if reverseKeyInsertion {
					index = len(keys) - offset - 1
				}
				key := keys[index]
				ndv := uint64(10 + i)
				if i == 4+index {
					ndv = 1000
				}
				candidates[i].distinct[key] = ndv
			}
		}
		return candidates
	}
	retain := func(candidates []joinOrderDPState) []int {
		kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{
				states:    candidates,
				workspace: new(joinOrderSignatureWorkspace),
			},
			3,
			false,
			nil,
		)
		orders := make([]int, 0, len(kept))
		for _, state := range kept {
			orders = append(orders, state.order[0])
		}
		sort.Ints(orders)
		return orders
	}
	first := retain(buildCandidates(false))
	second := retain(buildCandidates(true))
	reversedCandidates := buildCandidates(false)
	for left, right := 0, len(reversedCandidates)-1; left < right; left, right = left+1, right-1 {
		reversedCandidates[left], reversedCandidates[right] = reversedCandidates[right], reversedCandidates[left]
	}
	third := retain(reversedCandidates)
	// Exercise many deterministic candidate-source permutations. Reverse-only
	// coverage can miss order-sensitive heap and reservation interactions.
	for seed := uint64(1); seed <= 128; seed++ {
		permuted := buildCandidates(false)
		rng := seed
		for i := len(permuted) - 1; i > 0; i-- {
			rng = rng*6364136223846793005 + 1442695040888963407
			j := int(rng % uint64(i+1))
			permuted[i], permuted[j] = permuted[j], permuted[i]
		}
		got := retain(permuted)
		if !reflect.DeepEqual(got, []int{0, 4, 5}) {
			t.Fatalf("retained candidates changed for deterministic permutation seed %d: got %v, want [0 4 5]", seed, got)
		}
	}
	want := []int{0, 4, 5}
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("retained candidates=%v, want stable-priority reservations %v", first, want)
	}
	if !reflect.DeepEqual(second, want) {
		t.Fatalf("retained candidates changed with key insertion order: got %v, want %v", second, want)
	}
	if !reflect.DeepEqual(third, want) {
		t.Fatalf("retained candidates changed with source order: got %v, want %v", third, want)
	}
}
