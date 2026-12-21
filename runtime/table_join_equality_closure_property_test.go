package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

type joinEqualityClosureTestNode struct {
	relation int
	key      string
}

func joinEqualityClosureReachable(edges [][2]joinEqualityClosureTestNode, from, to joinEqualityClosureTestNode) bool {
	adjacency := make(map[joinEqualityClosureTestNode][]joinEqualityClosureTestNode)
	for _, edge := range edges {
		adjacency[edge[0]] = append(adjacency[edge[0]], edge[1])
		adjacency[edge[1]] = append(adjacency[edge[1]], edge[0])
	}
	seen := map[joinEqualityClosureTestNode]bool{from: true}
	queue := []joinEqualityClosureTestNode{from}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == to {
			return true
		}
		for _, next := range adjacency[current] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
}

// TestJoinOrderRedundantEqualityClosureAgainstGraphReachability compares the
// optimizer's union-find closure with an independent BFS oracle over generated
// equality graphs. It covers reversed edges, multiple key namespaces,
// disconnected components, and composite predicates.
func TestJoinOrderRedundantEqualityClosureAgainstGraphReachability(t *testing.T) {
	rng := rand.New(rand.NewSource(0x4a6f696e))
	keys := []string{"account_id", "region_id", "tenant_id"}
	for trial := 0; trial < 512; trial++ {
		prefixSize := 2 + rng.Intn(4)
		candidate := prefixSize
		predicates := make([]JoinOrderPredicate, 0, 16)
		connecting := make([]int, 0, 8)
		prefix := make([]int, prefixSize)
		for i := range prefix {
			prefix[i] = i
		}
	
		add := func(leftRelation, rightRelation int, leftKeys, rightKeys []string) int {
			index := len(predicates)
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: leftRelation, RightRelation: rightRelation,
				LeftKeys: append([]string(nil), leftKeys...),
				RightKeys: append([]string(nil), rightKeys...),
			})
			return index
		}

		// Generate equality edges entirely inside the already joined prefix.
		for left := 0; left < prefixSize; left++ {
			for right := left + 1; right < prefixSize; right++ {
				if rng.Intn(3) == 0 {
					continue
				}
				width := 1 + rng.Intn(len(keys))
				leftKeys := append([]string(nil), keys[:width]...)
				rightKeys := append([]string(nil), leftKeys...)
				if rng.Intn(2) == 0 {
					leftKeys, rightKeys = rightKeys, leftKeys
				}
				add(left, right, leftKeys, rightKeys)
			}
		}

		// The first edge admits the candidate into the joined prefix.
		first := add(0, candidate, []string{keys[rng.Intn(len(keys))]}, []string{keys[rng.Intn(len(keys))]})
		connecting = append(connecting, first)

		// Extra candidate edges may be implied or may introduce independent
		// equalities. The oracle sees only prefix edges and the first edge.
		extraCount := 1 + rng.Intn(5)
		for i := 0; i < extraCount; i++ {
			relation := rng.Intn(prefixSize)
			width := 1 + rng.Intn(len(keys))
			leftKeys := make([]string, width)
			rightKeys := make([]string, width)
			for k := 0; k < width; k++ {
				leftKeys[k] = keys[rng.Intn(len(keys))]
				rightKeys[k] = leftKeys[k]
			}
			// Occasionally change one side to model a distinct equality class.
			if rng.Intn(4) == 0 {
				rightKeys[rng.Intn(width)] = keys[rng.Intn(len(keys))]
			}
			if rng.Intn(2) == 0 {
				leftKeys, rightKeys = rightKeys, leftKeys
			}
			index := add(relation, candidate, leftKeys, rightKeys)
			connecting = append(connecting, index)
		}

		// Only prefix edges and the first candidate edge establish the closure.
		var closureEdges [][2]joinEqualityClosureTestNode
		for index, predicate := range predicates {
			if index == first {
				for i := range predicate.LeftKeys {
					closureEdges = append(closureEdges, [2]joinEqualityClosureTestNode{
						{relation: predicate.LeftRelation, key: predicate.LeftKeys[i]},
						{relation: predicate.RightRelation, key: predicate.RightKeys[i]},
					})
				}
				continue
			}
			if predicate.LeftRelation < prefixSize && predicate.RightRelation < prefixSize {
				for i := range predicate.LeftKeys {
					closureEdges = append(closureEdges, [2]joinEqualityClosureTestNode{
						{relation: predicate.LeftRelation, key: predicate.LeftKeys[i]},
						{relation: predicate.RightRelation, key: predicate.RightKeys[i]},
					})
				}
			}
		}

		got := joinOrderRedundantConnectingEqualities(candidate, first, connecting, prefix, predicates)
		if got == nil {
			t.Fatalf("trial %d: expected a valid closure", trial)
		}
		sharedClosure := newJoinOrderPrefixEqualityClosure(prefix, predicates)
		baseParent := append([]int(nil), sharedClosure.parent...)
		baseRank := append([]uint8(nil), sharedClosure.rank...)
		baseNodes := make(map[joinOrderEqualityNode]int, len(sharedClosure.nodeIDs))
		for node, id := range sharedClosure.nodeIDs { baseNodes[node] = id }
		rollbackWorkspace := &joinOrderEqualityRollbackWorkspace{
			changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
		}
		rollbackGot := joinOrderRedundantConnectingEqualitiesRollbackInto(
			nil, rollbackWorkspace, candidate, first, connecting, sharedClosure, predicates)
		if len(rollbackGot) != len(got) {
			t.Fatalf("trial %d: rollback result length %d, want %d", trial, len(rollbackGot), len(got))
		}
		for i := range got {
			if rollbackGot[i] != got[i] {
				t.Fatalf("trial %d predicate %d: rollback=%v, clone=%v", trial, i, rollbackGot[i], got[i])
			}
		}
		if len(rollbackWorkspace.changes) != 0 || len(rollbackWorkspace.nodeIDs) != 0 {
			t.Fatalf("trial %d: rollback workspace was not reset: changes=%d nodeIDs=%d",
				trial, len(rollbackWorkspace.changes), len(rollbackWorkspace.nodeIDs))
		}
		if len(sharedClosure.parent) != len(sharedClosure.nodeIDs) ||
			len(sharedClosure.parent) != len(baseParent) || len(sharedClosure.rank) != len(baseRank) ||
			len(sharedClosure.nodeIDs) != len(baseNodes) {
			t.Fatalf("trial %d: rollback left prefix closure nodes behind", trial)
		}
		for i := range baseParent {
			if sharedClosure.parent[i] != baseParent[i] || sharedClosure.rank[i] != baseRank[i] {
				t.Fatalf("trial %d: rollback changed prefix union-find node %d", trial, i)
			}
		}
		for node, id := range baseNodes {
			if gotID, ok := sharedClosure.nodeIDs[node]; !ok || gotID != id {
				t.Fatalf("trial %d: rollback changed prefix node mapping for %+v", trial, node)
			}
		}
		for _, index := range connecting[1:] {
			predicate := predicates[index]
			want := true
			for i := range predicate.LeftKeys {
				from := joinEqualityClosureTestNode{relation: predicate.LeftRelation, key: predicate.LeftKeys[i]}
				to := joinEqualityClosureTestNode{relation: predicate.RightRelation, key: predicate.RightKeys[i]}
				if !joinEqualityClosureReachable(closureEdges, from, to) {
					want = false
					break
				}
			}
			if got[index] != want {
				t.Fatalf("trial %d predicate %d: got redundant=%v want=%v (candidate=%d, prefix=%v, edges=%v)",
					trial, index, got[index], want, candidate, prefix, fmt.Sprint(closureEdges))
			}
		}
	}
}


var benchmarkJoinEqualityClosureResult []bool

// BenchmarkJoinOrderRedundantEqualityClosure measures closure construction as
// the joined prefix and number of candidate edges grow.
func BenchmarkJoinOrderRedundantEqualityClosure(b *testing.B) {
	for _, prefixSize := range []int{4, 8, 11} {
		b.Run(fmt.Sprintf("relations_%d", prefixSize), func(b *testing.B) {
			candidate := prefixSize
			predicates := make([]JoinOrderPredicate, 0, prefixSize*2)
			prefix := make([]int, prefixSize)
			for i := range prefix {
				prefix[i] = i
			}
			for relation := 0; relation+1 < prefixSize; relation++ {
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: relation, RightRelation: relation + 1,
					LeftKey: "id", RightKey: "id",
				})
			}
			firstIndex := len(predicates)
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: 0, RightRelation: candidate,
				LeftKey: "id", RightKey: "id",
			})
			connecting := []int{firstIndex}
			for relation := 1; relation < prefixSize; relation++ {
				connecting = append(connecting, len(predicates))
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: relation, RightRelation: candidate,
					LeftKey: "id", RightKey: "id",
				})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				benchmarkJoinEqualityClosureResult = joinOrderRedundantConnectingEqualities(
					candidate, firstIndex, connecting, prefix, predicates)
			}
		})
	}
}



func TestJoinOrderRedundantEqualityClosureReusesPrefixAcrossCandidates(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
	}
	prefix := []int{0, 1}
	shared := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	if shared == nil {
		t.Fatal("expected a valid reusable prefix closure")
	}
	for _, candidate := range []struct {
		relation int
		connecting []int
	}{
		{relation: 2, connecting: []int{1, 2}},
		{relation: 3, connecting: []int{3, 4}},
	} {
		got := joinOrderRedundantConnectingEqualitiesFromPrefix(
			candidate.relation, candidate.connecting[0], candidate.connecting, shared, predicates)
			if got == nil || !got[candidate.connecting[1]] {
				t.Fatalf("candidate %d: expected second equality to be implied, got %v", candidate.relation, got)
			}
			want := joinOrderRedundantConnectingEqualities(
				candidate.relation, candidate.connecting[0], candidate.connecting, prefix, predicates)
			if len(got) != len(want) {
				t.Fatalf("candidate %d: result length %d, want %d", candidate.relation, len(got), len(want))
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("candidate %d predicate %d: reused=%v rebuilt=%v", candidate.relation, i, got[i], want[i])
				}
			}
	}
	// Candidate-local unions must not leak into the reusable prefix closure.
	if len(shared.nodeIDs) != 2 || len(shared.parent) != 2 {
		t.Fatalf("candidate edges mutated shared prefix closure: nodes=%d parent=%v", len(shared.nodeIDs), shared.parent)
	}
}



var benchmarkJoinEqualityClosureReuseResult []bool

// BenchmarkJoinOrderRedundantEqualityClosurePrefixReuse compares rebuilding
// the same prefix closure for every candidate with building it once per state.
func BenchmarkJoinOrderRedundantEqualityClosurePrefixReuse(b *testing.B) {
	const prefixSize = 8
	const candidateCount = 4
	prefix := make([]int, prefixSize)
	predicates := make([]JoinOrderPredicate, 0, prefixSize+candidateCount*2)
	for i := range prefix { prefix[i] = i }
	for relation := 0; relation+1 < prefixSize; relation++ {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: relation, RightRelation: relation + 1,
			LeftKey: "id", RightKey: "id",
		})
	}
	candidateIndexes := make([][]int, candidateCount)
	firstIndexes := make([]int, candidateCount)
	for candidate := 0; candidate < candidateCount; candidate++ {
		relation := prefixSize + candidate
		firstIndexes[candidate] = len(predicates)
		candidateIndexes[candidate] = append(candidateIndexes[candidate], len(predicates))
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: 0, RightRelation: relation, LeftKey: "id", RightKey: "id",
		})
		candidateIndexes[candidate] = append(candidateIndexes[candidate], len(predicates))
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: prefixSize - 1, RightRelation: relation, LeftKey: "id", RightKey: "id",
		})
	}
	b.Run("rebuild_per_candidate", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			for candidate := 0; candidate < candidateCount; candidate++ {
				benchmarkJoinEqualityClosureReuseResult = joinOrderRedundantConnectingEqualities(
					prefixSize+candidate, firstIndexes[candidate], candidateIndexes[candidate], prefix, predicates)
			}
		}
	})
	b.Run("reuse_prefix_per_state", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			shared := newJoinOrderPrefixEqualityClosure(prefix, predicates)
			for candidate := 0; candidate < candidateCount; candidate++ {
				benchmarkJoinEqualityClosureReuseResult = joinOrderRedundantConnectingEqualitiesFromPrefix(
					prefixSize+candidate, firstIndexes[candidate], candidateIndexes[candidate], shared, predicates)
			}
		}
	})
}


func TestJoinOrderRedundantEqualityClosureRejectsInvalidFirstPredicate(t *testing.T) {
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id",
	}}
	if got := joinOrderRedundantConnectingEqualities(1, -1, []int{0}, []int{0}, predicates); got != nil {
		t.Fatalf("negative first predicate index: got %v, want nil", got)
	}
	if got := joinOrderRedundantConnectingEqualities(1, len(predicates), []int{0}, []int{0}, predicates); got != nil {
		t.Fatalf("out-of-range first predicate index: got %v, want nil", got)
	}
}

func TestJoinOrderRedundantEqualityClosureIgnoresInvalidAdditionalIndexes(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 2, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "id", RightKey: "id"},
	}
	got := joinOrderRedundantConnectingEqualities(2, 0, []int{0, 2, -1, len(predicates)}, []int{0, 1}, predicates)
	if got == nil {
		t.Fatal("expected a valid closure")
	}
	if !got[2] {
		t.Fatalf("second equality should be implied by prefix equality and first edge; got %v", got)
	}
	if len(got) != len(predicates) {
		t.Fatalf("result length = %d, want %d", len(got), len(predicates))
	}
}


func TestJoinOrderRedundantEqualityClosureRejectsInvalidPrefixRelation(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 2, LeftKey: "id", RightKey: "id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "id", RightKey: "id"},
	}
	if got := joinOrderRedundantConnectingEqualities(2, 0, []int{0, 1}, []int{0, 16}, predicates); got != nil {
		t.Fatalf("out-of-range prefix relation: got %v, want nil", got)
	}
	if got := joinOrderRedundantConnectingEqualities(2, 0, []int{0, 1}, []int{0, -1}, predicates); got != nil {
		t.Fatalf("negative prefix relation: got %v, want nil", got)
	}
}


// TestJoinOrderRedundantEqualityClosureScratchReuse verifies that the optimizer
// can reuse its result buffer without leaking true flags between candidates.
func TestJoinOrderRedundantEqualityClosureScratchReuse(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "region_id", RightKey: "region_id"},
	}
	prefix := []int{0, 1}
	closure := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	if closure == nil {
		t.Fatal("expected a valid prefix equality closure")
	}
	scratch := make([]bool, 0, len(predicates))
	cases := []struct {
		candidate int
		connecting []int
		wantRedundant bool
	}{
		{candidate: 2, connecting: []int{1, 2}, wantRedundant: true},
		{candidate: 3, connecting: []int{3, 4}, wantRedundant: false},
	}
	for _, tc := range cases {
		got := joinOrderRedundantConnectingEqualitiesFromPrefixInto(
			scratch[:0], tc.candidate, tc.connecting[0], tc.connecting, closure, predicates)
		if got == nil {
			t.Fatalf("candidate %d: expected a valid result", tc.candidate)
		}
		scratch = got
		if got[tc.connecting[1]] != tc.wantRedundant {
			t.Fatalf("candidate %d: redundant=%v, want %v", tc.candidate, got[tc.connecting[1]], tc.wantRedundant)
		}
		want := joinOrderRedundantConnectingEqualitiesFromPrefix(
			tc.candidate, tc.connecting[0], tc.connecting, closure, predicates)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("candidate %d predicate %d: reused=%v, fresh=%v", tc.candidate, i, got[i], want[i])
			}
		}
	}
}


// TestJoinOrderEqualityClosureWorkspaceReuse checks candidate-local union-find
// state is reset between candidates while the immutable prefix closure stays
// unchanged.
func TestJoinOrderEqualityClosureWorkspaceReuse(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "region_id", RightKey: "region_id"},
	}
	prefix := []int{0, 1}
	shared := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	if shared == nil {
		t.Fatal("expected prefix closure")
	}
	originalNodes := len(shared.nodeIDs)
	originalParent := append([]int(nil), shared.parent...)
	originalRank := append([]uint8(nil), shared.rank...)
	workspace := newJoinOrderEqualityClosure(2 * len(predicates))
	for _, candidate := range []struct {
		relation int
		connecting []int
	}{
		{relation: 2, connecting: []int{1, 2}},
		{relation: 3, connecting: []int{3, 4}},
	} {
		got := joinOrderRedundantConnectingEqualitiesFromPrefixAndClosureInto(
			nil, workspace, candidate.relation, candidate.connecting[0],
			candidate.connecting, shared, predicates)
		want := joinOrderRedundantConnectingEqualitiesFromPrefix(
			candidate.relation, candidate.connecting[0], candidate.connecting, shared, predicates)
		if len(got) != len(want) {
			t.Fatalf("candidate %d: result length %d, want %d", candidate.relation, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("candidate %d predicate %d: workspace=%v, fresh=%v", candidate.relation, i, got[i], want[i])
			}
		}
	}
	if len(shared.nodeIDs) != originalNodes || len(shared.parent) != len(originalParent) || len(shared.rank) != len(originalRank) {
		t.Fatalf("candidate workspace mutated shared prefix closure")
	}
	for i := range originalParent {
		if shared.parent[i] != originalParent[i] || shared.rank[i] != originalRank[i] {
			t.Fatalf("candidate workspace changed prefix closure at node %d", i)
		}
	}
}


// TestJoinOrderEqualityRollbackWorkspaceReuseAcrossCandidates exercises one
// rollback workspace across candidates with different equality shapes. Each
// result is compared with the clone-based implementation, and the shared
// prefix closure is checked after every rollback.
func TestJoinOrderEqualityRollbackWorkspaceReuseAcrossCandidates(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 0, RightRelation: 4, LeftKey: "account_id", RightKey: "account_id"},
		{LeftRelation: 2, RightRelation: 4, LeftKey: "region_id", RightKey: "region_id"},
		{LeftRelation: 1, RightRelation: 5, LeftKeys: []string{"account_id", "tenant_id"}, RightKeys: []string{"account_id", "tenant_id"}},
		{LeftRelation: 2, RightRelation: 5, LeftKeys: []string{"account_id", "tenant_id"}, RightKeys: []string{"account_id", "tenant_id"}},
	}
	prefix := []int{0, 1, 2}
	shared := newJoinOrderPrefixEqualityClosure(prefix, predicates)
	if shared == nil {
		t.Fatal("expected prefix equality closure")
	}
	baseParent := append([]int(nil), shared.parent...)
	baseRank := append([]uint8(nil), shared.rank...)
	baseNodes := make(map[joinOrderEqualityNode]int, len(shared.nodeIDs))
	for node, id := range shared.nodeIDs {
		baseNodes[node] = id
	}
	workspace := &joinOrderEqualityRollbackWorkspace{
		changes: make([]joinOrderEqualityUnionChange, 0, 2*len(predicates)),
		nodeIDs: make(map[joinOrderEqualityNode]int, 2*len(predicates)),
	}
	candidates := []struct {
		relation int
		edges    []int
	}{
		{relation: 3, edges: []int{2, 3}},
		{relation: 4, edges: []int{4, 5}},
		{relation: 5, edges: []int{6, 7}},
	}
	var result []bool
	for round := 0; round < 24; round++ {
		for offset := range candidates {
			candidate := candidates[(offset+round)%len(candidates)]
			first := candidate.edges[0]
			want := joinOrderRedundantConnectingEqualitiesFromPrefixInto(
				nil, candidate.relation, first, candidate.edges, shared, predicates)
			result = joinOrderRedundantConnectingEqualitiesRollbackInto(
				result[:0], workspace, candidate.relation, first, candidate.edges, shared, predicates)
			if len(result) != len(want) {
				t.Fatalf("round %d candidate %d: result length=%d want=%d",
					round, candidate.relation, len(result), len(want))
			}
			for i := range want {
				if result[i] != want[i] {
					t.Fatalf("round %d candidate %d predicate %d: rollback=%v clone=%v",
						round, candidate.relation, i, result[i], want[i])
				}
			}
			if len(workspace.changes) != 0 || len(workspace.nodeIDs) != 0 {
				t.Fatalf("round %d candidate %d: workspace not reset: changes=%d nodes=%d",
					round, candidate.relation, len(workspace.changes), len(workspace.nodeIDs))
			}
			if len(shared.parent) != len(baseParent) || len(shared.rank) != len(baseRank) ||
				len(shared.nodeIDs) != len(baseNodes) {
				t.Fatalf("round %d candidate %d: shared prefix closure size changed",
					round, candidate.relation)
			}
			for i := range baseParent {
				if shared.parent[i] != baseParent[i] || shared.rank[i] != baseRank[i] {
					t.Fatalf("round %d candidate %d: prefix union-find state changed at node %d",
						round, candidate.relation, i)
				}
			}
			for node, id := range baseNodes {
				if got, ok := shared.nodeIDs[node]; !ok || got != id {
					t.Fatalf("round %d candidate %d: prefix node mapping changed for %+v",
						round, candidate.relation, node)
				}
			}
		}
	}
}
