package runtime

import (
	"fmt"
	"testing"
)

func makeJoinOrderBenchmarkInput(relationCount int, dense bool) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount*2)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("r%d", i),
			Rows: uint64(1000 + i*137),
			DistinctKeys: map[string]uint64{
				"id": uint64(100 + i*11),
			},
			MaxKeyFrequency: map[string]uint64{
				"id": uint64(15 + i),
			},
		}
	}
	add := func(left, right int) {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left,
			RightRelation: right,
			LeftKey: "id",
			RightKey: "id",
		})
	}
	for i := 1; i < relationCount; i++ {
		add(i-1, i)
	}
	if dense {
		for i := 0; i < relationCount; i++ {
			for j := i + 2; j < relationCount; j++ {
				add(i, j)
			}
		}
	}
	return relations, predicates
}

func BenchmarkOptimizeInnerJoinOrder(b *testing.B) {
	for _, relationCount := range []int{4, 6, 8, 10, 12} {
		for _, dense := range []bool{false, true} {
			name := fmt.Sprintf("relations_%02d/dense_%t", relationCount, dense)
			b.Run(name, func(b *testing.B) {
				relations, predicates := makeJoinOrderBenchmarkInput(relationCount, dense)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					plan, err := OptimizeInnerJoinOrder(relations, predicates)
					if err != nil {
						b.Fatal(err)
					}
					if len(plan.RelationOrder) != relationCount {
						b.Fatalf("plan has %d relations, want %d", len(plan.RelationOrder), relationCount)
					}
				}
			})
		}
	}
}


var joinOrderEqualityClosureBenchmarkSink []bool

func makeJoinOrderEqualityClosureBenchmarkInput(prefixCount int) ([]int, []int, []JoinOrderPredicate, *joinOrderEqualityClosure) {
	candidate := prefixCount
	prefix := make([]int, prefixCount)
	for i := range prefix { prefix[i] = i }
	predicates := make([]JoinOrderPredicate, 0, (prefixCount-1)+prefixCount)
	for i := 1; i < prefixCount; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: i-1, RightRelation: i, LeftKey: "account_id", RightKey: "account_id",
		})
	}
	connecting := make([]int, 0, prefixCount)
	for i := 0; i < prefixCount; i++ {
		connecting = append(connecting, len(predicates))
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: i, RightRelation: candidate, LeftKey: "account_id", RightKey: "account_id",
		})
	}
	closure := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	return prefix, connecting, predicates, closure
}

func BenchmarkJoinOrderEqualityClosureCandidate(b *testing.B) {
	for _, prefixCount := range []int{4, 8, 12, 16} {
		_, connecting, predicates, prefixClosure := makeJoinOrderEqualityClosureBenchmarkInput(prefixCount)
		candidate := prefixCount
		firstIndex := connecting[0]
		b.Run(fmt.Sprintf("prefix_%02d/clone", prefixCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderEqualityClosureBenchmarkSink = joinOrderRedundantConnectingEqualitiesFromPrefixInto(
					joinOrderEqualityClosureBenchmarkSink[:0], candidate, firstIndex,
					connecting, prefixClosure, predicates)
			}
		})
		prepared := prepareJoinOrderPredicateKeys(predicates)
		b.Run(fmt.Sprintf("prefix_%02d/rollback_reprepare", prefixCount), func(b *testing.B) {
			workspace := &joinOrderEqualityRollbackWorkspace{
				changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
			}
			result := make([]bool, 0, len(predicates))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result = joinOrderRedundantConnectingEqualitiesRollbackInto(
					result[:0], workspace, candidate, firstIndex, connecting, prefixClosure, predicates)
			}
			joinOrderEqualityClosureBenchmarkSink = result
		})
		b.Run(fmt.Sprintf("prefix_%02d/rollback_prepared", prefixCount), func(b *testing.B) {
			workspace := &joinOrderEqualityRollbackWorkspace{
				changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
			}
			result := make([]bool, 0, len(predicates))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
					result[:0], workspace, candidate, firstIndex, connecting, prefixClosure, predicates, prepared)
			}
			joinOrderEqualityClosureBenchmarkSink = result
		})
	}
}


func TestJoinOrderEqualityClosureRollbackReusesPreallocatedWorkspace(t *testing.T) {
	_, connecting, predicates, prefixClosure := makeJoinOrderEqualityClosureBenchmarkInput(12)
	candidate := 12
	firstIndex := connecting[0]
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
	}
	prepared := prepareJoinOrderPredicateKeys(predicates)
	result := make([]bool, len(predicates))
	// Warm up map buckets and all reusable slices before measuring steady state.
	result = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
		result[:0], workspace, candidate, firstIndex, connecting, prefixClosure, predicates, prepared)
	if result == nil {
		t.Fatal("warm-up rollback evaluation returned nil")
	}
	allocations := testing.AllocsPerRun(100, func() {
		result = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
			result[:0], workspace, candidate, firstIndex, connecting, prefixClosure, predicates, prepared)
	})
	if allocations != 0 {
		t.Fatalf("steady-state rollback allocated %.2f objects/op, want 0", allocations)
	}
	if len(workspace.changes) != 0 || len(workspace.nodeIDs) != 0 {
		t.Fatalf("workspace state was not reset: changes=%d nodeIDs=%d",
			len(workspace.changes), len(workspace.nodeIDs))
	}
}


type joinOrderEqualityCandidateBatchEntry struct {
	relation   int
	firstIndex int
	connecting []int
}

// makeJoinOrderEqualityCandidateBatchBenchmarkInput builds one immutable
// prefix closure and several candidate relations. Every candidate connects to
// every prefix relation, which makes repeated candidate evaluation exercise
// the same workspace with distinct candidate-local equality nodes.
func makeJoinOrderEqualityCandidateBatchBenchmarkInput(prefixCount, candidateCount int) (
	[]JoinOrderPredicate, *joinOrderEqualityClosure, []joinOrderEqualityCandidateBatchEntry,
) {
	prefix := make([]int, prefixCount)
	predicates := make([]JoinOrderPredicate, 0,
		max(0, prefixCount-1)+prefixCount*candidateCount)
	for i := range prefix {
		prefix[i] = i
	}
	for i := 1; i < prefixCount; i++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: i - 1, RightRelation: i,
			LeftKey: "account_id", RightKey: "account_id",
		})
	}
	candidates := make([]joinOrderEqualityCandidateBatchEntry, 0, candidateCount)
	for candidateOffset := 0; candidateOffset < candidateCount; candidateOffset++ {
		relation := prefixCount + candidateOffset
		connecting := make([]int, 0, prefixCount)
		for prefixRelation := 0; prefixRelation < prefixCount; prefixRelation++ {
			connecting = append(connecting, len(predicates))
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: prefixRelation, RightRelation: relation,
				LeftKey: "account_id", RightKey: "account_id",
			})
		}
		candidates = append(candidates, joinOrderEqualityCandidateBatchEntry{
			relation: relation, firstIndex: connecting[0], connecting: connecting,
		})
	}
	return predicates, newJoinOrderPrefixEqualityClosure(prefix, predicates), candidates
}

// BenchmarkJoinOrderEqualityClosureCandidateBatch compares clone and rollback
// evaluation when many candidates share one prefix. The rollback variant
// reuses a single workspace across the complete batch, matching the optimizer's
// sequential candidate-expansion lifecycle.
func BenchmarkJoinOrderEqualityClosureCandidateBatch(b *testing.B) {
	for _, prefixCount := range []int{4, 8, 12, 16} {
		for _, candidateCount := range []int{2, 4, 8} {
			name := fmt.Sprintf("prefix_%02d/candidates_%02d", prefixCount, candidateCount)
			predicates, prefixClosure, candidates :=
				makeJoinOrderEqualityCandidateBatchBenchmarkInput(prefixCount, candidateCount)
			b.Run(name+"/clone", func(b *testing.B) {
				result := make([]bool, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, candidate := range candidates {
						result = joinOrderRedundantConnectingEqualitiesFromPrefixInto(
							result[:0], candidate.relation, candidate.firstIndex,
							candidate.connecting, prefixClosure, predicates)
					}
				}
				joinOrderEqualityClosureBenchmarkSink = result
			})
			prepared := prepareJoinOrderPredicateKeys(predicates)
			b.Run(name+"/rollback_reprepare", func(b *testing.B) {
				workspace := &joinOrderEqualityRollbackWorkspace{
					changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
				}
				result := make([]bool, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, candidate := range candidates {
						result = joinOrderRedundantConnectingEqualitiesRollbackInto(
							result[:0], workspace, candidate.relation, candidate.firstIndex,
							candidate.connecting, prefixClosure, predicates)
					}
				}
				joinOrderEqualityClosureBenchmarkSink = result
			})
			b.Run(name+"/rollback_prepared", func(b *testing.B) {
				workspace := &joinOrderEqualityRollbackWorkspace{
					changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
				}
				result := make([]bool, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, candidate := range candidates {
						result = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
							result[:0], workspace, candidate.relation, candidate.firstIndex,
							candidate.connecting, prefixClosure, predicates, prepared)
					}
				}
				joinOrderEqualityClosureBenchmarkSink = result
			})
		}
	}
}


func TestJoinOrderEqualityCandidateBatchMatchesCloneAcrossCandidates(t *testing.T) {
	predicates, prefixClosure, candidates :=
		makeJoinOrderEqualityCandidateBatchBenchmarkInput(8, 6)
	if prefixClosure == nil {
		t.Fatal("expected prefix equality closure")
	}
	baseParent := append([]int(nil), prefixClosure.parent...)
	baseRank := append([]uint8(nil), prefixClosure.rank...)
	baseNodeIDs := make(map[joinOrderEqualityNode]int, len(prefixClosure.nodeIDs))
	for node, id := range prefixClosure.nodeIDs {
		baseNodeIDs[node] = id
	}
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
	}
	prepared := prepareJoinOrderPredicateKeys(predicates)
	var rollbackResult, cloneResult []bool
	for round := 0; round < 12; round++ {
		for offset := range candidates {
			candidate := candidates[(offset+round)%len(candidates)]
			cloneResult = joinOrderRedundantConnectingEqualitiesFromPrefixInto(
				cloneResult[:0], candidate.relation, candidate.firstIndex,
				candidate.connecting, prefixClosure, predicates)
			rollbackResult = joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
				rollbackResult[:0], workspace, candidate.relation, candidate.firstIndex,
				candidate.connecting, prefixClosure, predicates, prepared)
			if len(rollbackResult) != len(cloneResult) {
				t.Fatalf("round %d candidate %d: rollback result length=%d, clone=%d",
					round, candidate.relation, len(rollbackResult), len(cloneResult))
			}
			for i := range cloneResult {
				if rollbackResult[i] != cloneResult[i] {
					t.Fatalf("round %d candidate %d predicate %d: rollback=%v clone=%v",
						round, candidate.relation, i, rollbackResult[i], cloneResult[i])
				}
			}
			if len(workspace.changes) != 0 || len(workspace.nodeIDs) != 0 {
				t.Fatalf("round %d candidate %d: workspace retained state", round, candidate.relation)
			}
			if len(prefixClosure.parent) != len(baseParent) ||
				len(prefixClosure.rank) != len(baseRank) ||
				len(prefixClosure.nodeIDs) != len(baseNodeIDs) {
				t.Fatalf("round %d candidate %d: prefix closure shape changed",
					round, candidate.relation)
			}
			for i := range baseParent {
				if prefixClosure.parent[i] != baseParent[i] ||
					prefixClosure.rank[i] != baseRank[i] {
					t.Fatalf("round %d candidate %d: prefix union-find changed at %d",
						round, candidate.relation, i)
				}
			}
			for node, id := range baseNodeIDs {
				if got, ok := prefixClosure.nodeIDs[node]; !ok || got != id {
					t.Fatalf("round %d candidate %d: prefix node mapping changed for %+v",
						round, candidate.relation, node)
				}
			}
		}
	}
}


func TestJoinOrderPreparedPredicateKeysMatchDirectClosure(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 2,
			LeftKeys: []string{"account_id", "tenant_id"},
			RightKeys: []string{"account_id", "tenant_id"}},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "region_id", RightKey: "region_id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "bad\x1fkey", RightKey: "bad\x1fkey"},
	}
	prepared := prepareJoinOrderPredicateKeys(predicates)
	if len(prepared) != len(predicates) {
		t.Fatalf("prepared key count=%d, want %d", len(prepared), len(predicates))
	}
	for i := range predicates {
		_, _, valid := joinOrderPredicateKeys(predicates[i])
		if prepared[i].valid != valid {
			t.Fatalf("predicate %d: prepared valid=%v, direct valid=%v", i, prepared[i].valid, valid)
		}
	}
	prefix := []int{0, 1, 2}
	got := newJoinOrderPrefixEqualityClosurePrepared(prefix, predicates, prepared)
	want := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	if got == nil || want == nil {
		t.Fatal("expected both prepared and direct prefix closures")
	}
	if len(got.nodeIDs) != len(want.nodeIDs) || len(got.parent) != len(want.parent) ||
		len(got.rank) != len(want.rank) {
		t.Fatalf("closure shapes differ: prepared nodes=%d parents=%d, direct nodes=%d parents=%d",
			len(got.nodeIDs), len(got.parent), len(want.nodeIDs), len(want.parent))
	}
	for node, id := range want.nodeIDs {
		if gotID, ok := got.nodeIDs[node]; !ok || gotID != id {
			t.Fatalf("prepared node mapping for %+v = %d (%v), want %d",
				node, gotID, ok, id)
		}
	}
	for i := range want.parent {
		if got.parent[i] != want.parent[i] || got.rank[i] != want.rank[i] {
			t.Fatalf("prepared closure differs at node %d: parent/rank=%d/%d, want %d/%d",
				i, got.parent[i], got.rank[i], want.parent[i], want.rank[i])
		}
	}
}

func TestJoinOrderPreparedRollbackRejectsMismatchedKeyCache(t *testing.T) {
	_, connecting, predicates, prefixClosure := makeJoinOrderEqualityClosureBenchmarkInput(4)
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
	}
	prepared := prepareJoinOrderPredicateKeys(predicates[:len(predicates)-1])
	if got := joinOrderRedundantConnectingEqualitiesRollbackPreparedInto(
		nil, workspace, 4, connecting[0], connecting, prefixClosure, predicates, prepared); got != nil {
		t.Fatalf("mismatched prepared key cache returned %v, want nil", got)
	}
	if len(workspace.changes) != 0 || len(workspace.nodeIDs) != 0 {
		t.Fatalf("mismatched cache mutated workspace: changes=%d nodes=%d",
			len(workspace.changes), len(workspace.nodeIDs))
	}
}


func makeJoinOrderCompositeBenchmarkInput(relationCount int, dense bool) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount*2)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("composite_r%d", i),
			Rows: uint64(2000 + i*173),
			DistinctKeys: map[string]uint64{
				"tenant_id\x1faccount_id": uint64(180 + i*13),
				"region_id\x1faccount_id": uint64(120 + i*9),
			},
		}
	}
	add := func(left, right int) {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right,
			LeftKeys: []string{"tenant_id", "account_id"},
			RightKeys: []string{"tenant_id", "account_id"},
		})
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right,
			LeftKeys: []string{"region_id", "account_id"},
			RightKeys: []string{"region_id", "account_id"},
		})
	}
	for i := 1; i < relationCount; i++ {
		add(i-1, i)
	}
	if dense {
		for i := 0; i < relationCount; i++ {
			for j := i + 2; j < relationCount; j++ {
				add(i, j)
			}
		}
	}
	return relations, predicates
}

func BenchmarkOptimizeInnerJoinOrderCompositeKeys(b *testing.B) {
	for _, relationCount := range []int{4, 6, 8, 10, 12} {
		for _, dense := range []bool{false, true} {
			name := fmt.Sprintf("relations_%02d/dense_%t", relationCount, dense)
			b.Run(name, func(b *testing.B) {
				relations, predicates := makeJoinOrderCompositeBenchmarkInput(relationCount, dense)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					plan, err := OptimizeInnerJoinOrder(relations, predicates)
					if err != nil {
						b.Fatal(err)
					}
					if len(plan.RelationOrder) != relationCount {
						b.Fatalf("plan has %d relations, want %d", len(plan.RelationOrder), relationCount)
					}
				}
			})
		}
	}
}
