package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// Compare the bounded discarded-signature cache with a deliberately simple
// FIFO reference model under interleaved inserts, duplicate improvements,
// duplicate regressions, evictions, and reinsertion after eviction.
func TestJoinOrderDiscardedSignatureCacheRandomizedReference(t *testing.T) {
	const (
		limit      = 257
		iterations = 20_000
		keySpace   = 1_024
	)
	rng := rand.New(rand.NewSource(1704))
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.state.rows < right.state.rows
	}
	cache := joinOrderDiscardedSignatureCache{limit: limit}
	model := make(map[string]joinOrderDPRankedState, limit)
	order := make([]string, 0, limit)

	for iteration := 0; iteration < iterations; iteration++ {
		key := fmt.Sprintf("random-signature-%04d", rng.Intn(keySpace))
		item := joinOrderDPRankedState{
			signature: key,
			state: joinOrderDPState{
				work: uint64(rng.Intn(10_000) + 1),
				rows: uint64(rng.Intn(1_000_000) + 1),
			},
		}

		if current, exists := model[key]; exists {
			if less(item, current) {
				model[key] = item
			}
		} else {
			if len(order) == limit {
				delete(model, order[0])
				copy(order, order[1:])
				order = order[:len(order)-1]
			}
			order = append(order, key)
			model[key] = item
		}
		cache.remember(item, less)

		if len(cache.entries) != len(model) || len(cache.entries) > limit ||
			len(cache.order) > limit {
			t.Fatalf("iteration %d: cache sizes entries=%d order=%d; model=%d limit=%d",
				iteration, len(cache.entries), len(cache.order), len(model), limit)
		}

		if iteration%113 == 0 || iteration == iterations-1 {
			if !reflect.DeepEqual(cache.entries, model) {
				t.Fatalf("iteration %d: cache representatives differ from FIFO model", iteration)
			}
			for signature, expected := range model {
				actual, exists := cache.get(signature)
				if !exists || actual.state.work != expected.state.work ||
					actual.state.rows != expected.state.rows {
					t.Fatalf("iteration %d: signature %q got=%+v exists=%t want=%+v",
						iteration, signature, actual, exists, expected)
				}
			}
			actualOrder := make([]string, 0, len(cache.order))
			if len(cache.order) < limit {
				actualOrder = append(actualOrder, cache.order...)
			} else {
				actualOrder = append(actualOrder, cache.order[cache.next:]...)
				actualOrder = append(actualOrder, cache.order[:cache.next]...)
			}
			if !reflect.DeepEqual(actualOrder, order) {
				t.Fatalf("iteration %d: FIFO order differs from reference model", iteration)
			}
		}
	}
}
