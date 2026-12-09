package runtime

import (
	"fmt"
	"math/big"
	"math/rand"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)


func referenceJoinOrderRelationOrder(left, right []int) int {
	for i := 0; i < len(left) && i < len(right); i++ {
		if left[i] < right[i] { return -1 }
		if left[i] > right[i] { return 1 }
	}
	if len(left) < len(right) { return -1 }
	if len(left) > len(right) { return 1 }
	return 0
}

func TestJoinOrderStateSignatureStableAcrossRandomizedMapInsertionOrders(t *testing.T) {
	rng := rand.New(rand.NewSource(1190))
	keys := make([]string, 24)
	for i := range keys {
		keys[i] = fmt.Sprintf("key|%02d:\\x1f", i)
	}
	values := make([]string, 17)
	for i := range values {
		values[i] = fmt.Sprintf("value;=%02d/\\x00", i)
	}

	want := joinOrderDPState{
		rows: 987654,
		feedbackApplied: true,
		distinct: make(map[string]uint64, len(keys)),
		maxFrequency: make(map[string]uint64, len(keys)),
		valueFrequency: make(map[string]map[string]uint64, len(keys)),
	}
	for i, key := range keys {
		want.distinct[key] = uint64(i*13 + 1)
		want.maxFrequency[key] = uint64(i*7 + 2)
		buckets := make(map[string]uint64, len(values))
		for j, value := range values {
			buckets[value] = uint64((i+1)*(j+3))
		}
		want.valueFrequency[key] = buckets
	}
	wantSignature := joinOrderStateSignature(want)
	workspace := new(joinOrderSignatureWorkspace)

	for iteration := 0; iteration < 100; iteration++ {
		keyOrder := append([]string(nil), keys...)
		valueOrder := append([]string(nil), values...)
		rng.Shuffle(len(keyOrder), func(i, j int) { keyOrder[i], keyOrder[j] = keyOrder[j], keyOrder[i] })
		rng.Shuffle(len(valueOrder), func(i, j int) { valueOrder[i], valueOrder[j] = valueOrder[j], valueOrder[i] })

		got := joinOrderDPState{
			rows: want.rows,
			feedbackApplied: want.feedbackApplied,
			distinct: make(map[string]uint64, len(keys)),
			maxFrequency: make(map[string]uint64, len(keys)),
			valueFrequency: make(map[string]map[string]uint64, len(keys)),
		}
		for _, key := range keyOrder {
			got.distinct[key] = want.distinct[key]
			got.maxFrequency[key] = want.maxFrequency[key]
			buckets := make(map[string]uint64, len(values))
			for _, value := range valueOrder {
				buckets[value] = want.valueFrequency[key][value]
			}
			got.valueFrequency[key] = buckets
		}
		if signature := workspace.signature(got); signature != wantSignature {
			t.Fatalf("iteration %d: reusable workspace signature changed with map insertion order", iteration)
		}
	}
}

func TestJoinOrderStateSignatureEncodingCompatibility(t *testing.T) {
	state := joinOrderDPState{
		rows: 42,
		feedbackApplied: true,
		distinct: map[string]uint64{"k": 3},
		maxFrequency: map[string]uint64{"k": 4},
		valueFrequency: map[string]map[string]uint64{"k": {"x": 2, "yy": 5}},
	}
	const want = "42|F1|1|H0|1:k=3/4;V1:k=1:x=2;2:yy=5;"
	if got := joinOrderStateSignature(state); got != want {
		t.Fatalf("signature encoding changed: got %q want %q", got, want)
	}
}

func TestJoinOrderStateSignatureSharedKeySortPreservesSectionEncoding(t *testing.T) {
	state := joinOrderDPState{
		rows: 17,
		distinct: map[string]uint64{"z-distinct": 3, "a-distinct": 5, "m-distinct": 7},
		maxFrequency: map[string]uint64{
			"z-distinct": 11,
			"a-distinct": 13,
			"m-distinct": 17,
			"b-orphan": 19,
			"y-orphan": 23,
			"ignored-zero-orphan": 0,
		},
	}
	const want = "17|F0|H0|C0|E0|V0|10:a-distinct=5/13;10:m-distinct=7/17;10:z-distinct=3/11;O2|8:b-orphan=19;8:y-orphan=23;"
	if got := joinOrderStateSignature(state); got != want {
		t.Fatalf("shared key sort changed signature encoding:\n got %q\nwant %q", got, want)
	}
	workspace := new(joinOrderSignatureWorkspace)
	for i := 0; i < 20; i++ {
		if got := workspace.signature(state); got != want {
			t.Fatalf("workspace iteration %d changed signature: got %q want %q", i, got, want)
		}
	}
}

func BenchmarkJoinOrderStateSignatureOrphanFrequencyKeys(b *testing.B) {
	for _, orphanCount := range []int{0, 4, 16, 64} {
		b.Run(fmt.Sprintf("orphans_%02d", orphanCount), func(b *testing.B) {
			state := joinOrderDPState{
				rows: 100000,
				distinct: make(map[string]uint64, 8),
				maxFrequency: make(map[string]uint64, 8+orphanCount),
			}
			for i := 0; i < 8; i++ {
				key := fmt.Sprintf("distinct-%02d", i)
				state.distinct[key] = uint64(i + 1)
				state.maxFrequency[key] = uint64(i + 10)
			}
			for i := 0; i < orphanCount; i++ {
				state.maxFrequency[fmt.Sprintf("orphan-%02d", i)] = uint64(i + 20)
			}
			workspace := new(joinOrderSignatureWorkspace)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = workspace.signature(state)
			}
		})
	}
}




func TestCompareJoinOrderSkewRatioMatchesBigIntOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1539))
	values := []uint64{0, 1, 2, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	for i := 0; i < 20000; i++ {
		var leftFrequency, leftNDV, leftRows uint64
		var rightFrequency, rightNDV, rightRows uint64
		if i < len(values)*len(values) {
			leftFrequency = values[i%len(values)]
			leftNDV = values[(i/len(values))%len(values)]
			leftRows = values[(i/3)%len(values)]
			rightFrequency = values[(i/5)%len(values)]
			rightNDV = values[(i/7)%len(values)]
			rightRows = values[(i/11)%len(values)]
		} else {
			leftFrequency, leftNDV, leftRows = rng.Uint64(), rng.Uint64(), rng.Uint64()
			rightFrequency, rightNDV, rightRows = rng.Uint64(), rng.Uint64(), rng.Uint64()
		}
		left := new(big.Int).SetUint64(leftFrequency)
		left.Mul(left, new(big.Int).SetUint64(leftNDV))
		left.Mul(left, new(big.Int).SetUint64(rightRows))
		right := new(big.Int).SetUint64(rightFrequency)
		right.Mul(right, new(big.Int).SetUint64(rightNDV))
		right.Mul(right, new(big.Int).SetUint64(leftRows))
		want := left.Cmp(right)
		got := compareJoinOrderSkewRatio(
			leftFrequency, leftNDV, leftRows,
			rightFrequency, rightNDV, rightRows,
		)
		if got != want {
			t.Fatalf("case %d compare(%d*%d*%d, %d*%d*%d) = %d, want %d",
				i, leftFrequency, leftNDV, rightRows,
				rightFrequency, rightNDV, leftRows, got, want)
		}
	}
}



func TestCompareJoinOrderSkewRatioExhaustiveBoundaryProducts(t *testing.T) {
	values := []uint64{0, 1, 2, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	type triple struct { frequency, ndv, rows uint64 }
	products := make([]triple, 0, len(values)*len(values)*len(values))
	for _, frequency := range values {
		for _, ndv := range values {
			for _, rows := range values {
				products = append(products, triple{frequency, ndv, rows})
			}
		}
	}
	bigProduct := func(value triple) *big.Int {
		product := new(big.Int).SetUint64(value.frequency)
		product.Mul(product, new(big.Int).SetUint64(value.ndv))
		return product.Mul(product, new(big.Int).SetUint64(value.rows))
	}
	for i, left := range products {
		leftProduct := bigProduct(left)
		for j, right := range products {
			// The comparator cross-multiplies leftFrequency*leftNDV*rightRows
			// against rightFrequency*rightNDV*leftRows.
			lhs := bigProduct(triple{left.frequency, left.ndv, right.rows})
			rhs := bigProduct(triple{right.frequency, right.ndv, left.rows})
			want := lhs.Cmp(rhs)
			got := compareJoinOrderSkewRatio(
				left.frequency, left.ndv, left.rows,
				right.frequency, right.ndv, right.rows,
			)
			if got != want {
				t.Fatalf("pair (%d,%d): compare(%+v,%+v) = %d, want %d (left product %s)",
					i, j, left, right, got, want, leftProduct.String())
			}
			if reverse := compareJoinOrderSkewRatio(
				right.frequency, right.ndv, right.rows,
				left.frequency, left.ndv, left.rows,
			); reverse != -got {
				t.Fatalf("pair (%d,%d): comparator is not antisymmetric: forward=%d reverse=%d", i, j, got, reverse)
			}
		}
	}
}


func TestMultiplyJoinOrderSkewProductMatchesBigIntOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1540))
	values := []uint64{0, 1, 2, 1<<32 - 1, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	check := func(a, b, c uint64) {
		t.Helper()
		high, middle, low := multiplyJoinOrderSkewProduct(a, b, c)
		got := new(big.Int).SetUint64(high)
		got.Lsh(got, 64)
		got.Or(got, new(big.Int).SetUint64(middle))
		got.Lsh(got, 64)
		got.Or(got, new(big.Int).SetUint64(low))
		want := new(big.Int).SetUint64(a)
		want.Mul(want, new(big.Int).SetUint64(b))
		want.Mul(want, new(big.Int).SetUint64(c))
		if got.Cmp(want) != 0 {
			t.Fatalf("multiply(%d, %d, %d) = %x:%x:%x, want %x",
				a, b, c, high, middle, low, want)
		}
	}
	for _, a := range values {
		for _, b := range values {
			for _, c := range values {
				check(a, b, c)
			}
		}
	}
	for i := 0; i < 20000; i++ {
		check(rng.Uint64(), rng.Uint64(), rng.Uint64())
	}
}


func BenchmarkJoinOrderSkewRatioComparison(b *testing.B) {
	const (
		leftFrequency = uint64(0xfedcba9876543210)
		leftNDV = uint64(0xabcdef0123456789)
		leftRows = uint64(0xfffffffffffffff1)
		rightFrequency = uint64(0x123456789abcdef0)
		rightNDV = uint64(0xfedcba9876543211)
		rightRows = uint64(0xffffffffffffffe3)
	)
	b.Run("fixed_192_bit", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			benchmarkJoinSkewComparisonSink = compareJoinOrderSkewRatio(
				leftFrequency, leftNDV, leftRows,
				rightFrequency, rightNDV, rightRows,
			)
		}
	})
	b.Run("big_int_oracle", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			left := new(big.Int).SetUint64(leftFrequency)
			left.Mul(left, new(big.Int).SetUint64(leftNDV))
			left.Mul(left, new(big.Int).SetUint64(rightRows))
			right := new(big.Int).SetUint64(rightFrequency)
			right.Mul(right, new(big.Int).SetUint64(rightNDV))
			right.Mul(right, new(big.Int).SetUint64(leftRows))
			benchmarkJoinSkewComparisonSink = left.Cmp(right)
		}
	})
}

var benchmarkJoinSkewComparisonSink int

func TestJoinFrontierCombinedReservationScanMatchesRankedSource(t *testing.T) {
	const count = 160
	states := make([]joinOrderDPState, count)
	ranked := make([]joinOrderDPRankedState, count)
	for i := range states {
		feedback := i%4 != 0
		keyA := fmt.Sprintf("key-%02d", i%7)
		keyB := fmt.Sprintf("key-%02d", (i*3+2)%9)
		states[i] = joinOrderDPState{
			rows: uint64(500 + (i*97)%1300),
			work: uint64((i*7919)%17000),
			order: []int{i % 11, (i*5 + 3) % 11, (i*7 + 1) % 11},
			distinct: map[string]uint64{
				keyA: uint64(1 + (i*13)%97),
				keyB: uint64(1 + (i*19)%113),
			},
			maxFrequency: map[string]uint64{
				keyA: uint64(1 + (i*17)%61),
				keyB: uint64(1 + (i*23)%73),
			},
			feedbackApplied: feedback,
			confidenceLineage: uint16((i*37)%1024),
		}
		ranked[i] = joinOrderDPRankedState{
			state: states[i],
			signature: joinOrderStateSignature(states[i]),
		}
	}
	const limit = 32
	generated := joinOrderFrontierCandidateSource{
		states: states,
		workspace: new(joinOrderSignatureWorkspace),
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		generated, limit, true, nil)
	if generated.signatureCache != nil {
		t.Fatalf("generated reservation path allocated a full signature cache for %d candidates", len(states))
	}
	want := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: ranked}, limit, true, nil)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("generated source differs from ranked source: got %d states, want %d", len(got), len(want))
	}
}

func TestJoinOrderFrontierEvictionHeapMatchesSortedReference(t *testing.T) {
	const count = 513
	states := make(map[string]joinOrderDPState, count)
	want := make([]joinOrderDPRankedState, 0, count)
	for i := 0; i < count; i++ {
		signature := fmt.Sprintf("sig-%04d", i)
		state := joinOrderDPState{
			work: uint64((i * 7919) % 997),
			feedbackApplied: i%7 != 0,
		}
		states[signature] = state
		if state.feedbackApplied {
			want = append(want, joinOrderDPRankedState{state: state, signature: signature})
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}
	sort.Slice(want, func(i, j int) bool {
		return less(want[j], want[i])
	})
	heap := newJoinOrderFrontierEvictionHeap(states, true, less)
	for i, expected := range want {
		got, ok := heap.popWorst()
		if !ok {
			t.Fatalf("pop %d unexpectedly found an empty heap", i)
		}
		if got.signature != expected.signature || got.state.work != expected.state.work {
			t.Fatalf("pop %d = (%s,%d), want (%s,%d)",
				i, got.signature, got.state.work, expected.signature, expected.state.work)
		}
		if _, exists := heap.index[got.signature]; exists {
			t.Fatalf("popped signature %q remains indexed", got.signature)
		}
	}
	if _, ok := heap.popWorst(); ok {
		t.Fatal("pop from empty heap succeeded")
	}
}

func TestJoinOrderFrontierEvictionHeapRemovesProtectedCandidates(t *testing.T) {
	states := map[string]joinOrderDPState{
		"a": {work: 1, feedbackApplied: true},
		"b": {work: 9, feedbackApplied: true},
		"c": {work: 5, feedbackApplied: true},
		"baseline": {work: 100, feedbackApplied: false},
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}
	heap := newJoinOrderFrontierEvictionHeap(states, true, less)
	if !heap.remove("a") {
		t.Fatal("removing a non-root indexed candidate failed")
	}
	if heap.remove("a") {
		t.Fatal("removing the same candidate twice succeeded")
	}
	if _, exists := heap.index["baseline"]; exists {
		t.Fatal("baseline state entered the eviction heap")
	}
	got, ok := heap.popWorst()
	if !ok || got.signature != "b" {
		t.Fatalf("worst remaining candidate = (%q,%v), want b", got.signature, ok)
	}
	if len(heap.index) != len(heap.items) {
		t.Fatalf("heap index size = %d, item count = %d", len(heap.index), len(heap.items))
	}
}

func TestJoinOrderFrontierEvictionHeapRandomRemovalsMatchLinearReference(t *testing.T) {
	const count = 257
	states := make(map[string]joinOrderDPState, count)
	remaining := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		signature := fmt.Sprintf("random-%04d", i)
		state := joinOrderDPState{work: uint64((i*104729)%4093), feedbackApplied: true}
		states[signature] = state
		remaining[signature] = state
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}
	heap := newJoinOrderFrontierEvictionHeap(states, false, less)
	permutation := rand.New(rand.NewSource(1546)).Perm(count)
	for _, index := range permutation[:count/3] {
		signature := fmt.Sprintf("random-%04d", index)
		if !heap.remove(signature) {
			t.Fatalf("failed to remove %q", signature)
		}
		delete(remaining, signature)
	}
	for len(remaining) > 0 {
		var expected joinOrderDPRankedState
		hasExpected := false
		for signature, state := range remaining {
			item := joinOrderDPRankedState{state: state, signature: signature}
			if !hasExpected || less(expected, item) {
				expected, hasExpected = item, true
			}
		}
		got, ok := heap.popWorst()
		if !ok || got.signature != expected.signature {
			t.Fatalf("heap pop = (%q,%v), linear reference = %q", got.signature, ok, expected.signature)
		}
		delete(remaining, expected.signature)
	}
	if len(heap.index) != 0 || len(heap.items) != 0 {
		t.Fatalf("heap not empty after removals: index=%d items=%d", len(heap.index), len(heap.items))
	}
}

func TestJoinOrderFrontierReservationHeapMatchesLinearSemantics(t *testing.T) {
	const count = 96
	states := make(map[string]joinOrderDPState, count)
	for i := 0; i < count; i++ {
		states[fmt.Sprintf("state-%03d", i)] = joinOrderDPState{
			work: uint64((i * 3571) % 1009), feedbackApplied: i%9 != 0,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}
	heapKept := make(map[string]joinOrderDPState, len(states)+count)
	linearKept := make(map[string]joinOrderDPState, len(states)+count)
	for key, state := range states {
		heapKept[key], linearKept[key] = state, state
	}
	heap := newJoinOrderFrontierEvictionHeap(heapKept, true, less)
	linearProtected := make(map[string]struct{})
	rng := rand.New(rand.NewSource(1547))
	for step := 0; step < count; step++ {
		var candidate joinOrderDPRankedState
		if step%4 == 0 {
			candidate = joinOrderDPRankedState{
				signature: fmt.Sprintf("new-%03d", step),
				state: joinOrderDPState{work: uint64(rng.Intn(2000)), feedbackApplied: true},
			}
		} else {
			keys := make([]string, 0, len(linearKept))
			for key := range linearKept {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			key := keys[rng.Intn(len(keys))]
			candidate = joinOrderDPRankedState{signature: key, state: linearKept[key]}
		}
		if _, exists := heapKept[candidate.signature]; exists {
			heap.remove(candidate.signature)
		} else {
			if worst, ok := heap.popWorst(); ok {
				delete(heapKept, worst.signature)
				candidate.state.heuristic = true
				heapKept[candidate.signature] = candidate.state
			}
		}
		if _, exists := linearKept[candidate.signature]; exists {
			linearProtected[candidate.signature] = struct{}{}
		} else {
			var worst joinOrderDPRankedState
			worstSignature := ""
			hasWorst := false
			for key, state := range linearKept {
				if _, isProtected := linearProtected[key]; isProtected || !state.feedbackApplied {
					continue
				}
				item := joinOrderDPRankedState{signature: key, state: state}
				if !hasWorst || less(worst, item) {
					worst, worstSignature, hasWorst = item, key, true
				}
			}
			if hasWorst {
				delete(linearKept, worstSignature)
				candidate.state.heuristic = true
				linearKept[candidate.signature] = candidate.state
				linearProtected[candidate.signature] = struct{}{}
			}
		}
		if !reflect.DeepEqual(heapKept, linearKept) {
			t.Fatalf("reservation step %d diverged: heap=%d states, linear=%d states", step, len(heapKept), len(linearKept))
		}
	}
}

func BenchmarkJoinOrderFrontierEvictionStrategies(b *testing.B) {
	for _, count := range []int{16, 64, 256} {
		for _, baselinePercent := range []int{0, 50, 90} {
			states := make(map[string]joinOrderDPState, count)
			eligible := 0
			for i := 0; i < count; i++ {
				feedbackApplied := i*100/count >= baselinePercent
				if feedbackApplied {
					eligible++
				}
				states[fmt.Sprintf("state-%04d", i)] = joinOrderDPState{
					work: uint64((i * 7919) % 100003), feedbackApplied: feedbackApplied,
				}
			}
			less := func(left, right joinOrderDPRankedState) bool {
				if left.state.work != right.state.work {
					return left.state.work < right.state.work
				}
				return left.signature < right.signature
			}
			for _, evictionCount := range []int{1, 8, 32} {
				name := fmt.Sprintf("frontier_%d/baseline_%d/evictions_%d", count, baselinePercent, evictionCount)
				b.Run("linear/"+name, func(b *testing.B) {
					b.ReportAllocs()
					for n := 0; n < b.N; n++ {
						remaining := make(map[string]joinOrderDPState, len(states))
						for key, state := range states {
							remaining[key] = state
						}
						for evictions := 0; evictions < evictionCount && evictions < eligible; evictions++ {
							var worst joinOrderDPRankedState
							worstKey := ""
							hasWorst := false
							for key, state := range remaining {
								if !state.feedbackApplied {
									continue
								}
								item := joinOrderDPRankedState{signature: key, state: state}
								if !hasWorst || less(worst, item) {
									worst, worstKey, hasWorst = item, key, true
								}
							}
							if hasWorst {
								delete(remaining, worstKey)
							}
						}
					}
				})
				b.Run("heap/"+name, func(b *testing.B) {
					b.ReportAllocs()
					for n := 0; n < b.N; n++ {
						heap := newJoinOrderFrontierEvictionHeap(states, true, less)
						for evictions := 0; evictions < evictionCount && evictions < eligible; evictions++ {
							heap.popWorst()
						}
					}
				})
			}
		}
	}
}

func TestJoinFrontierReservationScratchReuseMatchesRankedSources(t *testing.T) {
	const count = 256
	for _, keyCount := range []int{4, count} {
		for _, limit := range []int{16, 48} {
			t.Run(fmt.Sprintf("keys_%d/limit_%d", keyCount, limit), func(t *testing.T) {
				states := make([]joinOrderDPState, count)
				ranked := make([]joinOrderDPRankedState, count)
				for i := range states {
					key := fmt.Sprintf("key-%03d", i%keyCount)
					states[i] = joinOrderDPState{
						rows: uint64(1000 + (i*43)%90000),
						work: uint64((i*7919)%500000),
						order: []int{i % 19, (i*7 + 2) % 19, (i*11 + 5) % 19},
						distinct: map[string]uint64{key: uint64(1 + (i*17)%997)},
						maxFrequency: map[string]uint64{key: uint64(1 + (i*29)%401)},
						feedbackApplied: i%6 != 0,
						confidenceLineage: uint16((i*31)%2048),
					}
					ranked[i] = joinOrderDPRankedState{
						state: states[i],
						signature: joinOrderStateSignature(states[i]),
					}
				}
				generated := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
				}
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					generated, limit, true, nil)
				if generated.signatureCache != nil {
					t.Fatalf("generated source allocated a full signature cache for %d candidates", count)
				}
				want := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: ranked}, limit, true, nil)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("generated and ranked reservation results differ: got %d states, want %d", len(got), len(want))
				}
			})
		}
	}
}

func BenchmarkJoinFrontierCombinedReservationScan(b *testing.B) {
	for _, count := range []int{512, 1024, 4096} {
		for _, keyCount := range []int{8, count} {
			for _, limit := range []int{16, 96} {
				name := fmt.Sprintf("candidates_%d/keys_%d/limit_%d", count, keyCount, limit)
				b.Run(name, func(b *testing.B) {
				states := make([]joinOrderDPState, count)
				for i := range states {
					keyA := fmt.Sprintf("key-%04d", i%keyCount)
					keyB := fmt.Sprintf("key-%04d", (i*7+3)%keyCount)
					states[i] = joinOrderDPState{
						rows: uint64(1000 + (i*97)%100000),
						work: uint64((i*7919)%1000000),
						order: []int{i % 16, (i*5 + 3) % 16, (i*7 + 1) % 16},
						distinct: map[string]uint64{
							keyA: uint64(1 + (i*13)%997),
							keyB: uint64(1 + (i*19)%991),
						},
						maxFrequency: map[string]uint64{
							keyA: uint64(1 + (i*17)%401),
							keyB: uint64(1 + (i*23)%409),
						},
						feedbackApplied: i%5 != 0,
						confidenceLineage: uint16((i*37)%1024),
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					source := joinOrderFrontierCandidateSource{
						states: states,
						workspace: new(joinOrderSignatureWorkspace),
					}
					_ = retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, limit, true, nil)
				}
				})
			}
		}
	}
}

func TestJoinOrderFrontierCandidateSourceCachesGeneratedSignatures(t *testing.T) {
	states := []joinOrderDPState{
		{rows: 10, distinct: map[string]uint64{"b": 2, "a": 3}},
		{rows: 20, distinct: map[string]uint64{"z": 5}, maxFrequency: map[string]uint64{"orphan": 7}},
		{rows: 30, valueFrequency: map[string]map[string]uint64{"k": {"x": 2, "y": 4}}},
	}
	workspace := new(joinOrderSignatureWorkspace)
	source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
	source.prepareSignatureCache()
	if len(source.signatureCache) != len(states) {
		t.Fatalf("signature cache length = %d, want %d", len(source.signatureCache), len(states))
	}
	want := make([]string, len(states))
	for i, state := range states {
		want[i] = joinOrderStateSignature(state)
		first := source.at(i)
		if first.signature != want[i] {
			t.Fatalf("candidate %d first signature = %q, want %q", i, first.signature, want[i])
		}
		cached := source.signatureCache[i]
		if cached != want[i] {
			t.Fatalf("candidate %d cache = %q, want %q", i, cached, want[i])
		}
		// Reusing the workspace for unrelated signatures must not mutate
		// strings already stored as frontier map keys.
		_ = workspace.signature(joinOrderDPState{
			rows: uint64(1000 + i),
			distinct: map[string]uint64{"unrelated": uint64(i + 1)},
			maxFrequency: map[string]uint64{"orphan-unrelated": uint64(i + 2)},
		})
		for repeat := 0; repeat < 5; repeat++ {
			got := source.at(i)
			if got.signature != want[i] {
				t.Fatalf("candidate %d repeat %d signature = %q, want %q", i, repeat, got.signature, want[i])
			}
			if source.signatureCache[i] != want[i] {
				t.Fatalf("candidate %d repeat %d mutated cached signature", i, repeat)
			}
		}
	}
}

var benchmarkJoinFrontierCandidateSink joinOrderDPRankedState

func BenchmarkJoinOrderFrontierCandidateSignatureReuse(b *testing.B) {
	states := make([]joinOrderDPState, 128)
	for i := range states {
		states[i] = joinOrderDPState{
			rows: uint64(1000 + i),
			work: uint64(i * 3),
			distinct: map[string]uint64{"account": uint64(i + 10), "region": uint64(i + 20)},
			maxFrequency: map[string]uint64{"account": uint64(i + 30), "region": uint64(i + 40), "future": uint64(i + 50)},
			valueFrequency: map[string]map[string]uint64{"account": {"hot": uint64(i + 1), "cold": uint64(i + 2)}},
		}
	}
	b.Run("rebuild_each_pass", func(b *testing.B) {
		workspace := new(joinOrderSignatureWorkspace)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for pass := 0; pass < 4; pass++ {
				for _, state := range states {
					benchmarkJoinFrontierCandidateSink = joinOrderDPRankedState{
						state: state,
						signature: workspace.signature(state),
					}
				}
			}
		}
	})
	b.Run("cache_across_passes", func(b *testing.B) {
		source := joinOrderFrontierCandidateSource{
			states: states,
			workspace: new(joinOrderSignatureWorkspace),
		}
		source.prepareSignatureCache()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for pass := 0; pass < 4; pass++ {
				for index := range states {
					benchmarkJoinFrontierCandidateSink = source.at(index)
				}
			}
		}
	})
}

func TestWriteJoinOrderSignatureUint(t *testing.T) {
	values := []uint64{0, 1, 9, 10, 99, 100, 18446744073709551615}
	for _, value := range values {
		var builder strings.Builder
		writeJoinOrderSignatureUint(&builder, value)
		if got, want := builder.String(), strconv.FormatUint(value, 10); got != want {
			t.Errorf("writeJoinOrderSignatureUint(%d) = %q, want %q", value, got, want)
		}
	}
}

func TestJoinOrderSignatureWorkspaceReuseIsDeterministic(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	states := []joinOrderDPState{
		{rows: 100, distinct: map[string]uint64{"b": 2, "a": 1}, maxFrequency: map[string]uint64{"b": 4, "a": 3}},
		{rows: 200, distinct: map[string]uint64{"z": 9}, maxFrequency: map[string]uint64{"z": 10},
			valueFrequency: map[string]map[string]uint64{"z": {"y": 3, "x": 7}}},
		{rows: 300, valueFrequency: map[string]map[string]uint64{"q": {"only": 12}}},
	}
	for index, state := range states {
		want := joinOrderStateSignature(state)
		for repeat := 0; repeat < 4; repeat++ {
			if got := workspace.signature(state); got != want {
				t.Fatalf("state %d repeat %d: workspace signature differs: got %q want %q", index, repeat, got, want)
			}
		}
	}
}

func TestJoinOrderSignatureWorkspaceSkipsScratchForSingletonBuckets(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	singletons := joinOrderDPState{
		rows: 3,
		valueFrequency: map[string]map[string]uint64{
			"a": {"only-a": 1},
			"b": {"only-b": 2},
			"c": {"only-c": 3},
		},
	}
	want := joinOrderStateSignature(singletons)
	if got := workspace.signature(singletons); got != want {
		t.Fatalf("singleton signature differs: got %q want %q", got, want)
	}
	if cap(workspace.values) != 0 {
		t.Fatalf("singleton-only distributions allocated sorting scratch: len=%d cap=%d", len(workspace.values), cap(workspace.values))
	}

	multiple := joinOrderDPState{
		rows: 6,
		valueFrequency: map[string]map[string]uint64{
			"a": {"x": 1, "y": 2, "z": 3},
		},
	}
	if got, want := workspace.signature(multiple), joinOrderStateSignature(multiple); got != want {
		t.Fatalf("multi-value signature differs: got %q want %q", got, want)
	}
	if cap(workspace.values) < 3 {
		t.Fatalf("multi-value distribution did not provision sorting scratch: cap=%d", cap(workspace.values))
	}
}

func TestJoinOrderSignatureWorkspaceClearsRetainedStringReferences(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	large := joinOrderDPState{
		distinct: map[string]uint64{"distinct-key-a": 1, "distinct-key-b": 2, "distinct-key-c": 3},
		maxFrequency: map[string]uint64{"orphan-frequency-a": 4, "orphan-frequency-b": 5},
		valueFrequency: map[string]map[string]uint64{
			"distribution-a": {"value-a1": 1, "value-a2": 2, "value-a3": 3},
			"distribution-b": {"value-b1": 4, "value-b2": 5},
		},
	}
	_ = workspace.signature(large)
	if cap(workspace.keys) == 0 || cap(workspace.valueKeys) == 0 || cap(workspace.values) == 0 {
		t.Fatal("large signature did not populate all expected scratch buffers")
	}

	small := joinOrderDPState{
		distinct: map[string]uint64{"small-key": 1},
		valueFrequency: map[string]map[string]uint64{"small-distribution": {"only": 1}},
	}
	_ = workspace.signature(small)

	assertCleared := func(name string, values []string) {
		t.Helper()
		if len(values) != 0 {
			t.Fatalf("%s scratch should be retained at zero length, got %d", name, len(values))
		}
	}
	assertBackingCleared := func(name string, values []string) {
		t.Helper()
		for i, value := range values {
			if value != "" {
				t.Fatalf("%s backing slot %d retains %q", name, i, value)
			}
		}
	}
	assertCleared("keys", workspace.keys)
	assertCleared("valueKeys", workspace.valueKeys)
	assertCleared("values", workspace.values)
	assertBackingCleared("keys", workspace.keys[:cap(workspace.keys)])
	assertBackingCleared("valueKeys", workspace.valueKeys[:cap(workspace.valueKeys)])
	assertBackingCleared("values", workspace.values[:cap(workspace.values)])
}

func TestJoinOrderSignatureWorkspaceClearsOnlyUsedPrefixesAndPreservesTailInvariant(t *testing.T) {
	workspace := &joinOrderSignatureWorkspace{
		keys: make([]string, 0, 64),
		valueKeys: make([]string, 0, 64),
		values: make([]string, 0, 64),
	}
	state := joinOrderDPState{
		rows: 12,
		distinct: map[string]uint64{"k1": 1, "k2": 2},
		valueFrequency: map[string]map[string]uint64{
			"distribution-large": {"v1": 1, "v2": 2, "v3": 3, "v4": 4},
			"distribution-small": {"only": 5},
		},
	}
	want := joinOrderStateSignature(state)
	if got := workspace.signature(state); got != want {
		t.Fatalf("signature differs: got %q want %q", got, want)
	}
	for name, values := range map[string][]string{
		"keys": workspace.keys[:cap(workspace.keys)],
		"valueKeys": workspace.valueKeys[:cap(workspace.valueKeys)],
		"values": workspace.values[:cap(workspace.values)],
	} {
		for index, value := range values {
			if value != "" {
				t.Fatalf("%s backing slot %d retains %q", name, index, value)
			}
		}
	}
	if cap(workspace.keys) != 64 || cap(workspace.valueKeys) != 64 || cap(workspace.values) != 64 {
		t.Fatalf("cleanup unexpectedly discarded reusable capacity: keys=%d valueKeys=%d values=%d",
			cap(workspace.keys), cap(workspace.valueKeys), cap(workspace.values))
	}
}

func TestJoinOrderStateSignatureTreatsNilAndEmptyMapsEqually(t *testing.T) {
	nilMaps := joinOrderDPState{rows: 42}
	emptyMaps := joinOrderDPState{
		rows: 42,
		distinct: make(map[string]uint64),
		maxFrequency: make(map[string]uint64),
		valueFrequency: make(map[string]map[string]uint64),
	}
	if got, want := joinOrderStateSignature(nilMaps), joinOrderStateSignature(emptyMaps); got != want {
		t.Fatalf("nil and empty statistics maps changed signature: nil=%q empty=%q", got, want)
	}
}

func BenchmarkJoinOrderStateSignatureShape(b *testing.B) {
	shapes := []struct {
		name string
		keys int
		values int
	}{
		{name: "single_key_no_distribution", keys: 1},
		{name: "single_key_single_value", keys: 1, values: 1},
		{name: "single_key_many_values", keys: 1, values: 16},
		{name: "many_keys_single_values", keys: 8, values: 1},
		{name: "many_keys_many_values", keys: 8, values: 16},
	}
	for _, shape := range shapes {
		b.Run(shape.name, func(b *testing.B) {
			state := joinOrderDPState{
				rows: 100000,
				distinct: make(map[string]uint64, shape.keys),
				maxFrequency: make(map[string]uint64, shape.keys),
			}
			if shape.values > 0 {
				state.valueFrequency = make(map[string]map[string]uint64, shape.keys)
			}
			for i := 0; i < shape.keys; i++ {
				key := fmt.Sprintf("key-%02d", i)
				state.distinct[key] = uint64(i + 10)
				state.maxFrequency[key] = uint64(i + 20)
				if shape.values > 0 {
					buckets := make(map[string]uint64, shape.values)
					for j := 0; j < shape.values; j++ {
						buckets[fmt.Sprintf("value-%02d", j)] = uint64(j + 1)
					}
					state.valueFrequency[key] = buckets
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = joinOrderStateSignature(state)
			}
		})
	}
}

func BenchmarkJoinOrderStateSignatureWorkspace(b *testing.B) {
	state := joinOrderDPState{
		rows: 100000,
		distinct: make(map[string]uint64, 8),
		maxFrequency: make(map[string]uint64, 8),
		valueFrequency: make(map[string]map[string]uint64, 8),
	}
	for i := 0; i < 8; i++ {
		key := fmt.Sprintf("key-%02d", i)
		state.distinct[key] = uint64(i + 10)
		state.maxFrequency[key] = uint64(i + 20)
		buckets := make(map[string]uint64, 16)
		for j := 0; j < 16; j++ {
			buckets[fmt.Sprintf("value-%02d", j)] = uint64(j + 1)
		}
		state.valueFrequency[key] = buckets
	}
	workspace := new(joinOrderSignatureWorkspace)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = workspace.signature(state)
	}
}

var benchmarkJoinOrderStatsMapSink map[string]uint64

func BenchmarkJoinOrderStatsMapCopyOnWrite(b *testing.B) {
	parent := make(map[string]uint64, 32)
	for i := 0; i < 32; i++ {
		parent[fmt.Sprintf("key-%02d", i)] = uint64(i + 1)
	}
	b.Run("eager_clone", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			benchmarkJoinOrderStatsMapSink = cloneJoinDistinct(parent)
		}
	})
	b.Run("cow_unchanged", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var current map[string]uint64
			setJoinOrderStatsValue(&current, parent, "key-00", 1)
			benchmarkJoinOrderStatsMapSink = current
		}
	})
	b.Run("cow_first_mutation", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var current map[string]uint64
			setJoinOrderStatsValue(&current, parent, "key-00", 99)
			benchmarkJoinOrderStatsMapSink = current
		}
	})
}

func TestRetainJoinOrderDPFrontierHighCardinalityMatchesSortedReference(t *testing.T) {
	const candidateCount, limit = 600, 48
	rng := rand.New(rand.NewSource(1200))
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for i := range candidates {
		// Repeated signatures exercise representative replacement while
		// randomized costs and feedback lineage exercise the bounded heap.
		feedbackApplied := rng.Intn(4) != 0
		signature := fmt.Sprintf("state-%03d-feedback-%t", rng.Intn(180), feedbackApplied)
		order := []int{i % 13, (i*7 + 3) % 13}
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: uint64(rng.Intn(10000)),
				order: order,
				feedbackApplied: feedbackApplied,
			},
			signature: signature,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work { return left.state.work < right.state.work }
		if order := referenceJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 { return order < 0 }
		return left.signature < right.signature
	}
	bestBySignature := make(map[string]joinOrderDPRankedState)
	var baseline joinOrderDPRankedState
	hasBaseline := false
	for _, candidate := range candidates {
		if !candidate.state.feedbackApplied && (!hasBaseline || less(candidate, baseline)) {
			baseline, hasBaseline = candidate, true
		}
		if current, ok := bestBySignature[candidate.signature]; !ok || less(candidate, current) {
			bestBySignature[candidate.signature] = candidate
		}
	}
	unique := make([]joinOrderDPRankedState, 0, len(bestBySignature))
	for _, candidate := range bestBySignature { unique = append(unique, candidate) }
	sort.Slice(unique, func(i, j int) bool { return less(unique[i], unique[j]) })
	if len(unique) > limit { unique = unique[:limit] }
	foundBaseline := false
	for _, candidate := range unique {
		if candidate.signature == baseline.signature { foundBaseline = true; break }
	}
	if hasBaseline && !foundBaseline && len(unique) > 0 {
		unique[len(unique)-1] = baseline
		sort.Slice(unique, func(i, j int) bool { return less(unique[i], unique[j]) })
	}
	want := make(map[string]joinOrderDPState, len(unique))
	for _, candidate := range unique {
		state := candidate.state
		state.heuristic = true
		want[candidate.signature] = state
	}
	got := retainJoinOrderDPFrontierRanked(candidates, limit, true)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bounded frontier differs from sorted reference: got %d states, want %d", len(got), len(want))
	}
}

func BenchmarkRetainJoinOrderDPFrontierHighCardinality(b *testing.B) {
	for _, shape := range []struct {
		name string
		count int
		unique int
	}{
		{name: "256_unique", count: 256, unique: 256},
		{name: "1024_mixed", count: 1024, unique: 512},
		{name: "4096_duplicate_heavy", count: 4096, unique: 512},
	} {
		b.Run(shape.name, func(b *testing.B) {
			candidates := make([]joinOrderDPRankedState, shape.count)
			for i := range candidates {
				candidates[i] = joinOrderDPRankedState{
					state: joinOrderDPState{
						work: uint64((i*7919)%100000),
						order: []int{i % 16, (i*7 + 1) % 16},
						feedbackApplied: i%5 != 0,
					},
					signature: fmt.Sprintf("frontier-%04d", i%shape.unique),
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontierRanked(candidates, 128, true)
			}
		})
	}
}


func TestCompareJoinOrderRelationOrderMatchesLexicographicReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1201))
	for iteration := 0; iteration < 5000; iteration++ {
		left := make([]int, rng.Intn(13))
		right := make([]int, rng.Intn(13))
		for i := range left { left[i] = rng.Intn(12) }
		for i := range right { right[i] = rng.Intn(12) }
		got := compareJoinOrderRelationOrder(left, right)
		want := referenceJoinOrderRelationOrder(left, right)
		if got != want {
			t.Fatalf("iteration %d: compare(%v, %v) = %d, want %d", iteration, left, right, got, want)
		}
	}
	if got := compareJoinOrderRelationOrder([]int{1, 2}, []int{1, 2, 0}); got >= 0 {
		t.Fatalf("a strict prefix must sort first, got %d", got)
	}
	if got := compareJoinOrderRelationOrder([]int{1, 2, 0}, []int{1, 2}); got <= 0 {
		t.Fatalf("a longer sequence must sort after its strict prefix, got %d", got)
	}
}


func TestRetainJoinOrderDPFrontierDiscardedDuplicateImprovementMatchesSortedReference(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 10, order: []int{0}, feedbackApplied: true}, signature: "kept-a"},
		{state: joinOrderDPState{work: 20, order: []int{1}, feedbackApplied: true}, signature: "kept-b"},
		{state: joinOrderDPState{work: 90, order: []int{9}, feedbackApplied: true}, signature: "discarded-x"},
		{state: joinOrderDPState{work: 91, order: []int{9, 1}, feedbackApplied: true}, signature: "discarded-x"},
		{state: joinOrderDPState{work: 3, order: []int{2}, feedbackApplied: true}, signature: "discarded-x"},
		{state: joinOrderDPState{work: 30, order: []int{3}, feedbackApplied: true}, signature: "discarded-y"},
		{state: joinOrderDPState{work: 4, order: []int{8}, feedbackApplied: false}, signature: "baseline"},
	}
	got := retainJoinOrderDPFrontierRanked(candidates, 2, true)
	want := referenceRetainJoinOrderDPFrontierRanked(candidates, 2, true)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discarded duplicate improvement differs from sorted reference: got %#v, want %#v", got, want)
	}
	if state, ok := got["discarded-x"]; !ok || state.work != 3 {
		t.Fatalf("expected improved discarded representative to enter frontier, got %#v, present=%t", state, ok)
	}
	if _, ok := got["baseline"]; !ok {
		t.Fatal("expected cheapest non-feedback baseline to remain reserved")
	}
}

func referenceRetainJoinOrderDPFrontierRanked(candidates []joinOrderDPRankedState, limit int, reserveBaseline bool) map[string]joinOrderDPState {
	if limit <= 0 { return map[string]joinOrderDPState{} }
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work { return left.state.work < right.state.work }
		if order := referenceJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 { return order < 0 }
		return left.signature < right.signature
	}
	best := make(map[string]joinOrderDPRankedState, len(candidates))
	var baseline joinOrderDPRankedState
	hasBaseline := false
	for _, item := range candidates {
		if current, ok := best[item.signature]; !ok || less(item, current) { best[item.signature] = item }
		if reserveBaseline && !item.state.feedbackApplied && (!hasBaseline || less(item, baseline)) {
			baseline, hasBaseline = item, true
		}
	}
	unique := make([]joinOrderDPRankedState, 0, len(best))
	for _, item := range best { unique = append(unique, item) }
	sort.Slice(unique, func(i, j int) bool { return less(unique[i], unique[j]) })
	if len(unique) > limit { unique = unique[:limit] }
	if hasBaseline {
		found := false
		for _, item := range unique { if item.signature == baseline.signature { found = true; break } }
		if !found && len(unique) > 0 { unique[len(unique)-1] = baseline; sort.Slice(unique, func(i, j int) bool { return less(unique[i], unique[j]) }) }
	}
	out := make(map[string]joinOrderDPState, len(unique))
	for _, item := range unique { state := item.state; state.heuristic = true; out[item.signature] = state }
	return out
}


func BenchmarkRetainJoinOrderDPFrontierRepeatedDiscardedSignatures(b *testing.B) {
	for _, duplicateCount := range []int{4, 16, 64} {
		b.Run(fmt.Sprintf("duplicates_%d", duplicateCount), func(b *testing.B) {
			const unique = 1024
			candidates := make([]joinOrderDPRankedState, unique*duplicateCount)
			for i := range candidates {
				id := i % unique
				// Most signatures rank beyond the initial Top-K boundary; each
				// later copy repeats the same rank and should avoid heap checks.
				candidates[i] = joinOrderDPRankedState{
					state: joinOrderDPState{work: uint64(1000 + id), order: []int{id}, feedbackApplied: true},
					signature: fmt.Sprintf("rejected-%04d", id),
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ { _ = retainJoinOrderDPFrontierRanked(candidates, 128, false) }
		})
	}
}


func TestRetainJoinOrderDPFrontierBoundedDiscardCacheMatchesSortedReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1203))
	for iteration := 0; iteration < 80; iteration++ {
		limit := 1 + rng.Intn(24)
		candidates := make([]joinOrderDPRankedState, 1800)
		for i := range candidates {
			// Deliberately exceed the cache window and revisit signatures after
			// FIFO eviction, including occasional improved representatives.
			id := rng.Intn(900)
			work := uint64(1000 + id*2 + rng.Intn(20))
			if i%7 == 0 { work = uint64(rng.Intn(80)) }
			candidates[i] = joinOrderDPRankedState{
				state: joinOrderDPState{
					work: work,
					order: []int{id % 31, (id*7 + iteration) % 37},
					feedbackApplied: rng.Intn(5) != 0,
				},
				signature: fmt.Sprintf("bounded-%04d", id),
			}
		}
		got := retainJoinOrderDPFrontierRanked(candidates, limit, true)
		want := referenceRetainJoinOrderDPFrontierRanked(candidates, limit, true)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("iteration %d (limit %d): bounded discard cache differs from sorted reference: got %d states, want %d", iteration, limit, len(got), len(want))
		}
	}
}


func BenchmarkRetainJoinOrderDPFrontierHighCardinalityCacheBound(b *testing.B) {
	for _, unique := range []int{512, 4096, 16384} {
		b.Run(fmt.Sprintf("unique_%d", unique), func(b *testing.B) {
			candidates := make([]joinOrderDPRankedState, unique)
			for i := range candidates {
				candidates[i] = joinOrderDPRankedState{
					state: joinOrderDPState{work: uint64(i + 1000), order: []int{i % 23, i % 29}, feedbackApplied: true},
					signature: fmt.Sprintf("unique-%05d", i),
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ { _ = retainJoinOrderDPFrontierRanked(candidates, 128, false) }
		})
	}
}


func BenchmarkRetainJoinOrderDPFrontierDiscardCacheOccupancy(b *testing.B) {
	for _, distinctRejected := range []int{1, 8, 64, 512} {
		b.Run(fmt.Sprintf("rejected_%d", distinctRejected), func(b *testing.B) {
			const retained = 128
			candidates := make([]joinOrderDPRankedState, retained+distinctRejected*4)
			for i := 0; i < retained; i++ {
				candidates[i] = joinOrderDPRankedState{
					state: joinOrderDPState{work: uint64(i + 1), order: []int{i}, feedbackApplied: true},
					signature: fmt.Sprintf("kept-%04d", i),
				}
			}
			for i := retained; i < len(candidates); i++ {
				id := (i - retained) % distinctRejected
				candidates[i] = joinOrderDPRankedState{
					state: joinOrderDPState{work: uint64(10000 + id), order: []int{1000 + id}, feedbackApplied: true},
					signature: fmt.Sprintf("rejected-%04d", id),
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = retainJoinOrderDPFrontierRanked(candidates, retained, false)
			}
		})
	}
}


func TestRetainJoinOrderDPFrontierGeneratedMatchesRankedPath(t *testing.T) {
	rng := rand.New(rand.NewSource(1205))
	for iteration := 0; iteration < 100; iteration++ {
		count := 1 + rng.Intn(1200)
		states := make([]joinOrderDPState, count)
		ranked := make([]joinOrderDPRankedState, count)
		workspace := new(joinOrderSignatureWorkspace)
		for i := range states {
			id := rng.Intn(500)
			states[i] = joinOrderDPState{
				work: uint64(rng.Intn(10000)),
				rows: uint64(1 + rng.Intn(100000)),
				order: []int{id % 17, (id*3 + iteration) % 19},
				feedbackApplied: rng.Intn(4) != 0,
			}
			if i%3 == 0 {
				states[i].distinct = map[string]uint64{"k": uint64(id%13 + 1)}
			}
			ranked[i] = joinOrderDPRankedState{state: states[i], signature: workspace.signature(states[i])}
		}
		limit := 1 + rng.Intn(64)
		reserve := iteration%2 == 0
		got := retainJoinOrderDPFrontier(states, limit, reserve)
		want := retainJoinOrderDPFrontierRanked(ranked, limit, reserve)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("iteration %d: generated frontier differs from ranked path (count=%d limit=%d)", iteration, count, limit)
		}
	}
}


func BenchmarkRetainJoinOrderDPFrontierSignatureMaterialization(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		b.Run(fmt.Sprintf("candidates_%d", count), func(b *testing.B) {
			states := make([]joinOrderDPState, count)
			workspace := new(joinOrderSignatureWorkspace)
			ranked := make([]joinOrderDPRankedState, count)
			for i := range states {
				states[i] = joinOrderDPState{
					work: uint64((i*7919)%100000),
					rows: uint64(i + 1),
					order: []int{i % 16, (i*7 + 1) % 16},
					feedbackApplied: i%5 != 0,
				}
				ranked[i] = joinOrderDPRankedState{state: states[i], signature: workspace.signature(states[i])}
			}
			b.Run("generated", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ { _ = retainJoinOrderDPFrontier(states, 128, true) }
			})
			b.Run("pre_ranked", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ { _ = retainJoinOrderDPFrontierRanked(ranked, 128, true) }
			})
		})
	}
}

func TestJoinOrderStateSignatureSeparatesEqualAggregatesWithDifferentExactDistributions(t *testing.T) {
	base := joinOrderDPState{
		rows: 100,
		work: 500,
		order: []int{0, 1},
		distinct: map[string]uint64{"k": 3},
		maxFrequency: map[string]uint64{"k": 60},
	}
	left := base
	left.valueFrequency = map[string]map[string]uint64{
		"k": {"hot": 60, "warm": 30, "cold": 10},
	}
	right := base
	right.valueFrequency = map[string]map[string]uint64{
		"k": {"hot": 60, "warm": 20, "cold": 20},
	}

	leftSignature := joinOrderStateSignature(left)
	rightSignature := joinOrderStateSignature(right)
	if leftSignature == rightSignature {
		t.Fatalf("different exact frequency distributions collapsed to one DP signature: %q", leftSignature)
	}

	retained := retainJoinOrderDPFrontierRanked([]joinOrderDPRankedState{
		{state: left, signature: leftSignature},
		{state: right, signature: rightSignature},
	}, 2, false)
	if len(retained) != 2 {
		t.Fatalf("frontier retained %d states, want both distinct frequency distributions", len(retained))
	}
	if _, ok := retained[leftSignature]; !ok {
		t.Fatal("frontier lost the 60/30/10 exact distribution")
	}
	if _, ok := retained[rightSignature]; !ok {
		t.Fatal("frontier lost the 60/20/20 exact distribution")
	}
}

func TestJoinOrderStateSignatureSeparatesExactDistributionsWithDifferentValueDomains(t *testing.T) {
	base := joinOrderDPState{
		rows: 12,
		distinct: map[string]uint64{"k": 2},
		maxFrequency: map[string]uint64{"k": 8},
	}
	left := base
	left.valueFrequency = map[string]map[string]uint64{"k": {"a": 8, "b": 4}}
	right := base
	right.valueFrequency = map[string]map[string]uint64{"k": {"a": 8, "c": 4}}

	if joinOrderStateSignature(left) == joinOrderStateSignature(right) {
		t.Fatal("different exact value domains must not share a DP state signature")
	}
}

func TestJoinOrderStateSignatureSeparatesExactAndHeuristicLineage(t *testing.T) {
	exact := joinOrderDPState{
		rows: 100,
		work: 500,
		order: []int{0, 1},
		distinct: map[string]uint64{"k": 2},
		maxFrequency: map[string]uint64{"k": 80},
		valueFrequency: map[string]map[string]uint64{"k": {"hot": 80, "cold": 20}},
	}
	heuristic := exact
	heuristic.heuristic = true

	exactSignature := joinOrderStateSignature(exact)
	heuristicSignature := joinOrderStateSignature(heuristic)
	if exactSignature == heuristicSignature {
		t.Fatal("exact and heuristic states must have different signatures")
	}

	retained := retainJoinOrderDPFrontierRanked([]joinOrderDPRankedState{
		{state: exact, signature: exactSignature},
		{state: heuristic, signature: heuristicSignature},
	}, 2, false)
	if len(retained) != 2 {
		t.Fatalf("frontier retained %d accuracy lineages, want 2", len(retained))
	}
	if _, ok := retained[exactSignature]; !ok {
		t.Fatal("frontier lost exact-estimate state")
	}
	if _, ok := retained[heuristicSignature]; !ok {
		t.Fatal("frontier lost heuristic-estimate state")
	}
	if !joinOrderDPStateDominates(exact, heuristic) {
		t.Fatal("exact state with equal metrics should dominate heuristic state")
	}
	if joinOrderDPStateDominates(heuristic, exact) {
		t.Fatal("heuristic state must not dominate exact state")
	}
}

func TestJoinOrderStateSignatureSeparatesOrphanMaximumFrequencyStatistics(t *testing.T) {
	base := joinOrderDPState{
		rows: 20,
		distinct: map[string]uint64{"known-key": 2},
		maxFrequency: map[string]uint64{"known-key": 10, "future-key-a": 7},
	}
	other := base
	other.maxFrequency = map[string]uint64{"known-key": 10, "future-key-b": 7}

	baseSignature := joinOrderStateSignature(base)
	otherSignature := joinOrderStateSignature(other)
	if baseSignature == otherSignature {
		t.Fatalf("different non-zero max-frequency key domains collapsed: %q", baseSignature)
	}
	if joinOrderDPStateDominates(base, other) || joinOrderDPStateDominates(other, base) {
		t.Fatal("states with different maximum-frequency key domains must not dominate each other")
	}

	retained := retainJoinOrderDPFrontierRanked([]joinOrderDPRankedState{
		{state: base, signature: baseSignature},
		{state: other, signature: otherSignature},
	}, 2, false)
	if len(retained) != 2 {
		t.Fatalf("frontier retained %d states, want both distinct frequency domains", len(retained))
	}
	if _, ok := retained[baseSignature]; !ok {
		t.Fatal("frontier lost the future-key-a frequency statistic")
	}
	if _, ok := retained[otherSignature]; !ok {
		t.Fatal("frontier lost the future-key-b frequency statistic")
	}
}

func TestJoinOrderStateSignatureIgnoresZeroOrphanMaximumFrequency(t *testing.T) {
	base := joinOrderDPState{
		rows: 20,
		distinct: map[string]uint64{"known-key": 2},
		maxFrequency: map[string]uint64{"known-key": 10},
	}
	zeroOrphan := base
	zeroOrphan.maxFrequency = map[string]uint64{"known-key": 10, "unused-key": 0}
	if got, want := joinOrderStateSignature(zeroOrphan), joinOrderStateSignature(base); got != want {
		t.Fatalf("zero orphan frequency changed semantic signature: got %q want %q", got, want)
	}
}

func TestJoinOrderDPDominanceRequiresZeroFrequencyValueKeyMembership(t *testing.T) {
	left := joinOrderDPState{
		rows: 20,
		work: 10,
		distinct: map[string]uint64{"k": 2},
		maxFrequency: map[string]uint64{"k": 10},
		valueFrequency: map[string]map[string]uint64{"k": {"left-only": 0}},
	}
	right := joinOrderDPState{
		rows: 20,
		work: 20,
		distinct: map[string]uint64{"k": 2},
		maxFrequency: map[string]uint64{"k": 10},
		valueFrequency: map[string]map[string]uint64{"k": {"right-only": 0}},
	}

	if joinOrderDPStateDominates(left, right) {
		t.Fatal("left state must not dominate a different zero-frequency value domain")
	}
	if joinOrderDPStateDominates(right, left) {
		t.Fatal("right state must not dominate a different zero-frequency value domain")
	}
}

func TestJoinOrderDPDominanceAcceptsMatchingZeroFrequencyValueKeys(t *testing.T) {
	left := joinOrderDPState{
		rows: 20,
		work: 10,
		distinct: map[string]uint64{"k": 2},
		maxFrequency: map[string]uint64{"k": 10},
		valueFrequency: map[string]map[string]uint64{"k": {"shared": 0}},
	}
	right := left
	right.work = 20
	if !joinOrderDPStateDominates(left, right) {
		t.Fatal("matching zero-frequency value keys should remain comparable")
	}
}

func TestJoinOrderDPDominanceGeneratedPartialOrderProperties(t *testing.T) {
	rng := rand.New(rand.NewSource(1280))
	states := make([]joinOrderDPState, 96)
	for i := range states {
		states[i] = joinOrderDPState{
			rows: uint64(rng.Intn(8) + 1),
			work: uint64(rng.Intn(8) + 1),
			heuristic: rng.Intn(2) == 1,
			feedbackApplied: rng.Intn(2) == 1,
			distinct: map[string]uint64{
				"key-a": uint64(rng.Intn(5)),
				"key-b": uint64(rng.Intn(5)),
			},
			maxFrequency: map[string]uint64{
				"key-a": uint64(rng.Intn(8)),
				"key-b": uint64(rng.Intn(8)),
			},
			valueFrequency: map[string]map[string]uint64{
				"key-a": {
					"value-0": uint64(rng.Intn(4)),
					"value-1": uint64(rng.Intn(4)),
				},
				"key-b": {
					"value-0": uint64(rng.Intn(4)),
					"value-1": uint64(rng.Intn(4)),
				},
			},
		}
	}

	for i := range states {
		for j := range states {
			if !joinOrderDPStateDominates(states[i], states[j]) {
				continue
			}
			if joinOrderDPStateDominates(states[j], states[i]) {
				t.Fatalf("dominance is not asymmetric for generated states %d and %d: left=%+v right=%+v", i, j, states[i], states[j])
			}
			for k := range states {
				if joinOrderDPStateDominates(states[j], states[k]) &&
					!joinOrderDPStateDominates(states[i], states[k]) {
					t.Fatalf("dominance is not transitive for generated states %d, %d, %d", i, j, k)
				}
			}
		}
	}
}

var joinOrderSignatureBenchmarkSink string

func BenchmarkJoinOrderStateSignatureWorkspaceShapes(b *testing.B) {
	for _, keyCount := range []int{1, 4, 16} {
		for _, valueCount := range []int{0, 1, 8} {
			state := joinOrderDPState{
				rows: 987654, work: 123456,
				distinct: make(map[string]uint64, keyCount),
				maxFrequency: make(map[string]uint64, keyCount),
				valueFrequency: make(map[string]map[string]uint64, valueCount),
			}
			for i := 0; i < keyCount; i++ {
				key := fmt.Sprintf("key-%03d", i)
				state.distinct[key] = uint64(100 + i*17)
				state.maxFrequency[key] = uint64(7 + i*3)
			}
			for i := 0; i < valueCount; i++ {
				key := fmt.Sprintf("value-key-%03d", i)
				buckets := make(map[string]uint64, 8)
				for j := 0; j < 8; j++ {
					buckets[fmt.Sprintf("value-%03d", j)] = uint64(j + i + 1)
				}
				state.valueFrequency[key] = buckets
			}
			name := fmt.Sprintf("keys_%d/value_distributions_%d", keyCount, valueCount)
			b.Run("fresh/"+name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					joinOrderSignatureBenchmarkSink = joinOrderStateSignature(state)
				}
			})
			b.Run("reused/"+name, func(b *testing.B) {
				workspace := new(joinOrderSignatureWorkspace)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					joinOrderSignatureBenchmarkSink = workspace.signature(state)
				}
			})
		}
	}
}


func TestJoinOrderSignatureWorkspaceReuseAcrossChangingShapes(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	states := []joinOrderDPState{
		{
			rows: 1,
		},
		{
			rows: 987654,
			work: 123456,
			feedbackApplied: true,
			distinct: map[string]uint64{
				"customer|id": 1001,
				"order:id": 812,
				"region\\x1fkey": 37,
			},
			maxFrequency: map[string]uint64{
				"customer|id": 9,
				"order:id": 17,
				"region\\x1fkey": 3,
				"orphan-frequency": 5,
			},
			valueFrequency: map[string]map[string]uint64{
				"customer|id": {
					"north;west": 400,
					"east=central": 300,
					"other": 301,
				},
				"order:id": {
					"pending": 500,
					"closed": 312,
				},
			},
		},
		{
			rows: 42,
			work: 99,
			distinct: map[string]uint64{"only-key": 7},
			maxFrequency: map[string]uint64{"only-key": 11},
			valueFrequency: map[string]map[string]uint64{
				"only-key": {"single-value": 7},
			},
		},
		{
			rows: 0,
			work: 0,
			distinct: map[string]uint64{},
			maxFrequency: map[string]uint64{},
			valueFrequency: map[string]map[string]uint64{},
		},
	}

	for iteration := 0; iteration < 8; iteration++ {
		for stateIndex, state := range states {
			want := joinOrderStateSignature(state)
			if got := workspace.signature(state); got != want {
				t.Fatalf("iteration %d state %d: reused workspace signature differs from fresh encoding: got %q want %q",
					iteration, stateIndex, got, want)
			}
		}
	}
}


func BenchmarkJoinOrderSignatureWorkspaceShapeTransitions(b *testing.B) {
	makeState := func(keyCount, valueCount int) joinOrderDPState {
		state := joinOrderDPState{
			rows: 987654,
			work: 123456,
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount+2),
			valueFrequency: make(map[string]map[string]uint64, keyCount),
		}
		for i := 0; i < keyCount; i++ {
			key := fmt.Sprintf("transition-key-%03d", i)
			state.distinct[key] = uint64(100 + i)
			state.maxFrequency[key] = uint64(7 + i)
			bucketCount := valueCount
			if bucketCount > 0 {
				buckets := make(map[string]uint64, bucketCount)
				for j := 0; j < bucketCount; j++ {
					buckets[fmt.Sprintf("value-%03d", j)] = uint64(i + j + 1)
				}
				state.valueFrequency[key] = buckets
			}
		}
		state.maxFrequency["orphan-transition-a"] = 31
		state.maxFrequency["orphan-transition-b"] = 47
		return state
	}
	states := []joinOrderDPState{
		makeState(0, 0),
		makeState(1, 1),
		makeState(4, 8),
		makeState(16, 32),
		makeState(2, 0),
		makeState(0, 0),
	}

	b.Run("fresh_workspace_each_state", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, state := range states {
				joinOrderSignatureBenchmarkSink = joinOrderStateSignature(state)
			}
		}
	})
	b.Run("single_reused_workspace", func(b *testing.B) {
		workspace := new(joinOrderSignatureWorkspace)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for _, state := range states {
				joinOrderSignatureBenchmarkSink = workspace.signature(state)
			}
		}
	})
}
