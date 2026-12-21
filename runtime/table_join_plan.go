package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ErrJoinOrderResidualSelectivityConflict reports predicates that supply both
// the exact post-residual key distribution and a rational residual
// selectivity. Each input independently describes the same filtered row count,
// so honoring one would silently discard the other.
var ErrJoinOrderResidualSelectivityConflict = errors.New("exact residual key frequencies cannot be combined with rational residual selectivity")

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
	// MaxKeyFrequency optionally records the largest observed frequency for
	// each join-key vector. Keys use the same naming convention as DistinctKeys.
	// It is distribution metadata, not a complete frequency histogram.
	MaxKeyFrequency map[string]uint64
	// KeyFrequencyHistogram optionally records observed bucket sizes for each
	// join-key vector, largest first or in arbitrary order. Values are bucket
	// row counts, not key values; the optimizer uses the largest bucket as a
	// measured skew bound. Each bucket is clamped to Rows.
	KeyFrequencyHistogram map[string][]uint64
	// KeyFrequencyByValue stores exact value-to-row-frequency observations.
	// A key is complete only when its positive bucket counts sum to Rows;
	// incomplete maps are ignored for exact cardinality estimation.
	KeyFrequencyByValue map[string]map[string]uint64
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
	// ResidualKeyFrequencyByValue optionally supplies the exact post-residual
	// output frequency for each value of this predicate's join-key vector.
	// It is usable only with complete exact input distributions, one
	// connecting predicate, and no rational residual selectivity.
	ResidualKeyFrequencyByValue map[string]uint64
}

type joinOrderPredicateKeyPair struct {
	left  []string
	right []string
	valid bool
}

func prepareJoinOrderPredicateKeys(predicates []JoinOrderPredicate) []joinOrderPredicateKeyPair {
	prepared := make([]joinOrderPredicateKeyPair, len(predicates))
	for i, predicate := range predicates {
		left, right, valid := joinOrderPredicateKeys(predicate)
		prepared[i] = joinOrderPredicateKeyPair{left: left, right: right, valid: valid}
	}
	return prepared
}

func joinOrderPredicateKeys(predicate JoinOrderPredicate) ([]string, []string, bool) {
	// Each side must use exactly one representation. Silently preferring the
	// vector form when both are populated can hide caller metadata mistakes.
	if (len(predicate.LeftKeys) > 0 && predicate.LeftKey != "") ||
		(len(predicate.RightKeys) > 0 && predicate.RightKey != "") {
		return nil, nil, false
	}
	left, right := predicate.LeftKeys, predicate.RightKeys
	if len(left) == 0 && predicate.LeftKey != "" { left = []string{predicate.LeftKey} }
	if len(right) == 0 && predicate.RightKey != "" { right = []string{predicate.RightKey} }
	if len(left) == 0 || len(left) != len(right) { return nil, nil, false }
	for i := range left {
		// The unit separator is the canonical delimiter for composite key
		// vectors. Allowing it inside a column name makes a single key
		// indistinguishable from a multi-column vector in statistics maps.
		if left[i] == "" || right[i] == "" ||
			strings.Contains(left[i], "\x1f") || strings.Contains(right[i], "\x1f") {
			return nil, nil, false
		}
	}
	return left, right, true
}

func joinOrderKeyName(keys []string) string { return strings.Join(keys, "\x1f") }

// joinKeyID formats the legacy relation-local join key identity. Callers inside
// the optimizer use the precomputed identity cache; this helper covers
// package-level analysis helpers that run without a cache.
func joinKeyID(relation int, key string) string { return strconv.Itoa(relation) + ":" + key }

 
// joinOrderEqualityNode identifies one relation-local join-key component.
// Keeping relation and key separate avoids formatting composite string IDs
// during equality-closure construction.
type joinOrderEqualityNode struct {
	relation int
	key      string
}

// joinOrderRedundantConnectingEqualities builds the equality closure for the
// joined prefix plus the first edge admitting candidate. It identifies extra
// connecting edges whose equality conditions are already implied. Residual
// filters remain independent and are never classified as redundant here.
type joinOrderEqualityClosure struct {
	nodeIDs map[joinOrderEqualityNode]int
	parent  []int
	rank    []uint8
}

func newJoinOrderEqualityClosure(capacity int) *joinOrderEqualityClosure {
	if capacity < 0 { capacity = 0 }
	return &joinOrderEqualityClosure{
		nodeIDs: make(map[joinOrderEqualityNode]int, capacity),
		parent: make([]int, 0, capacity),
		rank: make([]uint8, 0, capacity),
	}
}

func (closure *joinOrderEqualityClosure) cloneInto(dst *joinOrderEqualityClosure) *joinOrderEqualityClosure {
	if closure == nil { return nil }
	if dst == nil || dst == closure {
		dst = newJoinOrderEqualityClosure(len(closure.nodeIDs))
	}
	if dst.nodeIDs == nil {
		dst.nodeIDs = make(map[joinOrderEqualityNode]int, len(closure.nodeIDs))
	}
	clear(dst.nodeIDs)
	for node, id := range closure.nodeIDs { dst.nodeIDs[node] = id }
	dst.parent = append(dst.parent[:0], closure.parent...)
	dst.rank = append(dst.rank[:0], closure.rank...)
	return dst
}

func (closure *joinOrderEqualityClosure) clone() *joinOrderEqualityClosure {
	return closure.cloneInto(nil)
}

func (closure *joinOrderEqualityClosure) nodeID(relation int, key string) int {
	node := joinOrderEqualityNode{relation: relation, key: key}
	if id, ok := closure.nodeIDs[node]; ok { return id }
	id := len(closure.parent)
	closure.nodeIDs[node] = id
	closure.parent = append(closure.parent, id)
	closure.rank = append(closure.rank, 0)
	return id
}

func (closure *joinOrderEqualityClosure) find(id int) int {
	if closure.parent[id] != id { closure.parent[id] = closure.find(closure.parent[id]) }
	return closure.parent[id]
}

func (closure *joinOrderEqualityClosure) union(left, right int) {
	leftRoot, rightRoot := closure.find(left), closure.find(right)
	if leftRoot == rightRoot { return }
	if closure.rank[leftRoot] < closure.rank[rightRoot] { leftRoot, rightRoot = rightRoot, leftRoot }
	closure.parent[rightRoot] = leftRoot
	if closure.rank[leftRoot] == closure.rank[rightRoot] { closure.rank[leftRoot]++ }
}

func (closure *joinOrderEqualityClosure) addPredicateKeys(leftRelation, rightRelation int, leftKeys, rightKeys []string) {
	for i := range leftKeys {
		closure.union(
			closure.nodeID(leftRelation, leftKeys[i]),
			closure.nodeID(rightRelation, rightKeys[i]),
		)
	}
}

func (closure *joinOrderEqualityClosure) addPredicate(predicate JoinOrderPredicate) bool {
	leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
	if !valid { return false }
	closure.addPredicateKeys(predicate.LeftRelation, predicate.RightRelation, leftKeys, rightKeys)
	return true
}

// newJoinOrderPrefixEqualityClosure builds only the equalities internal to an
// already joined prefix. The optimizer treats the cached closure as a base
// state: candidate edges are applied with rollback and the base is restored
// before another candidate or DP state can observe it.
func newJoinOrderPrefixEqualityClosure(prefix []int, predicates []JoinOrderPredicate) *joinOrderEqualityClosure {
	return newJoinOrderPrefixEqualityClosurePrepared(prefix, predicates, prepareJoinOrderPredicateKeys(predicates))
}

const joinOrderPrefixEqualityClosureCacheMaxEntries = 256

// joinOrderPrefixEqualityClosureForMask bounds the per-optimization cache.
// The cache is local to one planning call, but a wide relation graph can still
// visit many subsets; retaining one O(predicate-count) closure per subset can
// otherwise dominate the planner's peak memory. Once the small cache is full,
// later subsets are built on demand without being retained.
func joinOrderPrefixEqualityClosureForMask(
	cache map[uint64]*joinOrderEqualityClosure,
	mask uint64,
	prefix []int,
	predicates []JoinOrderPredicate,
	prepared []joinOrderPredicateKeyPair,
) (*joinOrderEqualityClosure, bool) {
	if closure, ok := cache[mask]; ok {
		return closure, true
	}
	closure := newJoinOrderPrefixEqualityClosurePrepared(prefix, predicates, prepared)
	if len(cache) < joinOrderPrefixEqualityClosureCacheMaxEntries {
		cache[mask] = closure
	}
	return closure, false
}

func newJoinOrderPrefixEqualityClosurePrepared(
	prefix []int,
	predicates []JoinOrderPredicate,
	prepared []joinOrderPredicateKeyPair,
) *joinOrderEqualityClosure {
	if len(prepared) != len(predicates) { return nil }
	var prefixMask uint16
	for _, relation := range prefix {
		if relation < 0 || relation >= 16 { return nil }
		prefixMask |= uint16(1) << relation
	}
	inPrefix := func(relation int) bool {
		return relation >= 0 && relation < 16 && prefixMask&(uint16(1)<<relation) != 0
	}
	closure := newJoinOrderEqualityClosure(2 * len(predicates))
	for i, predicate := range predicates {
		if inPrefix(predicate.LeftRelation) && inPrefix(predicate.RightRelation) {
			keys := prepared[i]
			if !keys.valid { return nil }
			closure.addPredicateKeys(predicate.LeftRelation, predicate.RightRelation, keys.left, keys.right)
		}
	}
	return closure
}

type joinOrderEqualityUnionChange struct {
	child int
	parent int
	oldRank uint8
}

// Avoid pinning pathological one-off equality-closure scratch buffers.
const joinOrderEqualityRollbackWorkspaceMaxRetainedEntries = 4096

type joinOrderEqualityRollbackWorkspace struct {
	changes []joinOrderEqualityUnionChange
	nodeIDs map[joinOrderEqualityNode]int
}

func (closure *joinOrderEqualityClosure) findRootWithoutCompression(id int) int {
	for closure.parent[id] != id {
		id = closure.parent[id]
	}
	return id
}

func (closure *joinOrderEqualityClosure) nodeIDTracked(relation int, key string, workspace *joinOrderEqualityRollbackWorkspace) int {
	node := joinOrderEqualityNode{relation: relation, key: key}
	if id, ok := closure.nodeIDs[node]; ok {
		return id
	}
	if id, ok := workspace.nodeIDs[node]; ok {
		return id
	}
	id := len(closure.parent)
	workspace.nodeIDs[node] = id
	closure.parent = append(closure.parent, id)
	closure.rank = append(closure.rank, 0)
	return id
}

func (closure *joinOrderEqualityClosure) addPredicateTrackedKeys(
	leftRelation, rightRelation int,
	leftKeys, rightKeys []string,
	workspace *joinOrderEqualityRollbackWorkspace,
) {
	for i := range leftKeys {
		left := closure.nodeIDTracked(leftRelation, leftKeys[i], workspace)
		right := closure.nodeIDTracked(rightRelation, rightKeys[i], workspace)
		leftRoot, rightRoot := closure.findRootWithoutCompression(left), closure.findRootWithoutCompression(right)
		if leftRoot == rightRoot { continue }
		if closure.rank[leftRoot] < closure.rank[rightRoot] {
			leftRoot, rightRoot = rightRoot, leftRoot
		}
		workspace.changes = append(workspace.changes, joinOrderEqualityUnionChange{
			child: rightRoot, parent: leftRoot, oldRank: closure.rank[leftRoot],
		})
		closure.parent[rightRoot] = leftRoot
		if closure.rank[leftRoot] == closure.rank[rightRoot] {
			closure.rank[leftRoot]++
		}
	}
}

func (closure *joinOrderEqualityClosure) addPredicateTracked(predicate JoinOrderPredicate, workspace *joinOrderEqualityRollbackWorkspace) bool {
	leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
	if !valid { return false }
	closure.addPredicateTrackedKeys(predicate.LeftRelation, predicate.RightRelation, leftKeys, rightKeys, workspace)
	return true
}

func (closure *joinOrderEqualityClosure) rollback(workspace *joinOrderEqualityRollbackWorkspace, parentLen, rankLen int) {
	for i := len(workspace.changes)-1; i >= 0; i-- {
		change := workspace.changes[i]
		closure.parent[change.child] = change.child
		closure.rank[change.parent] = change.oldRank
	}
	nodeCount := len(workspace.nodeIDs)
	clear(workspace.nodeIDs)
	if nodeCount > joinOrderEqualityRollbackWorkspaceMaxRetainedEntries {
		workspace.nodeIDs = nil
	}
	closure.parent = closure.parent[:parentLen]
	closure.rank = closure.rank[:rankLen]
	if cap(workspace.changes) > joinOrderEqualityRollbackWorkspaceMaxRetainedEntries {
		workspace.changes = nil
	} else {
		workspace.changes = workspace.changes[:0]
	}
}

// joinOrderRedundantConnectingEqualitiesRollbackInto temporarily adds the
// candidate's admission edge to its cached prefix closure, evaluates the other
// edges, and rolls every union and newly introduced node back before returning.
// The optimizer visits candidates sequentially, so this avoids cloning the
// closure map and parent/rank arrays for each candidate.
func joinOrderRedundantConnectingEqualitiesRollbackInto(dst []bool, workspace *joinOrderEqualityRollbackWorkspace, candidate, firstIndex int, connecting []int, prefixClosure *joinOrderEqualityClosure, predicates []JoinOrderPredicate) []bool {
	return joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
		dst, workspace, candidate, firstIndex, connecting, prefixClosure, predicates,
		prepareJoinOrderPredicateKeys(predicates))
}

func joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
	dst []bool,
	workspace *joinOrderEqualityRollbackWorkspace,
	candidate, firstIndex int,
	connecting []int,
	prefixClosure *joinOrderEqualityClosure,
	predicates []JoinOrderPredicate,
	prepared []joinOrderPredicateKeyPair,
) []bool {
	if firstIndex < 0 || firstIndex >= len(predicates) || prefixClosure == nil ||
		workspace == nil || len(prepared) != len(predicates) { return nil }
	first := predicates[firstIndex]
	firstKeys := prepared[firstIndex]
	if !firstKeys.valid || (first.LeftRelation != candidate && first.RightRelation != candidate) { return nil }
	parentLen, rankLen := len(prefixClosure.parent), len(prefixClosure.rank)
	workspace.changes = workspace.changes[:0]
	if workspace.nodeIDs == nil {
		workspace.nodeIDs = make(map[joinOrderEqualityNode]int, len(connecting)*2)
	}
	prefixClosure.addPredicateTrackedKeys(
		first.LeftRelation, first.RightRelation, firstKeys.left, firstKeys.right, workspace)
	if cap(dst) < len(predicates) {
		dst = make([]bool, len(predicates))
	} else {
		dst = dst[:len(predicates)]
		clear(dst)
	}
	for _, predicateIndex := range connecting[1:] {
		if predicateIndex < 0 || predicateIndex >= len(predicates) { continue }
		predicate := predicates[predicateIndex]
		keys := prepared[predicateIndex]
		if !keys.valid || (predicate.LeftRelation != candidate && predicate.RightRelation != candidate) { continue }
		implied := true
		for i := range keys.left {
			left := prefixClosure.nodeIDTracked(predicate.LeftRelation, keys.left[i], workspace)
			right := prefixClosure.nodeIDTracked(predicate.RightRelation, keys.right[i], workspace)
			if prefixClosure.findRootWithoutCompression(left) != prefixClosure.findRootWithoutCompression(right) {
				implied = false
				break
			}
		}
		dst[predicateIndex] = implied
	}
	prefixClosure.rollback(workspace, parentLen, rankLen)
	return dst
}

// joinOrderRedundantConnectingEqualitiesFromPrefix adds the candidate's first
// edge to a private copy of the shared prefix closure, then checks which
// additional candidate equalities are already implied.
func joinOrderRedundantConnectingEqualitiesFromPrefixAndClosureInto(dst []bool, closureScratch *joinOrderEqualityClosure, candidate, firstIndex int, connecting []int, prefixClosure *joinOrderEqualityClosure, predicates []JoinOrderPredicate) []bool {
	if firstIndex < 0 || firstIndex >= len(predicates) || prefixClosure == nil { return nil }
	first := predicates[firstIndex]
	if first.LeftRelation != candidate && first.RightRelation != candidate { return nil }
	closure := prefixClosure.cloneInto(closureScratch)
	if !closure.addPredicate(first) { return nil }
	if cap(dst) < len(predicates) {
		dst = make([]bool, len(predicates))
	} else {
		dst = dst[:len(predicates)]
		clear(dst)
	}
	for _, predicateIndex := range connecting[1:] {
		if predicateIndex < 0 || predicateIndex >= len(predicates) { continue }
		predicate := predicates[predicateIndex]
		leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
		if !valid || (predicate.LeftRelation != candidate && predicate.RightRelation != candidate) { continue }
		implied := true
		for i := range leftKeys {
			if closure.find(closure.nodeID(predicate.LeftRelation, leftKeys[i])) !=
				closure.find(closure.nodeID(predicate.RightRelation, rightKeys[i])) {
				implied = false
				break
			}
		}
		dst[predicateIndex] = implied
	}
	return dst
}

func joinOrderRedundantConnectingEqualitiesFromPrefixInto(dst []bool, candidate, firstIndex int, connecting []int, prefixClosure *joinOrderEqualityClosure, predicates []JoinOrderPredicate) []bool {
	return joinOrderRedundantConnectingEqualitiesFromPrefixAndClosureInto(
		dst, nil, candidate, firstIndex, connecting, prefixClosure, predicates)
}

func joinOrderRedundantConnectingEqualitiesFromPrefix(candidate, firstIndex int, connecting []int, prefixClosure *joinOrderEqualityClosure, predicates []JoinOrderPredicate) []bool {
	return joinOrderRedundantConnectingEqualitiesFromPrefixInto(nil, candidate, firstIndex, connecting, prefixClosure, predicates)
}

// joinOrderRedundantConnectingEqualities retains the standalone entry point
// used by tests and benchmarks; the optimizer reuses the prefix closure.
func joinOrderRedundantConnectingEqualities(candidate, firstIndex int, connecting, prefix []int, predicates []JoinOrderPredicate) []bool {
	if firstIndex < 0 || firstIndex >= len(predicates) { return nil }
	prefixClosure := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	return joinOrderRedundantConnectingEqualitiesFromPrefix(candidate, firstIndex, connecting, prefixClosure, predicates)
}

// joinOrderPreparedPredicate caches the state-independent parts of a
// predicate's transition priority. The DP loop evaluates this for every
// connecting predicate at every state transition, so formatting relation/key
// identities once removes repeated string allocation from the planner's
// hottest path without changing ranking semantics.
type joinOrderPreparedPredicate struct {
	identity string
	leftRelation int
	leftID string
	rightID string
	leftNDV uint64
	rightNDV uint64
}

func prepareJoinOrderPredicatePriorities(
	predicates []JoinOrderPredicate,
	preparedKeys []joinOrderPredicateKeyPair,
	relations []JoinOrderRelation,
	joinKeyID func(int, string) string,
) []joinOrderPreparedPredicate {
	prepared := make([]joinOrderPreparedPredicate, len(predicates))
	for index, predicate := range predicates {
		keys := preparedKeys[index]
		leftKeyName := joinOrderKeyName(keys.left)
		rightKeyName := joinOrderKeyName(keys.right)
		left := relations[predicate.LeftRelation]
		right := relations[predicate.RightRelation]
		identity := left.Name + ":" + leftKeyName + "|" + right.Name + ":" + rightKeyName + "|" +
			strconv.FormatUint(predicate.ResidualSelectivityNumerator, 10) + "/" +
			strconv.FormatUint(predicate.ResidualSelectivityDenominator, 10)
		prepared[index] = joinOrderPreparedPredicate{
			identity: identity,
			leftRelation: predicate.LeftRelation,
			leftID: joinKeyID(predicate.LeftRelation, leftKeyName),
			rightID: joinKeyID(predicate.RightRelation, rightKeyName),
			leftNDV: minUint64(left.DistinctKeys[leftKeyName], left.Rows),
			rightNDV: minUint64(right.DistinctKeys[rightKeyName], right.Rows),
		}
	}
	return prepared
}

func joinOrderPreparedPredicatePriority(predicate joinOrderPreparedPredicate, state joinOrderDPState, candidate int) (uint64, string) {
	priorNDV := state.distinct[predicate.leftID]
	candidateNDV := predicate.rightNDV
	if predicate.leftRelation == candidate {
		priorNDV = state.distinct[predicate.rightID]
		candidateNDV = predicate.leftNDV
	}
	denominator := maxUint64(priorNDV, candidateNDV)
	if denominator == 0 { denominator = ^uint64(0) }
	return denominator, predicate.identity
}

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

// JoinPredicateStatisticsEvidence describes the input evidence available
// for one equality predicate. It is diagnostic metadata; it does not change
// predicate legality or claim that estimated cardinalities are exact.
type JoinPredicateStatisticsEvidence struct {
	PredicateIndex int
	LeftRelation int
	RightRelation int
	LeftKey string
	RightKey string
	LeftConfidence JoinStatisticsConfidence
	RightConfidence JoinStatisticsConfidence
	LeftRows uint64
	LeftCoveredRows uint64
	LeftDistinctKeys uint64
	LeftCoverageBasisPoints uint16
	RightRows uint64
	RightCoveredRows uint64
	RightDistinctKeys uint64
	RightCoverageBasisPoints uint16
	ExactJoinEligible bool
	Reason string
}

// JoinCardinalityEvidence classifies the evidence used for one cardinality transition.
type JoinCardinalityEvidence uint8

const (
	JoinCardinalityEvidenceUnknown JoinCardinalityEvidence = iota
	JoinCardinalityEvidenceExact
	JoinCardinalityEvidenceEstimated
	JoinCardinalityEvidenceUnavailable
	JoinCardinalityEvidenceFeedbackAdjusted
	JoinCardinalityEvidenceCompound
	JoinCardinalityEvidenceCompoundFeedbackAdjusted
)

func (e JoinCardinalityEvidence) String() string {
	switch e {
	case JoinCardinalityEvidenceExact: return "exact"
	case JoinCardinalityEvidenceEstimated: return "estimated"
	case JoinCardinalityEvidenceUnavailable: return "unavailable"
	case JoinCardinalityEvidenceFeedbackAdjusted: return "feedback-adjusted"
	case JoinCardinalityEvidenceCompound: return "compound"
	case JoinCardinalityEvidenceCompoundFeedbackAdjusted: return "compound-feedback-adjusted"
	default: return "unknown"
	}
}

// joinOrderTransitionEvidenceCoverage returns the minimum row coverage
// across both inputs of every equality predicate used by this transition.
// A joined intermediate contributes coverage only when its exact value
// distribution was propagated; stale base-table coverage is never reused.
func joinOrderTransitionEvidenceCoverage(state joinOrderDPState, candidate int, connecting []int, predicates []JoinOrderPredicate, relations []JoinOrderRelation) uint16 {
	coverage := uint16(10000)
	for _, predicateIndex := range connecting {
		predicate := predicates[predicateIndex]
		leftKeys, rightKeys, _ := joinOrderPredicateKeys(predicate)
		priorRelation, priorKeys, candidateKeys := predicate.LeftRelation, leftKeys, rightKeys
		if predicate.LeftRelation == candidate {
			priorRelation, priorKeys, candidateKeys = predicate.RightRelation, rightKeys, leftKeys
		}
		priorCoverage := uint16(0)
		priorID := joinKeyID(priorRelation, joinOrderKeyName(priorKeys))
		if buckets, ok := state.valueFrequency[priorID]; ok && len(buckets) > 0 {
			priorCoverage = 10000
		} else if len(state.order) == 1 {
			priorCoverage = ClassifyJoinOrderKeyStatistics(relations[priorRelation], priorKeys).CoverageBasisPoints
		}
		candidateCoverage := ClassifyJoinOrderKeyStatistics(relations[candidate], candidateKeys).CoverageBasisPoints
		if priorCoverage < coverage { coverage = priorCoverage }
		if candidateCoverage < coverage { coverage = candidateCoverage }
	}
	if len(connecting) == 0 { return 0 }
	return coverage
}

// classifyJoinCardinalityEvidence assigns one stable evidence class to a
// transition. Compound takes precedence over a single-source estimate, while
// feedback remains visible when it adjusts a compound estimate.
func classifyJoinCardinalityEvidence(heuristic bool, connectingPredicates, selectivityFactors int, feedbackApplied, exactFrequencyUnavailable, residualDistributionUnavailable bool) JoinCardinalityEvidence {
	compound := connectingPredicates > 1 || selectivityFactors > 0
	if compound && feedbackApplied { return JoinCardinalityEvidenceCompoundFeedbackAdjusted }
	if compound { return JoinCardinalityEvidenceCompound }
	if feedbackApplied { return JoinCardinalityEvidenceFeedbackAdjusted }
	if exactFrequencyUnavailable || residualDistributionUnavailable { return JoinCardinalityEvidenceUnavailable }
	if heuristic { return JoinCardinalityEvidenceEstimated }
	return JoinCardinalityEvidenceExact
}

// JoinOrderPlan is a left-deep inner-join order. EstimatedRowsAfterStep and
// EstimatedWork are heuristic planning values, not execution measurements.
type JoinOrderPlan struct {
	RelationOrder []int
	EstimatedRowsAfterStep []uint64
	EstimatedJoinKeyDistinctAfterStep []uint64
	// EstimatedJoinSkewRatioAfterStep compares the estimated largest joined
	// key bucket with the estimated average bucket. Values above four indicate
	// a skew risk; they do not alter expected cardinality.
	EstimatedJoinSkewRatioAfterStep []float64
	// EstimatedJoinSkewIsExactAfterStep is true only when a complete exact
	// value-frequency distribution determined the reported skew ratio.
	// False means the ratio is a heuristic, not that skew is absent.
	EstimatedJoinSkewIsExactAfterStep []bool
	// EstimatedCardinalityIsHeuristicAfterStep identifies which individual
	// join transitions used heuristic cardinality evidence.
	EstimatedCardinalityIsHeuristicAfterStep []bool
	// CardinalityEvidenceAfterStep preserves the evidence class for each
	// transition. It is more expressive than the compatibility heuristic flag.
	CardinalityEvidenceAfterStep []JoinCardinalityEvidence
	// EvidenceCoverageBasisPointsAfterStep is the conservative minimum
	// per-value-frequency row coverage across the equality inputs used by
	// each transition. Values are in [0, 10000].
	EvidenceCoverageBasisPointsAfterStep []uint16
	EstimatedWork uint64
	UsedHeuristic bool
	// FeedbackApplied reports whether any transition consumed execution
	// feedback. It is independent of UsedHeuristic, which describes the
	// cardinality model rather than the evidence source.
	FeedbackApplied bool
	// FeedbackAppliedAfterStep identifies which individual transitions blended
	// execution feedback into their cardinality estimate.
	FeedbackAppliedAfterStep []bool
	// FeedbackRejectedReason explains when a feedback-aware entry point safely
	// fell back to the baseline plan.
	FeedbackRejectedReason string
	// StatisticsEvidence is ordered by input predicate index and explains
	// whether each base-input key distribution can support exact matching.
	StatisticsEvidence []JoinPredicateStatisticsEvidence
}

// OptimizeInnerJoinOrder exhaustively evaluates connected left-deep orders for
// small inner-join components. It intentionally rejects outer/semi/anti joins:
// their null-extension and row-preservation semantics require stronger
// legality analysis before reordering is safe. Components are capped at twelve
// relations; subset-state retention is bounded to control planning memory.
type joinSelectivityFactor struct { numerator, denominator uint64 }

func applyJoinSelectivityFactors(rows uint64, factors []joinSelectivityFactor) uint64 {
	n := new(big.Int).SetUint64(rows)
	d := big.NewInt(1)
	for _, factor := range factors {
		if factor.denominator == 0 || factor.numerator == 0 { return 0 }
		n.Mul(n, new(big.Int).SetUint64(factor.numerator))
		d.Mul(d, new(big.Int).SetUint64(factor.denominator))
	}
	n.Quo(n, d)
	if !n.IsUint64() { return ^uint64(0) }
	return n.Uint64()
}

type joinOrderDPHistory struct {
	parent *joinOrderDPHistory
	rows uint64
	ndv uint64
	skewRatio float64
	skewExact bool
	stepHeuristic bool
	stepEvidence JoinCardinalityEvidence
	stepCoverageBasisPoints uint16
	stepFeedbackApplied bool
	depth int
}

// joinOrderDPLineage is a compact immutable parent link. DP states share
// prefixes instead of copying full path histories at every transition.
type joinOrderDPLineage struct {
	signature string
	relationIndex int
	predicateIndexes []int
	rows uint64
	work uint64
	parent *joinOrderDPLineage
}

// newJoinOrderDPLineage snapshots the predicate indexes for a retained
// diagnostic candidate. Callers should invoke it only after same-signature
// deduplication has selected the candidate as the representative.
func newJoinOrderDPLineage(signature string, relationIndex int, predicateIndexes []int, rows, work uint64, parent *joinOrderDPLineage) *joinOrderDPLineage {
	return &joinOrderDPLineage{
		signature: signature,
		relationIndex: relationIndex,
		predicateIndexes: append([]int(nil), predicateIndexes...),
		rows: rows,
		work: work,
		parent: parent,
	}
}

type joinOrderDPState struct {
	rows uint64
	work uint64
	heuristic bool
	// confidenceLineage records per-step cardinality confidence in execution
	// order. A set bit means that step used a heuristic estimate.
	confidenceLineage uint16
	// evidenceLineage stores three bits per transition in execution order.
	evidenceLineage uint64
	// coverageLineage stores two bytes per step in execution order.
	coverageLineage string
	feedbackApplied bool
	// statisticsBoundedByRows means every NDV and maximum-frequency entry
	// is already <= rows. It allows non-selective transitions to share the
	// immutable maps without rescanning every entry.
	statisticsBoundedByRows bool
	order []int
	distinct map[string]uint64
	maxFrequency map[string]uint64
	// valueFrequency retains complete exact distributions for join-key
	// vectors whose frequencies remain derivable after prior joins.
	valueFrequency map[string]map[string]uint64
	history *joinOrderDPHistory
	lineage *joinOrderDPLineage
}

// appendJoinOrderDPHistory adds one immutable step without copying the
// accumulated metric slices. A candidate state owns only this small node.
func appendJoinOrderDPHistory(parent *joinOrderDPHistory, rows, ndv uint64, skewRatio float64, skewExact, stepHeuristic bool, evidence ...JoinCardinalityEvidence) *joinOrderDPHistory {
	depth := 1
	if parent != nil {
		depth = parent.depth + 1
	}
	stepEvidence := JoinCardinalityEvidenceExact
	if stepHeuristic { stepEvidence = JoinCardinalityEvidenceEstimated }
	if len(evidence) > 0 { stepEvidence = evidence[0] }
	return &joinOrderDPHistory{parent: parent, rows: rows, ndv: ndv, skewRatio: skewRatio, skewExact: skewExact, stepHeuristic: stepHeuristic, stepEvidence: stepEvidence, depth: depth}
}

// appendJoinOrderDPHistoryWithCoverage preserves the legacy helper signature
// while attaching coverage to the newly allocated immutable history node.
func appendJoinOrderDPHistoryWithCoverage(parent *joinOrderDPHistory, rows, ndv uint64, skewRatio float64, skewExact, stepHeuristic bool, evidence JoinCardinalityEvidence, coverage uint16) *joinOrderDPHistory {
	history := appendJoinOrderDPHistory(parent, rows, ndv, skewRatio, skewExact, stepHeuristic, evidence)
	history.stepCoverageBasisPoints = coverage
	return history
}

// appendJoinOrderDPHistoryWithEvidence attaches every diagnostic fact for one
// transition. It exists alongside the legacy helpers so callers that only
// need a subset of the lineage keep their short call sites.
func appendJoinOrderDPHistoryWithEvidence(parent *joinOrderDPHistory, rows, ndv uint64, skewRatio float64, skewExact, stepHeuristic, stepFeedbackApplied bool, evidence JoinCardinalityEvidence, coverage uint16) *joinOrderDPHistory {
	history := appendJoinOrderDPHistoryWithCoverage(parent, rows, ndv, skewRatio, skewExact, stepHeuristic, evidence, coverage)
	history.stepFeedbackApplied = stepFeedbackApplied
	return history
}

// materializeJoinOrderDPHistory restores the public plan slices in forward
// execution order after the winning DP state has been selected.
func materializeJoinOrderDPHistory(history *joinOrderDPHistory) (rows, ndv []uint64, skewRatio []float64, skewExact, stepHeuristic []bool) {
	if history == nil {
		return nil, nil, nil, nil, nil
	}
	rows = make([]uint64, history.depth)
	ndv = make([]uint64, history.depth)
	skewRatio = make([]float64, history.depth)
	skewExact = make([]bool, history.depth)
	stepHeuristic = make([]bool, history.depth)
	for node, index := history, history.depth-1; node != nil; node, index = node.parent, index-1 {
		rows[index], ndv[index], skewRatio[index], skewExact[index], stepHeuristic[index] = node.rows, node.ndv, node.skewRatio, node.skewExact, node.stepHeuristic
	}
	return rows, ndv, skewRatio, skewExact, stepHeuristic
}

// materializeJoinOrderEvidence restores per-transition evidence classes.
func materializeJoinOrderEvidence(history *joinOrderDPHistory) []JoinCardinalityEvidence {
	if history == nil { return nil }
	evidence := make([]JoinCardinalityEvidence, history.depth)
	for node, index := history, history.depth-1; node != nil; node, index = node.parent, index-1 {
		evidence[index] = node.stepEvidence
	}
	return evidence
}

// materializeJoinOrderEvidenceCoverage restores per-step coverage in
// forward execution order.
func materializeJoinOrderEvidenceCoverage(history *joinOrderDPHistory) []uint16 {
	if history == nil { return nil }
	coverage := make([]uint16, history.depth)
	for node, index := history, history.depth-1; node != nil; node, index = node.parent, index-1 {
		coverage[index] = node.stepCoverageBasisPoints
	}
	return coverage
}

// materializeJoinOrderFeedbackApplied restores per-step execution-feedback
// usage in forward execution order.
func materializeJoinOrderFeedbackApplied(history *joinOrderDPHistory) []bool {
	if history == nil { return nil }
	applied := make([]bool, history.depth)
	for node, index := history, history.depth-1; node != nil; node, index = node.parent, index-1 {
		applied[index] = node.stepFeedbackApplied
	}
	return applied
}

// joinOrderStatsValue reads a branch-local statistics map, falling back to
// its immutable parent while the branch has not needed a private copy.
func joinOrderStatsValue(current, parent map[string]uint64, key string) uint64 {
	if current != nil { return current[key] }
	return parent[key]
}

// joinOrderStatsHas distinguishes an absent key from a present zero estimate.
func joinOrderStatsHas(current, parent map[string]uint64, key string) bool {
	if current != nil { _, ok := current[key]; return ok }
	_, ok := parent[key]
	return ok
}

// setJoinOrderStatsValue performs copy-on-write: unchanged values keep sharing
// the parent map; the first actual mutation creates a branch-owned copy.
func setJoinOrderStatsValue(current *map[string]uint64, parent map[string]uint64, key string, value uint64, extraCapacity int) {
	if *current == nil {
		if prior, ok := parent[key]; ok && prior == value { return }
		*current = cloneJoinDistinctCapacity(parent, extraCapacity)
	}
	// Presence, not the numeric value, decides whether the branch must record
	// the write: an absent key and a present zero estimate are distinct states
	// (see joinOrderStatsHas), so comparing only the zero values would silently
	// drop the insertion.
	if prior, ok := (*current)[key]; !ok || prior != value { (*current)[key] = value }
}

// joinOrderStatsNeedRowCap reports whether a transition must revisit every
// inherited statistic to enforce the output-row upper bound. Initial singleton
// states carry statistics for all relations and are not yet globally bounded.
// joinOrderMaxFrequencyStatsCapacity counts distinct candidate keys across
// both frequency metadata sources. The maps commonly describe the same keys;
// summing their lengths over-reserves the branch-local statistics map.
func joinOrderMaxFrequencyStatsCapacity(relation JoinOrderRelation) int {
	capacity := len(relation.MaxKeyFrequency)
	for key := range relation.KeyFrequencyHistogram {
		if _, exists := relation.MaxKeyFrequency[key]; !exists { capacity++ }
	}
	return capacity
}

func joinOrderStatsNeedRowCap(state joinOrderDPState, nextRows uint64) bool {
	if len(state.distinct) == 0 && len(state.maxFrequency) == 0 {
		return false
	}
	return !state.statisticsBoundedByRows || nextRows < state.rows
}

func cloneJoinDistinctCapacity(src map[string]uint64, extraCapacity int) map[string]uint64 {
	if extraCapacity < 0 { extraCapacity = 0 }
	dst := make(map[string]uint64, len(src)+extraCapacity)
	for key, value := range src { dst[key] = value }
	return dst
}

// cloneJoinOrderStatsCapped creates a branch-owned statistics map while
// enforcing the output-row bound in the same pass. This is used when a
// transition must revisit every inherited entry anyway, avoiding a separate
// full-map clone followed by a second full-map cap pass.
func cloneJoinOrderStatsCapped(src map[string]uint64, maxRows uint64, extraCapacity int) map[string]uint64 {
	if extraCapacity < 0 { extraCapacity = 0 }
	dst := make(map[string]uint64, len(src)+extraCapacity)
	for key, value := range src {
		dst[key] = minUint64(value, maxRows)
	}
	return dst
}


// joinOrderSkewRatio compares one key's largest bucket with its own average
// bucket size. A zero NDV or row count has no measurable skew.
func joinOrderSkewRatio(rows, ndv, maxFrequency uint64) float64 {
	if rows == 0 || ndv == 0 {
		return 0
	}
	// Use the mathematical average (rows / NDV), not ceil(rows / NDV).
	// Rounding the average up can hide real skew for non-divisible inputs.
	// Convert before multiplication so uint64 arithmetic cannot overflow.
	boundedNDV := minUint64(ndv, rows)
	boundedFrequency := minUint64(maxFrequency, rows)
	return float64(boundedFrequency) * float64(boundedNDV) / float64(rows)
}

// joinOrderObservedMaxFrequency returns the strongest available observed
// frequency bound. An explicit MaxKeyFrequency wins when present; otherwise
// the histogram's largest bucket is used. Zero means no usable observation.

 // joinOrderExactHistogramMatches returns exact equi-join matches only when
 // both value-frequency maps account for every row on their respective
 // relations. Partial maps deliberately fall back to the NDV estimator.
// joinOrderValueFrequencyForJoinedKeys shares a newly derived exact
// distribution between equivalent join-key identities. The caller owns this
// result from the exact frequency join and treats it as immutable thereafter;
// copying every bucket here would duplicate work without adding isolation.
func joinOrderValueFrequencyForJoinedKeys(leftID, rightID string, distribution map[string]uint64, additionalKeyPairs ...int) map[string]map[string]uint64 {
	if len(distribution) == 0 {
		return nil
	}
	extraPairs := 0
	if len(additionalKeyPairs) > 0 && additionalKeyPairs[0] > 0 {
		extraPairs = additionalKeyPairs[0]
	}
	// Each additional connecting equality contributes two key identities.
	// Reserve the complete outer index once; all identities intentionally
	// share the same immutable bucket map.
	joinedKeys := make(map[string]map[string]uint64, 2+2*extraPairs)
	joinedKeys[leftID] = distribution
	joinedKeys[rightID] = distribution
	return joinedKeys
}

// completeJoinValueFrequencyMap accepts only positive, non-overflowing
// buckets that account for every row in the represented relation.
func completeJoinValueFrequencyMap(buckets map[string]uint64, rows uint64) bool {
	// An empty map is the complete distribution of an empty relation.
	if rows == 0 { return len(buckets) == 0 }
	if len(buckets) == 0 { return false }
	var total uint64
	for _, count := range buckets {
		if count == 0 || ^uint64(0)-total < count { return false }
		total += count
	}
	return total == rows
}

// joinOrderExactFrequencyJoin computes exact output cardinality and its
// resulting key distribution, reusable by a later join on the same key.
func joinOrderExactFrequencyJoin(left map[string]uint64, leftRows uint64, right map[string]uint64, rightRows uint64) (uint64, map[string]uint64, bool) {
	if !completeJoinValueFrequencyMap(left, leftRows) || !completeJoinValueFrequencyMap(right, rightRows) {
		return 0, nil, false
	}
	out := make(map[string]uint64)
	var rows uint64
	for value, leftCount := range left {
		if rightCount, ok := right[value]; ok {
			if rightCount > 0 && leftCount > ^uint64(0)/rightCount {
				return 0, nil, false
			}
			count := leftCount * rightCount
			if ^uint64(0)-rows < count {
				return 0, nil, false
			}
			if count > 0 {
				out[value] = count
				rows += count
			}
		}
	}
	return rows, out, true
}

// joinOrderApplyExactResidualDistribution validates caller-supplied exact
// post-filter bucket counts against the unfiltered equality-join distribution.
func joinOrderApplyExactResidualDistribution(raw, filtered map[string]uint64) (uint64, map[string]uint64, bool) {
	if filtered == nil { return 0, nil, false }
	out := make(map[string]uint64, len(filtered))
	var rows uint64
	for value, count := range filtered {
		rawCount, exists := raw[value]
		if !exists || count == 0 || count > rawCount || ^uint64(0)-rows < count {
			return 0, nil, false
		}
		out[value] = count
		rows += count
	}
	return rows, out, true
}

func joinOrderExactHistogramMatches(left, right JoinOrderRelation, leftKey, rightKey string) (uint64, bool) {
	rows, _, ok := joinOrderExactFrequencyJoin(left.KeyFrequencyByValue[leftKey], left.Rows,
		right.KeyFrequencyByValue[rightKey], right.Rows)
	return rows, ok
}

func joinOrderObservedMaxFrequency(relation JoinOrderRelation, key string) uint64 {
	if frequency, ok := relation.MaxKeyFrequency[key]; ok && frequency > 0 {
		return minUint64(frequency, relation.Rows)
	}
	var maximum uint64
	for _, frequency := range relation.KeyFrequencyHistogram[key] {
		if frequency > maximum { maximum = frequency }
	}
	return minUint64(maximum, relation.Rows)
}

func joinOrderEstimatedDistinct(rows, distinct uint64) uint64 {
	if rows == 0 { return 0 }
	if distinct == 0 { return integerSqrtCeil(rows) }
	return minUint64(distinct, rows)
}

func joinOrderEstimatedMaxFrequency(rows, distinct uint64) uint64 {
	if rows == 0 { return 0 }
	if distinct == 0 { distinct = integerSqrtCeil(rows) }
	return ceilDiv(rows, maxUint64(distinct, 1))
}

// writeJoinOrderSignatureUint appends a base-10 integer without creating a
// temporary formatted string.
func writeJoinOrderSignatureUint(builder *strings.Builder, value uint64) {
	var digits [20]byte
	index := len(digits)
	for value >= 10 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	index--
	digits[index] = byte('0' + value)
	_, _ = builder.Write(digits[index:])
}

// Keep ordinary workspaces reusable without retaining pathological one-off
// statistics shapes for the lifetime of the optimizer invocation.
const joinOrderSignatureWorkspaceMaxRetainedEntries = 4096

type joinOrderSignatureExtra struct {
	key string
	maxFrequency uint64
}

type joinOrderSignatureWorkspace struct {
	// keys is reused sequentially for statistics keys and value-distribution
	// keys; the two sorted domains are encoded in separate signature sections.
	keys []string
	values []string
	extras []joinOrderSignatureExtra
}

func joinOrderStateSignature(state joinOrderDPState) string {
	return new(joinOrderSignatureWorkspace).signature(state)
}

func (workspace *joinOrderSignatureWorkspace) signature(state joinOrderDPState) string {
	keys := workspace.keys[:0]
	var singleValueKey string
	if len(state.valueFrequency) == 1 {
		for key := range state.valueFrequency { singleValueKey = key }
	}
	// Merge the two key domains before sorting. Distinct keys and non-zero
	// max-frequency-only keys are disjoint, so one sorted workspace can serve
	// both signature sections without changing their encoded order.
	if len(state.distinct) > 0 {
		if cap(keys) < len(state.distinct) { keys = make([]string, 0, len(state.distinct)) }
		for key := range state.distinct { keys = append(keys, key) }
	}
	for key, frequency := range state.maxFrequency {
		if _, hasDistinct := state.distinct[key]; !hasDistinct && frequency != 0 {
			keys = append(keys, key)
		}
	}
	if len(keys) > 1 {
		sort.Strings(keys)
	}
	// Account for each encoded key exactly once. The previous estimate
	// reserved an extra fixed allowance per statistics key and counted the
	// singleton value-frequency key twice, inflating Builder allocations.
	capacity := 24
	for _, key := range keys { capacity += len(key) + 24 }
	// Derive the largest sortable distribution while estimating encoded
	// capacity. This avoids a second full map traversal before value sorting.
	maxValueCount := 0
	for key, buckets := range state.valueFrequency {
		capacity += len(key) + 24
		for value := range buckets { capacity += len(value) + 24 }
		if len(buckets) > maxValueCount && len(buckets) > 1 {
			maxValueCount = len(buckets)
		}
	}
	var encoded strings.Builder
	encoded.Grow(capacity)
	writeJoinOrderSignatureUint(&encoded, state.rows)
	_ = encoded.WriteByte('|')
	_ = encoded.WriteByte('F')
	if state.feedbackApplied { _, _ = encoded.WriteString("1|") } else { _, _ = encoded.WriteString("0|") }
	// Accuracy lineage is part of state identity: otherwise an exact state
	// and a heuristic state with identical estimates can collapse before
	// Pareto pruning gets a chance to prefer the exact state.
	_ = encoded.WriteByte('H')
	if state.heuristic { _, _ = encoded.WriteString("1|") } else { _, _ = encoded.WriteString("0|") }
	_ = encoded.WriteByte('C')
	writeJoinOrderSignatureUint(&encoded, uint64(state.confidenceLineage))
	_ = encoded.WriteByte('|')
	_ = encoded.WriteByte('E')
	writeJoinOrderSignatureUint(&encoded, state.evidenceLineage)
	_ = encoded.WriteByte('|')
	_ = encoded.WriteByte('V')
	writeJoinOrderSignatureUint(&encoded, uint64(len(state.coverageLineage)))
	_, _ = encoded.WriteString(state.coverageLineage)
	_ = encoded.WriteByte('|')
	extras := workspace.extras[:0]
	for _, key := range keys {
		distinct, hasDistinct := state.distinct[key]
		if !hasDistinct {
			extras = append(extras, joinOrderSignatureExtra{key: key, maxFrequency: state.maxFrequency[key]})
			continue
		}
		writeJoinOrderSignatureUint(&encoded, uint64(len(key)))
		_ = encoded.WriteByte(':')
		_, _ = encoded.WriteString(key)
		_ = encoded.WriteByte('=')
		writeJoinOrderSignatureUint(&encoded, distinct)
		_ = encoded.WriteByte('/')
		writeJoinOrderSignatureUint(&encoded, state.maxFrequency[key])
		_ = encoded.WriteByte(';')
	}
	// Preserve non-zero max-frequency entries outside the distinct-key
	// domain. The sorted workspace keeps them in key order while their values
	// are captured during the same pass that partitions the two domains.
	if len(extras) > 0 {
		_ = encoded.WriteByte('O')
		writeJoinOrderSignatureUint(&encoded, uint64(len(extras)))
		_ = encoded.WriteByte('|')
		for _, extra := range extras {
			writeJoinOrderSignatureUint(&encoded, uint64(len(extra.key)))
			_ = encoded.WriteByte(':')
			_, _ = encoded.WriteString(extra.key)
			_ = encoded.WriteByte('=')
			writeJoinOrderSignatureUint(&encoded, extra.maxFrequency)
			_ = encoded.WriteByte(';')
		}
	}
	if cap(extras) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		workspace.extras = nil
	} else {
		clear(extras)
		workspace.extras = extras[:0]
	}
	// Statistic keys used to be collected by copying all distinct keys and
	// then re-scanning them for the distinct and max-frequency sections. The
	// single sorted pass above records both values at once, so a singleton
	// distinct map no longer needs a dedicated scanned-key fast path.
	// The statistics-key section is complete. Reuse its now-dead sorted
	// key buffer for value-frequency keys instead of retaining a second slice.
	clear(keys)
	keys = keys[:0]
	if len(state.valueFrequency) > 1 {
		if cap(keys) < len(state.valueFrequency) {
			keys = make([]string, 0, len(state.valueFrequency))
		}
		for key := range state.valueFrequency { keys = append(keys, key) }
		sort.Strings(keys)
	}
	// Singleton buckets are encoded directly below and never use the
	// sorting scratch slice. Do not allocate that slice unless at least one
	// distribution actually needs sorting.
	values := workspace.values[:0]
	if cap(values) < maxValueCount { values = make([]string, 0, maxValueCount) }
	appendValueDistribution := func(key string) {
		buckets := state.valueFrequency[key]
		_ = encoded.WriteByte('V')
		writeJoinOrderSignatureUint(&encoded, uint64(len(key)))
		_ = encoded.WriteByte(':')
		_, _ = encoded.WriteString(key)
		_ = encoded.WriteByte('=')
		if len(buckets) == 1 {
			for value, frequency := range buckets {
				writeJoinOrderSignatureUint(&encoded, uint64(len(value)))
				_ = encoded.WriteByte(':')
				_, _ = encoded.WriteString(value)
				_ = encoded.WriteByte('=')
				writeJoinOrderSignatureUint(&encoded, frequency)
				_ = encoded.WriteByte(';')
			}
			return
		}
		values = values[:0]
		for value := range buckets { values = append(values, value) }
		sort.Strings(values)
		for _, value := range values {
			writeJoinOrderSignatureUint(&encoded, uint64(len(value)))
			_ = encoded.WriteByte(':')
			_, _ = encoded.WriteString(value)
			_ = encoded.WriteByte('=')
			writeJoinOrderSignatureUint(&encoded, buckets[value])
			_ = encoded.WriteByte(';')
		}
	}
	if len(state.valueFrequency) == 1 {
		appendValueDistribution(singleValueKey)
	} else {
		for _, key := range keys { appendValueDistribution(key) }
	}
	// Scratch slices contain references into candidate statistics maps.
	// Clear every populated prefix before retaining the backing arrays so a
	// later smaller state cannot keep obsolete key/value strings alive.
	clear(keys)
	// A later, smaller distribution may have shortened values after a larger
	// one was sorted. Clear the largest prefix used during this invocation.
	clear(values[:maxValueCount])
	// Retain the common-case scratch buffers, but release unusually large
	// backing arrays. A single high-cardinality state must not pin thousands
	// of string slots in a workspace reused by later, smaller DP states.
	if cap(keys) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		workspace.keys = nil
	} else {
		workspace.keys = keys[:0]
	}
	if cap(values) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		workspace.values = nil
	} else {
		workspace.values = values[:0]
	}
	return encoded.String()
}
// joinOrderDPFrontierBudget maps the confidence-weighted feedback supplied
// for this optimization run to a bounded per-subset search budget. With no
// feedback, retain the historical 128-state budget. With feedback, reserve a
// small exploration floor at low confidence and scale toward a larger ceiling
// as the mean confidence weight rises. The baseline lineage is still reserved
// independently by retainJoinOrderDPFrontier.
func joinOrderDPFrontierBudget(feedbackByStage map[string]JoinOrderStageFeedback) int {
	const (
		minimum = 32
		maximum = 256
		legacy  = 128
	)
	if len(feedbackByStage) == 0 {
		return legacy
	}
	var total uint64
	var effectiveStages uint64
	for _, feedback := range feedbackByStage {
		if feedback.WeightPercent == 0 {
			continue
		}
		weight := feedback.WeightPercent
		if weight > 100 {
			weight = 100
		}
		total += weight
		effectiveStages++
	}
	if effectiveStages == 0 {
		return minimum
	}
	confidence := total / effectiveStages
	span := uint64(maximum - minimum)
	return minimum + int((span*confidence+99)/100)
}

// joinOrderDPFrontierBudgetForSubset adapts each subset's frontier to feedback
// that actually matched one of its candidate paths. Unmatched feedback must
// not shrink a subset's search space. Matched coverage scales the confidence
// budget, while the no-match case preserves the legacy exploration budget.
func joinOrderDPFrontierBudgetForSubset(
	feedbackByStage map[string]JoinOrderStageFeedback,
	candidates []joinOrderDPState,
) int {
	matched := 0
	for _, candidate := range candidates {
		if candidate.feedbackApplied {
			matched++
		}
	}
	return joinOrderDPFrontierBudgetForSubsetCounts(feedbackByStage, len(candidates), matched)
}

func joinOrderDPFrontierBudgetForSubsetCounts(
	feedbackByStage map[string]JoinOrderStageFeedback,
	candidateCount, matched int,
) int {
	const legacy = 128
	if len(feedbackByStage) == 0 || candidateCount == 0 || matched == 0 {
		return legacy
	}
	globalBudget := joinOrderDPFrontierBudget(feedbackByStage)
	coverageScaled := (uint64(matched)*100 + uint64(candidateCount)-1) / uint64(candidateCount)
	if coverageScaled > 100 {
		coverageScaled = 100
	}
	if globalBudget >= legacy {
		return legacy + int((uint64(globalBudget-legacy)*coverageScaled+99)/100)
	}
	return legacy - int((uint64(legacy-globalBudget)*coverageScaled+99)/100)
}

// compareJoinOrderRelationOrder compares two relation sequences in one
// pass. Frontier ranking calls this comparator repeatedly while maintaining
// its bounded heap; a three-way result avoids scanning equal prefixes twice.
func compareJoinOrderRelationOrder(left, right []int) int {
	common := len(left)
	if len(right) < common {
		common = len(right)
	}
	for i := 0; i < common; i++ {
		if left[i] < right[i] {
			return -1
		}
		if left[i] > right[i] {
			return 1
		}
	}
	if len(left) < len(right) {
		return -1
	}
	if len(left) > len(right) {
		return 1
	}
	return 0
}

func joinOrderLexicographicallyLess(left, right []int) bool {
	return compareJoinOrderRelationOrder(left, right) < 0
}

// compareJoinOrderByStableRank compares sequences using ranks derived from
// stable relation identity, rather than caller-local slice indexes.
func compareJoinOrderByStableRank(left, right, stableRank []int) int {
	common := len(left)
	if len(right) < common { common = len(right) }
	for i := 0; i < common; i++ {
		leftRank := stableRank[left[i]]
		rightRank := stableRank[right[i]]
		if leftRank < rightRank { return -1 }
		if leftRank > rightRank { return 1 }
	}
	if len(left) < len(right) { return -1 }
	if len(left) > len(right) { return 1 }
	return 0
}

// compareJoinOrderDPStateRank compares the inexpensive primary ordering
// dimensions. Callers should compute signatures only when this returns zero.
func compareJoinOrderDPStateRank(left, right joinOrderDPState, stableRank []int) int {
	if left.work < right.work {
		return -1
	}
	if left.work > right.work {
		return 1
	}
	if len(stableRank) > 0 {
		return compareJoinOrderByStableRank(left.order, right.order, stableRank)
	}
	return compareJoinOrderRelationOrder(left.order, right.order)
}

// compareJoinOrderDPRankedState is the canonical total ordering for ranked
// candidates, including the deterministic signature tie-break.
func compareJoinOrderDPRankedState(left, right joinOrderDPRankedState, stableRank []int) int {
	if order := compareJoinOrderDPStateRank(left.state, right.state, stableRank); order != 0 {
		return order
	}
	return strings.Compare(left.signature, right.signature)
}

// rankJoinOrderFrontierCandidateIndexes builds deterministic diagnostic ranks
// without copying the comparatively large DP-state records. Duplicate
// signatures retain the first (best) rank, matching the diagnostic contract.
func rankJoinOrderFrontierCandidateIndexes(candidates []joinOrderDPRankedState, stableRank []int) ([]int, map[string]int) {
	indexes := make([]int, len(candidates))
	for index := range indexes {
		indexes[index] = index
	}
	sort.Slice(indexes, func(i, j int) bool {
		return compareJoinOrderDPRankedState(candidates[indexes[i]], candidates[indexes[j]], stableRank) < 0
	})
	rankBySignature := make(map[string]int, len(indexes))
	for rank, index := range indexes {
		signature := candidates[index].signature
		if _, exists := rankBySignature[signature]; !exists {
			rankBySignature[signature] = rank + 1
		}
	}
	return indexes, rankBySignature
}

// retainJoinOrderDPFrontier bounds one subset's path-dependent states. If
// feedback is enabled, the cheapest state that has not consumed feedback is
// reserved before filling the remaining slots by estimated work.
type joinOrderDPRankedState struct {
	state joinOrderDPState
	signature string
}

const joinOrderFrontierSignatureCacheMaxBytes = 1 << 20

// The signature index is optional memoization. Bound its pointer-bearing
// slots independently from retained signature bytes so candidate count alone
// cannot make cache metadata grow without limit.
const joinOrderFrontierSignatureCacheMaxEntries = 4096

type joinOrderFrontierCandidateSource struct {
	states []joinOrderDPState
	ranked []joinOrderDPRankedState
	workspace *joinOrderSignatureWorkspace
	// signatureCache is populated lazily for multi-pass Top-K selection.
	// Both entry count and retained encoded bytes are bounded: a small number
	// of unusually wide statistics states must not pin an unbounded amount of
	// signature text for the rest of the planning call.
	signatureCache []string
	signatureCacheBytes int
}

func (source joinOrderFrontierCandidateSource) len() int {
	if source.ranked != nil {
		return len(source.ranked)
	}
	return len(source.states)
}

func (source *joinOrderFrontierCandidateSource) prepareSignatureCache() {
	if source.ranked == nil && source.signatureCache == nil && len(source.states) > 0 &&
		len(source.states) <= joinOrderFrontierSignatureCacheMaxEntries {
		source.signatureCache = make([]string, len(source.states))
	}
}

func (source joinOrderFrontierCandidateSource) stateAt(index int) joinOrderDPRankedState {
	if source.ranked != nil {
		return source.ranked[index]
	}
	return joinOrderDPRankedState{state: source.states[index]}
}

func (source *joinOrderFrontierCandidateSource) signature(state joinOrderDPState) string {
	if source.workspace != nil {
		return source.workspace.signature(state)
	}
	return joinOrderStateSignature(state)
}

func (source *joinOrderFrontierCandidateSource) at(index int) joinOrderDPRankedState {
	if source.ranked != nil {
		// Ranked callers may supply states without cached signatures. Derive
		// the missing signature lazily: retention and reservation deduplicate
		// on it, so returning an empty one would collapse every candidate.
		item := source.ranked[index]
		if item.signature == "" {
			item.signature = source.signature(item.state)
		}
		return item
	}
	state := source.states[index]
	if source.signatureCache != nil {
		if signature := source.signatureCache[index]; signature != "" {
			return joinOrderDPRankedState{state: state, signature: signature}
		}
		signature := source.signature(state)
		// The cache is an optimization only. If the next encoded signature
		// would exceed the per-source byte budget, return it to this caller
		// without retaining it; later candidates may still fit.
		if len(signature) <= joinOrderFrontierSignatureCacheMaxBytes-source.signatureCacheBytes {
			source.signatureCache[index] = signature
			source.signatureCacheBytes += len(signature)
		}
		return joinOrderDPRankedState{state: state, signature: signature}
	}
	return joinOrderDPRankedState{state: state, signature: source.signature(state)}
}

func retainJoinOrderDPFrontier(
	candidates []joinOrderDPState,
	limit int,
	reserveBaseline bool,
) map[string]joinOrderDPState {
	source := joinOrderFrontierCandidateSource{
		states: candidates,
		workspace: new(joinOrderSignatureWorkspace),
	}
	return retainJoinOrderDPFrontierGenerated(source, limit, reserveBaseline)
}

func retainJoinOrderDPFrontierRanked(
	candidates []joinOrderDPRankedState,
	limit int,
	reserveBaseline bool,
) map[string]joinOrderDPState {
	source := joinOrderFrontierCandidateSource{ranked: candidates}
	return retainJoinOrderDPFrontierGenerated(source, limit, reserveBaseline)
}

// retainJoinOrderDPFrontierGenerated consumes ranked candidates on demand.
// This lets the state-based path compute one signature at a time rather than
// materializing a second slice proportional to the full candidate set.
func retainJoinOrderDPFrontierGenerated(
	source joinOrderFrontierCandidateSource,
	limit int,
	reserveBaseline bool,
) map[string]joinOrderDPState {
	return retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, reserveBaseline, nil)
}

// joinOrderDiscardedSignatureCacheLimit bounds the FIFO of signatures
// rejected from the Top-K heap. Keep a small minimum for useful short-range
// duplicate suppression while preventing the cache from scaling without bound.
const joinOrderDiscardedSignatureCacheMaxBytes = 1 << 20

type joinOrderDiscardedSignatureCache struct {
	limit int
	initialCapacity int
	maxBytes int
	retainedBytes int
	entries map[string]joinOrderDPRankedState
	order []string
	next int
}

func (cache *joinOrderDiscardedSignatureCache) get(signature string) (joinOrderDPRankedState, bool) {
	if cache.entries == nil {
		return joinOrderDPRankedState{}, false
	}
	item, exists := cache.entries[signature]
	return item, exists
}

func (cache *joinOrderDiscardedSignatureCache) remember(item joinOrderDPRankedState, less func(joinOrderDPRankedState, joinOrderDPRankedState) bool) {
	if cache.limit <= 0 {
		return
	}
	if current, exists := cache.entries[item.signature]; exists {
		if less(item, current) {
			cache.entries[item.signature] = compactJoinOrderDiscardedSignatureItem(item)
		}
		return
	}
	maxBytes := cache.maxBytes
	if maxBytes <= 0 {
		maxBytes = joinOrderDiscardedSignatureCacheMaxBytes
	}
	if cache.retainedBytes > maxBytes || len(item.signature) > maxBytes-cache.retainedBytes {
		return
	}
	if cache.entries == nil {
		initialCapacity := cache.initialCapacity
		if initialCapacity <= 0 {
			initialCapacity = cache.limit
			if initialCapacity > 8 {
				initialCapacity = 8
			}
		}
		if initialCapacity > cache.limit {
			initialCapacity = cache.limit
		}
		cache.entries = make(map[string]joinOrderDPRankedState, initialCapacity)
		cache.order = make([]string, 0, initialCapacity)
	}
	if len(cache.order) < cache.limit {
		cache.order = append(cache.order, item.signature)
	} else {
		evictedSignature := cache.order[cache.next]
		delete(cache.entries, evictedSignature)
		cache.retainedBytes -= len(evictedSignature)
		cache.order[cache.next] = item.signature
		cache.next++
		if cache.next == cache.limit {
			cache.next = 0
		}
	}
	cache.entries[item.signature] = compactJoinOrderDiscardedSignatureItem(item)
	cache.retainedBytes += len(item.signature)
}

// The discarded cache only needs the ranking fields to decide whether a
// repeated signature improves its previous representative. Retaining the
// original DP state would also pin statistics maps, histograms, and lineage
// chains after the candidate had already been rejected by Top-K.
func compactJoinOrderDiscardedSignatureItem(item joinOrderDPRankedState) joinOrderDPRankedState {
	return joinOrderDPRankedState{
		state: joinOrderDPState{
			rows: item.state.rows,
			work: item.state.work,
			order: append([]int(nil), item.state.order...),
		},
		signature: item.signature,
	}
}

// joinOrderDiscardedSignatureCacheInitialCapacity estimates a safe upper
// bound for the cache's first allocation. A candidate can add its rejected
// signature and can also displace a heap root, so reserve for up to two
// insertions per candidate. Duplicate-heavy streams may write before the
// heap fills; the estimate therefore does not subtract frontier capacity.
// The result is capped before multiplication to avoid integer overflow. The
// cache remains lazy until the first rejected signature is remembered.
func joinOrderDiscardedSignatureCacheInitialCapacity(candidateCount, cacheLimit int) int {
	if cacheLimit <= 0 || candidateCount <= 0 {
		return 0
	}
	// A candidate can cause at most two distinct cache insertions: the
	// incoming rejected representative and, when it replaces the heap root,
	// the evicted representative. Duplicates may arrive before the heap is
	// full, so frontierCapacity cannot safely be subtracted from this bound.
	// Saturate before multiplication to avoid integer overflow.
	initialCapacity := cacheLimit
	if candidateCount <= cacheLimit/2 {
		initialCapacity = candidateCount * 2
	}
	if initialCapacity < 8 {
		initialCapacity = 8
	}
	if initialCapacity > cacheLimit {
		initialCapacity = cacheLimit
	}
	return initialCapacity
}

func joinOrderDiscardedSignatureCacheLimit(capacity int) int {
	// Apply the cap before multiplication so large capacities cannot overflow
	// int and wrap into a negative or unexpectedly small cache bound.
	if capacity >= 1024 {
		return 4096
	}
	if capacity <= 16 {
		return 64
	}
	return capacity * 4
}

func retainJoinOrderDPFrontierGeneratedWithStableRank(
	source joinOrderFrontierCandidateSource,
	limit int,
	reserveBaseline bool,
	stableRank []int,
) map[string]joinOrderDPState {
	candidateCount := source.len()
	if limit <= 0 {
		return map[string]joinOrderDPState{}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPRankedState(left, right, stableRank) < 0
	}

	// When every input candidate fits in the requested frontier, no Top-K
	// eviction is possible. Deduplicate directly and skip heap/index setup.
	if candidateCount <= limit {
		kept := make(map[string]joinOrderDPState, candidateCount)
		for candidateIndex := 0; candidateIndex < candidateCount; candidateIndex++ {
			item := source.at(candidateIndex)
			if current, exists := kept[item.signature]; exists {
				currentItem := joinOrderDPRankedState{state: current, signature: item.signature}
				if !less(item, currentItem) {
					continue
				}
			}
			// No frontier pruning occurred in the all-fit branch. Preserve the
			// candidate's existing accuracy lineage instead of marking an exact
			// path heuristic merely because it passed through frontier retention.
			kept[item.signature] = item.state
		}
		return kept
	}

	// The retention scan visits each candidate exactly once. Do not allocate
	// an O(candidateCount) signature cache here: source.at can build each
	// signature directly with the reusable workspace. Callers that explicitly
	// revisit a generated source may still prepare its cache themselves.

	// The max-heap root is the worst retained unique state. The index keeps
	// duplicate signatures from consuming multiple Top-K slots and lets a
	// better-ranked representative replace the one already retained.
	capacity := limit
	if capacity > candidateCount {
		capacity = candidateCount
	}
	heap := make([]joinOrderDPRankedState, 0, capacity)
	positions := make(map[string]int, capacity)
	swap := func(i, j int) {
		heap[i], heap[j] = heap[j], heap[i]
		positions[heap[i].signature] = i
		positions[heap[j].signature] = j
	}
	siftUp := func(index int) {
		for index > 0 {
			parent := (index - 1) / 2
			if !less(heap[parent], heap[index]) {
				break
			}
			swap(parent, index)
			index = parent
		}
	}
	siftDown := func(index int) {
		for {
			left := index*2 + 1
			if left >= len(heap) {
				break
			}
			worst := left
			right := left + 1
			if right < len(heap) && less(heap[worst], heap[right]) {
				worst = right
			}
			if !less(heap[index], heap[worst]) {
				break
			}
			swap(index, worst)
			index = worst
		}
	}

	var baseline joinOrderDPRankedState
	hasBaseline := false
	// Signatures evicted from the Top-K heap cannot re-enter unless a later
	// path produces a better representative. Remember their best rejected
	// representative so duplicate-heavy input does not repeatedly compare
	// the same signature against the heap root.
	// Bound the rejected-signature cache: high-cardinality inputs should
	// not retain one additional map entry for every distinct candidate.
	// A small FIFO window still captures adjacent/repeated paths, while the
	// Top-K heap remains the authoritative set of retained representatives.
	cacheLimit := joinOrderDiscardedSignatureCacheLimit(capacity)
	discarded := joinOrderDiscardedSignatureCache{
		limit: cacheLimit,
		initialCapacity: joinOrderDiscardedSignatureCacheInitialCapacity(candidateCount, cacheLimit),
	}
	for candidateIndex := 0; candidateIndex < candidateCount; candidateIndex++ {
		item := source.at(candidateIndex)
		candidate := item.state
		if reserveBaseline && !candidate.feedbackApplied && (!hasBaseline || less(item, baseline)) {
			baseline, hasBaseline = item, true
		}
		if index, exists := positions[item.signature]; exists {
			// A retained signature may still improve its heap representative.
			if less(item, heap[index]) {
				heap[index] = item
				siftDown(index)
			}
			continue
		}
		if previous, exists := discarded.get(item.signature); exists {
			// The signature is currently outside the frontier. Ignore equal or
			// worse paths; only a better representative can justify heap work.
			if !less(item, previous) {
				continue
			}
			discarded.remember(item, less)
		} else if len(heap) < capacity {
			// This signature has not been seen before and there is still room.
			heap = append(heap, item)
			positions[item.signature] = len(heap) - 1
			siftUp(len(heap) - 1)
			continue
		}
		if capacity == 0 || !less(item, heap[0]) {
			discarded.remember(item, less)
			continue
		}
		// A better discarded representative (or a new candidate) enters the
		// heap; preserve the displaced root in the rejected-signature index.
		evicted := heap[0]
		delete(positions, evicted.signature)
		discarded.remember(evicted, less)
		heap[0] = item
		positions[item.signature] = 0
		siftDown(0)
	}

	// Reserve the cheapest non-feedback lineage even when it falls outside
	// the ordinary Top-K window. The map is updated with the heap replacement.
	if hasBaseline {
		if _, found := positions[baseline.signature]; !found && len(heap) > 0 {
			delete(positions, heap[0].signature)
			heap[0] = baseline
			positions[baseline.signature] = 0
			siftDown(0)
		}
	}
	sort.Slice(heap, func(i, j int) bool { return less(heap[i], heap[j]) })
	kept := make(map[string]joinOrderDPState, len(heap))
	for _, item := range heap {
		state := item.state
		state.heuristic = true
		kept[item.signature] = state
	}
	return kept
}

// retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve keeps
// one low-cardinality continuation alongside the cheapest-work Top-K states.
// Current work is sunk cost for future transitions; a slightly more expensive
// prefix can still win after the next build-side multiplication. When feedback
// is active, the reserved candidate is selected from the unmodified lineage so
// the existing baseline reservation remains meaningful.
// joinOrderDPStateDominates reports conservative Pareto dominance for two
// paths reaching the same relation subset. Lower work and row count are
// beneficial; larger NDV is beneficial to equality-join selectivity, while a
// lower maximum bucket frequency is beneficial to skew. Exact distributions
// and feedback/accuracy lineages must match so this check never discards a
// path merely because its statistical evidence is different.
func joinOrderDistinctDominates(left, right map[string]uint64) (bool, bool) {
	strict := false
	for key, rightValue := range right {
		leftValue, exists := left[key]
		if !exists || leftValue < rightValue {
			return false, false
		}
		if leftValue > rightValue {
			strict = true
		}
	}
	return true, strict
}

func joinOrderMaxFrequencyDominates(left, right map[string]uint64) (bool, bool) {
	strict := false
	for key, rightValue := range right {
		leftValue, exists := left[key]
		if !exists || leftValue > rightValue {
			return false, false
		}
		if leftValue < rightValue {
			strict = true
		}
	}
	return true, strict
}

func joinOrderHistogramsEqual(left, right map[string]map[string]uint64) bool {
	for key, rightBuckets := range right {
		leftBuckets, exists := left[key]
		if !exists || len(leftBuckets) != len(rightBuckets) {
			return false
		}
		for value, frequency := range rightBuckets {
			if leftFrequency, valueExists := leftBuckets[value]; !valueExists || leftFrequency != frequency {
				return false
			}
		}
	}
	return true
}

type joinOrderDPStateSummary struct {
	distinctEntries int
	maxFrequencyEntries int
	distinctKeySum uint64
	distinctKeyXOR uint64
	maxFrequencyKeySum uint64
	maxFrequencyKeyXOR uint64
	histogramMaps int
	histogramBuckets int
	histogramContentSum uint64
	histogramContentXOR uint64
	// dominanceCheckOrder is the stable ascending-cost order of exact checks.
	// It is computed once per state and reused across frontier comparisons.
	dominanceCheckOrder [3]uint8
}

// summarizeJoinOrderDPState computes immutable comparison-cost hints once per
// candidate. It never participates in the dominance result.
func summarizeJoinOrderDPState(state joinOrderDPState) joinOrderDPStateSummary {
	return summarizeJoinOrderDPStateMeasured(state, nil)
}

// summarizeJoinOrderDPStateMeasured also records summary-construction work
// when called from an instrumented pruning path.
func summarizeJoinOrderDPStateMeasured(state joinOrderDPState, stats *joinOrderParetoPruneStats) joinOrderDPStateSummary {
	_, _, _, bucketCount, contentSum, contentXOR := joinOrderNestedMapKeyFingerprintWithCounts(state.valueFrequency)
	return summarizeJoinOrderDPStateWithHistogramBucketCount(state, bucketCount, contentSum, contentXOR, stats)
}

// summarizeJoinOrderDPStateWithHistogramBucketCount builds the immutable
// comparison hints when the nested histogram bucket count is already known.
// The compatibility fingerprint path supplies that count, avoiding another
// traversal of every histogram map.
func summarizeJoinOrderDPStateWithHistogramBucketCount(state joinOrderDPState, bucketCount int, contentSum, contentXOR uint64, stats *joinOrderParetoPruneStats) joinOrderDPStateSummary {
	distinctKeySum, distinctKeyXOR := joinOrderMapKeyFingerprint(state.distinct)
	maxFrequencyKeySum, maxFrequencyKeyXOR := joinOrderMapKeyFingerprint(state.maxFrequency)
	if stats != nil {
		stats.SummaryDistinctKeysFingerprinted += len(state.distinct)
		stats.SummaryMaxFrequencyKeysFingerprinted += len(state.maxFrequency)
	}
	return summarizeJoinOrderDPStateWithFingerprints(
		state, bucketCount, contentSum, contentXOR,
		distinctKeySum, distinctKeyXOR, maxFrequencyKeySum, maxFrequencyKeyXOR, stats,
	)
}

// summarizeJoinOrderDPStateWithFingerprints reuses statistic key fingerprints
// when the caller already computed them while building compatibility groups.
func summarizeJoinOrderDPStateWithFingerprints(
	state joinOrderDPState,
	bucketCount int,
	contentSum, contentXOR uint64,
	distinctKeySum, distinctKeyXOR uint64,
	maxFrequencyKeySum, maxFrequencyKeyXOR uint64,
	stats *joinOrderParetoPruneStats,
) joinOrderDPStateSummary {
	summary := joinOrderDPStateSummary{
		distinctEntries: len(state.distinct),
		maxFrequencyEntries: len(state.maxFrequency),
		distinctKeySum: distinctKeySum,
		distinctKeyXOR: distinctKeyXOR,
		maxFrequencyKeySum: maxFrequencyKeySum,
		maxFrequencyKeyXOR: maxFrequencyKeyXOR,
		histogramMaps: len(state.valueFrequency),
		histogramBuckets: bucketCount,
		histogramContentSum: contentSum,
		histogramContentXOR: contentXOR,
	}
	if stats != nil {
		stats.SummaryBuilds++
		stats.SummaryHistogramMapsVisited += summary.histogramMaps
		stats.SummaryHistogramBucketsCounted += summary.histogramBuckets
	}
	costs := [3]int{
		summary.distinctEntries,
		summary.maxFrequencyEntries,
		summary.histogramBuckets + summary.histogramMaps,
	}
	summary.dominanceCheckOrder = [3]uint8{0, 1, 2}
	for i := 1; i < len(summary.dominanceCheckOrder); i++ {
		for j := i; j > 0; j-- {
			current := summary.dominanceCheckOrder[j]
			previous := summary.dominanceCheckOrder[j-1]
			if costs[current] >= costs[previous] { break }
			summary.dominanceCheckOrder[j], summary.dominanceCheckOrder[j-1] = previous, current
		}
	}
	return summary
}

func joinOrderDPStateDominatesSummarized(left, right joinOrderDPState, leftSummary, rightSummary joinOrderDPStateSummary) bool {
	if left.feedbackApplied != right.feedbackApplied ||
		left.confidenceLineage != right.confidenceLineage ||
		left.evidenceLineage != right.evidenceLineage ||
		left.coverageLineage != right.coverageLineage ||
		(left.heuristic && !right.heuristic) ||
		left.work > right.work || left.rows > right.rows {
		return false
	}
	if leftSummary.distinctEntries != rightSummary.distinctEntries ||
		leftSummary.maxFrequencyEntries != rightSummary.maxFrequencyEntries ||
		leftSummary.histogramMaps != rightSummary.histogramMaps {
		return false
	}
	// Key-set fingerprints reject incompatible statistic domains before the
	// repeated exact per-key dominance walks. Fingerprint matches are not
	// accepted as proof: the exact dominance checks below remain mandatory.
	if leftSummary.distinctKeySum != rightSummary.distinctKeySum ||
		leftSummary.distinctKeyXOR != rightSummary.distinctKeyXOR ||
		leftSummary.maxFrequencyKeySum != rightSummary.maxFrequencyKeySum ||
		leftSummary.maxFrequencyKeyXOR != rightSummary.maxFrequencyKeyXOR {
		return false
	}
	strict := left.work < right.work || left.rows < right.rows || left.heuristic != right.heuristic
	// The content fingerprint is a constant-time rejection filter. Check it
	// before traversing any exact statistics map; matching fingerprints still
	// require the exact histogram comparison below because hashes can collide.
	if leftSummary.histogramContentSum != rightSummary.histogramContentSum ||
		leftSummary.histogramContentXOR != rightSummary.histogramContentXOR {
		return false
	}
	// The exact-check order is precomputed in the immutable candidate
	// summary, avoiding a sort for every pairwise comparison.
	for _, kind := range rightSummary.dominanceCheckOrder {
		switch kind {
		case 0:
			dominates, improved := joinOrderDistinctDominates(left.distinct, right.distinct)
			if !dominates { return false }; strict = strict || improved
		case 1:
			dominates, improved := joinOrderMaxFrequencyDominates(left.maxFrequency, right.maxFrequency)
			if !dominates { return false }; strict = strict || improved
		case 2:
			if !joinOrderHistogramsEqual(left.valueFrequency, right.valueFrequency) { return false }
		}
	}
	return strict
}
func joinOrderDPStateDominates(left, right joinOrderDPState) bool {
	if left.feedbackApplied != right.feedbackApplied ||
		left.confidenceLineage != right.confidenceLineage ||
		left.evidenceLineage != right.evidenceLineage ||
		left.coverageLineage != right.coverageLineage ||
		(left.heuristic && !right.heuristic) ||
		left.work > right.work || left.rows > right.rows {
		return false
	}
	if len(left.distinct) != len(right.distinct) ||
		len(left.maxFrequency) != len(right.maxFrequency) ||
		len(left.valueFrequency) != len(right.valueFrequency) {
		return false
	}
	strict := left.work < right.work || left.rows < right.rows || left.heuristic != right.heuristic

	// Check the smallest top-level statistics map first. This preserves the
	// exact dominance relation while allowing cheap, likely-to-reject shapes
	// (especially empty histograms) to avoid traversing larger maps.
	distinctSize := len(right.distinct)
	maxFrequencySize := len(right.maxFrequency)
	histogramSize := len(right.valueFrequency)
	if histogramSize < distinctSize && histogramSize < maxFrequencySize {
		if !joinOrderHistogramsEqual(left.valueFrequency, right.valueFrequency) {
			return false
		}
		dominates, improved := joinOrderDistinctDominates(left.distinct, right.distinct)
		if !dominates {
			return false
		}
		strict = strict || improved
		dominates, improved = joinOrderMaxFrequencyDominates(left.maxFrequency, right.maxFrequency)
		if !dominates {
			return false
		}
		strict = strict || improved
	} else if distinctSize <= maxFrequencySize {
		dominates, improved := joinOrderDistinctDominates(left.distinct, right.distinct)
		if !dominates {
			return false
		}
		strict = strict || improved
		dominates, improved = joinOrderMaxFrequencyDominates(left.maxFrequency, right.maxFrequency)
		if !dominates {
			return false
		}
		strict = strict || improved
		if !joinOrderHistogramsEqual(left.valueFrequency, right.valueFrequency) {
			return false
		}
	} else {
		dominates, improved := joinOrderMaxFrequencyDominates(left.maxFrequency, right.maxFrequency)
		if !dominates {
			return false
		}
		strict = strict || improved
		dominates, improved = joinOrderDistinctDominates(left.distinct, right.distinct)
		if !dominates {
			return false
		}
		strict = strict || improved
		if !joinOrderHistogramsEqual(left.valueFrequency, right.valueFrequency) {
			return false
		}
	}
	return strict
}

// joinOrderDPStateDominatesMeasured keeps the production predicate identical
// while optionally exposing the cost distribution of its staged checks.
func joinOrderDPStateDominatesMeasured(left, right joinOrderDPState, stats *joinOrderParetoPruneStats) bool {
	if stats != nil { stats.ScalarChecks++ }
	if left.feedbackApplied != right.feedbackApplied ||
		left.confidenceLineage != right.confidenceLineage ||
		left.evidenceLineage != right.evidenceLineage ||
		left.coverageLineage != right.coverageLineage ||
		(left.heuristic && !right.heuristic) ||
		left.work > right.work || left.rows > right.rows {
		if stats != nil { stats.ScalarRejects++ }
		return false
	}
	if stats != nil { stats.MapShapeChecks++ }
	if len(left.distinct) != len(right.distinct) ||
		len(left.maxFrequency) != len(right.maxFrequency) ||
		len(left.valueFrequency) != len(right.valueFrequency) {
		if stats != nil { stats.MapShapeRejects++ }
		return false
	}
	strict := left.work < right.work || left.rows < right.rows || left.heuristic != right.heuristic
	if stats != nil { stats.DistinctEntriesChecked += len(right.distinct) }
	for key, rightNDV := range right.distinct {
		leftNDV, exists := left.distinct[key]
		if !exists || leftNDV < rightNDV {
			if stats != nil { stats.DistinctRejects++ }
			return false
		}
		if leftNDV > rightNDV { strict = true }
	}
	if stats != nil { stats.MaxFrequencyEntriesChecked += len(right.maxFrequency) }
	for key, rightFrequency := range right.maxFrequency {
		leftFrequency, exists := left.maxFrequency[key]
		if !exists || leftFrequency > rightFrequency {
			if stats != nil { stats.MaxFrequencyRejects++ }
			return false
		}
		if leftFrequency < rightFrequency { strict = true }
	}
	if stats != nil { stats.HistogramMapsChecked += len(right.valueFrequency) }
	for key, rightBuckets := range right.valueFrequency {
		leftBuckets, exists := left.valueFrequency[key]
		if !exists || len(leftBuckets) != len(rightBuckets) {
			if stats != nil { stats.HistogramRejects++ }
			return false
		}
		if stats != nil { stats.HistogramBucketsChecked += len(rightBuckets) }
		for value, frequency := range rightBuckets {
			leftFrequency, valueExists := leftBuckets[value]
			if !valueExists || leftFrequency != frequency {
				if stats != nil { stats.HistogramRejects++ }
				return false
			}
		}
	}
	return strict
}

// pruneJoinOrderDominatedStates removes only candidates for which another
// candidate in the same feedback and accuracy lineage is no worse in every
// modeled dimension and strictly better in at least one. Signature ordering
// makes pair traversal deterministic despite Go map iteration order.
// joinOrderStringMapKeyFingerprint computes an order-independent fingerprint
// of a string-keyed map's key set. Collisions only admit extra comparisons:
// joinOrderDPStateDominates still verifies every key and value exactly.
func joinOrderStringKeyFingerprint(key string) uint64 {
	hash := uint64(14695981039346656037)
	for i := 0; i < len(key); i++ {
		hash ^= uint64(key[i])
		hash *= 1099511628211
	}
	hash ^= uint64(len(key)) + 0x9e3779b97f4a7c15
	hash ^= hash >> 30
	hash *= 0xbf58476d1ce4e5b9
	hash ^= hash >> 27
	hash *= 0x94d049bb133111eb
	hash ^= hash >> 31
	return hash
}

func joinOrderMapKeyFingerprint[T any](values map[string]T) (sum, xor uint64) {
	for key := range values {
		hash := joinOrderStringKeyFingerprint(key)
		sum += hash
		xor ^= hash
	}
	return sum, xor
}

func joinOrderFrequencyEntryFingerprint(value string, frequency uint64) uint64 {
	return joinOrderFrequencyEntryFingerprintFromKeyHash(joinOrderStringKeyFingerprint(value), frequency)
}

// joinOrderFrequencyEntryFingerprintFromKeyHash avoids hashing a bucket key
// twice when its key-set and frequency fingerprints are built together.
func joinOrderFrequencyEntryFingerprintFromKeyHash(keyHash, frequency uint64) uint64 {
	hash := keyHash
	hash ^= frequency + 0x517cc1b727220a95
	hash ^= hash >> 30
	hash *= 0xbf58476d1ce4e5b9
	hash ^= hash >> 27
	hash *= 0x94d049bb133111eb
	hash ^= hash >> 31
	return hash
}

// The key-set fingerprint remains a compatibility partition. The content
// fingerprint includes bucket frequencies and only rejects unequal maps;
// exact map comparison remains authoritative.
func joinOrderNestedMapKeyFingerprintWithCounts(values map[string]map[string]uint64) (sum, xor uint64, outerMaps, bucketCount int, contentSum, contentXOR uint64) {
	for outerKey, buckets := range values {
		outerMaps++
		bucketCount += len(buckets)
		innerSum, innerXOR := uint64(0), uint64(0)
		valueSum, valueXOR := uint64(0), uint64(0)
		for value, frequency := range buckets {
			keyHash := joinOrderStringKeyFingerprint(value)
			innerSum += keyHash
			innerXOR ^= keyHash
			entry := joinOrderFrequencyEntryFingerprintFromKeyHash(keyHash, frequency)
			valueSum += entry
			valueXOR ^= entry
		}
		hash := joinOrderStringKeyFingerprint(outerKey)
		hash ^= innerSum + 0x517cc1b727220a95
		hash ^= innerXOR + uint64(len(buckets))*0x9e3779b97f4a7c15
		hash ^= hash >> 30
		hash *= 0xbf58476d1ce4e5b9
		hash ^= hash >> 27
		hash *= 0x94d049bb133111eb
		hash ^= hash >> 31
		sum += hash
		xor ^= hash
		contentHash := hash ^ valueSum ^ (valueXOR + uint64(len(buckets))*0x94d049bb133111eb)
		contentHash ^= contentHash >> 30
		contentHash *= 0xbf58476d1ce4e5b9
		contentHash ^= contentHash >> 27
		contentHash *= 0x94d049bb133111eb
		contentHash ^= contentHash >> 31
		contentSum += contentHash
		contentXOR ^= contentHash
	}
	return sum, xor, outerMaps, bucketCount, contentSum, contentXOR
}
func joinOrderNestedMapKeyFingerprint(values map[string]map[string]uint64) (uint64, uint64) {
	sum, xor, _, _, _, _ := joinOrderNestedMapKeyFingerprintWithCounts(values)
	return sum, xor
}

type joinOrderParetoPruneStats struct {
	Candidates int
	FrontierStateMapLookups int
	SummaryBuilds int
	SummaryHistogramMapsVisited int
	SummaryHistogramBucketsCounted int
	SummaryDistinctKeysFingerprinted int
	SummaryMaxFrequencyKeysFingerprinted int
	FrontierBufferAllocations int
	Groups int
	GroupedCandidates int
	MaxGroupWidth int
	SingletonGroups int
	GroupSizeSquares uint64
	WithinGroupPairUpperBound uint64
	FingerprintEntries int
	FingerprintBuckets int
	SortComparisons int
	DominanceComparisons int
	ScalarChecks int
	ScalarRejects int
	MapShapeChecks int
	MapShapeRejects int
	DistinctEntriesChecked int
	DistinctRejects int
	MaxFrequencyEntriesChecked int
	MaxFrequencyRejects int
	HistogramMapsChecked int
	HistogramBucketsChecked int
	HistogramRejects int
}

// joinOrderParetoCostFeatures summarizes structural work for strategy evaluation.
// It deliberately does not predict wall-clock latency or select a production path.
type joinOrderParetoCostFeatures struct {
	Candidates int
	Groups int
	MaxGroupWidth int
	AverageGroupWidth float64
	SingletonGroups int
	GlobalPairUpperBound uint64
	PartitionPairUpperBound uint64
	PairReductionRatio float64
	FingerprintEntries int
	FingerprintBuckets int
	SortComparisons int
}

func estimateJoinOrderParetoCostFeatures(stats joinOrderParetoPruneStats) joinOrderParetoCostFeatures {
	features := joinOrderParetoCostFeatures{
		Candidates: stats.Candidates,
		Groups: stats.Groups,
		MaxGroupWidth: stats.MaxGroupWidth,
		SingletonGroups: stats.SingletonGroups,
		PartitionPairUpperBound: stats.WithinGroupPairUpperBound,
		FingerprintEntries: stats.FingerprintEntries,
		FingerprintBuckets: stats.FingerprintBuckets,
		SortComparisons: stats.SortComparisons,
	}
	if stats.Groups > 0 {
		features.AverageGroupWidth = float64(stats.GroupedCandidates) / float64(stats.Groups)
	}
	if stats.Candidates > 1 {
		n := uint64(stats.Candidates)
		features.GlobalPairUpperBound = n * (n - 1)
		if features.GlobalPairUpperBound > 0 {
			saved := features.GlobalPairUpperBound
			if stats.WithinGroupPairUpperBound < saved { saved -= stats.WithinGroupPairUpperBound } else { saved = 0 }
			features.PairReductionRatio = float64(saved) / float64(features.GlobalPairUpperBound)
		}
	}
	return features
}

// pruneJoinOrderDominatedStates preserves the allocation-light production API.
// The instrumented helper is used by tests and benchmarks only.
func pruneJoinOrderDominatedStates(states map[string]joinOrderDPState) {
	pruneJoinOrderDominatedStatesMeasured(states, nil)
}

// joinOrderParetoPartitionThreshold avoids building compatibility fingerprints
// when a direct pairwise scan is cheaper for a small frontier. Keep this
// conservative and benchmark-driven; changing it must not change the result.
const joinOrderParetoPartitionThreshold = 16

func pruneJoinOrderDominatedStatesPairwise(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	// Canonicalize the slice before the measured sort. Go randomizes map
	// iteration, and a comparison-counting sort reports different totals for
	// different input permutations, which made these diagnostics depend on map
	// insertion order.
	sort.Strings(keys)
	if stats != nil {
		sort.Slice(keys, func(i, j int) bool {
			stats.SortComparisons++
			return keys[i] < keys[j]
		})
	}
	if stats != nil {
		stats.Candidates = len(keys)
		if len(keys) > 0 { stats.Groups = 1 }
	}
	dominated := make([]string, 0, len(keys)/2)
	for _, candidateKey := range keys {
		for _, otherKey := range keys {
			if candidateKey == otherKey { continue }
			if stats != nil { stats.DominanceComparisons++ }
			if joinOrderDPStateDominatesMeasured(states[otherKey], states[candidateKey], stats) {
				dominated = append(dominated, candidateKey)
				break
			}
		}
	}
	for _, key := range dominated { delete(states, key) }
}

// pruneJoinOrderDominatedStatesIncremental builds the Pareto set as candidates
// arrive in stable key order. A candidate is rejected as soon as an existing
// frontier member dominates it; otherwise, members dominated by the candidate
// are removed. This is an alternative implementation kept separate from the
// production batch path until differential tests and benchmarks justify use.
type joinOrderDPFrontierEntry struct {
	key string
	summary joinOrderDPStateSummary
}

// pruneJoinOrderDominatedStatesIncremental builds the Pareto set as candidates
// arrive in stable key order. Keeping each key and its immutable summary in one
// entry avoids two parallel frontier slices and keeps the comparison metadata
// adjacent to the candidate identity.
func pruneJoinOrderDominatedStatesIncremental(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if stats != nil {
		stats.Candidates = len(keys)
		if len(keys) > 0 {
			stats.Groups = 1
		}
	}

	frontier := make([]joinOrderDPFrontierEntry, 0, len(keys))
	for _, candidateKey := range keys {
		candidate := states[candidateKey]
		candidateSummary := summarizeJoinOrderDPStateMeasured(candidate, stats)
		dominated := false
		for _, existing := range frontier {
			if stats != nil {
				stats.DominanceComparisons++
			}
			if joinOrderDPStateDominatesSummarized(states[existing.key], candidate, existing.summary, candidateSummary) {
				dominated = true
				break
			}
		}
		if dominated {
			continue
		}

		kept := frontier[:0]
		for _, existing := range frontier {
			if stats != nil {
				stats.DominanceComparisons++
			}
			if joinOrderDPStateDominatesSummarized(candidate, states[existing.key], candidateSummary, existing.summary) {
				continue
			}
			kept = append(kept, existing)
		}
		frontier = append(kept, joinOrderDPFrontierEntry{key: candidateKey, summary: candidateSummary})
	}

	frontierIndex := 0
	for _, candidateKey := range keys {
		if frontierIndex < len(frontier) && frontier[frontierIndex].key == candidateKey {
			frontierIndex++
			continue
		}
		delete(states, candidateKey)
	}
}

type joinOrderParetoCompatibilityKey struct {
	feedbackApplied bool
	// Lineage fields are part of the dominance precondition
	// (joinOrderDPStateDominatesSummarized requires both sides to match), so two
	// candidates that differ in any lineage digit can never dominate each other.
	// Leaving them out of the key merged the whole frontier into one
	// compatibility group, which forced a full O(N^2) scan that could not
	// possibly reject anything: on hub topologies the group held thousands of
	// mutually incomparable states.
	confidenceLineage uint64
	evidenceLineage uint64
	coverageLineage string
	distinctKeys, maxFrequencyKeys, valueFrequencyKeys int
	distinctSum, distinctXOR uint64
	maxSum, maxXOR uint64
	valueSum, valueXOR uint64
}

type joinOrderParetoCompatibilityGroups struct {
	byKey map[joinOrderParetoCompatibilityKey][]string
	ordered []joinOrderParetoCompatibilityKey
}

type joinOrderParetoFlatGroup struct {
	key joinOrderParetoCompatibilityKey
	start, end int
}

type joinOrderParetoFlatEntry struct {
	groupKey joinOrderParetoCompatibilityKey
	key string
	state joinOrderDPState
	summary joinOrderDPStateSummary
}

type joinOrderParetoFlatGroups struct {
	groups []joinOrderParetoFlatGroup
	entries []joinOrderParetoFlatEntry
}

func joinOrderParetoCompatibilityKeyLess(a, b joinOrderParetoCompatibilityKey) bool {
	if a.feedbackApplied != b.feedbackApplied { return !a.feedbackApplied }
	if a.confidenceLineage != b.confidenceLineage { return a.confidenceLineage < b.confidenceLineage }
	if a.evidenceLineage != b.evidenceLineage { return a.evidenceLineage < b.evidenceLineage }
	if a.coverageLineage != b.coverageLineage { return a.coverageLineage < b.coverageLineage }
	if a.distinctKeys != b.distinctKeys { return a.distinctKeys < b.distinctKeys }
	if a.maxFrequencyKeys != b.maxFrequencyKeys { return a.maxFrequencyKeys < b.maxFrequencyKeys }
	if a.valueFrequencyKeys != b.valueFrequencyKeys { return a.valueFrequencyKeys < b.valueFrequencyKeys }
	if a.distinctSum != b.distinctSum { return a.distinctSum < b.distinctSum }
	if a.distinctXOR != b.distinctXOR { return a.distinctXOR < b.distinctXOR }
	if a.maxSum != b.maxSum { return a.maxSum < b.maxSum }
	if a.maxXOR != b.maxXOR { return a.maxXOR < b.maxXOR }
	if a.valueSum != b.valueSum { return a.valueSum < b.valueSum }
	return a.valueXOR < b.valueXOR
}

// buildJoinOrderParetoFlatCompatibilityGroups stores candidates contiguously
// after sorting by compatibility key and candidate key. Unlike the map-backed
// representation, it does not allocate one string slice per group.
func buildJoinOrderParetoFlatCompatibilityGroups(
	states map[string]joinOrderDPState,
	stats *joinOrderParetoPruneStats,
) joinOrderParetoFlatGroups {
	result := joinOrderParetoFlatGroups{
		entries: make([]joinOrderParetoFlatEntry, 0, len(states)),
		// Group count is workload-dependent. Let this slice grow with the
		// actual number of groups instead of reserving one range per candidate.
	}
	// Go randomizes map iteration, and the measured sort comparison count
	// depends on the permutation it feeds the sorter. Canonicalize the input
	// order first so the diagnostics report the same numbers for equal
	// candidate sets regardless of insertion order.
	ordered := make([]string, 0, len(states))
	for key := range states {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		state := states[key]
		ds, dx := joinOrderMapKeyFingerprint(state.distinct)
		ms, mx := joinOrderMapKeyFingerprint(state.maxFrequency)
		vs, vx, histogramMaps, histogramBuckets, contentSum, contentXOR := joinOrderNestedMapKeyFingerprintWithCounts(state.valueFrequency)
		if stats != nil {
			stats.FingerprintEntries += len(state.distinct) + len(state.maxFrequency) + histogramMaps + histogramBuckets
			stats.FingerprintBuckets += histogramBuckets
		}
		compatibilityKey := joinOrderParetoCompatibilityKey{
			feedbackApplied: state.feedbackApplied,
			confidenceLineage: uint64(state.confidenceLineage),
			evidenceLineage: state.evidenceLineage,
			coverageLineage: state.coverageLineage,
			distinctKeys: len(state.distinct), maxFrequencyKeys: len(state.maxFrequency),
			valueFrequencyKeys: len(state.valueFrequency),
			distinctSum: ds, distinctXOR: dx, maxSum: ms, maxXOR: mx, valueSum: vs, valueXOR: vx,
		}
		summary := summarizeJoinOrderDPStateWithFingerprints(
			state, histogramBuckets, contentSum, contentXOR,
			ds, dx, ms, mx, stats,
		)
		result.entries = append(result.entries, joinOrderParetoFlatEntry{
			groupKey: compatibilityKey, key: key, state: state, summary: summary,
		})
	}
	slices.SortFunc(result.entries, func(a, b joinOrderParetoFlatEntry) int {
		if stats != nil { stats.SortComparisons++ }
		if a.groupKey != b.groupKey {
			if joinOrderParetoCompatibilityKeyLess(a.groupKey, b.groupKey) { return -1 }
			return 1
		}
		if a.key < b.key { return -1 }
		if a.key > b.key { return 1 }
		return 0
	})
	for start := 0; start < len(result.entries); {
		end := start + 1
		groupKey := result.entries[start].groupKey
		for end < len(result.entries) && result.entries[end].groupKey == groupKey { end++ }
		result.groups = append(result.groups, joinOrderParetoFlatGroup{key: groupKey, start: start, end: end})
		start = end
	}
	if stats != nil {
		stats.Candidates = len(result.entries)
		stats.Groups = len(result.groups)
		stats.GroupedCandidates += len(result.entries)
		for _, group := range result.groups {
			width := group.end - group.start
			if width > stats.MaxGroupWidth { stats.MaxGroupWidth = width }
			if width == 1 { stats.SingletonGroups++ }
			stats.GroupSizeSquares += uint64(width) * uint64(width)
			stats.WithinGroupPairUpperBound += uint64(width) * uint64(width-1)
		}
	}
	return result
}

// joinOrderSortedStatsBlock stores the distinct and max-frequency statistics
// of one compatibility group as contiguous slices sorted by key. Comparing
// sorted parallel slices avoids two hash lookups per key per dominance test,
// which dominated Pareto pruning on wide frontiers.
type joinOrderSortedStatsBlock struct {
	keys     []string
	values   []uint64
	offsets  []int
}

func appendJoinOrderSortedStats(block *joinOrderSortedStatsBlock, values map[string]uint64, scratch []string) []string {
	if cap(scratch) < len(values) {
		scratch = make([]string, 0, len(values))
	}
	scratch = scratch[:0]
	for key := range values {
		scratch = append(scratch, key)
	}
	sort.Strings(scratch)
	for _, key := range scratch {
		block.keys = append(block.keys, key)
		block.values = append(block.values, values[key])
	}
	block.offsets = append(block.offsets, len(block.keys))
	return scratch
}

func joinOrderDPStateDominatesSorted(
	left, right joinOrderDPState,
	leftSummary, rightSummary joinOrderDPStateSummary,
	leftDistinct, rightDistinct, leftMaxFrequency, rightMaxFrequency joinOrderSortedStatsBlock,
	leftIndex, rightIndex int,
) bool {
	if left.feedbackApplied != right.feedbackApplied ||
		left.confidenceLineage != right.confidenceLineage ||
		left.evidenceLineage != right.evidenceLineage ||
		left.coverageLineage != right.coverageLineage ||
		(left.heuristic && !right.heuristic) ||
		left.work > right.work || left.rows > right.rows {
		return false
	}
	if leftSummary.distinctEntries != rightSummary.distinctEntries ||
		leftSummary.maxFrequencyEntries != rightSummary.maxFrequencyEntries ||
		leftSummary.histogramMaps != rightSummary.histogramMaps {
		return false
	}
	if leftSummary.distinctKeySum != rightSummary.distinctKeySum ||
		leftSummary.distinctKeyXOR != rightSummary.distinctKeyXOR ||
		leftSummary.maxFrequencyKeySum != rightSummary.maxFrequencyKeySum ||
		leftSummary.maxFrequencyKeyXOR != rightSummary.maxFrequencyKeyXOR {
		return false
	}
	strict := left.work < right.work || left.rows < right.rows || left.heuristic != right.heuristic
	if leftSummary.histogramContentSum != rightSummary.histogramContentSum ||
		leftSummary.histogramContentXOR != rightSummary.histogramContentXOR {
		return false
	}
	for _, kind := range rightSummary.dominanceCheckOrder {
		switch kind {
		case 0:
			leftStart, leftEnd := leftDistinct.offsets[leftIndex], leftDistinct.offsets[leftIndex+1]
			rightStart, rightEnd := rightDistinct.offsets[rightIndex], rightDistinct.offsets[rightIndex+1]
			if leftEnd-leftStart != rightEnd-rightStart {
				return false
			}
			leftKeys := leftDistinct.keys[leftStart:leftEnd]
			rightKeys := rightDistinct.keys[rightStart:rightEnd]
			leftValues := leftDistinct.values[leftStart:leftEnd]
			rightValues := rightDistinct.values[rightStart:rightEnd]
			for i, key := range rightKeys {
				if leftKeys[i] != key || leftValues[i] < rightValues[i] {
					return false
				}
				if leftValues[i] > rightValues[i] {
					strict = true
				}
			}
		case 1:
			leftStart, leftEnd := leftMaxFrequency.offsets[leftIndex], leftMaxFrequency.offsets[leftIndex+1]
			rightStart, rightEnd := rightMaxFrequency.offsets[rightIndex], rightMaxFrequency.offsets[rightIndex+1]
			if leftEnd-leftStart != rightEnd-rightStart {
				return false
			}
			leftKeys := leftMaxFrequency.keys[leftStart:leftEnd]
			rightKeys := rightMaxFrequency.keys[rightStart:rightEnd]
			leftValues := leftMaxFrequency.values[leftStart:leftEnd]
			rightValues := rightMaxFrequency.values[rightStart:rightEnd]
			for i, key := range rightKeys {
				if leftKeys[i] != key || leftValues[i] > rightValues[i] {
					return false
				}
				if leftValues[i] < rightValues[i] {
					strict = true
				}
			}
		case 2:
			if !joinOrderHistogramsEqual(left.valueFrequency, right.valueFrequency) {
				return false
			}
		}
	}
	return strict
}

func pruneJoinOrderDominatedStatesFlatPartitioned(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	if len(states) < 2 {
		if stats != nil { stats.Candidates = len(states) }
		return
	}
	if len(states) <= joinOrderParetoPartitionThreshold {
		pruneJoinOrderDominatedStatesPairwise(states, stats)
		return
	}
	groups := buildJoinOrderParetoFlatCompatibilityGroups(states, stats)
	// Candidates are already sorted by compatibility group and stable key.
	// Compact each group's Pareto frontier into its own consumed prefix instead
	// of allocating a second frontier slice. The write cursor never advances
	// beyond the current read position, so unread candidates remain intact.
	//
	// Frontier slots hold indexes into the flat entry slice rather than copies
	// of the large entry structs, and the statistics maps of each group are
	// flattened into sorted parallel slices once. That removes both the
	// per-iteration struct copies and the hashed map lookups that dominated
	// pruning on wide hub frontiers.
	var frontier []int
	var distinct, maxFrequency joinOrderSortedStatsBlock
	var scratch []string
	for _, group := range groups.groups {
		width := group.end - group.start
		if width < 2 { continue }
		distinct.keys, distinct.values, distinct.offsets = distinct.keys[:0], distinct.values[:0], distinct.offsets[:0]
		maxFrequency.keys, maxFrequency.values, maxFrequency.offsets = maxFrequency.keys[:0], maxFrequency.values[:0], maxFrequency.offsets[:0]
		distinct.offsets = append(distinct.offsets, 0)
		maxFrequency.offsets = append(maxFrequency.offsets, 0)
		for index := group.start; index < group.end; index++ {
			entry := &groups.entries[index]
			scratch = appendJoinOrderSortedStats(&distinct, entry.state.distinct, scratch)
			scratch = appendJoinOrderSortedStats(&maxFrequency, entry.state.maxFrequency, scratch)
		}
		frontier = frontier[:0]
		for index := group.start; index < group.end; index++ {
			candidate := &groups.entries[index]
			candidateIndex := index - group.start
			dominated := false
			for _, existingIndex := range frontier {
				existing := &groups.entries[group.start+existingIndex]
				if stats != nil { stats.DominanceComparisons++ }
				if joinOrderDPStateDominatesSorted(
					existing.state, candidate.state, existing.summary, candidate.summary,
					distinct, distinct, maxFrequency, maxFrequency, existingIndex, candidateIndex,
				) {
					dominated = true
					break
				}
			}
			if dominated {
				delete(states, candidate.key)
				continue
			}
			kept := frontier[:0]
			for _, existingIndex := range frontier {
				existing := &groups.entries[group.start+existingIndex]
				if stats != nil { stats.DominanceComparisons++ }
				if joinOrderDPStateDominatesSorted(
					candidate.state, existing.state, candidate.summary, existing.summary,
					distinct, distinct, maxFrequency, maxFrequency, candidateIndex, existingIndex,
				) {
					delete(states, existing.key)
					continue
				}
				kept = append(kept, existingIndex)
			}
			frontier = append(kept, candidateIndex)
		}
	}
}


// buildJoinOrderParetoCompatibilityGroups fingerprints each candidate once.
// Fingerprint collisions only merge groups; the exact dominance predicate
// remains responsible for proving that one state can dominate another.
func buildJoinOrderParetoCompatibilityGroups(states map[string]joinOrderDPState) joinOrderParetoCompatibilityGroups {
	return buildJoinOrderParetoCompatibilityGroupsMeasured(states, nil)
}

// buildJoinOrderParetoCompatibilityGroupsMeasured is the single fingerprint
// and ordering implementation shared by production pruning, adaptive
// dispatch, and diagnostics. Optional counters are updated during the same
// traversal, so instrumentation never requires a second fingerprint pass.
func buildJoinOrderParetoCompatibilityGroupsMeasured(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) joinOrderParetoCompatibilityGroups {
	groups, _ := buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries(states, stats, false)
	return groups
}

// buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries computes
// compatibility fingerprints and optional immutable comparison summaries in
// one candidate-map traversal. The nested histogram fingerprint also returns
// its bucket count, which is reused by the summary rather than recounted.
func buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries(
	states map[string]joinOrderDPState,
	stats *joinOrderParetoPruneStats,
	includeSummaries bool,
) (joinOrderParetoCompatibilityGroups, map[string]joinOrderDPStateSummary) {
	result := joinOrderParetoCompatibilityGroups{
		byKey: make(map[joinOrderParetoCompatibilityKey][]string, len(states)),
		ordered: make([]joinOrderParetoCompatibilityKey, 0, len(states)),
	}
	var summaries map[string]joinOrderDPStateSummary
	if includeSummaries { summaries = make(map[string]joinOrderDPStateSummary, len(states)) }
	for key, state := range states {
		ds, dx := joinOrderMapKeyFingerprint(state.distinct)
		ms, mx := joinOrderMapKeyFingerprint(state.maxFrequency)
		var vs, vx uint64
		var histogramMaps, histogramBuckets int
		var contentSum, contentXOR uint64
		vs, vx, histogramMaps, histogramBuckets, contentSum, contentXOR = joinOrderNestedMapKeyFingerprintWithCounts(state.valueFrequency)
		if stats != nil {
			stats.FingerprintEntries += len(state.distinct) + len(state.maxFrequency) + histogramMaps + histogramBuckets
			stats.FingerprintBuckets += histogramBuckets
		}
		group := joinOrderParetoCompatibilityKey{
			feedbackApplied: state.feedbackApplied,
			confidenceLineage: uint64(state.confidenceLineage),
			evidenceLineage: state.evidenceLineage,
			coverageLineage: state.coverageLineage,
			distinctKeys: len(state.distinct), maxFrequencyKeys: len(state.maxFrequency),
			valueFrequencyKeys: len(state.valueFrequency),
			distinctSum: ds, distinctXOR: dx, maxSum: ms, maxXOR: mx, valueSum: vs, valueXOR: vx,
		}
		if _, exists := result.byKey[group]; !exists {
			result.ordered = append(result.ordered, group)
		}
		result.byKey[group] = append(result.byKey[group], key)
		if includeSummaries {
			summaries[key] = summarizeJoinOrderDPStateWithHistogramBucketCount(state, histogramBuckets, contentSum, contentXOR, stats)
		}
	}
	for group, keys := range result.byKey {
		if len(keys) > 1 {
			if stats == nil {
				sort.Strings(keys)
			} else {
				sort.Slice(keys, func(i, j int) bool {
					stats.SortComparisons++
					return keys[i] < keys[j]
				})
			}
			result.byKey[group] = keys
		}
	}
	if len(result.ordered) > 1 {
		sort.Slice(result.ordered, func(i, j int) bool {
			if stats != nil { stats.SortComparisons++ }
			return joinOrderParetoCompatibilityKeyLess(result.ordered[i], result.ordered[j])
		})
	}
	return result, summaries
}

func pruneJoinOrderDominatedStatesIncrementalPartitioned(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	groups := buildJoinOrderParetoCompatibilityGroups(states)
	pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states, groups, stats)
}

func pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states map[string]joinOrderDPState, groups joinOrderParetoCompatibilityGroups, stats *joinOrderParetoPruneStats) {
	if stats != nil {
		stats.Candidates = len(states)
		stats.Groups = len(groups.byKey)
	}
	// Reuse one scratch frontier across compatibility groups. The previous
	// implementation allocated a fresh backing array for every group, even
	// when thousands of groups contained only one candidate.
	var frontierBuffer []joinOrderDPFrontierEntry
	for _, group := range groups.ordered {
		groupKeys := groups.byKey[group]
		if cap(frontierBuffer) < len(groupKeys) {
			frontierBuffer = make([]joinOrderDPFrontierEntry, 0, len(groupKeys))
			if stats != nil {
				stats.FrontierBufferAllocations++
			}
		} else {
			frontierBuffer = frontierBuffer[:0]
		}
		frontier := frontierBuffer
		for _, candidateKey := range groupKeys {
			candidate := states[candidateKey]
			candidateSummary := summarizeJoinOrderDPStateMeasured(candidate, stats)
			dominated := false
			for _, existing := range frontier {
				if stats != nil {
					stats.DominanceComparisons++
				}
				if joinOrderDPStateDominatesSummarized(states[existing.key], candidate, existing.summary, candidateSummary) {
					dominated = true
					break
				}
			}
			if dominated {
				continue
			}
			kept := frontier[:0]
			for _, existing := range frontier {
				if stats != nil {
					stats.DominanceComparisons++
				}
				if joinOrderDPStateDominatesSummarized(candidate, states[existing.key], candidateSummary, existing.summary) {
					continue
				}
				kept = append(kept, existing)
			}
			frontier = append(kept, joinOrderDPFrontierEntry{key: candidateKey, summary: candidateSummary})
		}
		frontierBuffer = frontier

		// The frontier remains a subsequence of the stable group key order.
		// Delete rejected candidates directly without allocating a second map.
		frontierIndex := 0
		for _, candidateKey := range groupKeys {
			if frontierIndex < len(frontier) && frontier[frontierIndex].key == candidateKey {
				frontierIndex++
				continue
			}
			delete(states, candidateKey)
		}
	}
}

// joinOrderParetoCostEstimate describes structural work before pruning.
// Comparison counts are upper bounds, not measured runtime predictions: the
// dominance predicate may reject early and incremental pruning may shrink its
// frontier. FingerprintEntries counts key material traversed while forming
// compatibility groups, keeping hashing overhead visible as a separate unit.
type joinOrderParetoCostEstimate struct {
	Candidates int
	CompatibilityGroups int
	MaxGroupWidth int
	AverageGroupWidth float64
	SingletonGroups int
	FingerprintEntries int
	FingerprintBuckets int
	SortComparisonEstimate uint64
	UnpartitionedComparisonUpperBound uint64
	PartitionedComparisonUpperBound uint64
	SampledCandidates int
	SampledDominanceComparisons uint64
	SampledDominanceHits uint64
	SampledDominanceDensity float64
	SampledFrontierWidth int
}

// joinOrderParetoStrategyCostProfile keeps unlike work dimensions separate.
// These are structural bounds, not calibrated CPU-time estimates.
type joinOrderParetoStrategyCostProfile struct {
	DominanceComparisonUpperBound uint64
	FingerprintEntries int
	FingerprintBuckets int
	SortComparisonEstimate uint64
}

// joinOrderParetoStrategyCostModel compares candidate algorithms without
// collapsing map traversal, sorting, and dominance checks into arbitrary units.
type joinOrderParetoStrategyCostModel struct {
	Pairwise joinOrderParetoStrategyCostProfile
	Incremental joinOrderParetoStrategyCostProfile
	PartitionedIncremental joinOrderParetoStrategyCostProfile
}

// joinOrderParetoCostSampleLimit bounds the additional quadratic diagnostic
// work independently of the input frontier size.
const joinOrderParetoCostSampleLimit = 24

// estimateJoinOrderParetoCost computes deterministic workload features without
// mutating states. Hash collisions only merge groups, so the resulting
// partitioned comparison bound remains conservative for correctness.
func estimateJoinOrderParetoCost(states map[string]joinOrderDPState) joinOrderParetoCostEstimate {
	type groupKey struct {
		feedbackApplied bool
		// The dominance predicate also requires matching lineage, so a cost
		// estimate that omits it would understate the number of compatibility
		// groups the real prune forms.
		confidenceLineage, evidenceLineage uint64
		coverageLineage string
		distinctKeys, maxFrequencyKeys, valueFrequencyKeys int
		distinctSum, distinctXOR uint64
		maxSum, maxXOR uint64
		valueSum, valueXOR uint64
	}
	groups := make(map[groupKey]int, len(states))
	estimate := joinOrderParetoCostEstimate{Candidates: len(states)}
	for _, state := range states {
		ds, dx := joinOrderMapKeyFingerprint(state.distinct)
		ms, mx := joinOrderMapKeyFingerprint(state.maxFrequency)
		vs, vx, histogramMaps, histogramBuckets, _, _ := joinOrderNestedMapKeyFingerprintWithCounts(state.valueFrequency)
		group := groupKey{
			feedbackApplied: state.feedbackApplied,
			confidenceLineage: uint64(state.confidenceLineage),
			evidenceLineage: state.evidenceLineage,
			coverageLineage: state.coverageLineage,
			distinctKeys: len(state.distinct), maxFrequencyKeys: len(state.maxFrequency),
			valueFrequencyKeys: len(state.valueFrequency),
			distinctSum: ds, distinctXOR: dx, maxSum: ms, maxXOR: mx, valueSum: vs, valueXOR: vx,
		}
		groups[group]++
		estimate.FingerprintEntries += len(state.distinct) + len(state.maxFrequency) + histogramMaps + histogramBuckets
		estimate.FingerprintBuckets += histogramBuckets
	}
	estimate.CompatibilityGroups = len(groups)
	n := uint64(len(states))
	for _, groupSize := range groups {
		size := uint64(groupSize)
		if groupSize > estimate.MaxGroupWidth { estimate.MaxGroupWidth = groupSize }
		if groupSize == 1 { estimate.SingletonGroups++ }
		if size > 1 { estimate.PartitionedComparisonUpperBound += size * (size - 1) }
	}
	if estimate.CompatibilityGroups > 0 {
		estimate.AverageGroupWidth = float64(estimate.Candidates) / float64(estimate.CompatibilityGroups)
	}
	if n > 1 {
		estimate.UnpartitionedComparisonUpperBound = n * (n - 1)
		// Order-of-growth proxy for sorting work, not an observed count or worst-case bound.
		estimate.SortComparisonEstimate = n * uint64(bits.Len(uint(estimate.Candidates)))
	}

	// Sample evenly spaced, stable keys. The fixed sample cap makes the
	// diagnostic cost bounded while avoiding dependence on Go map iteration.
	keys := make([]string, 0, len(states))
	for key := range states { keys = append(keys, key) }
	sort.Strings(keys)
	sampleCount := len(keys)
	if sampleCount > joinOrderParetoCostSampleLimit { sampleCount = joinOrderParetoCostSampleLimit }
	sample := make([]joinOrderDPState, 0, sampleCount)
	for i := 0; i < sampleCount; i++ {
		index := i
		if sampleCount > 1 {
			index = i * (len(keys) - 1) / (sampleCount - 1)
		}
		sample = append(sample, states[keys[index]])
	}
	estimate.SampledCandidates = len(sample)
	dominated := make([]bool, len(sample))
	for i := range sample {
		for j := range sample {
			if i == j { continue }
			estimate.SampledDominanceComparisons++
			if joinOrderDPStateDominates(sample[i], sample[j]) {
				estimate.SampledDominanceHits++
				dominated[j] = true
			}
		}
	}
	for _, isDominated := range dominated {
		if !isDominated { estimate.SampledFrontierWidth++ }
	}
	if estimate.SampledDominanceComparisons > 0 {
		estimate.SampledDominanceDensity = float64(estimate.SampledDominanceHits) / float64(estimate.SampledDominanceComparisons)
	}
	return estimate
}

// buildJoinOrderParetoStrategyCostModel maps workload features to per-strategy
// structural work. Incremental pruning retains a quadratic worst-case bound;
// sampled frontier statistics are descriptive and are not used as guarantees.
func buildJoinOrderParetoStrategyCostModel(estimate joinOrderParetoCostEstimate) joinOrderParetoStrategyCostModel {
	fingerprint := estimate.FingerprintEntries
	buckets := estimate.FingerprintBuckets
	sorting := estimate.SortComparisonEstimate
	return joinOrderParetoStrategyCostModel{
		Pairwise: joinOrderParetoStrategyCostProfile{
			DominanceComparisonUpperBound: estimate.UnpartitionedComparisonUpperBound,
			SortComparisonEstimate: sorting,
		},
		Incremental: joinOrderParetoStrategyCostProfile{
			DominanceComparisonUpperBound: estimate.UnpartitionedComparisonUpperBound,
			SortComparisonEstimate: sorting,
		},
		PartitionedIncremental: joinOrderParetoStrategyCostProfile{
			DominanceComparisonUpperBound: estimate.PartitionedComparisonUpperBound,
			FingerprintEntries: fingerprint,
			FingerprintBuckets: buckets,
			SortComparisonEstimate: sorting,
		},
	}
}

type joinOrderParetoPruneStrategy uint8

const (
	joinOrderParetoStrategyPairwise joinOrderParetoPruneStrategy = iota
	joinOrderParetoStrategyIncremental
	joinOrderParetoStrategyPartitionedIncremental
)

// joinOrderParetoCompatibilityGroupCount counts groups that cannot dominate
// one another. Fingerprints are only a coarse partition key: collisions merge
// groups and therefore affect cost, never correctness.
func joinOrderParetoCompatibilityGroupCount(states map[string]joinOrderDPState) int {
	return len(buildJoinOrderParetoCompatibilityGroups(states).byKey)
}
// selectJoinOrderParetoPruneStrategy keeps tiny frontiers on the low-overhead
// pairwise path, homogeneous large frontiers on incremental maintenance, and
// mixed frontiers on compatibility-partitioned incremental maintenance.
func selectJoinOrderParetoPruneStrategy(candidateCount, compatibilityGroups int) joinOrderParetoPruneStrategy {
	if candidateCount <= joinOrderParetoPartitionThreshold {
		return joinOrderParetoStrategyPairwise
	}
	if compatibilityGroups <= 1 {
		return joinOrderParetoStrategyIncremental
	}
	return joinOrderParetoStrategyPartitionedIncremental
}

// pruneJoinOrderDominatedStatesAdaptive is an experimental dispatcher. The
// production entry point remains on the established batch implementation
// until differential tests and real benchmark measurements justify adoption.
func pruneJoinOrderDominatedStatesAdaptive(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) joinOrderParetoPruneStrategy {
	if len(states) <= joinOrderParetoPartitionThreshold {
		pruneJoinOrderDominatedStatesPairwise(states, stats)
		return joinOrderParetoStrategyPairwise
	}
	groups := buildJoinOrderParetoCompatibilityGroupsMeasured(states, stats)
	strategy := selectJoinOrderParetoPruneStrategy(len(states), len(groups.byKey))
	switch strategy {
	case joinOrderParetoStrategyPairwise:
		pruneJoinOrderDominatedStatesPairwise(states, stats)
	case joinOrderParetoStrategyIncremental:
		pruneJoinOrderDominatedStatesIncremental(states, stats)
	default:
		pruneJoinOrderDominatedStatesIncrementalPartitionedGroups(states, groups, stats)
	}
	return strategy
}
// pruneJoinOrderDominatedStatesSummarizedBatch is an experimental batch
// variant. It preserves the production algorithm's compare-against-the-original
// candidate set semantics while building immutable map-shape summaries once
// per candidate instead of rediscovering those shapes on every comparison.
// It remains outside the production entry point until end-to-end benchmarks
// show that summary construction amortizes for real frontier distributions.
func pruneJoinOrderDominatedStatesSummarizedBatch(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	if len(states) < 2 {
		if stats != nil { stats.Candidates = len(states) }
		return
	}
	if len(states) <= joinOrderParetoPartitionThreshold {
		pruneJoinOrderDominatedStatesPairwise(states, stats)
		return
	}

	groups, summaries := buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries(states, stats, true)
	if stats != nil {
		stats.Candidates = len(states)
		stats.Groups = len(groups.byKey)
		stats.GroupedCandidates += len(states)
		for _, keys := range groups.byKey {
			width := len(keys)
			if width > stats.MaxGroupWidth { stats.MaxGroupWidth = width }
			if width == 1 { stats.SingletonGroups++ }
			stats.GroupSizeSquares += uint64(width * width)
			stats.WithinGroupPairUpperBound += uint64(width * (width - 1))
		}
	}
	dominated := make([]string, 0, len(states)/2)
	for _, group := range groups.ordered {
		keys := groups.byKey[group]
		if len(keys) < 2 { continue }
		for _, candidateKey := range keys {
			candidate := states[candidateKey]
			for _, otherKey := range keys {
				if candidateKey == otherKey { continue }
				if stats != nil { stats.DominanceComparisons++ }
				if joinOrderDPStateDominatesSummarized(
					states[otherKey], candidate, summaries[otherKey], summaries[candidateKey],
				) {
					dominated = append(dominated, candidateKey)
					break
				}
			}
		}
	}
	for _, key := range dominated { delete(states, key) }
}

func pruneJoinOrderDominatedStatesMeasured(states map[string]joinOrderDPState, stats *joinOrderParetoPruneStats) {
	// Use the flat grouped representation for production pruning. It computes
	// each candidate's immutable summary alongside its compatibility
	// fingerprint, then reuses that summary for every comparison in the group.
	// This also makes the exact-histogram content fingerprint a production
	// negative filter while retaining exact map comparison as the authority.
	pruneJoinOrderDominatedStatesFlatPartitioned(states, stats)
}

// Small frontiers retain the allocation-light linear scan. The indexed
// heap pays off only after its slice and signature index amortize over several
// reservation operations.
const joinOrderFrontierEvictionHeapThreshold = 32

// joinOrderFrontierEvictionHeap keeps the worst currently evictable
// frontier state at the root. Selected reservations are removed from the heap
// and become protected, so reserve operations do not rescan the whole frontier.
type joinOrderFrontierEvictionHeap struct {
	items      []joinOrderDPRankedState
	index      map[string]int
	less       func(joinOrderDPRankedState, joinOrderDPRankedState) bool
	stableRank []int
}

func newJoinOrderFrontierEvictionHeap(
	states map[string]joinOrderDPState,
	reserveBaseline bool,
	less func(joinOrderDPRankedState, joinOrderDPRankedState) bool,
) *joinOrderFrontierEvictionHeap {
	return newJoinOrderFrontierEvictionHeapWithComparator(states, reserveBaseline, less, nil)
}

func newJoinOrderFrontierEvictionHeapWithStableRank(
	states map[string]joinOrderDPState,
	reserveBaseline bool,
	stableRank []int,
) *joinOrderFrontierEvictionHeap {
	return newJoinOrderFrontierEvictionHeapWithComparator(states, reserveBaseline, nil, stableRank)
}

func newJoinOrderFrontierEvictionHeapWithComparator(
	states map[string]joinOrderDPState,
	reserveBaseline bool,
	less func(joinOrderDPRankedState, joinOrderDPRankedState) bool,
	stableRank []int,
) *joinOrderFrontierEvictionHeap {
	eligible := len(states)
	if reserveBaseline {
		eligible = 0
		for _, state := range states {
			if state.feedbackApplied {
				eligible++
			}
		}
	}
	heap := &joinOrderFrontierEvictionHeap{
		items: make([]joinOrderDPRankedState, 0, eligible),
		index: make(map[string]int, eligible),
		less: less,
		stableRank: stableRank,
	}
	for signature, state := range states {
		if reserveBaseline && !state.feedbackApplied {
			continue
		}
		heap.index[signature] = len(heap.items)
		heap.items = append(heap.items, joinOrderDPRankedState{state: state, signature: signature})
	}
	for i := len(heap.items)/2 - 1; i >= 0; i-- {
		heap.down(i)
	}
	return heap
}

func (heap *joinOrderFrontierEvictionHeap) worse(left, right joinOrderDPRankedState) bool {
	if heap.less != nil {
		return heap.less(right, left)
	}
	if order := compareJoinOrderDPStateRank(right.state, left.state, heap.stableRank); order != 0 {
		return order < 0
	}
	return right.signature < left.signature
}

func (heap *joinOrderFrontierEvictionHeap) up(index int) {
	if index <= 0 {
		return
	}
	item := heap.items[index]
	for index > 0 {
		parent := (index - 1) / 2
		if !heap.worse(item, heap.items[parent]) {
			break
		}
		heap.items[index] = heap.items[parent]
		heap.index[heap.items[index].signature] = index
		index = parent
	}
	heap.items[index] = item
	heap.index[item.signature] = index
}

func (heap *joinOrderFrontierEvictionHeap) down(index int) {
	if index < 0 || index >= len(heap.items) {
		return
	}
	item := heap.items[index]
	size := len(heap.items)
	for {
		left := index*2 + 1
		if left >= size {
			break
		}
		worst := left
		right := left + 1
		if right < size && heap.worse(heap.items[right], heap.items[left]) {
			worst = right
		}
		if !heap.worse(heap.items[worst], item) {
			break
		}
		heap.items[index] = heap.items[worst]
		heap.index[heap.items[index].signature] = index
		index = worst
	}
	heap.items[index] = item
	heap.index[item.signature] = index
}

func (heap *joinOrderFrontierEvictionHeap) removeAt(index int) joinOrderDPRankedState {
	removed := heap.items[index]
	last := len(heap.items) - 1
	delete(heap.index, removed.signature)
	if index == last {
		heap.items[last] = joinOrderDPRankedState{}
		heap.items = heap.items[:last]
		return removed
	}
	heap.items[index] = heap.items[last]
	heap.items[last] = joinOrderDPRankedState{}
	heap.items = heap.items[:last]
	if index > 0 && heap.worse(heap.items[index], heap.items[(index-1)/2]) {
		heap.up(index)
	} else {
		heap.down(index)
	}
	return removed
}

func (heap *joinOrderFrontierEvictionHeap) remove(signature string) bool {
	index, exists := heap.index[signature]
	if !exists {
		return false
	}
	heap.removeAt(index)
	return true
}

func (heap *joinOrderFrontierEvictionHeap) popWorst() (joinOrderDPRankedState, bool) {
	size := len(heap.items)
	if size == 0 {
		return joinOrderDPRankedState{}, false
	}
	worst := heap.items[0]
	delete(heap.index, worst.signature)
	last := size - 1
	if last == 0 {
		heap.items[0] = joinOrderDPRankedState{}
		heap.items = heap.items[:0]
		return worst, true
	}
	replacement := heap.items[last]
	heap.items[last] = joinOrderDPRankedState{}
	heap.items = heap.items[:last]
	heap.items[0] = replacement
	heap.down(0)
	return worst, true
}

// shouldCacheJoinOrderFrontierSignatures bounds the O(candidateCount)
// signature cache to sources no larger than twice the requested frontier.
// Near-limit sources revisit enough candidates during reservation to benefit
// from cached encodings; much larger sources use sparse winner signatures.
func shouldCacheJoinOrderFrontierSignatures(candidateCount, limit int) bool {
	return limit > 0 && candidateCount > limit && candidateCount-limit <= limit
}

func retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
	source joinOrderFrontierCandidateSource,
	limit int,
	reserveBaseline bool,
	stableRank []int,
) map[string]joinOrderDPState {
	// The first pass needs every candidate signature for exact deduplication.
	// For a frontier only slightly larger than its limit, retain those already
	// generated signatures in a bounded source-index cache: the reservation
	// pass then reuses them without a second map scan and encoding allocation.
	// Large candidate sets keep the sparse-winner path and avoid O(N) strings.
	if shouldCacheJoinOrderFrontierSignatures(source.len(), limit) {
		source.prepareSignatureCache()
	}
	kept := retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, reserveBaseline, stableRank)
	if limit <= 1 || source.len() <= limit || len(kept) == 0 {
		return kept
	}

	signatureOf := func(item joinOrderDPRankedState) string {
		if item.signature != "" {
			return item.signature
		}
		if source.workspace != nil {
			return source.workspace.signature(item.state)
		}
		return joinOrderStateSignature(item.state)
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if order := compareJoinOrderDPStateRank(left.state, right.state, stableRank); order != 0 {
			return order < 0
		}
		return signatureOf(left) < signatureOf(right)
	}
	compare := func(left, right joinOrderDPRankedState) int {
		if order := compareJoinOrderDPStateRank(left.state, right.state, stableRank); order != 0 {
			return order
		}
		return strings.Compare(signatureOf(left), signatureOf(right))
	}

	// Small frontiers use a protected-set linear scan to avoid allocating a
	// heap and signature index. Larger frontiers use indexed heap maintenance,
	// replacing repeated O(frontier) scans with O(log frontier) updates.
	var evictable *joinOrderFrontierEvictionHeap
	var protected map[string]struct{}
	if len(kept) > joinOrderFrontierEvictionHeapThreshold {
		evictable = newJoinOrderFrontierEvictionHeapWithStableRank(kept, reserveBaseline, stableRank)
	} else {
		protected = make(map[string]struct{}, 4)
	}
	reserve := func(candidate joinOrderDPRankedState) {
		candidate.signature = signatureOf(candidate)
		if _, exists := kept[candidate.signature]; exists {
			if evictable != nil {
				evictable.remove(candidate.signature)
			} else {
				protected[candidate.signature] = struct{}{}
			}
			return
		}
		var worst joinOrderDPRankedState
		var exists bool
		if evictable != nil {
			worst, exists = evictable.popWorst()
		} else {
			worstSignature := ""
			for signature, state := range kept {
				if _, reserved := protected[signature]; reserved {
					continue
				}
				if reserveBaseline && !state.feedbackApplied {
					continue
				}
				item := joinOrderDPRankedState{state: state, signature: signature}
				if !exists || less(worst, item) {
					worst, worstSignature, exists = item, signature, true
				}
			}
			if exists {
				delete(kept, worstSignature)
			}
		}
		if !exists {
			return
		}
		if evictable != nil {
			delete(kept, worst.signature)
		}
		candidate.state.heuristic = true
		kept[candidate.signature] = candidate.state
		if protected != nil {
			protected[candidate.signature] = struct{}{}
		}
	}

	// Collect every reservation signal in one candidate pass. These
	// statistics are independent, while the reservation calls below retain
	// their historical order so protected-slot and eviction semantics do not
	// change.
	var strongestConfidenceIndex int
	strongestConfidenceRank := 0
	hasStrongestConfidence := false
	var smallestIndex int
	var smallestRows uint64
	hasSmallest := false
	type keyWinners struct {
		// Store source indexes as index+1 so zero values represent no winner.
		// This removes two bool fields and their alignment padding from every
		// map value while keeping candidate index zero representable.
		highestIndexPlusOne int
		highestNDV uint64
		leastSkewIndexPlusOne int
		leastSkewRows uint64
		leastSkewProductHigh uint64
		leastSkewProductLow uint64
	}
	// Only candidates selected as reservation winners need a signature in
	// this phase. Cache those signatures by source index so one state winning
	// several equality keys is encoded only once, without an O(N) cache.
	// State-backed sources with a workspace or bounded source-index cache
	// already memoize signatures in source.at. This sparse fallback also covers
	// state-backed sources without either cache, so a selected winner is not
	// re-encoded across keys or between the NDV and Skew reservation phases.
	const inlineSelectedSignatureLimit = 4
	type indexedSelectedSignature struct {
		index int
		value string
	}
	var inlineSelectedSignatures [inlineSelectedSignatureLimit]indexedSelectedSignature
	inlineSelectedSignatureCount := 0
	var selectedSignatures map[int]string
	signatureForItem := func(index int, item joinOrderDPRankedState) string {
		// Ranked sources already carry their signature. Check that before
		// consulting the sparse index cache so the precomputed path stays
		// free of cache probes.
		if item.signature != "" {
			return item.signature
		}
		// Once promoted, every inline entry has been copied into the map.
		// Avoid probing the same four inline slots before every map lookup.
		if selectedSignatures != nil {
			if signature, exists := selectedSignatures[index]; exists {
				return signature
			}
		} else {
			for cacheIndex := 0; cacheIndex < inlineSelectedSignatureCount; cacheIndex++ {
				entry := inlineSelectedSignatures[cacheIndex]
				if entry.index == index {
					return entry.value
				}
			}
		}
		// State-backed sources may reuse the bounded source-index cache
		// populated during the first retention pass.
		if source.signatureCache != nil {
			return source.at(index).signature
		}
		// Large state-backed sources intentionally avoid an O(N) cache.
		// Memoize only selected winners, regardless of whether their first
		// signature is produced by the reusable workspace or a fresh encoder.
		if source.workspace != nil {
			item.signature = source.workspace.signature(item.state)
		} else {
			item.signature = joinOrderStateSignature(item.state)
		}
		if inlineSelectedSignatureCount < len(inlineSelectedSignatures) {
			inlineSelectedSignatures[inlineSelectedSignatureCount] = indexedSelectedSignature{
				index: index,
				value: item.signature,
			}
			inlineSelectedSignatureCount++
			return item.signature
		}
		if selectedSignatures == nil {
			selectedSignatures = make(map[int]string)
			for cacheIndex := 0; cacheIndex < inlineSelectedSignatureCount; cacheIndex++ {
				entry := inlineSelectedSignatures[cacheIndex]
				selectedSignatures[entry.index] = entry.value
			}
		}
		selectedSignatures[index] = item.signature
		return item.signature
	}
	candidateForIndex := func(index int, item joinOrderDPRankedState) joinOrderDPRankedState {
		if item.signature == "" {
			item.signature = signatureForItem(index, item)
		}
		return item
	}
	candidateAt := func(index int) joinOrderDPRankedState {
		return candidateForIndex(index, source.stateAt(index))
	}
	// Candidate states at one DP stage usually share the same statistics
	// key shape. Seed the per-key winner storage from the first candidate.
	// NDV-only stages use a compact value type that does not reserve space for
	// the unused Skew winner fields. If histogram evidence appears later in a
	// mixed source, promote the accumulated NDV winners exactly once.
	type ndvKeyWinner struct {
		highestIndexPlusOne int
		highestNDV uint64
	}
	sourceLen := source.len()
	keyCapacity := 0
	var firstItem joinOrderDPRankedState
	if sourceLen > 0 {
		// Reuse the first scan record rather than fetching index zero once
		// for capacity and again when the reservation scan begins.
		firstItem = source.stateAt(0)
		// Winner storage is populated exclusively by iterating distinct.
		// maxFrequency is only probed for those keys.
		keyCapacity = len(firstItem.state.distinct)
	}
	var byKey map[string]keyWinners
	var ndvOnlyByKey map[string]ndvKeyWinner

	lessScannedCandidate := func(index int, candidate *joinOrderDPRankedState, otherIndex int) bool {
		other := source.stateAt(otherIndex)
		// Most winner comparisons are decided by the stable state rank. Avoid
		// encoding either signature unless every ranked field ties; signature
		// generation scans and sorts key maps and is substantially more costly
		// than the scalar rank comparison.
		if order := compareJoinOrderDPStateRank(candidate.state, other.state, stableRank); order != 0 {
			return order < 0
		}
		if candidate.signature == "" {
			*candidate = candidateForIndex(index, *candidate)
		}
		other = candidateForIndex(otherIndex, other)
		return strings.Compare(candidate.signature, other.signature) < 0
	}
	for i := 0; i < sourceLen; i++ {
		item := firstItem
		if i != 0 {
			item = source.stateAt(i)
		}
		// Several reservation dimensions can tie for this same candidate.
		// Resolve its signature lazily once, then reuse the local ranked item
		// across all confidence/row/key comparisons in this iteration.
		itemConfidenceRank := bits.OnesCount16(item.state.confidenceLineage)
		if !hasStrongestConfidence || itemConfidenceRank < strongestConfidenceRank ||
			(itemConfidenceRank == strongestConfidenceRank && lessScannedCandidate(i, &item, strongestConfidenceIndex)) {
			strongestConfidenceIndex, strongestConfidenceRank, hasStrongestConfidence = i, itemConfidenceRank, true
		}
		if !hasSmallest || item.state.rows < smallestRows ||
			(item.state.rows == smallestRows && lessScannedCandidate(i, &item, smallestIndex)) {
			smallestIndex, smallestRows, hasSmallest = i, item.state.rows, true
		}
		// NDV and skew share the future equality-join key. Keep source
		// indexes rather than copying ranked states into every key winner.
		// Hoist the histogram-presence check out of the per-key loop: NDV-only
		// candidates may carry hundreds of keys, but need no frequency probes.
		maxFrequency := item.state.maxFrequency
		if len(maxFrequency) == 0 {
			// Keep the NDV-only loop free of histogram probes. Its map values
			// contain only the source index and NDV, not unused Skew fields.
			if byKey == nil {
				if ndvOnlyByKey == nil {
					ndvOnlyByKey = make(map[string]ndvKeyWinner, keyCapacity)
				}
				for key, ndv := range item.state.distinct {
					winners := ndvOnlyByKey[key]
					if winners.highestIndexPlusOne == 0 || ndv > winners.highestNDV ||
						(ndv == winners.highestNDV && lessScannedCandidate(i, &item, winners.highestIndexPlusOne-1)) {
						winners.highestIndexPlusOne = i + 1
						winners.highestNDV = ndv
						ndvOnlyByKey[key] = winners
					}
				}
			} else {
				for key, ndv := range item.state.distinct {
					winners := byKey[key]
					if winners.highestIndexPlusOne == 0 || ndv > winners.highestNDV ||
						(ndv == winners.highestNDV && lessScannedCandidate(i, &item, winners.highestIndexPlusOne-1)) {
						winners.highestIndexPlusOne = i + 1
						winners.highestNDV = ndv
						byKey[key] = winners
					}
				}
			}
		} else {
			if byKey == nil {
				// A mixed source may introduce histogram evidence after
				// NDV-only candidates. Promote the compact records before
				// processing this candidate so prior NDV winners are retained.
				byKey = make(map[string]keyWinners, len(ndvOnlyByKey)+len(item.state.distinct))
				for key, winner := range ndvOnlyByKey {
					byKey[key] = keyWinners{
						highestIndexPlusOne: winner.highestIndexPlusOne,
						highestNDV: winner.highestNDV,
					}
				}
				ndvOnlyByKey = nil
			}
			for key, ndv := range item.state.distinct {
				winners := byKey[key]
				changed := false
				if winners.highestIndexPlusOne == 0 || ndv > winners.highestNDV ||
					(ndv == winners.highestNDV && lessScannedCandidate(i, &item, winners.highestIndexPlusOne-1)) {
					winners.highestIndexPlusOne = i + 1
					winners.highestNDV = ndv
					changed = true
				}
				frequency := maxFrequency[key]
				if frequency != 0 && ndv != 0 && item.state.rows != 0 {
					productHigh, productLow := bits.Mul64(frequency, ndv)
					comparison := -1
					if winners.leastSkewIndexPlusOne != 0 {
						comparison = compareJoinOrderSkewProducts(
							productHigh, productLow, item.state.rows,
							winners.leastSkewProductHigh, winners.leastSkewProductLow, winners.leastSkewRows,
						)
					}
					if winners.leastSkewIndexPlusOne == 0 || comparison < 0 ||
						(comparison == 0 && lessScannedCandidate(i, &item, winners.leastSkewIndexPlusOne-1)) {
						winners.leastSkewIndexPlusOne = i + 1
						winners.leastSkewRows = item.state.rows
						winners.leastSkewProductHigh = productHigh
						winners.leastSkewProductLow = productLow
						changed = true
					}
				}
				if changed {
					byKey[key] = winners
				}
			}
		}
	}
	if hasStrongestConfidence {
		reserve(candidateAt(strongestConfidenceIndex))
	}
	if hasSmallest {
		reserve(candidateAt(smallestIndex))
	}

	// With no equality statistics keys there can be no NDV or skew
	// reservation. Confidence and minimum-row reservations above are the
	// complete reservation set, so skip winner maps, signature caches,
	// deduplication, and continuation sorting entirely.
	keyCount := len(byKey)
	if byKey == nil {
		keyCount = len(ndvOnlyByKey)
	}
	if keyCount == 0 {
		return kept
	}
	forEachWinner := func(visit func(keyWinners)) {
		if byKey != nil {
			for _, winners := range byKey {
				visit(winners)
			}
			return
		}
		for _, winners := range ndvOnlyByKey {
			visit(keyWinners{
				highestIndexPlusOne: winners.highestIndexPlusOne,
				highestNDV: winners.highestNDV,
			})
		}
	}

	// A bounded frontier may not have room for every key's preferred NDV
	// continuation. Deduplicate per-key winners, then admit them by the same
	// stable candidate ranking used by the work frontier. Store slice indexes
	// rather than full ranked states in the signature map: the candidate slice
	// is the sole owner of these temporary records.
	// A single equality key has at most one NDV winner and one skew
	// winner. Process those two reservations directly: allocating a signature
	// index, continuation slice, and sorting them cannot change their order.
	// Keep the two calls separate because the first reservation may protect
	// the candidate from eviction during the second one.
	if keyCount == 1 {
		forEachWinner(func(winners keyWinners) {
			if winners.highestIndexPlusOne != 0 {
				reserve(candidateAt(winners.highestIndexPlusOne - 1))
			}
			if winners.leastSkewIndexPlusOne != 0 {
				reserve(candidateAt(winners.leastSkewIndexPlusOne - 1))
			}
		})
		return kept
	}

	const smallWinnerLimit = 4

	var bySignature map[string]int
	var continuations []joinOrderDPRankedState
	collectAndReserveWinnerIndexes := func(winnerIndexes []int) {
		// The shared winner-map scan has already deduplicated source indexes.
		// Keep this stage focused on Signature deduplication and reservation.
		var small [smallWinnerLimit]joinOrderDPRankedState
		smallCount := 0
		promoted := false
		for _, indexPlusOne := range winnerIndexes {
			if indexPlusOne == 0 {
				continue
			}
			sourceIndex := indexPlusOne - 1
			candidate := candidateAt(sourceIndex)
			if !promoted {
				found := false
				for index := 0; index < smallCount; index++ {
					if small[index].signature == candidate.signature {
						// Match the previous map path's last-winner behavior.
						small[index] = candidate
						found = true
						break
					}
				}
				if found {
					continue
				}
				if smallCount < smallWinnerLimit {
					small[smallCount] = candidate
					smallCount++
					continue
				}

				if bySignature == nil {
					bySignature = make(map[string]int, len(winnerIndexes))
					continuations = make([]joinOrderDPRankedState, 0, len(winnerIndexes))
				} else {
					clear(bySignature)
					continuations = continuations[:0]
				}
				for index := 0; index < smallCount; index++ {
					bySignature[small[index].signature] = index
					continuations = append(continuations, small[index])
				}
				promoted = true
			}
			if index, exists := bySignature[candidate.signature]; exists {
				continuations[index] = candidate
				continue
			}
			bySignature[candidate.signature] = len(continuations)
			continuations = append(continuations, candidate)
		}

		if !promoted {
			slices.SortFunc(small[:smallCount], compare)
			for _, candidate := range small[:smallCount] {
				reserve(candidate)
			}
			return
		}
		slices.SortFunc(continuations, compare)
		for _, candidate := range continuations {
			reserve(candidate)
		}
	}

	// Inspect the key-winner records once and materialize an index list only
	// for a stage that is not uniform. This shares the map traversal between
	// NDV and Skew while retaining their independent reservation order.
	// Partial-overlap workloads often map hundreds of keys onto only a few
	// candidate indexes. Deduplicate those indexes while collecting so the
	// temporary lists scale with distinct winners rather than key cardinality.
	const inlineWinnerIndexLimit = 4
	var ndvWinnerIndexes, skewWinnerIndexes []int
	var ndvSmallIndexes, skewSmallIndexes [inlineWinnerIndexLimit]int
	ndvSmallCount, skewSmallCount := 0, 0
	var seenWinnerIndexes map[int]uint8
	appendUniqueWinnerIndex := func(indexPlusOne int, stageMask uint8, indexes *[]int, small *[inlineWinnerIndexLimit]int, smallCount *int) {
		if indexPlusOne == 0 {
			return
		}
		index := indexPlusOne - 1
		if seenWinnerIndexes != nil {
			if seenWinnerIndexes[index]&stageMask != 0 {
				return
			}
			seenWinnerIndexes[index] |= stageMask
			*indexes = append(*indexes, indexPlusOne)
			return
		}
		for i := 0; i < *smallCount; i++ {
			if small[i] == indexPlusOne {
				return
			}
		}
		if *smallCount < len(small) {
			small[*smallCount] = indexPlusOne
			(*smallCount)++
			return
		}
		// Promote once for both stages. The bit mask records membership in
		// the independent NDV and Skew winner sets without merging their order.
		capacity := ndvSmallCount + skewSmallCount + 1
		seenWinnerIndexes = make(map[int]uint8, capacity)
		ndvWinnerIndexes = make([]int, 0, ndvSmallCount)
		skewWinnerIndexes = make([]int, 0, skewSmallCount)
		for i := 0; i < ndvSmallCount; i++ {
			previous := ndvSmallIndexes[i]
			seenWinnerIndexes[previous-1] |= 1
			ndvWinnerIndexes = append(ndvWinnerIndexes, previous)
		}
		for i := 0; i < skewSmallCount; i++ {
			previous := skewSmallIndexes[i]
			seenWinnerIndexes[previous-1] |= 2
			skewWinnerIndexes = append(skewWinnerIndexes, previous)
		}
		seenWinnerIndexes[index] |= stageMask
		*indexes = append(*indexes, indexPlusOne)
	}
	ndvUniformIndex, skewUniformIndex := 0, 0
	ndvUniform, skewUniform := true, true
	forEachWinner(func(winners keyWinners) {
		indexPlusOne := winners.highestIndexPlusOne
		if indexPlusOne != 0 {
			if ndvUniformIndex == 0 {
				ndvUniformIndex = indexPlusOne
			} else if ndvUniformIndex != indexPlusOne {
				ndvUniform = false
				appendUniqueWinnerIndex(ndvUniformIndex, 1, &ndvWinnerIndexes, &ndvSmallIndexes, &ndvSmallCount)
			}
			if !ndvUniform {
				appendUniqueWinnerIndex(indexPlusOne, 1, &ndvWinnerIndexes, &ndvSmallIndexes, &ndvSmallCount)
			}
		}

		indexPlusOne = winners.leastSkewIndexPlusOne
		if indexPlusOne != 0 {
			if skewUniformIndex == 0 {
				skewUniformIndex = indexPlusOne
			} else if skewUniformIndex != indexPlusOne {
				skewUniform = false
				appendUniqueWinnerIndex(skewUniformIndex, 2, &skewWinnerIndexes, &skewSmallIndexes, &skewSmallCount)
			}
			if !skewUniform {
				appendUniqueWinnerIndex(indexPlusOne, 2, &skewWinnerIndexes, &skewSmallIndexes, &skewSmallCount)
			}
		}
	})

	if ndvUniform {
		if ndvUniformIndex != 0 {
			reserve(candidateAt(ndvUniformIndex - 1))
		}
	} else if seenWinnerIndexes == nil {
		collectAndReserveWinnerIndexes(ndvSmallIndexes[:ndvSmallCount])
	} else {
		collectAndReserveWinnerIndexes(ndvWinnerIndexes)
	}
	if skewUniform {
		if skewUniformIndex != 0 {
			reserve(candidateAt(skewUniformIndex - 1))
		}
	} else if seenWinnerIndexes == nil {
		collectAndReserveWinnerIndexes(skewSmallIndexes[:skewSmallCount])
	} else {
		collectAndReserveWinnerIndexes(skewWinnerIndexes)
	}
	return kept
}

// compareJoinOrderSkewRatio compares maxFrequency*NDV/rows without
// overflow. Cross multiplication yields two products of three uint64 values;
// compare their exact 192-bit representations instead of allocating big.Ints.
// A lower ratio indicates a largest bucket closer to (or below) average.
func compareJoinOrderSkewRatio(leftFrequency, leftNDV, leftRows, rightFrequency, rightNDV, rightRows uint64) int {
	leftProductHigh, leftProductLow := bits.Mul64(leftFrequency, leftNDV)
	rightProductHigh, rightProductLow := bits.Mul64(rightFrequency, rightNDV)
	return compareJoinOrderSkewProducts(
		leftProductHigh, leftProductLow, leftRows,
		rightProductHigh, rightProductLow, rightRows,
	)
}

// compareJoinOrderSkewProducts compares (leftProduct*rightRows) with
// (rightProduct*leftRows). Each product is an exact 128-bit frequency*NDV
// value; cross multiplication produces exact 192-bit values without overflow.
func compareJoinOrderSkewProducts(
	leftProductHigh, leftProductLow, leftRows uint64,
	rightProductHigh, rightProductLow, rightRows uint64,
) int {
	leftHigh, leftMiddle, leftLow := multiplyJoinOrderSkewProduct128(leftProductHigh, leftProductLow, rightRows)
	rightHigh, rightMiddle, rightLow := multiplyJoinOrderSkewProduct128(rightProductHigh, rightProductLow, leftRows)
	if leftHigh < rightHigh {
		return -1
	}
	if leftHigh > rightHigh {
		return 1
	}
	if leftMiddle < rightMiddle {
		return -1
	}
	if leftMiddle > rightMiddle {
		return 1
	}
	if leftLow < rightLow {
		return -1
	}
	if leftLow > rightLow {
		return 1
	}
	return 0
}

// multiplyJoinOrderSkewProduct128 multiplies an existing 128-bit value by a
// uint64 and returns the exact 192-bit result in big-endian limbs.
func multiplyJoinOrderSkewProduct128(productHigh, productLow, c uint64) (high, middle, low uint64) {
	upperHigh, upperLow := bits.Mul64(productHigh, c)
	lowerHigh, lowerLow := bits.Mul64(productLow, c)
	middle, carry := bits.Add64(upperLow, lowerHigh, 0)
	high, _ = bits.Add64(upperHigh, 0, carry)
	return high, middle, lowerLow
}

// OptimizeInnerJoinOrder uses subset dynamic programming to find a connected
// left-deep order. Cyclic graphs and multiple predicates between a relation
// pair are supported. Each subset retains distinct path-dependent statistical
// states, deduplicating equivalent row-count/NDV signatures. The bounded
// frontier is a planning heuristic, not a proof of global optimality.
// OptimizeInnerJoinOrder computes a plan without historical execution feedback.
// joinOrderIdentityCacheCapacity estimates an upper bound for the per-plan
// relation/key identity cache. Statistics and predicate keys are counted
// separately because their names may overlap; a modest overestimate is
// preferable to repeated map growth in the transition hot path.
// joinOrderRelationIdentityPrefixes formats the relation portion of
// internal key identities once per optimization run. The resulting strings
// are immutable and shared by all key identities belonging to each relation.
func joinOrderRelationIdentityPrefixes(relationCount int) []string {
	if relationCount <= 0 { return nil }
	prefixes := make([]string, relationCount)
	for relation := range prefixes {
		prefixes[relation] = strconv.Itoa(relation) + ":"
	}
	return prefixes
}

type joinOrderKeyIdentity struct {
	relation int
	key      string
}

// joinOrderKeyIdentityCache owns one optimization run's formatted relation/key
// identities. Keeping the cache as a small explicit type makes its lifetime,
// capacity estimate, and prefix reuse independently testable.
type joinOrderKeyIdentityCache struct {
	ids      map[joinOrderKeyIdentity]string
	prefixes []string
}

func newJoinOrderKeyIdentityCache(relations []JoinOrderRelation, predicates []JoinOrderPredicate) *joinOrderKeyIdentityCache {
	return &joinOrderKeyIdentityCache{
		ids:      make(map[joinOrderKeyIdentity]string, joinOrderIdentityCacheCapacity(relations, predicates)),
		prefixes: joinOrderRelationIdentityPrefixes(len(relations)),
	}
}

func (cache *joinOrderKeyIdentityCache) id(relation int, key string) string {
	identity := joinOrderKeyIdentity{relation: relation, key: key}
	if id, ok := cache.ids[identity]; ok {
		return id
	}
	id := cache.prefixes[relation] + key
	cache.ids[identity] = id
	return id
}

func joinOrderIdentityCacheCapacity(relations []JoinOrderRelation, predicates []JoinOrderPredicate) int {
	capacity := 0
	add := func(n int) {
		if n <= 0 { return }
		maxInt := int(^uint(0) >> 1)
		if n > maxInt-capacity { capacity = maxInt; return }
		capacity += n
	}
	for _, relation := range relations {
		add(len(relation.DistinctKeys))
		add(len(relation.MaxKeyFrequency))
		add(len(relation.KeyFrequencyHistogram))
		add(len(relation.KeyFrequencyByValue))
	}
	for _, predicate := range predicates {
		left, right, valid := joinOrderPredicateKeys(predicate)
		if valid {
			add(len(left))
			add(len(right))
		}
	}
	return capacity
}

func OptimizeInnerJoinOrder(relations []JoinOrderRelation, predicates []JoinOrderPredicate) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrder(relations, predicates, nil)
}

// OptimizeInnerJoinOrderWithExecutionFeedback applies only feedback whose
// stage fingerprint exactly matches a candidate's ordered relation prefix and
// predicate set. Unmatched feedback is ignored rather than misapplied.
func OptimizeInnerJoinOrderWithExecutionFeedback(relations []JoinOrderRelation, predicates []JoinOrderPredicate, feedback []JoinOrderStageFeedback) (JoinOrderPlan, error) {
	byStage := make(map[string]JoinOrderStageFeedback, len(feedback))
	for _, item := range feedback {
		if item.StageFingerprint == "" || item.SampleCount <= 0 {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback requires a fingerprint and positive sample count")
		}
		if item.WeightPercent > 100 {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback weight must not exceed 100 percent")
		}
		if _, exists := byStage[item.StageFingerprint]; exists {
			return JoinOrderPlan{}, fmt.Errorf("Join stage feedback repeats fingerprint %q", item.StageFingerprint)
		}
		byStage[item.StageFingerprint] = item
	}
	return optimizeInnerJoinOrder(relations, predicates, byStage)
}

// resetJoinOrderStateKeysScratch releases map-key string references from the
// previous subset while preserving the reusable backing array. Clearing only
// the previous logical length is sufficient: each reuse clears its entire
// prior live range before a shorter slice can leave stale tail references.
func resetJoinOrderStateKeysScratch(keys []string) []string {
	clear(keys)
	return keys[:0]
}

func optimizeInnerJoinOrder(relations []JoinOrderRelation, predicates []JoinOrderPredicate, feedbackByStage map[string]JoinOrderStageFeedback) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, feedbackByStage, 0)
}

// optimizeInnerJoinOrderWithFrontierLimit keeps the production budget when
// limit is zero. A positive limit is an internal test/diagnostic ceiling used
// to measure how bounded-frontier capacity affects final plan regret.
type joinOrderFrontierRetentionEvent struct {
	// ParetoPrunedCandidates is the number removed by dominance pruning
	// immediately before this event's capacity decision.
	ParetoPrunedCandidates int
	// SubsetMask identifies the relation subset whose candidate frontier was
	// truncated. It makes event observations attributable to a DP stage.
	SubsetMask uint16
	CandidateCount int
	// BaselineBudget is the feedback-derived budget after explicit ceilings
	// but before the optional adaptive adjustment.
	BaselineBudget int
	// Budget is the final budget after adaptive adjustment and hard ceilings.
	Budget int
	WorkSpread uint64
	// BaselineBoundaryGap is the cost discontinuity at the pre-adaptation
	// Top-K cutoff. FinalBoundaryGap records the post-adaptation cutoff.
	BaselineBoundaryGap uint64
	FinalBoundaryGap uint64
	// BoundaryGap remains the final cutoff gap for existing diagnostics.
	BoundaryGap uint64
}

type joinOrderFrontierDiagnostics struct {
	// Predicate collection counters expose the work performed by the hybrid
	// edge collector without retaining per-transition diagnostic records.
	PredicatePairIndexBuilds int
	AdjacencyIndexBuilds int
	AdjacencyCollectionTransitions int
	PairIndexCollectionTransitions int
	ConnectingPredicatesCollected int
	PredicatePriorityEvaluations int
	CardinalityEstimateAttempts int
	PruneEvents int
	// ParetoPrunedCandidates counts states removed by the actual dominance
	// pruning pass before bounded Top-K retention.
	ParetoPrunedCandidates int
	CapacityLimitedEvents int
	PeakCandidates int
	CandidatesBeforeRetention int
	CandidatesAfterRetention int
	// Cost distribution is aggregated across retention events. The boundary
	// gap compares the cheapest candidate excluded by Top-K with the most
	// expensive candidate retained by the work ranking.
	LargestCandidateWorkSpread uint64
	LargestRetentionBoundaryGap uint64
	RetentionBoundaryGapEvents int
	// RetentionEvents preserves per-event observations for offline analysis.
	// Events from one optimization run are clustered, not independent samples.
	// A subset bucket is re-examined every time its population doubles, so the
	// same subset can be recorded several times. Consumers that need one row
	// per subset read RetentionDecisions instead.
	RetentionEvents []joinOrderFrontierRetentionEvent
	// RetentionDecisions replaces an earlier event for the same subset bucket
	// rather than appending, so its length is the number of distinct subsets
	// that were capacity truncated.
	RetentionDecisions []joinOrderFrontierRetentionEvent
	retentionDecisionIndex map[uint16]int
	// PrefixEqualityClosureBuilds and PrefixEqualityClosureCacheHits measure
	// per-run reuse of subset-invariant equality closures.
	PrefixEqualityClosureBuilds int
	PrefixEqualityClosureCacheHits int
	CandidateDecisions []JoinOrderFrontierCandidateDecision
	OmittedCandidateDecisions int
	SelectedLineage *joinOrderDPLineage
}

// adjustJoinOrderFrontierBudgetByBoundaryGap makes a bounded adjustment
// around the existing budget. A small cutoff gap relative to total work spread
// indicates an ambiguous retention boundary and earns more search capacity;
// a pronounced gap permits a modest reduction. The adjustment never exceeds
// twice the base budget or the available candidate count.
func adjustJoinOrderFrontierBudgetByBoundaryGap(
	candidates []joinOrderDPRankedState,
	baseBudget int,
) int {
	if baseBudget <= 0 || len(candidates) <= baseBudget+1 {
		return baseBudget
	}
	works := make([]uint64, len(candidates))
	for i, candidate := range candidates {
		works[i] = candidate.state.work
	}
	sort.Slice(works, func(i, j int) bool { return works[i] < works[j] })
	spread := works[len(works)-1] - works[0]
	if spread == 0 {
		increment := baseBudget / 2
		if increment < 1 { increment = 1 }
		adjusted := baseBudget + increment
		if adjusted > len(candidates) { adjusted = len(candidates) }
		return adjusted
	}
	gap := works[baseBudget] - works[baseBudget-1]
	adjusted := baseBudget
	switch {
	case gap <= spread/4:
		increment := baseBudget / 2
		if increment < 1 { increment = 1 }
		adjusted += increment
	case gap >= spread/2:
		decrement := baseBudget / 4
		if decrement < 1 { decrement = 1 }
		adjusted -= decrement
	}
	decrement := baseBudget / 4
	if decrement < 1 { decrement = 1 }
	lower := baseBudget - decrement
	if lower < 1 { lower = 1 }
	upper := len(candidates)
	if baseBudget <= len(candidates)/2 { upper = baseBudget * 2 }
	if adjusted < lower { adjusted = lower }
	if adjusted > upper { adjusted = upper }
	return adjusted
}

// adjustJoinOrderFrontierBudgetByConfidence adds a small exploration reserve
// when a high-confidence candidate sits just beyond the work-ranked cutoff.
// The existing cardinality reservation still guarantees one such candidate;
// this budget adjustment preserves neighboring alternatives as well.
func adjustJoinOrderFrontierBudgetByConfidence(
	candidates []joinOrderDPRankedState,
	baseBudget int,
) int {
	if baseBudget <= 0 || len(candidates) <= baseBudget {
		return baseBudget
	}
	ranked := append([]joinOrderDPRankedState(nil), candidates...)
	sort.Slice(ranked, func(i, j int) bool {
		left, right := ranked[i], ranked[j]
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
			return order < 0
		}
		return left.signature < right.signature
	})
	best := -1
	for i := range ranked {
		if best < 0 ||
			bits.OnesCount16(ranked[i].state.confidenceLineage) < bits.OnesCount16(ranked[best].state.confidenceLineage) {
			best = i
		}
	}
	if best < baseBudget {
		return baseBudget
	}
	spread := ranked[len(ranked)-1].state.work - ranked[0].state.work
	gap := ranked[best].state.work - ranked[baseBudget-1].state.work
	if spread > 0 && gap > spread/8 {
		return baseBudget
	}
	increment := baseBudget / 4
	if increment < 1 {
		increment = 1
	}
	upper := baseBudget * 2
	if upper < baseBudget || upper > len(ranked) {
		upper = len(ranked)
	}
	adjusted := upper
	if increment <= upper-baseBudget {
		adjusted = baseBudget + increment
	}
	return adjusted
}

func recordJoinOrderFrontierCostDiagnostics(
	candidates []joinOrderDPRankedState,
	baselineBudget int,
	budget int,
	subsetMask uint16,
	diagnostics *joinOrderFrontierDiagnostics,
) {
	if diagnostics == nil || len(candidates) < 2 {
		return
	}
	works := make([]uint64, len(candidates))
	for i, candidate := range candidates {
		works[i] = candidate.state.work
	}
	sort.Slice(works, func(i, j int) bool { return works[i] < works[j] })
	spread := works[len(works)-1] - works[0]
	if spread > diagnostics.LargestCandidateWorkSpread {
		diagnostics.LargestCandidateWorkSpread = spread
	}
	var baselineGap uint64
	if baselineBudget > 0 && baselineBudget < len(works) {
		baselineGap = works[baselineBudget] - works[baselineBudget-1]
	}
	if budget <= 0 || budget >= len(works) {
		return
	}
	gap := works[budget] - works[budget-1]
	diagnostics.RetentionBoundaryGapEvents++
	if gap > diagnostics.LargestRetentionBoundaryGap {
		diagnostics.LargestRetentionBoundaryGap = gap
	}
	event := joinOrderFrontierRetentionEvent{
		SubsetMask: subsetMask,
		CandidateCount: len(works), BaselineBudget: baselineBudget, Budget: budget,
		WorkSpread: spread, BaselineBoundaryGap: baselineGap,
		FinalBoundaryGap: gap, BoundaryGap: gap,
	}
	diagnostics.RetentionEvents = append(diagnostics.RetentionEvents, event)
	// A subset bucket is re-examined whenever its population doubles, so the
	// same subset can be truncated repeatedly. Replace the earlier observation
	// so RetentionDecisions holds exactly one row per truncated subset.
	if index, exists := diagnostics.retentionDecisionIndex[subsetMask]; exists {
		diagnostics.RetentionDecisions[index] = event
		return
	}
	if diagnostics.retentionDecisionIndex == nil {
		diagnostics.retentionDecisionIndex = make(map[uint16]int, 8)
	}
	diagnostics.retentionDecisionIndex[subsetMask] = len(diagnostics.RetentionDecisions)
	diagnostics.RetentionDecisions = append(diagnostics.RetentionDecisions, event)
}

func optimizeInnerJoinOrderWithFrontierLimit(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, feedbackByStage, frontierLimit, nil)
}

func optimizeInnerJoinOrderWithFrontierDiagnostics(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
	diagnostics *joinOrderFrontierDiagnostics,
) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithStageFrontierLimits(
		relations, predicates, feedbackByStage, frontierLimit, nil, diagnostics)
}

// optimizeInnerJoinOrderWithStageFrontierLimits applies optional per-stage
// ceilings in addition to the existing global ceiling. A missing/non-positive
// stage entry leaves that stage governed by the global limit and base budget.
func optimizeInnerJoinOrderWithStageFrontierLimits(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
	stageLimits map[int]int,
	diagnostics *joinOrderFrontierDiagnostics,
) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierPolicy(
		relations, predicates, feedbackByStage, frontierLimit, stageLimits, false, diagnostics)
}

// optimizeInnerJoinOrderWithAdaptiveFrontierBudget enables a bounded,
// boundary-gap-driven adjustment around the feedback-derived frontier budget.
func optimizeInnerJoinOrderWithAdaptiveFrontierBudget(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
	stageLimits map[int]int,
	diagnostics *joinOrderFrontierDiagnostics,
) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierPolicy(
		relations, predicates, feedbackByStage, frontierLimit, stageLimits, true, diagnostics)
}

func optimizeInnerJoinOrderWithFrontierPolicy(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
	stageLimits map[int]int,
	adaptiveBudget bool,
	diagnostics *joinOrderFrontierDiagnostics,
) (JoinOrderPlan, error) {
	return optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
		relations, predicates, feedbackByStage, frontierLimit, stageLimits,
		adaptiveBudget, diagnostics, 0)
}

func shouldUseJoinOrderPredicatePairIndex(relationCount int, predicates []JoinOrderPredicate) bool {
	if relationCount < 3 {
		return false
	}
	var seen [12][12]bool
	pairCount := 0
	for _, predicate := range predicates {
		left, right := predicate.LeftRelation, predicate.RightRelation
		if left > right {
			left, right = right, left
		}
		if !seen[left][right] {
			seen[left][right] = true
			pairCount++
		}
	}
	possiblePairs := relationCount * (relationCount - 1) / 2
	// The pair index is worthwhile only when at least half of all possible
	// relation pairs are represented. Sparse graphs keep the cheaper adjacency
	// scan and avoid allocating the pair matrix and its per-edge buckets.
	return pairCount*2 >= possiblePairs
}

// joinOrderExpandableRelationMask returns only unjoined relations adjacent
// to a relation subset. Its result depends on the subset, not on the order or
// statistics of a retained DP state, so callers should compute it once per
// subset and reuse it across that subset's Pareto states.
func joinOrderExpandableRelationMask(mask uint64, neighborMasks []uint16) uint64 {
	var candidates uint64
	for remaining := mask; remaining != 0; remaining &= remaining - 1 {
		relation := bits.TrailingZeros64(remaining)
		candidates |= uint64(neighborMasks[relation])
	}
	return candidates &^ mask
}

func appendJoinOrderConnectingPredicatesFromAdjacency(
	dst []int, candidate int, prefix []int, adjacent [][]int, predicates []JoinOrderPredicate,
) []int {
	var prefixMask uint64
	for _, relation := range prefix {
		prefixMask |= uint64(1) << relation
	}
	for _, predicateIndex := range adjacent[candidate] {
		predicate := predicates[predicateIndex]
		other := predicate.LeftRelation
		if other == candidate {
			other = predicate.RightRelation
		}
		if prefixMask&(uint64(1)<<other) != 0 {
			dst = append(dst, predicateIndex)
		}
	}
	return dst
}

// joinOrderPredicatePairIndex stores the directed relation-pair buckets in
// compressed sparse row form. Offsets address a contiguous predicate-index
// array, avoiding one slice header and backing allocation per relation pair.
type joinOrderPredicatePairIndex struct {
	relationCount int
	offsets       []int
	predicateIDs  []int
}

func buildJoinOrderPredicatePairIndex(relationCount int, predicates []JoinOrderPredicate) joinOrderPredicatePairIndex {
	cellCount := relationCount * relationCount
	index := joinOrderPredicatePairIndex{
		relationCount: relationCount,
		offsets:       make([]int, cellCount+1),
		predicateIDs:  make([]int, len(predicates)*2),
	}
	for _, predicate := range predicates {
		index.offsets[predicate.LeftRelation*relationCount+predicate.RightRelation+1]++
		index.offsets[predicate.RightRelation*relationCount+predicate.LeftRelation+1]++
	}
	for cell := 1; cell < len(index.offsets); cell++ {
		index.offsets[cell] += index.offsets[cell-1]
	}
	// The optimizer validates relationCount <= 12 before building this index.
	// Keep the per-cell write cursors on the stack to avoid a third heap allocation.
	var cursor [12 * 12]int
	copy(cursor[:cellCount], index.offsets[:cellCount])
	for predicateID, predicate := range predicates {
		leftCell := predicate.LeftRelation*relationCount + predicate.RightRelation
		rightCell := predicate.RightRelation*relationCount + predicate.LeftRelation
		index.predicateIDs[cursor[leftCell]] = predicateID
		cursor[leftCell]++
		index.predicateIDs[cursor[rightCell]] = predicateID
		cursor[rightCell]++
	}
	return index
}

func appendJoinOrderConnectingPredicates(dst []int, candidate int, prefix []int, byPair joinOrderPredicatePairIndex) []int {
	if candidate < 0 || candidate >= byPair.relationCount {
		return dst
	}
	// Count the selected buckets first so a short scratch buffer grows at most
	// once, rather than potentially reallocating once for every prefix relation.
	total := 0
	for _, existing := range prefix {
		if existing < 0 || existing >= byPair.relationCount {
			continue
		}
		cell := candidate*byPair.relationCount + existing
		total += byPair.offsets[cell+1] - byPair.offsets[cell]
	}
	if total == 0 {
		return dst
	}
	needed := len(dst) + total
	if needed > cap(dst) {
		grown := make([]int, len(dst), needed)
		copy(grown, dst)
		dst = grown
	}
	for _, existing := range prefix {
		if existing < 0 || existing >= byPair.relationCount {
			continue
		}
		cell := candidate*byPair.relationCount + existing
		start, end := byPair.offsets[cell], byPair.offsets[cell+1]
		dst = append(dst, byPair.predicateIDs[start:end]...)
	}
	return dst
}

// optimizeInnerJoinOrderWithFrontierPolicyAndBudget permits tests to raise
// the normal per-subset exploration budget and construct a small-graph oracle.
// A positive override retains every candidate up to that explicit budget.
func optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedbackByStage map[string]JoinOrderStageFeedback,
	frontierLimit int,
	stageLimits map[int]int,
	adaptiveBudget bool,
	diagnostics *joinOrderFrontierDiagnostics,
	frontierBudgetOverride int,
) (JoinOrderPlan, error) {
	const maxRelations = 12
	if len(relations) < 2 || len(relations) > maxRelations {
		return JoinOrderPlan{}, fmt.Errorf("inner join ordering requires 2 to %d relations", maxRelations)
	}
	if frontierLimit < 0 {
		return JoinOrderPlan{}, fmt.Errorf("Join frontier limit cannot be negative")
	}
	for stage, limit := range stageLimits {
		if stage < 2 || stage > len(relations) {
			return JoinOrderPlan{}, fmt.Errorf("Join frontier stage %d is outside the valid range [2,%d]", stage, len(relations))
		}
		if limit < 0 {
			return JoinOrderPlan{}, fmt.Errorf("Join frontier stage %d has a negative limit", stage)
		}
	}
	for i, relation := range relations {
		if relation.Name == "" { return JoinOrderPlan{}, fmt.Errorf("relation %d has an empty name", i) }
		for j := 0; j < i; j++ {
			if relations[j].Name == relation.Name { return JoinOrderPlan{}, fmt.Errorf("duplicate relation name %q", relation.Name) }
		}
	}
	if len(predicates) < len(relations)-1 {
		return JoinOrderPlan{}, fmt.Errorf("inner join ordering requires at least %d predicates", len(relations)-1)
	}
	preparedPredicateKeys := prepareJoinOrderPredicateKeys(predicates)
	var relationDegrees [12]int
	for index, predicate := range predicates {
		validKeys := preparedPredicateKeys[index].valid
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
		if predicate.ResidualKeyFrequencyByValue != nil && predicate.ResidualSelectivityDenominator > 0 {
			// Exact bucket counts already describe the filtered output; a
			// separate rational selectivity would describe it twice, and the
			// two inputs cannot be reconciled without knowing which one the
			// caller measured. Reject instead of silently preferring one.
			return JoinOrderPlan{}, fmt.Errorf("%w: %+v",
				ErrJoinOrderResidualSelectivityConflict, predicate)
		}
		relationDegrees[predicate.LeftRelation]++
		relationDegrees[predicate.RightRelation]++
	}
	for i := range relations {
		if relationDegrees[i] == 0 {
			return JoinOrderPlan{}, fmt.Errorf("relation %q is disconnected", relations[i].Name)
		}
	}

	// Index predicates by the unordered relation pair. During DP expansion,
	// the joined prefix is already available as state.order; looking up only
	// those pair buckets avoids rescanning every edge incident to a candidate.
	// Predicate indexes within each bucket retain input order, and the later
	// priority sort remains the sole ordering decision.
	usePredicatePairIndex := shouldUseJoinOrderPredicatePairIndex(len(relations), predicates)
	var predicatesByPair joinOrderPredicatePairIndex
	var adjacent [][]int
	neighborMasks := make([]uint16, len(relations))
	for _, predicate := range predicates {
		neighborMasks[predicate.LeftRelation] |= uint16(1) << predicate.RightRelation
		neighborMasks[predicate.RightRelation] |= uint16(1) << predicate.LeftRelation
	}
	if usePredicatePairIndex {
		predicatesByPair = buildJoinOrderPredicatePairIndex(len(relations), predicates)
		if diagnostics != nil {
			diagnostics.PredicatePairIndexBuilds++
		}
	} else {
		adjacent = make([][]int, len(relations))
		for index, predicate := range predicates {
			adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], index)
			adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], index)
		}
		if diagnostics != nil {
			diagnostics.AdjacencyIndexBuilds++
		}
	}

	statisticsEvidence := make([]JoinPredicateStatisticsEvidence, len(predicates))
	for index, predicate := range predicates {
		keys := preparedPredicateKeys[index]
		leftName, rightName := joinOrderKeyName(keys.left), joinOrderKeyName(keys.right)
		leftKeys, rightKeys := keys.left, keys.right
		leftCoverage := ClassifyJoinOrderKeyStatistics(relations[predicate.LeftRelation], leftKeys)
		rightCoverage := ClassifyJoinOrderKeyStatistics(relations[predicate.RightRelation], rightKeys)
		evidence := JoinPredicateStatisticsEvidence{
			PredicateIndex: index, LeftRelation: predicate.LeftRelation, RightRelation: predicate.RightRelation,
			LeftKey: leftName, RightKey: rightName,
			LeftConfidence: leftCoverage.Confidence, RightConfidence: rightCoverage.Confidence,
			LeftRows: leftCoverage.Rows, LeftCoveredRows: leftCoverage.CoveredRows,
			LeftDistinctKeys: leftCoverage.DistinctKeys,
			LeftCoverageBasisPoints: leftCoverage.CoverageBasisPoints,
			RightRows: rightCoverage.Rows, RightCoveredRows: rightCoverage.CoveredRows,
			RightDistinctKeys: rightCoverage.DistinctKeys,
			RightCoverageBasisPoints: rightCoverage.CoverageBasisPoints,
			ExactJoinEligible: leftCoverage.Confidence == JoinStatisticsExact && rightCoverage.Confidence == JoinStatisticsExact &&
				predicate.ResidualSelectivityDenominator == 0 && predicate.ResidualKeyFrequencyByValue == nil,
			Reason: "left: " + leftCoverage.Reason + "; right: " + rightCoverage.Reason,
		}
		if predicate.ResidualSelectivityDenominator > 0 {
			evidence.ExactJoinEligible = false
			evidence.Reason += "; rational residual selectivity requires estimation"
		}
		if predicate.ResidualKeyFrequencyByValue != nil {
			evidence.ExactJoinEligible = false
			evidence.Reason += "; residual frequency map is predicate-specific"
		}
		statisticsEvidence[index] = evidence
	}
	connected := make([]bool, len(relations))
	var markConnected func(int)
	markConnected = func(index int) {
		if connected[index] { return }
		connected[index] = true
		if usePredicatePairIndex {
			for next := range relations {
				cell := index*len(relations) + next
				if predicatesByPair.offsets[cell] != predicatesByPair.offsets[cell+1] {
					markConnected(next)
				}
			}
			return
		}
		for _, predicateIndex := range adjacent[index] {
			predicate := predicates[predicateIndex]
			next := predicate.LeftRelation
			if next == index { next = predicate.RightRelation }
			markConnected(next)
		}
	}
	markConnected(0)
	for i, ok := range connected {
		if !ok { return JoinOrderPlan{}, fmt.Errorf("relation %q is disconnected", relations[i].Name) }
	}

	// Keep formatted relation/key identities scoped to this optimization run.
	// The cache precomputes relation prefixes once and reuses each formatted
	// identity across all DP transitions.
	joinKeyID := newJoinOrderKeyIdentityCache(relations, predicates).id
	preparedPredicatePriorities := prepareJoinOrderPredicatePriorities(predicates, preparedPredicateKeys, relations, joinKeyID)
	initialDistinct := make(map[string]uint64)
	initialMaxFrequency := make(map[string]uint64)
	for relationIndex, relation := range relations {
		for key, ndv := range relation.DistinctKeys {
			id := joinKeyID(relationIndex, key)
			initialDistinct[id] = minUint64(ndv, relation.Rows)
		}
		for key, frequency := range relation.MaxKeyFrequency {
			id := joinKeyID(relationIndex, key)
			if _, exists := initialDistinct[id]; !exists {
				initialDistinct[id] = 0
			}
			if frequency > 0 {
				initialMaxFrequency[id] = minUint64(frequency, relation.Rows)
			}
		}
		for key := range relation.KeyFrequencyHistogram {
			id := joinKeyID(relationIndex, key)
			if _, exists := initialDistinct[id]; !exists {
				initialDistinct[id] = 0
			}
			if initialMaxFrequency[id] == 0 {
				initialMaxFrequency[id] = joinOrderObservedMaxFrequency(relation, key)
			}
		}
	}
	// Build a stable tie-break namespace from unique relation names. This
	// keeps equal-cost plan selection independent of caller slice indexes.
	nameOrder := make([]int, len(relations))
	for i := range nameOrder { nameOrder[i] = i }
	sort.Slice(nameOrder, func(i, j int) bool {
		return relations[nameOrder[i]].Name < relations[nameOrder[j]].Name
	})
	stableRank := make([]int, len(relations))
	for rank, relationIndex := range nameOrder { stableRank[relationIndex] = rank }

	fullMask := uint64(1<<len(relations)) - 1
	// The DP visits subsets in ascending mask order. Avoid reserving the full
	// exponential mask space up front; most disconnected or pruned subsets
	// never acquire a state bucket.
	states := make(map[uint64]map[string]joinOrderDPState)
	// Frontier pruning is synchronous: one scratch buffer can be reused for
	// every subset instead of allocating a candidate slice at each threshold.
	frontierCandidates := make([]joinOrderDPRankedState, 0, 256)
	// paretoPruneWatermark records, per subset bucket, the candidate population
	// that has already been completely pruned. Dominance is a strict partial
	// order, so every pass returns the same maximal antichain and only ever
	// discards states a later pass would also discard; repeating the pass after
	// each insertion cannot change the retained set. On hub topologies (one
	// relation joined to every other) that repetition dominated planner CPU,
	// because each pass rebuilt every candidate's statistics fingerprints.
	// Prune on population doubling plus once before a bucket is expanded, which
	// keeps the retained set identical while bounding transient growth.
	paretoPruneWatermark := make(map[uint64]int, 16)
	// limitedSubsets records subsets whose frontier was already counted as
	// capacity limited, so repeated re-prune passes do not inflate the total.
	limitedSubsets := make(map[uint16]struct{}, 16)
	// Signature key slices are reused across every state in this optimization run.
	signatureWorkspace := new(joinOrderSignatureWorkspace)
	stateKeysScratch := make([]string, 0, 256)
	// Candidate expansion is sequential. Reuse these scratch slices across
	// transitions; neither slice escapes into a retained DP state.
	connectingScratch := make([]int, 0, len(predicates))
	factorScratch := make([]joinSelectivityFactor, 0, len(predicates)*2)
	type rankedPredicate struct {
		index int
		rank uint64
		identity string
	}
	type jointKeyPair struct { prior, candidate string }
	rankedPredicateScratch := make([]rankedPredicate, 0, len(predicates))
	jointPairsScratch := make([]jointKeyPair, 0, len(predicates))
	jointPriorKeysScratch := make([]string, 0, len(predicates))
	jointCandidateKeysScratch := make([]string, 0, len(predicates))
	redundantConnectingEqualitiesScratch := make([]bool, 0, len(predicates))
	equalityRollbackWorkspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
		nodeIDs: make(map[joinOrderEqualityNode]int, 2*len(predicates)),
	}
	// Prefix equality closure depends only on the joined relation subset and
	// the immutable predicate list, not on a DP state's cardinality/statistics
	// signature or the order in which that subset was reached. Cache one
	// read-only closure per subset and temporarily extend it with rollback
	// when testing an admission edge. Candidate-only node IDs live in a reusable
	// workspace map, so the cached prefix map is never mutated. This avoids
	// rebuilding the same O(predicate-count) structure for every Pareto state.
	var prefixEqualityClosures map[uint64]*joinOrderEqualityClosure
	for start, relation := range relations {
		mask := uint64(1) << start
		var initialValueFrequency map[string]map[string]uint64
		for key, buckets := range relation.KeyFrequencyByValue {
			if completeJoinValueFrequencyMap(buckets, relation.Rows) {
				if initialValueFrequency == nil {
					initialValueFrequency = make(map[string]map[string]uint64, len(relation.KeyFrequencyByValue))
				}
				// Input histograms are read-only throughout planning. Share their
				// bucket maps instead of copying every value into a DP-owned map;
				// derived join distributions are newly allocated and immutable too.
				initialValueFrequency[joinKeyID(start, key)] = buckets
			}
		}
		state := joinOrderDPState{
			rows: relation.Rows, order: []int{start},
			// Singleton states share immutable initial statistics maps.
			// Transitions use copy-on-write, so branches only clone a map when
			// a statistic actually changes.
			distinct: initialDistinct,
			maxFrequency: initialMaxFrequency,
			valueFrequency: initialValueFrequency,
		}
		if diagnostics != nil {
			state.lineage = &joinOrderDPLineage{relationIndex: start, rows: relation.Rows}
		}
		rootSignature := signatureWorkspace.signature(state)
		if diagnostics != nil && state.lineage != nil { state.lineage.signature = rootSignature }
		states[mask] = map[string]joinOrderDPState{rootSignature: state}
	}
	for mask := uint64(1); mask <= fullMask; mask++ {
		// The prior subset's sorted map keys are no longer needed. Clear
		// their references before reusing the slice, including on empty masks.
		stateKeysScratch = resetJoinOrderStateKeysScratch(stateKeysScratch)
		subsetStates := states[mask]
		if len(subsetStates) == 0 { continue }
		signatures := stateKeysScratch
		if cap(signatures) < len(subsetStates) { signatures = make([]string, 0, len(subsetStates)) }
		for signature := range subsetStates { signatures = append(signatures, signature) }
		sort.Strings(signatures)
		stateKeysScratch = signatures
		// Every Pareto state in this bucket has the same relation subset.
		// Candidate connectivity is therefore shared across all signatures;
		// compute it once rather than walking each state's order repeatedly.
		subsetCandidateMask := joinOrderExpandableRelationMask(mask, neighborMasks)
		for _, signature := range signatures {
			state := subsetStates[signature]
			if len(state.order) == len(relations) { continue }
			candidateMask := subsetCandidateMask
			for candidateMask != 0 {
			candidate := bits.TrailingZeros64(candidateMask)
			candidateMask &= candidateMask - 1
			connecting := connectingScratch[:0]
			if usePredicatePairIndex {
				connecting = appendJoinOrderConnectingPredicates(connecting, candidate, state.order, predicatesByPair)
				if diagnostics != nil {
					diagnostics.PairIndexCollectionTransitions++
				}
			} else {
				connecting = appendJoinOrderConnectingPredicatesFromAdjacency(connecting, candidate, state.order, adjacent, predicates)
				if diagnostics != nil {
					diagnostics.AdjacencyCollectionTransitions++
				}
			}
			connectingScratch = connecting
			if diagnostics != nil {
				diagnostics.ConnectingPredicatesCollected += len(connecting)
			}
			if len(connecting) == 0 { continue }
			// Compute each predicate's ranking key once. The previous sort
			// comparator rebuilt formatted identity strings O(n log n) times.
			ranked := rankedPredicateScratch[:0]
			for _, predicateIndex := range connecting {
				if diagnostics != nil {
					diagnostics.PredicatePriorityEvaluations++
				}
				rank, identity := joinOrderPreparedPredicatePriority(preparedPredicatePriorities[predicateIndex], state, candidate)
				ranked = append(ranked, rankedPredicate{index: predicateIndex, rank: rank, identity: identity})
			}
			sort.Slice(ranked, func(i, j int) bool {
				if ranked[i].rank != ranked[j].rank { return ranked[i].rank < ranked[j].rank }
				if ranked[i].identity != ranked[j].identity { return ranked[i].identity < ranked[j].identity }
				// Multiple predicates can share the same relation/key identity
				// while carrying different residual evidence. Preserve their
				// original input order explicitly rather than depending on the
				// incidental order of an unstable sort.
				return ranked[i].index < ranked[j].index
			})
			rankedPredicateScratch = ranked
			connecting = connecting[:0]
			for _, item := range ranked { connecting = append(connecting, item.index) }
			connectingScratch = connecting

			first := predicates[connecting[0]]
			firstKeys := preparedPredicateKeys[connecting[0]]
			leftKeys, rightKeys := firstKeys.left, firstKeys.right
			existing := first.LeftRelation
			existingKeys, newKeys := leftKeys, rightKeys
			if first.LeftRelation == candidate {
				existing = first.RightRelation
				existingKeys, newKeys = rightKeys, leftKeys
			}
			existingNDV := state.distinct[joinKeyID(existing, joinOrderKeyName(existingKeys))]
			newNDV := minUint64(relations[candidate].DistinctKeys[joinOrderKeyName(newKeys)], relations[candidate].Rows)
			if diagnostics != nil {
				diagnostics.CardinalityEstimateAttempts++
			}
			estimate, err := EstimateJoinCardinality(JoinCardinalityInput{
				Kind: JoinKindInner, LeftRows: state.rows, RightRows: relations[candidate].Rows,
				LeftDistinctKeys: minUint64(existingNDV, state.rows), RightDistinctKeys: newNDV,
			})
			if err != nil { continue }
			// Complete value-frequency maps can replace the uniform prior
			// whenever both sides have exact distributions. A previous join
			// may supply the existing side's distribution through state; only
			// the current equality-key vector is propagated, because unrelated
			// column distributions are not derivable from per-key summaries.
			leftValueKey, rightValueKey := joinOrderKeyName(existingKeys), joinOrderKeyName(newKeys)
			leftValueID, rightValueID := joinKeyID(existing, leftValueKey), joinKeyID(candidate, rightValueKey)
			leftBuckets := state.valueFrequency[leftValueID]
			if len(state.order) == 1 {
				leftCoverage := ClassifyJoinOrderKeyStatistics(relations[existing], existingKeys)
				if leftCoverage.Confidence == JoinStatisticsExact {
					leftBuckets = relations[existing].KeyFrequencyByValue[leftValueKey]
				} else {
					leftBuckets = nil
				}
			}
			rightCoverage := ClassifyJoinOrderKeyStatistics(relations[candidate], newKeys)
			rightBuckets := relations[candidate].KeyFrequencyByValue[rightValueKey]
			if rightCoverage.Confidence != JoinStatisticsExact {
				rightBuckets = nil
			}
			exactFrequencyAttempted := leftBuckets != nil || rightBuckets != nil
			exactMatches, exactDistribution, exactDistributionAvailable := joinOrderExactFrequencyJoin(
				leftBuckets, state.rows, rightBuckets, relations[candidate].Rows)
			factors := factorScratch[:0]
			residualDistributionRequested := first.ResidualKeyFrequencyByValue != nil
			residualDistributionApplied := false
			if exactDistributionAvailable && residualDistributionRequested {
				if filteredRows, filteredDistribution, valid := joinOrderApplyExactResidualDistribution(
					exactDistribution, first.ResidualKeyFrequencyByValue); valid {
					if len(connecting) == 1 {
						// With one predicate the filtered buckets are the exact output
						// distribution and can be propagated to a later join.
						exactMatches, exactDistribution = filteredRows, filteredDistribution
					} else if exactMatches > 0 {
						// For multiple predicates this map describes only the first
						// predicate. Apply its exact reduction ratio to the combined
						// estimate, but never treat its buckets as the final Join result.
						factors = append(factors, joinSelectivityFactor{filteredRows, exactMatches})
					}
					residualDistributionApplied = true
				} else {
					// The supplied buckets contradict the exact join output, so
					// they cannot describe the post-filter result. The equality
					// statistics alone are still complete, but the caller asked
					// for a filtering estimate the optimizer could not honor;
					// reporting that step as exact would claim a guarantee the
					// rejected input never provided.
					exactDistributionAvailable = false
					exactFrequencyAttempted = false
					estimate.UsedHeuristic = true
				}
			}
			if exactDistributionAvailable {
				estimate = JoinCardinalityEstimate{Rows: exactMatches, InnerMatches: exactMatches}
			}
			if first.ResidualSelectivityDenominator > 0 {
				factors = append(factors, joinSelectivityFactor{first.ResidualSelectivityNumerator, first.ResidualSelectivityDenominator})
			}
			joinedNDV := minUint64(
				joinOrderEstimatedDistinct(state.rows, existingNDV),
				joinOrderEstimatedDistinct(relations[candidate].Rows, newNDV),
			)
			var redundantConnectingEqualities []bool
			if len(connecting) > 1 {
				if prefixEqualityClosures == nil {
					prefixEqualityClosures = make(map[uint64]*joinOrderEqualityClosure)
				}
				prefixEqualityClosure, cached := joinOrderPrefixEqualityClosureForMask(
					prefixEqualityClosures, mask, state.order, predicates, preparedPredicateKeys)
				if cached {
					if diagnostics != nil { diagnostics.PrefixEqualityClosureCacheHits++ }
				} else if diagnostics != nil {
					diagnostics.PrefixEqualityClosureBuilds++
				}
				redundantConnectingEqualitiesScratch = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
					redundantConnectingEqualitiesScratch[:0], equalityRollbackWorkspace,
					candidate, connecting[0], connecting, prefixEqualityClosure, predicates, preparedPredicateKeys)
				redundantConnectingEqualities = redundantConnectingEqualitiesScratch
			}
			// When several non-redundant scalar equalities connect the same
			// relation pair, an explicitly collected joint NDV is stronger
			// evidence than multiplying marginal selectivities. Use it to
			// replace the independence assumption when both sides provide it.
			jointEqualityNumerator, jointEqualityDenominator := uint64(0), uint64(0)
			jointEqualityStatsAvailable := false
			if len(connecting) > 1 {
				priorRelation := first.LeftRelation
				priorKeys, candidateKeys := leftKeys, rightKeys
				if first.LeftRelation == candidate {
					priorRelation = first.RightRelation
					priorKeys, candidateKeys = rightKeys, leftKeys
				}
				pairs := jointPairsScratch[:0]
				eligible := len(priorKeys) == 1 && len(candidateKeys) == 1
				if eligible {
					pairs = append(pairs, jointKeyPair{prior: priorKeys[0], candidate: candidateKeys[0]})
				}
				for _, predicateIndex := range connecting[1:] {
					if redundantConnectingEqualities[predicateIndex] { continue }
					predicate := predicates[predicateIndex]
					predicateKeys := preparedPredicateKeys[predicateIndex]
					pLeft, pRight := predicateKeys.left, predicateKeys.right
					if !predicateKeys.valid || len(pLeft) != 1 || len(pRight) != 1 {
						eligible = false
						break
					}
					pPriorRelation := predicate.LeftRelation
					pPriorKeys, pCandidateKeys := pLeft, pRight
					if predicate.LeftRelation == candidate {
						pPriorRelation = predicate.RightRelation
						pPriorKeys, pCandidateKeys = pRight, pLeft
					}
					if pPriorRelation != priorRelation {
						eligible = false
						break
					}
					pairs = append(pairs, jointKeyPair{prior: pPriorKeys[0], candidate: pCandidateKeys[0]})
				}
				// Statistics vectors have an explicit column order. Sort the
				// paired columns by the prefix-side name so predicate input
				// order cannot change the composite-statistics lookup.
				// Sort once by each side to detect duplicate columns in
				// O(k log k) without allocating the two temporary seen-key maps.
				// Restore prefix-side ordering before constructing statistics keys.
				sort.Slice(pairs, func(i, j int) bool {
					if pairs[i].candidate == pairs[j].candidate { return pairs[i].prior < pairs[j].prior }
					return pairs[i].candidate < pairs[j].candidate
				})
				for i := 1; i < len(pairs); i++ {
					if pairs[i-1].candidate == pairs[i].candidate {
						eligible = false
						break
					}
				}
				sort.Slice(pairs, func(i, j int) bool {
					if pairs[i].prior == pairs[j].prior { return pairs[i].candidate < pairs[j].candidate }
					return pairs[i].prior < pairs[j].prior
				})
				for i := 1; i < len(pairs); i++ {
					if pairs[i-1].prior == pairs[i].prior {
						eligible = false
						break
					}
				}
				jointPriorKeys := jointPriorKeysScratch[:0]
				jointCandidateKeys := jointCandidateKeysScratch[:0]
				for _, pair := range pairs {
					jointPriorKeys = append(jointPriorKeys, pair.prior)
					jointCandidateKeys = append(jointCandidateKeys, pair.candidate)
				}
				jointPairsScratch = pairs
				jointPriorKeysScratch = jointPriorKeys
				jointCandidateKeysScratch = jointCandidateKeys
				// The prior-side joint NDV is exact only while that relation
				// is still a singleton prefix. After another join, filtering
				// may have changed its joint distribution; a row-capped source
				// NDV is only an upper bound, not an exact replacement.
				if eligible && len(jointPriorKeys) > 1 && len(state.order) == 1 && state.order[0] == priorRelation {
					priorJointNDV := state.distinct[joinKeyID(priorRelation, joinOrderKeyName(jointPriorKeys))]
					candidateJointNDV := minUint64(relations[candidate].DistinctKeys[joinOrderKeyName(jointCandidateKeys)], relations[candidate].Rows)
					if existingNDV > 0 && newNDV > 0 && priorJointNDV > 0 && candidateJointNDV > 0 {
						jointEqualityNumerator = maxUint64(existingNDV, newNDV)
						jointEqualityDenominator = maxUint64(priorJointNDV, candidateJointNDV)
						jointEqualityStatsAvailable = true
					}
				}
			}
			additionalEqualityFilter := false
			for _, predicateIndex := range connecting[1:] {
				predicate := predicates[predicateIndex]
				redundantEquality := redundantConnectingEqualities[predicateIndex]
				if !redundantEquality { additionalEqualityFilter = true }
				predicateKeys := preparedPredicateKeys[predicateIndex]
				pLeft, pRight := predicateKeys.left, predicateKeys.right
				priorRelation := predicate.LeftRelation
				priorKeys, candidateKeys := pLeft, pRight
				if predicate.LeftRelation == candidate {
					priorRelation = predicate.RightRelation
					priorKeys, candidateKeys = pRight, pLeft
				}
				priorNDV := state.distinct[joinKeyID(priorRelation, joinOrderKeyName(priorKeys))]
				candidateNDV := minUint64(relations[candidate].DistinctKeys[joinOrderKeyName(candidateKeys)], relations[candidate].Rows)
				estimatedPriorNDV := joinOrderEstimatedDistinct(state.rows, priorNDV)
				estimatedCandidateNDV := joinOrderEstimatedDistinct(relations[candidate].Rows, candidateNDV)
				if !redundantEquality && priorNDV > 0 && candidateNDV > 0 && !jointEqualityStatsAvailable {
					factors = append(factors, joinSelectivityFactor{1, maxUint64(priorNDV, candidateNDV)})
				}
				if predicate.ResidualSelectivityDenominator > 0 {
					factors = append(factors, joinSelectivityFactor{predicate.ResidualSelectivityNumerator, predicate.ResidualSelectivityDenominator})
				}
				joinedNDV = minUint64(joinedNDV, minUint64(estimatedPriorNDV, estimatedCandidateNDV))
			}
			if jointEqualityStatsAvailable && jointEqualityDenominator > jointEqualityNumerator {
				factors = append(factors, joinSelectivityFactor{jointEqualityNumerator, jointEqualityDenominator})
			}
			if exactDistributionAvailable && !additionalEqualityFilter && len(factors) == 0 {
				joinedNDV = uint64(len(exactDistribution))
			}
			nextRows := applyJoinSelectivityFactors(estimate.Rows, factors)
			if residualDistributionApplied && len(connecting) == 1 && len(factors) == 0 { nextRows = estimate.Rows }
			factorScratch = factors
			nextOrder := append(append([]int(nil), state.order...), candidate)
			feedbackApplied := false
			if len(feedbackByStage) > 0 {
				stageFingerprint, fingerprintErr := joinOrderStageFingerprint(relations, predicates, nextOrder)
				if fingerprintErr != nil {
					return JoinOrderPlan{}, fingerprintErr
				}
				if stageFeedback, exists := feedbackByStage[stageFingerprint]; exists && stageFeedback.WeightPercent > 0 {
					nextRows = blendJoinCardinalityRows(nextRows, stageFeedback.ObservedRows, stageFeedback.WeightPercent)
					feedbackApplied = true
				}
			}
			nextWork := saturatingAdd(state.work, saturatingMul(state.rows, relations[candidate].Rows))
			nextWork = saturatingAdd(nextWork, nextRows)
			// Keep parent statistics immutable and share them until a value
			// actually changes in this branch. The first write takes a private copy.
			var nextDistinct map[string]uint64
			getDistinct := func(key string) uint64 { return joinOrderStatsValue(nextDistinct, state.distinct, key) }
			hasDistinct := func(key string) bool { return joinOrderStatsHas(nextDistinct, state.distinct, key) }
			setDistinct := func(key string, value uint64) {
				setJoinOrderStatsValue(&nextDistinct, state.distinct, key, value, len(relations[candidate].DistinctKeys))
			}
			needsRowCap := joinOrderStatsNeedRowCap(state, nextRows)
			if needsRowCap && len(state.distinct) > 0 {
				// Row-cap enforcement already requires visiting every inherited
				// entry. Build the branch-owned map in that pass instead of first
				// cloning the parent and then traversing it again to apply the cap.
				nextDistinct = cloneJoinOrderStatsCapped(state.distinct, nextRows, len(relations[candidate].DistinctKeys))
			}
			for key, ndv := range relations[candidate].DistinctKeys {
				setDistinct(joinKeyID(candidate, key), minUint64(ndv, nextRows))
			}
			// Most transitions cannot propagate an exact distribution. Keep
			// the map nil unless this transition actually produces one.
			var nextValueFrequency map[string]map[string]uint64
			// Only the join-key distribution is derivable from independent
			// per-key summaries. Other columns lose exactness after a join.
			if exactDistributionAvailable && !additionalEqualityFilter && len(factors) == 0 {
				if len(exactDistribution) > 0 {
					// The exact distribution belongs to every key identity on the
					// equality class that the surviving predicate closed over, not
					// only to the pair that admitted the candidate. Pairs that entered
					// the prefix through an earlier transition are on that class too,
					// and a later join on the same key needs their buckets to stay
					// exact. Skipping them would report unavailable evidence for a
					// fully populated distribution.
					nextValueFrequency = joinOrderValueFrequencyForJoinedKeys(leftValueID, rightValueID, exactDistribution, len(connecting)-1)
					for _, predicateIndex := range connecting[1:] {
						predicate := predicates[predicateIndex]
						pLeft, pRight, _ := joinOrderPredicateKeys(predicate)
						leftID := joinKeyID(predicate.LeftRelation, joinOrderKeyName(pLeft))
						rightID := joinKeyID(predicate.RightRelation, joinOrderKeyName(pRight))
						nextValueFrequency[leftID] = exactDistribution
						nextValueFrequency[rightID] = exactDistribution
					}
					if prefixEqualityClosures == nil {
						prefixEqualityClosures = make(map[uint64]*joinOrderEqualityClosure, len(predicates))
					}
					if len(state.order) > 1 {
						if closure, _ := joinOrderPrefixEqualityClosureForMask(
							prefixEqualityClosures, mask, state.order, predicates, preparedPredicateKeys); closure != nil {
							classRoot := closure.find(closure.nodeID(existing, leftValueKey))
							for node := range closure.nodeIDs {
								if node.relation < 0 || node.relation >= 16 {
									continue
								}
								if mask&(uint64(1)<<node.relation) == 0 {
									continue
								}
								id := joinKeyID(node.relation, node.key)
								if nextValueFrequency[id] != nil {
									continue
								}
								if closure.find(closure.nodeIDs[node]) == classRoot {
									nextValueFrequency[id] = exactDistribution
								}
							}
						}
					}
				}
			}
			var nextMaxFrequency map[string]uint64
			maxFrequencyCapacity := joinOrderMaxFrequencyStatsCapacity(relations[candidate])
			getMaxFrequency := func(key string) uint64 { return joinOrderStatsValue(nextMaxFrequency, state.maxFrequency, key) }
			setMaxFrequency := func(key string, value uint64) {
				setJoinOrderStatsValue(&nextMaxFrequency, state.maxFrequency, key, value, maxFrequencyCapacity)
			}
			// Filtering can only reduce a propagated bucket-count upper bound.
			// Once all entries are bounded by the current row count, a
			// non-selective transition cannot require another full-map pass.
			if needsRowCap && len(state.maxFrequency) > 0 {
				// As with NDV statistics, combine copy-on-write and row-cap
				// enforcement into one traversal of the inherited map.
				nextMaxFrequency = cloneJoinOrderStatsCapped(state.maxFrequency, nextRows, maxFrequencyCapacity)
			}
			for key := range relations[candidate].MaxKeyFrequency {
				id := joinKeyID(candidate, key)
				if !hasDistinct(id) { setDistinct(id, 0) }
				setMaxFrequency(id, minUint64(joinOrderObservedMaxFrequency(relations[candidate], key), nextRows))
			}
			for key := range relations[candidate].KeyFrequencyHistogram {
				id := joinKeyID(candidate, key)
				if getMaxFrequency(id) == 0 {
					setMaxFrequency(id, minUint64(joinOrderObservedMaxFrequency(relations[candidate], key), nextRows))
				}
			}
			stepSkewRatio := float64(0)
		// Exactness is retained only when this step's complete frequency
		// distribution determines the output buckets without feedback blending.
		stepSkewExact := exactDistributionAvailable && !additionalEqualityFilter && len(factors) == 0 && !feedbackApplied
			for _, predicateIndex := range connecting {
				predicate := predicates[predicateIndex]
				pLeft, pRight, _ := joinOrderPredicateKeys(predicate)
				leftID := joinKeyID(predicate.LeftRelation, joinOrderKeyName(pLeft))
				rightID := joinKeyID(predicate.RightRelation, joinOrderKeyName(pRight))
				leftRows, rightRows := state.rows, state.rows
				if predicate.LeftRelation == candidate {
					leftRows, rightRows = relations[candidate].Rows, state.rows
				} else if predicate.RightRelation == candidate {
					leftRows, rightRows = state.rows, relations[candidate].Rows
				}
				leftFrequency := getMaxFrequency(leftID)
				if leftFrequency == 0 {
					leftFrequency = joinOrderEstimatedMaxFrequency(leftRows, getDistinct(leftID))
				}
				rightFrequency := getMaxFrequency(rightID)
				if rightFrequency == 0 {
					rightFrequency = joinOrderEstimatedMaxFrequency(rightRows, getDistinct(rightID))
				}
				eqNDV := minUint64(getDistinct(leftID), getDistinct(rightID))
				eqNDV = minUint64(eqNDV, nextRows)
				joinedMaxFrequency := minUint64(saturatingMul(leftFrequency, rightFrequency), nextRows)
				// A complete propagated distribution provides exact NDV and
				// maximum-bucket statistics for this key, replacing the
				// conservative frequency-product proxy.
				if exactDistributionAvailable && !additionalEqualityFilter && len(factors) == 0 {
					eqNDV = minUint64(uint64(len(exactDistribution)), nextRows)
					joinedMaxFrequency = 0
					for _, frequency := range exactDistribution {
						if frequency > joinedMaxFrequency { joinedMaxFrequency = frequency }
					}
				}
				setDistinct(leftID, eqNDV)
				setDistinct(rightID, eqNDV)
				setMaxFrequency(leftID, joinedMaxFrequency)
				setMaxFrequency(rightID, joinedMaxFrequency)
				// Compare each predicate's maximum bucket with the average bucket
				// for that same key. Combining one key's maximum with another key's
				// NDV produces a ratio that describes neither distribution.
				// When neither side declares its NDV the equality-key count is
				// unknown, but the row estimate above already substituted the
				// uniform prior for it. Reuse that prior here: a zero NDV makes
				// the ratio undefined, which would report no skew at all for
				// exactly the inputs where only the prior is available.
				skewNDV := eqNDV
				if skewNDV == 0 {
					skewNDV = minUint64(joinOrderEstimatedDistinct(leftRows, 0),
						minUint64(joinOrderEstimatedDistinct(rightRows, 0), nextRows))
				}
				predicateSkew := joinOrderSkewRatio(nextRows, skewNDV, joinedMaxFrequency)
				if predicateSkew > stepSkewRatio { stepSkewRatio = predicateSkew }
			}
			stepNDV := minUint64(joinedNDV, nextRows)
			skewRatio := stepSkewRatio
			if nextDistinct == nil { nextDistinct = state.distinct }
			if nextMaxFrequency == nil { nextMaxFrequency = state.maxFrequency }
			effectiveConnectingPredicates := 1
			if additionalEqualityFilter { effectiveConnectingPredicates = 2 }
			stepHeuristic := estimate.UsedHeuristic || additionalEqualityFilter || len(factors) > 0 ||
				feedbackApplied || (exactFrequencyAttempted && !exactDistributionAvailable) ||
				(residualDistributionRequested && !residualDistributionApplied)
			stepEvidence := classifyJoinCardinalityEvidence(
				stepHeuristic, effectiveConnectingPredicates, len(factors), feedbackApplied,
				exactFrequencyAttempted && !exactDistributionAvailable,
				residualDistributionRequested && !residualDistributionApplied,
			)
			stepCoverage := joinOrderTransitionEvidenceCoverage(state, candidate, connecting, predicates, relations)
			coverageLineage := state.coverageLineage + string([]byte{byte(stepCoverage >> 8), byte(stepCoverage)})
			confidenceLineage := (state.confidenceLineage << 1)
			if stepHeuristic { confidenceLineage |= 1 }
			evidenceLineage := (state.evidenceLineage << 3) | uint64(stepEvidence)
			next := joinOrderDPState{
				rows: nextRows,
				work: nextWork,
				heuristic: state.heuristic || stepHeuristic,
				confidenceLineage: confidenceLineage,
				evidenceLineage: evidenceLineage,
				coverageLineage: coverageLineage,
				feedbackApplied: state.feedbackApplied || feedbackApplied,
				statisticsBoundedByRows: true,
				order: nextOrder,
				distinct: nextDistinct,
				maxFrequency: nextMaxFrequency,
				valueFrequency: nextValueFrequency,
				history: appendJoinOrderDPHistoryWithEvidence(state.history, nextRows, stepNDV, skewRatio, stepSkewExact, stepHeuristic, feedbackApplied, stepEvidence, stepCoverage),
			}
			nextMask := mask | (uint64(1) << uint(candidate))
			nextStates := states[nextMask]
			if nextStates == nil {
				// Most subsets retain only a handful of signatures; reserve a
				// modest initial capacity while avoiding the repeated map growth
				// caused by the previous zero-capacity allocation.
				nextStates = make(map[string]joinOrderDPState, 8)
				states[nextMask] = nextStates
			}
			nextSignature := signatureWorkspace.signature(next)
			current, hasCurrent := nextStates[nextSignature]
			if !hasCurrent || next.work < current.work ||
				(next.work == current.work && compareJoinOrderByStableRank(next.order, current.order, stableRank) < 0) {
				if hasCurrent { next.heuristic = next.heuristic || current.heuristic }
				// Diagnostics lineage is only needed for the representative
				// that survives same-signature deduplication. Delay both the
				// node and predicate-index copy until this candidate wins.
				if diagnostics != nil {
					next.lineage = newJoinOrderDPLineage(
						nextSignature, candidate, connecting, nextRows, nextWork, state.lineage,
					)
				}
				nextStates[nextSignature] = next
			} else if hasCurrent && current.work == next.work && next.heuristic && !current.heuristic {
				current.heuristic = true
				nextStates[nextSignature] = current
			}
			// Keep a bounded frontier. When execution feedback is active, reserve
			// one slot for the cheapest path that has never consumed feedback.
			// This keeps an unmodified search lineage alive through every subset
			// where such a path exists, rather than allowing feedback-driven
			// estimates to crowd every baseline state out of the frontier.
			//
			// A bucket is only re-examined once its population has doubled since
			// the last prune. Dominance is a strict partial order, so the retained
			// maximal antichain is a fixed point of the prune: repeating the pass
			// can only re-derive the same set while re-fingerprinting and
			// re-sorting every candidate. On hub topologies that repetition, not
			// the pruning itself, dominated planner CPU.
			if len(nextStates) > 32 && len(nextStates) >= 2*paretoPruneWatermark[nextMask] {
				paretoPruned := 0
				// Execution feedback is keyed by ordered-prefix fingerprints.
				// Different paths through the same subset can therefore have
				// different future feedback opportunities even when their current
				// statistics appear Pareto-comparable.
				if len(feedbackByStage) == 0 {
					beforePareto := len(nextStates)
					var beforeStates map[string]joinOrderDPState
					if diagnostics != nil {
						beforeStates = make(map[string]joinOrderDPState, beforePareto)
						for signature, state := range nextStates { beforeStates[signature] = state }
					}
					pruneJoinOrderDominatedStates(nextStates)
					paretoPruned = beforePareto - len(nextStates)
					if diagnostics != nil {
						diagnostics.ParetoPrunedCandidates += paretoPruned
						// Report the pruned candidates in signature order. Map
						// iteration order varies between runs, and the bounded
						// decision list is compared field by field, so recording
						// in map order would make the report non-deterministic.
						pruned := make([]string, 0, beforePareto-len(nextStates))
						for signature := range beforeStates {
							if _, kept := nextStates[signature]; kept { continue }
							pruned = append(pruned, signature)
						}
						sort.Strings(pruned)
						for _, signature := range pruned {
							candidate := beforeStates[signature]
							dominator := ""
							witnesses := make([]string, 0, len(beforeStates))
							for otherSignature := range beforeStates {
								if otherSignature != signature { witnesses = append(witnesses, otherSignature) }
							}
							sort.Strings(witnesses)
							for _, otherSignature := range witnesses {
								if joinOrderDPStateDominates(beforeStates[otherSignature], candidate) {
									dominator = otherSignature
									break
								}
							}
							if len(diagnostics.CandidateDecisions) < joinOrderFrontierExplainCandidateDecisionLimit {
								decision := joinOrderCandidateLineageDecisionFields(candidate.lineage)
								decision.ParentAncestry, decision.OmittedParentAncestrySteps = buildJoinOrderCandidateAncestry(candidate.lineage.parent, relations)
								for _, witnessSignature := range witnesses {
									if witnessSignature == dominator {
										witness := beforeStates[witnessSignature]
										decision.DominatorRelationOrder = append([]int(nil), witness.order...)
										decision.DominatorAncestry, decision.OmittedDominatorAncestrySteps = buildJoinOrderCandidateAncestry(witness.lineage, relations)
										break
									}
								}
								decision.Signature = signature
							decision.RelationOrder = append([]int(nil), candidate.order...)
							decision.EstimatedRows = candidate.rows
							decision.EstimatedWork = candidate.work
							decision.Reason = "pareto-dominated"
							decision.DominatedBySignature = dominator
								recordJoinOrderFrontierCandidateDecision(diagnostics, decision)
							} else {
								diagnostics.OmittedCandidateDecisions++
							}
						}
					}
				}
				frontierCandidates = frontierCandidates[:0]
				matchedFeedback := 0
				for signature, candidateState := range nextStates {
					frontierCandidates = append(frontierCandidates, joinOrderDPRankedState{
						state: candidateState,
						signature: signature,
					})
					if candidateState.feedbackApplied {
						matchedFeedback++
					}
				}
				budget := joinOrderDPFrontierBudgetForSubsetCounts(feedbackByStage, len(frontierCandidates), matchedFeedback)
				if frontierBudgetOverride > 0 && budget < frontierBudgetOverride {
					budget = frontierBudgetOverride
				}
				if diagnostics != nil {
					diagnostics.PruneEvents++
					diagnostics.CandidatesBeforeRetention += len(frontierCandidates)
					if len(frontierCandidates) > diagnostics.PeakCandidates {
						diagnostics.PeakCandidates = len(frontierCandidates)
					}
				}
				// Explicit global/stage ceilings constrain the adaptive
				// baseline. The adaptive adjustment may contract below them,
				// but a second clamp prevents it from exceeding either ceiling.
				limited := false
				if frontierLimit > 0 && budget > frontierLimit {
					budget = frontierLimit
					limited = true
				}
				stageSize := 0
				for bits := nextMask; bits != 0; bits &= bits - 1 {
					stageSize++
				}
				stageLimit := stageLimits[stageSize]
				if stageLimit > 0 && budget > stageLimit {
					budget = stageLimit
					limited = true
				}
				baselineBudget := budget
				if adaptiveBudget {
					budget = adjustJoinOrderFrontierBudgetByBoundaryGap(frontierCandidates, budget)
					budget = adjustJoinOrderFrontierBudgetByConfidence(frontierCandidates, budget)
				}
				if frontierLimit > 0 && budget > frontierLimit {
					budget = frontierLimit
					limited = true
				}
				if stageLimit > 0 && budget > stageLimit {
					budget = stageLimit
					limited = true
				}
				eventCountBefore := 0
				if diagnostics != nil { eventCountBefore = len(diagnostics.RetentionEvents) }
				recordJoinOrderFrontierCostDiagnostics(frontierCandidates, baselineBudget, budget, uint16(nextMask), diagnostics)
				if diagnostics != nil {
					if len(diagnostics.RetentionEvents) > eventCountBefore {
						diagnostics.RetentionEvents[len(diagnostics.RetentionEvents)-1].ParetoPrunedCandidates = paretoPruned
					}
					if index, exists := diagnostics.retentionDecisionIndex[uint16(nextMask)]; exists {
						diagnostics.RetentionDecisions[index].ParetoPrunedCandidates = paretoPruned
					}
					// A subset counts as capacity limited only when the
					// retained frontier shrank while the recorded budget also
					// came from an explicit ceiling. Re-prune passes that
					// truncate the same subset again must not inflate the
					// aggregate, so the subset is counted at most once.
					if limited && len(frontierCandidates) > budget {
						if _, counted := limitedSubsets[uint16(nextMask)]; !counted {
							limitedSubsets[uint16(nextMask)] = struct{}{}
							diagnostics.CapacityLimitedEvents++
						}
					}
				}
				if len(frontierCandidates) > budget {
					nextStates = retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{ranked: frontierCandidates},
						budget, len(feedbackByStage) > 0, stableRank)
					states[nextMask] = nextStates
					if diagnostics != nil {
						// Sort compact source indexes instead of copying the complete
						// ranked-state slice. DP states carry map/slice references, so
						// the copy adds O(N) struct traffic without adding information.
						_, rankBySignature := rankJoinOrderFrontierCandidateIndexes(frontierCandidates, stableRank)
						for _, item := range frontierCandidates {
							if _, kept := nextStates[item.signature]; kept { continue }
							rank := rankBySignature[item.signature]
							reason := "top-k-rank-cutoff"
							if rank <= budget { reason = "reservation-displacement" }
							if len(diagnostics.CandidateDecisions) < joinOrderFrontierExplainCandidateDecisionLimit {
								decision := joinOrderCandidateLineageDecisionFields(item.state.lineage)
								decision.ParentAncestry, decision.OmittedParentAncestrySteps = buildJoinOrderCandidateAncestry(item.state.lineage.parent, relations)
								decision.Signature = item.signature
								decision.RelationOrder = append([]int(nil), item.state.order...)
								decision.EstimatedRows = item.state.rows
								decision.EstimatedWork = item.state.work
								decision.Reason = reason
								decision.Rank = rank
								decision.RetentionBudget = budget
								recordJoinOrderFrontierCandidateDecision(diagnostics, decision)
							} else {
								diagnostics.OmittedCandidateDecisions++
							}
						}
						diagnostics.CandidatesAfterRetention += len(nextStates)
					}
				} else if diagnostics != nil {
					diagnostics.CandidatesAfterRetention += len(nextStates)
				}
				paretoPruneWatermark[nextMask] = len(nextStates)
			}
			}
		}
		// Every transition adds a relation, so no future mask can read this
		// bucket again. Retire it now to release Pareto states and their
		// statistics maps; preserve only the full-mask bucket for selection.
		if mask != fullMask {
			delete(states, mask)
			delete(paretoPruneWatermark, mask)
		}
	}
	finalStates := states[fullMask]
	if len(finalStates) == 0 { return JoinOrderPlan{}, fmt.Errorf("no legal connected inner join order") }
	var best joinOrderDPState
	firstBest := true
	for _, candidate := range finalStates {
		if firstBest || candidate.work < best.work ||
			(candidate.work == best.work && compareJoinOrderByStableRank(candidate.order, best.order, stableRank) < 0) {
			best, firstBest = candidate, false
		}
	}
	if diagnostics != nil {
		diagnostics.SelectedLineage = best.lineage
	}
	rowsAfter, ndvAfter, skewRatioAfter, skewExactAfter, stepHeuristicAfter := materializeJoinOrderDPHistory(best.history)
	evidenceAfter := materializeJoinOrderEvidence(best.history)
	evidenceCoverageAfter := materializeJoinOrderEvidenceCoverage(best.history)
	feedbackAppliedAfter := materializeJoinOrderFeedbackApplied(best.history)
	feedbackApplied := false
	for _, applied := range feedbackAppliedAfter {
		if applied { feedbackApplied = true }
	}
	return JoinOrderPlan{
		RelationOrder: best.order,
		EstimatedRowsAfterStep: rowsAfter,
		EstimatedJoinKeyDistinctAfterStep: ndvAfter,
				EstimatedJoinSkewRatioAfterStep: skewRatioAfter,
		EstimatedJoinSkewIsExactAfterStep: skewExactAfter,
		EstimatedCardinalityIsHeuristicAfterStep: stepHeuristicAfter,
		CardinalityEvidenceAfterStep: evidenceAfter,
		EvidenceCoverageBasisPointsAfterStep: evidenceCoverageAfter,
		EstimatedWork: best.work,
		UsedHeuristic: best.heuristic,
		FeedbackApplied: feedbackApplied,
		FeedbackAppliedAfterStep: feedbackAppliedAfter,
		StatisticsEvidence: statisticsEvidence,
	}, nil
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
