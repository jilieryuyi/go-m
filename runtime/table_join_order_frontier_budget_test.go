package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func TestJoinOrderDPFrontierBudgetScalesWithFeedbackConfidence(t *testing.T) {
	tests := []struct {
		name     string
		feedback map[string]JoinOrderStageFeedback
		want     int
	}{
		{name: "no feedback preserves legacy budget", feedback: nil, want: 128},
		{name: "zero confidence uses exploration floor", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 0}}, want: 32},
		{name: "half confidence scales budget", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 50}}, want: 144},
		{name: "full confidence reaches ceiling", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 100}}, want: 256},
		{name: "zero-weight stage does not dilute active confidence", feedback: map[string]JoinOrderStageFeedback{
			"a": {WeightPercent: 0}, "b": {WeightPercent: 100},
		}, want: 256},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderDPFrontierBudget(test.feedback); got != test.want {
				t.Fatalf("frontier budget=%d, want %d", got, test.want)
			}
		})
	}
}

func TestJoinOrderDPFrontierBudgetClampsInvalidWeights(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"a": {WeightPercent: 200}}
	if got := joinOrderDPFrontierBudget(feedback); got != 256 {
		t.Fatalf("frontier budget=%d, want capped maximum 256", got)
	}
}

func TestJoinOrderDPFrontierBudgetIgnoresZeroWeightStagesInMean(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{
		"active": {WeightPercent: 100},
		"inactive-a": {WeightPercent: 0},
		"inactive-b": {WeightPercent: 0},
	}
	if got := joinOrderDPFrontierBudget(feedback); got != 256 {
		t.Fatalf("frontier budget=%d, want 256; zero-weight stages must not dilute active confidence", got)
	}
}

func TestJoinOrderDPFrontierBudgetAllZeroWeightStagesUseFloor(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{
		"a": {WeightPercent: 0},
		"b": {WeightPercent: 0},
	}
	if got := joinOrderDPFrontierBudget(feedback); got != 32 {
		t.Fatalf("frontier budget=%d, want low-confidence floor 32", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetIgnoresUnmatchedFeedback(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"unmatched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{{work: 1}, {work: 2}, {work: 3}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 128 {
		t.Fatalf("unmatched feedback budget=%d, want legacy 128", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetScalesByMatchedCoverage(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"matched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{
		{feedbackApplied: true},
		{feedbackApplied: true},
		{},
		{},
	}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 192 {
		t.Fatalf("half-covered subset budget=%d, want 192", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetAllMatchedUsesGlobalBudget(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"matched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{{feedbackApplied: true}, {feedbackApplied: true}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 256 {
		t.Fatalf("fully covered subset budget=%d, want 256", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetZeroWeightUsesFloorWhenMatched(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"zero": {WeightPercent: 0}}
	candidates := []joinOrderDPState{{feedbackApplied: true}, {}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 80 {
		t.Fatalf("zero-weight matched subset budget=%d, want 80", got)
	}
}

func TestJoinOrderStateSignatureIsDeterministicAndUnambiguous(t *testing.T) {
	left := joinOrderDPState{
		rows: 42,
		distinct: map[string]uint64{"a|b": 3, "a": 4},
		maxFrequency: map[string]uint64{"a|b": 2, "a": 1},
		valueFrequency: map[string]map[string]uint64{
			"key": {"x;y": 2, "x": 1},
		},
	}
	right := joinOrderDPState{
		rows: 42,
		distinct: map[string]uint64{"a": 4, "a|b": 3},
		maxFrequency: map[string]uint64{"a": 1, "a|b": 2},
		valueFrequency: map[string]map[string]uint64{
			"key": {"x": 1, "x;y": 2},
		},
	}
	if got, want := joinOrderStateSignature(left), joinOrderStateSignature(right); got != want {
		t.Fatalf("map iteration order changed signature: %q != %q", got, want)
	}
	collision := right
	collision.valueFrequency = map[string]map[string]uint64{"key": {"x;y": 3}}
	if joinOrderStateSignature(left) == joinOrderStateSignature(collision) {
		t.Fatal("different value-frequency distributions produced the same signature")
	}
}

func TestJoinOrderStateSignatureDistinguishesFeedbackAndNormalizesEmptyMaps(t *testing.T) {
	empty := joinOrderDPState{rows: 7}
	allocatedEmpty := joinOrderDPState{
		rows: 7,
		distinct: map[string]uint64{},
		maxFrequency: map[string]uint64{},
		valueFrequency: map[string]map[string]uint64{},
	}
	if got, want := joinOrderStateSignature(empty), joinOrderStateSignature(allocatedEmpty); got != want {
		t.Fatalf("nil and empty statistics maps should normalize identically: %q != %q", got, want)
	}
	feedback := empty
	feedback.feedbackApplied = true
	if joinOrderStateSignature(empty) == joinOrderStateSignature(feedback) {
		t.Fatal("feedback-applied state must have a distinct signature")
	}
}

func BenchmarkRetainJoinOrderDPFrontierDuplicateHeavy(b *testing.B) {
	for _, size := range []int{128, 512, 2048} {
		b.Run(fmt.Sprintf("candidates_%d", size), func(b *testing.B) {
			candidates := make([]joinOrderDPState, size)
			for i := range candidates {
				candidates[i] = joinOrderDPState{
					rows: 100,
					work: uint64(size - i),
					order: []int{i % 12, (i / 12) % 12},
					distinct: map[string]uint64{"shared-key": 10},
					maxFrequency: map[string]uint64{"shared-key": 4},
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontier(candidates, 128, false)
			}
		})
	}
}

func BenchmarkJoinOrderStateSignature(b *testing.B) {
	state := joinOrderDPState{
		rows: 123456,
		distinct: map[string]uint64{
			"0:customer_id": 12000,
			"1:region_id": 120,
			"2:product_id": 5000,
			"3:order_date": 365,
		},
		maxFrequency: map[string]uint64{
			"0:customer_id": 20,
			"1:region_id": 3000,
			"2:product_id": 80,
			"3:order_date": 900,
		},
		valueFrequency: map[string]map[string]uint64{
			"0:customer_id": {"c1": 10, "c2": 20, "c3": 30},
			"2:product_id": {"p1": 100, "p2": 200},
		},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = joinOrderStateSignature(state)
	}
}

func TestCloneJoinValueFrequencyBucketsIsIndependent(t *testing.T) {
	source := map[string]uint64{"alpha": 2, "beta": 3}
	cloned := cloneJoinDistinct(source)
	cloned["alpha"] = 99
	cloned["gamma"] = 1
	if source["alpha"] != 2 {
		t.Fatalf("clone mutation changed source: %#v", source)
	}
	if _, exists := source["gamma"]; exists {
		t.Fatalf("clone insertion changed source: %#v", source)
	}
}

func BenchmarkCloneJoinValueFrequencyBuckets(b *testing.B) {
	source := make(map[string]uint64, 256)
	for i := 0; i < 256; i++ {
		source[fmt.Sprintf("value-%03d", i)] = uint64(i + 1)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneJoinDistinct(source)
	}
}


func TestJoinOrderDPHistoryMaterializesForwardOrder(t *testing.T) {
	var history *joinOrderDPHistory
	rows := []uint64{90, 40, 12}
	ndv := []uint64{30, 14, 5}
	skew := []float64{1.5, 2.25, 3.75}
	for i := range rows {
		history = appendJoinOrderDPHistory(history, rows[i], ndv[i], skew[i], false, false)
	}
	gotRows, gotNDV, gotSkew, _, _ := materializeJoinOrderDPHistory(history)
	if !reflect.DeepEqual(gotRows, rows) {
		t.Fatalf("rows history = %v, want %v", gotRows, rows)
	}
	if !reflect.DeepEqual(gotNDV, ndv) {
		t.Fatalf("NDV history = %v, want %v", gotNDV, ndv)
	}
	if !reflect.DeepEqual(gotSkew, skew) {
		t.Fatalf("skew history = %v, want %v", gotSkew, skew)
	}
	if history.depth != len(rows) {
		t.Fatalf("history depth = %d, want %d", history.depth, len(rows))
	}
}

func TestJoinOrderDPHistoryBranchesShareImmutablePrefix(t *testing.T) {
	root := appendJoinOrderDPHistory(nil, 100, 20, 1.0, false, false)
	left := appendJoinOrderDPHistory(root, 50, 10, 1.5, false, false)
	right := appendJoinOrderDPHistory(root, 25, 8, 2.0, false, false)
	if left.parent != root || right.parent != root {
		t.Fatal("branches do not share their immutable parent")
	}
	leftRows, _, _, _, _ := materializeJoinOrderDPHistory(left)
	rightRows, _, _, _, _ := materializeJoinOrderDPHistory(right)
	if !reflect.DeepEqual(leftRows, []uint64{100, 50}) || !reflect.DeepEqual(rightRows, []uint64{100, 25}) {
		t.Fatalf("branch histories differ: left=%v right=%v", leftRows, rightRows)
	}
}

func BenchmarkAppendJoinOrderDPHistory(b *testing.B) {
	for i := 0; i < b.N; i++ {
		var history *joinOrderDPHistory
		for step := 0; step < 12; step++ {
			history = appendJoinOrderDPHistory(history, uint64(1000-step), uint64(100-step), float64(step)/10, false, false)
		}
		_, _, _, _, _ = materializeJoinOrderDPHistory(history)
	}
}

func TestJoinOrderStateSignatureStableAcrossMapInsertionOrder(t *testing.T) {
	left := joinOrderDPState{
		rows: 12,
		distinct: map[string]uint64{"a": 3, "b": 4},
		maxFrequency: map[string]uint64{"a": 5, "b": 6},
		valueFrequency: map[string]map[string]uint64{
			"a": {"x": 2, "y": 1},
			"b": {"m": 3, "n": 2},
		},
	}
	right := joinOrderDPState{
		rows: 12,
		distinct: map[string]uint64{"b": 4, "a": 3},
		maxFrequency: map[string]uint64{"b": 6, "a": 5},
		valueFrequency: map[string]map[string]uint64{
			"b": {"n": 2, "m": 3},
			"a": {"y": 1, "x": 2},
		},
	}
	if got, want := joinOrderStateSignature(left), joinOrderStateSignature(right); got != want {
		t.Fatalf("signature depends on map insertion order: %q != %q", got, want)
	}
}

func TestRetainJoinOrderDPFrontierKeepsDeterministicCheapestStates(t *testing.T) {
	candidates := []joinOrderDPState{
		{rows: 30, work: 30, order: []int{2, 1}, distinct: map[string]uint64{"k": 3}},
		{rows: 10, work: 10, order: []int{1, 2}, distinct: map[string]uint64{"k": 1}},
		{rows: 20, work: 20, order: []int{1, 3}, distinct: map[string]uint64{"k": 2}},
	}
	first := retainJoinOrderDPFrontier(append([]joinOrderDPState(nil), candidates...), 2, false)
	second := retainJoinOrderDPFrontier(append([]joinOrderDPState(nil), candidates...), 2, false)
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("frontier sizes = %d and %d, want 2", len(first), len(second))
	}
	for signature, state := range first {
		other, ok := second[signature]
		if !ok || other.work != state.work {
			t.Fatalf("frontier differs between runs at signature %q", signature)
		}
	}
	for _, state := range first {
		if state.work == 30 {
			t.Fatal("frontier retained a more expensive state over a cheaper state")
		}
	}
}


func TestRetainJoinOrderDPFrontierTopKMatchesSortedReference(t *testing.T) {
	candidates := make([]joinOrderDPState, 40)
	for i := range candidates {
		candidates[i] = joinOrderDPState{
			rows: uint64(i+1), work: uint64((i*17)%43),
			order: []int{i%5, i/5},
			distinct: map[string]uint64{"key": uint64(i+1)},
			feedbackApplied: i%7 == 0,
		}
	}
	for _, reserve := range []bool{false, true} {
		for _, limit := range []int{1, 3, 12, 64} {
			got := retainJoinOrderDPFrontier(append([]joinOrderDPState(nil), candidates...), limit, reserve)
			// The reference intentionally sorts the complete candidate list,
			// matching the pre-heap retention semantics.
			type ranked struct { state joinOrderDPState; signature string }
			wantItems := make([]ranked, 0, len(candidates))
			for _, state := range candidates {
				wantItems = append(wantItems, ranked{state: state, signature: joinOrderStateSignature(state)})
			}
			less := func(a, b ranked) bool {
				if a.state.work != b.state.work { return a.state.work < b.state.work }
				if joinOrderLexicographicallyLess(a.state.order, b.state.order) { return true }
				if joinOrderLexicographicallyLess(b.state.order, a.state.order) { return false }
				return a.signature < b.signature
			}
			sort.Slice(wantItems, func(i, j int) bool { return less(wantItems[i], wantItems[j]) })
			// When every candidate fits, retention cannot prune and therefore
			// does not re-mark the accuracy lineage as heuristic.
			allFit := len(candidates) <= limit
			want := make(map[string]joinOrderDPState, limit)
			if reserve && !allFit {
				for _, item := range wantItems {
					if !item.state.feedbackApplied {
						state := item.state; state.heuristic = true
						want[item.signature] = state
						break
					}
				}
			}
			for _, item := range wantItems {
				if len(want) >= limit { break }
				if _, exists := want[item.signature]; exists { continue }
				state := item.state
				if !allFit { state.heuristic = true }
				want[item.signature] = state
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("reserve=%v limit=%d: top-K frontier differs from sorted reference\ngot=%v\nwant=%v", reserve, limit, got, want)
			}
		}
	}
}


func retainJoinOrderDPFrontierSortedReference(
	candidates []joinOrderDPState,
	limit int,
	reserveBaseline bool,
) map[string]joinOrderDPState {
	type rankedState struct {
		state joinOrderDPState
		signature string
	}
	items := make([]rankedState, 0, len(candidates))
	for _, candidate := range candidates {
		items = append(items, rankedState{
			state: candidate,
			signature: joinOrderStateSignature(candidate),
		})
	}
	less := func(left, right rankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		if joinOrderLexicographicallyLess(left.state.order, right.state.order) {
			return true
		}
		if joinOrderLexicographicallyLess(right.state.order, left.state.order) {
			return false
		}
		return left.signature < right.signature
	}
	sort.Slice(items, func(i, j int) bool { return less(items[i], items[j]) })
	capacity := limit
	if capacity < 0 { capacity = 0 }
	if capacity > len(items) { capacity = len(items) }
	kept := make(map[string]joinOrderDPState, capacity)
	if limit <= 0 {
		return kept
	}
	if reserveBaseline {
		for _, item := range items {
			if !item.state.feedbackApplied {
				state := item.state
				state.heuristic = true
				kept[item.signature] = state
				break
			}
		}
	}
	for _, item := range items {
		if len(kept) >= limit {
			break
		}
		if _, exists := kept[item.signature]; exists {
			continue
		}
		state := item.state
		state.heuristic = true
		kept[item.signature] = state
	}
	return kept
}

func BenchmarkRetainJoinOrderDPFrontierSortedReference(b *testing.B) {
	for _, size := range []int{128, 512, 2048} {
		b.Run(fmt.Sprintf("candidates_%d", size), func(b *testing.B) {
			candidates := make([]joinOrderDPState, size)
			for i := range candidates {
				candidates[i] = joinOrderDPState{
					rows: uint64(i + 1),
					work: uint64((i * 37) % size),
					order: []int{i % 12, i / 12},
					distinct: map[string]uint64{"key": uint64(i + 1)},
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontierSortedReference(candidates, 128, false)
			}
		})
	}
}

func BenchmarkRetainJoinOrderDPFrontier(b *testing.B) {
	for _, size := range []int{128, 512, 2048} {
		b.Run(fmt.Sprintf("candidates_%d", size), func(b *testing.B) {
			candidates := make([]joinOrderDPState, size)
			for i := range candidates {
				candidates[i] = joinOrderDPState{
					rows: uint64(i+1), work: uint64((i*37)%size),
					order: []int{i%12, i/12},
					distinct: map[string]uint64{"key": uint64(i+1)},
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontier(candidates, 128, false)
			}
		})
	}
}


func TestRetainJoinOrderDPFrontierTopKDeduplicatesBeforeApplyingLimit(t *testing.T) {
	base := joinOrderDPState{
		rows: 10,
		work: 50,
		order: []int{4, 5},
		distinct: map[string]uint64{"key": 3},
	}
	duplicateBetter := base
	duplicateBetter.work = 1
	duplicateBetter.order = []int{0, 1}
	candidates := []joinOrderDPState{
		base,
		{rows: 20, work: 2, order: []int{1, 0}, distinct: map[string]uint64{"key": 4}},
		{rows: 30, work: 3, order: []int{2, 0}, distinct: map[string]uint64{"key": 5}},
		duplicateBetter, // Same signature, but a better representative appears later.
		{rows: 40, work: 4, order: []int{3, 0}, distinct: map[string]uint64{"key": 6}},
	}
	for _, reserve := range []bool{false, true} {
		for _, limit := range []int{1, 2, 3, 4} {
			got := retainJoinOrderDPFrontier(candidates, limit, reserve)

			type ranked struct {
				state joinOrderDPState
				signature string
			}
			items := make([]ranked, 0, len(candidates))
			for _, candidate := range candidates {
				items = append(items, ranked{state: candidate, signature: joinOrderStateSignature(candidate)})
			}
			less := func(a, b ranked) bool {
				if a.state.work != b.state.work {
					return a.state.work < b.state.work
				}
				if joinOrderLexicographicallyLess(a.state.order, b.state.order) {
					return true
				}
				if joinOrderLexicographicallyLess(b.state.order, a.state.order) {
					return false
				}
				return a.signature < b.signature
			}
			sort.Slice(items, func(i, j int) bool { return less(items[i], items[j]) })
			want := make(map[string]joinOrderDPState, limit)
			if reserve {
				for _, item := range items {
					if !item.state.feedbackApplied {
						state := item.state
						state.heuristic = true
						want[item.signature] = state
						break
					}
				}
			}
			for _, item := range items {
				if len(want) >= limit {
					break
				}
				if _, exists := want[item.signature]; exists {
					continue
				}
				state := item.state
				state.heuristic = true
				want[item.signature] = state
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("reserve=%v limit=%d: deduplicated Top-K differs from sorted reference\ngot=%v\nwant=%v", reserve, limit, got, want)
			}
		}
	}
}


func TestRetainJoinOrderDPFrontierMatchesSortedReferenceRandomized(t *testing.T) {
	rng := rand.New(rand.NewSource(1177))
	for iteration := 0; iteration < 300; iteration++ {
		candidateCount := 1 + rng.Intn(80)
		candidates := make([]joinOrderDPState, candidateCount)
		for i := range candidates {
			// Reuse a small statistical-state pool to deliberately create
			// duplicate signatures with different path costs and orders.
			stateID := rng.Intn(18)
			feedbackApplied := rng.Intn(2) == 1
			order := []int{stateID % 6, (stateID/2 + rng.Intn(6)) % 6}
			if order[0] == order[1] {
				order[1] = (order[1] + 1) % 6
			}
			candidates[i] = joinOrderDPState{
				rows: uint64(10 + stateID),
				work: uint64(rng.Intn(500)),
				feedbackApplied: feedbackApplied,
				order: order,
				distinct: map[string]uint64{"key": uint64(1 + stateID%5)},
				maxFrequency: map[string]uint64{"key": uint64(1 + stateID%3)},
				heuristic: rng.Intn(2) == 1,
			}
		}
		// Compute each signature once per candidate. Recomputing signatures
		// inside sort's O(n log n) comparator made this reference test dominate
		// the runtime package suite despite its small candidate sets.
		rankedCandidates := make([]frontierRankedStateForTest, len(candidates))
		for i, state := range candidates {
			rankedCandidates[i] = rankedStateForFrontierTest(state)
		}
		limits := []int{1, 2, 4, 8, candidateCount, candidateCount + 1}
		for _, limit := range limits {
			for _, reserve := range []bool{false, true} {
				got := retainJoinOrderDPFrontier(candidates, limit, reserve)
				ordered := append([]frontierRankedStateForTest(nil), rankedCandidates...)
				sort.Slice(ordered, func(i, j int) bool {
					return lessRankedStateForFrontierTest(ordered[i], ordered[j])
				})
				unique := make([]frontierRankedStateForTest, 0, len(ordered))
				seen := make(map[string]struct{}, len(ordered))
				for _, ranked := range ordered {
					if _, exists := seen[ranked.signature]; exists {
						continue
					}
					seen[ranked.signature] = struct{}{}
					unique = append(unique, ranked)
				}
				want := make(map[string]joinOrderDPState, limit)
				allFit := candidateCount <= limit
				if !allFit && reserve {
					for _, ranked := range unique {
						state := ranked.state
						if !state.feedbackApplied {
							// The signature keys the pre-retention state; marking
							// the accuracy lineage must not move the map key.
							state.heuristic = true
							want[ranked.signature] = state
							break
						}
					}
				}
				for _, ranked := range unique {
					if len(want) >= limit {
						break
					}
					if _, exists := want[ranked.signature]; exists {
						continue
					}
					state := ranked.state
					if !allFit {
						state.heuristic = true
					}
					want[ranked.signature] = state
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("iteration=%d limit=%d reserve=%v: randomized sorted-reference mismatch\ngot=%v\nwant=%v", iteration, limit, reserve, got, want)
				}
			}
		}
	}
}

type frontierRankedStateForTest struct {
	state joinOrderDPState
	signature string
}

func rankedStateForFrontierTest(state joinOrderDPState) frontierRankedStateForTest {
	return frontierRankedStateForTest{state: state, signature: joinOrderStateSignature(state)}
}

func lessRankedStateForFrontierTest(left, right frontierRankedStateForTest) bool {
	if left.state.work != right.state.work {
		return left.state.work < right.state.work
	}
	if joinOrderLexicographicallyLess(left.state.order, right.state.order) {
		return true
	}
	if joinOrderLexicographicallyLess(right.state.order, left.state.order) {
		return false
	}
	return left.signature < right.signature
}


func TestRetainJoinOrderDPFrontierRankedMatchesSignatureWrapper(t *testing.T) {
	candidates := []joinOrderDPState{
		{rows: 10, work: 50, order: []int{0, 1}, distinct: map[string]uint64{"k": 4}},
		{rows: 10, work: 40, order: []int{1, 0}, distinct: map[string]uint64{"k": 4}},
		{rows: 12, work: 30, order: []int{2, 0}, distinct: map[string]uint64{"k": 5}},
		{rows: 8, work: 60, order: []int{0, 2}, distinct: map[string]uint64{"k": 3}, feedbackApplied: true},
	}
	ranked := make([]joinOrderDPRankedState, 0, len(candidates))
	for _, candidate := range candidates {
		ranked = append(ranked, joinOrderDPRankedState{
			state: candidate,
			signature: joinOrderStateSignature(candidate),
		})
	}
	for _, reserveBaseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontierRanked(ranked, 2, reserveBaseline)
		want := retainJoinOrderDPFrontier(candidates, 2, reserveBaseline)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("ranked frontier differs from signature wrapper (reserveBaseline=%v): got=%v want=%v", reserveBaseline, got, want)
		}
	}
}

func TestJoinOrderDPFrontierBudgetCountsMatchCandidateSlice(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{
		"stage": {StageFingerprint: "stage", SampleCount: 10, WeightPercent: 80},
	}
	candidates := []joinOrderDPState{
		{feedbackApplied: true},
		{},
		{feedbackApplied: true},
		{},
		{},
	}
	matched := 0
	for _, candidate := range candidates {
		if candidate.feedbackApplied {
			matched++
		}
	}
	got := joinOrderDPFrontierBudgetForSubsetCounts(feedback, len(candidates), matched)
	want := joinOrderDPFrontierBudgetForSubset(feedback, candidates)
	if got != want {
		t.Fatalf("count-based budget=%d, slice-based budget=%d", got, want)
	}
}


func TestRetainJoinOrderDPFrontierAllCandidatesFit(t *testing.T) {
	candidates := []joinOrderDPState{
		{rows: 10, work: 50, order: []int{4, 5}, distinct: map[string]uint64{"key": 3}},
		{rows: 10, work: 1, order: []int{0, 1}, distinct: map[string]uint64{"key": 3}},
		{rows: 20, work: 2, order: []int{1, 0}, distinct: map[string]uint64{"key": 4}, feedbackApplied: true},
		{rows: 30, work: 3, order: []int{2, 0}, distinct: map[string]uint64{"key": 5}},
	}
	ranked := make([]joinOrderDPRankedState, 0, len(candidates))
	for _, candidate := range candidates {
		ranked = append(ranked, joinOrderDPRankedState{state: candidate, signature: joinOrderStateSignature(candidate)})
	}
	for _, reserveBaseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontierRanked(ranked, len(ranked), reserveBaseline)
		want := retainJoinOrderDPFrontier(candidates, len(candidates), reserveBaseline)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("all-fit frontier differs from compatibility path (reserveBaseline=%v): got=%v want=%v", reserveBaseline, got, want)
		}
	}
}

func BenchmarkRetainJoinOrderDPFrontierAllFit(b *testing.B) {
	for _, size := range []int{8, 16, 32, 64} {
		b.Run(fmt.Sprintf("candidates_%d", size), func(b *testing.B) {
			candidates := make([]joinOrderDPRankedState, size)
			for i := range candidates {
				state := joinOrderDPState{
					rows: uint64(i + 1), work: uint64((i * 17) % size),
					order: []int{i % 12, i / 12},
					distinct: map[string]uint64{"key": uint64(i + 1)},
				}
				candidates[i] = joinOrderDPRankedState{
					state: state, signature: joinOrderStateSignature(state),
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontierRanked(candidates, size, false)
			}
		})
	}
}

// TestJoinOrderDPFrontierBudgetMonotonicAcrossConfidenceAndCoverage checks
// the adaptive budget as a two-dimensional policy. Confidence must never
// reduce the budget; matched coverage moves the subset budget from the legacy
// value toward the confidence-derived global budget.
func TestJoinOrderDPFrontierBudgetMonotonicAcrossConfidenceAndCoverage(t *testing.T) {
	const candidateCount = 40
	for confidence := uint64(0); confidence <= 100; confidence += 5 {
		feedback := map[string]JoinOrderStageFeedback{
			"stage": {WeightPercent: uint64(confidence)},
		}
		globalBudget := joinOrderDPFrontierBudget(feedback)
		previousCoverageBudget := 128
		for matched := 0; matched <= candidateCount; matched++ {
			budget := joinOrderDPFrontierBudgetForSubsetCounts(
				feedback, candidateCount, matched,
			)
			if budget < 32 || budget > 256 {
				t.Fatalf("confidence=%d matched=%d budget=%d outside [32,256]",
					confidence, matched, budget)
			}
			if matched == 0 && budget != 128 {
				t.Fatalf("confidence=%d with no matched paths got budget=%d, want legacy 128",
					confidence, budget)
			}
			if globalBudget < 128 && budget > previousCoverageBudget {
				t.Fatalf("coverage moved budget away from low-confidence target: confidence=%d matched=%d budget=%d previous=%d",
					confidence, matched, budget, previousCoverageBudget)
			}
			if globalBudget > 128 && budget < previousCoverageBudget {
				t.Fatalf("coverage moved budget away from high-confidence target: confidence=%d matched=%d budget=%d previous=%d",
					confidence, matched, budget, previousCoverageBudget)
			}
			previousCoverageBudget = budget
		}
	}

	for matched := 1; matched <= candidateCount; matched++ {
		previous := 0
		for confidence := uint64(0); confidence <= 100; confidence += 5 {
			feedback := map[string]JoinOrderStageFeedback{
				"stage": {WeightPercent: uint64(confidence)},
			}
			budget := joinOrderDPFrontierBudgetForSubsetCounts(
				feedback, candidateCount, matched,
			)
			if budget < previous {
				t.Fatalf("confidence reduced budget at matched=%d confidence=%d: budget=%d previous=%d",
					matched, confidence, budget, previous)
			}
			previous = budget
		}
	}
}

// TestJoinOrderDPFrontierBudgetCoverageEndpoints verifies that subset coverage
// is normalized by each subset's own candidate count and reaches the global
// confidence target only when every candidate path is feedback-matched.
func TestJoinOrderDPFrontierBudgetCoverageEndpoints(t *testing.T) {
	for _, confidence := range []uint64{0, 1, 25, 50, 75, 99, 100} {
		feedback := map[string]JoinOrderStageFeedback{
			"stage": {WeightPercent: confidence},
		}
		wantGlobal := joinOrderDPFrontierBudget(feedback)
		for _, candidateCount := range []int{1, 2, 3, 7, 40, 257, 1024} {
			zero := joinOrderDPFrontierBudgetForSubsetCounts(feedback, candidateCount, 0)
			if zero != 128 {
				t.Fatalf("confidence=%d candidates=%d zero coverage budget=%d, want legacy 128",
					confidence, candidateCount, zero)
			}
			full := joinOrderDPFrontierBudgetForSubsetCounts(feedback, candidateCount, candidateCount)
			if full != wantGlobal {
				t.Fatalf("confidence=%d candidates=%d full coverage budget=%d, want global target %d",
					confidence, candidateCount, full, wantGlobal)
			}
			overfull := joinOrderDPFrontierBudgetForSubsetCounts(feedback, candidateCount, candidateCount+1)
			if overfull != wantGlobal {
				t.Fatalf("confidence=%d candidates=%d overfull coverage budget=%d, want clamped global target %d",
					confidence, candidateCount, overfull, wantGlobal)
			}
		}
	}
}


func TestJoinOrderFrontierBudgetExpandsForNearBoundaryConfidenceCandidate(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "cheap-a", state: joinOrderDPState{work: 1, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-b", state: joinOrderDPState{work: 10, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "better-confidence", state: joinOrderDPState{work: 10, confidenceLineage: 0, order: []int{2, 3}}},
		{signature: "other", state: joinOrderDPState{work: 11, confidenceLineage: 3, order: []int{3, 4}}},
	}
	if got := adjustJoinOrderFrontierBudgetByConfidence(candidates, 2); got != 3 {
		t.Fatalf("confidence-aware budget=%d, want 3", got)
	}
}

func TestJoinOrderFrontierBudgetDoesNotExpandForRemoteConfidenceCandidate(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "cheap-a", state: joinOrderDPState{work: 1, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-b", state: joinOrderDPState{work: 2, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "other", state: joinOrderDPState{work: 3, confidenceLineage: 3, order: []int{2, 3}}},
		{signature: "expensive-exact", state: joinOrderDPState{work: 100, confidenceLineage: 0, order: []int{3, 4}}},
	}
	if got := adjustJoinOrderFrontierBudgetByConfidence(candidates, 2); got != 2 {
		t.Fatalf("remote confidence candidate expanded budget to %d, want 2", got)
	}
}

func TestJoinOrderFrontierConfidenceBudgetIsPermutationInvariant(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "cheap-a", state: joinOrderDPState{work: 1, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-b", state: joinOrderDPState{work: 10, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "better-confidence", state: joinOrderDPState{work: 10, confidenceLineage: 0, order: []int{2, 3}}},
		{signature: "other", state: joinOrderDPState{work: 11, confidenceLineage: 3, order: []int{3, 4}}},
	}
	want := adjustJoinOrderFrontierBudgetByConfidence(candidates, 2)
	for shift := 1; shift < len(candidates); shift++ {
		permuted := append(append([]joinOrderDPRankedState(nil), candidates[shift:]...), candidates[:shift]...)
		if got := adjustJoinOrderFrontierBudgetByConfidence(permuted, 2); got != want {
			t.Fatalf("shift %d budget=%d, want %d", shift, got, want)
		}
	}
}

func TestJoinOrderFrontierConfidenceBudgetHonorsCapacityAndInvalidBudget(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "a", state: joinOrderDPState{work: 1, confidenceLineage: 3}},
		{signature: "b", state: joinOrderDPState{work: 1, confidenceLineage: 3}},
		{signature: "c", state: joinOrderDPState{work: 1, confidenceLineage: 0}},
	}
	if got := adjustJoinOrderFrontierBudgetByConfidence(candidates, 0); got != 0 {
		t.Fatalf("zero budget changed to %d", got)
	}
	if got := adjustJoinOrderFrontierBudgetByConfidence(candidates, 2); got > len(candidates) {
		t.Fatalf("adjusted budget=%d exceeds candidate count=%d", got, len(candidates))
	}
}
