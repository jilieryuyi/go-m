package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// Replacing a snapshot is a new publication and therefore moves it to the
// newest FIFO position. A subsequent capacity eviction must remove B, not A.
func TestJoinStatisticsCatalogReplacementRefreshesFIFOOrder(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Publish("a", 1, catalogFixtureStatistics("a", "A", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Publish("b", 1, catalogFixtureStatistics("b", "B", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Publish("a", 2, catalogFixtureStatistics("a", "A2", 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Publish("c", 1, catalogFixtureStatistics("c", "C", 1)); err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Get("a", 2); !ok {
		t.Fatal("refreshed snapshot a should survive FIFO eviction")
	}
	if _, ok := catalog.Get("b", 1); ok {
		t.Fatal("b should be evicted because a's replacement refreshed its FIFO order")
	}
	if _, ok := catalog.Get("c", 1); !ok {
		t.Fatal("newly published snapshot c should remain")
	}
}

// The heap-based production planner must match a simple sorted FIFO oracle
// across varied entry counts, replacement states, and byte/entry pressure.
func TestJoinStatisticsCatalogEvictionHeapMatchesSortedOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1510))
	for trial := 0; trial < 2000; trial++ {
		count := rng.Intn(40)
		entries := make(map[string]joinStatisticsCatalogEntry, count)
		var totalBytes int64
		for i := 0; i < count; i++ {
			name := fmt.Sprintf("entry-%02d", i)
			bytes := int64(1 + rng.Intn(500))
			order := uint64(1 + rng.Intn(1_000_000))
			entries[name] = joinStatisticsCatalogEntry{
				snapshot: JoinStatisticsSnapshot{Name: name, EstimatedBytes: bytes},
				order: order,
			}
			totalBytes += bytes
		}

		replacing := count > 0 && rng.Intn(2) == 0
		replacingName := ""
		baseBytes := totalBytes
		if replacing {
			index := rng.Intn(count)
			replacingName = fmt.Sprintf("entry-%02d", index)
			baseBytes -= entries[replacingName].snapshot.EstimatedBytes
		}
		incomingBytes := int64(1 + rng.Intn(500))
		maxEntries := 1 + rng.Intn(40)
		maxBytes := incomingBytes + int64(rng.Intn(8000))

		gotEvictions, gotBytes, gotErr := planJoinStatisticsCatalogEvictions(
			entries, replacingName, replacing, baseBytes, incomingBytes, maxEntries, maxBytes,
		)

		type candidate struct {
			name string
			order uint64
			bytes int64
		}
		candidates := make([]candidate, 0, count)
		projectedEntries := count
		for name, entry := range entries {
			if replacing && name == replacingName {
				projectedEntries--
				continue
			}
			candidates = append(candidates, candidate{name: name, order: entry.order, bytes: entry.snapshot.EstimatedBytes})
		}
		sort.Slice(candidates, func(i, j int) bool {
			if candidates[i].order != candidates[j].order {
				return candidates[i].order < candidates[j].order
			}
			return candidates[i].name < candidates[j].name
		})
		wantEvictions := make([]string, 0)
		wantBytes := baseBytes
		for projectedEntries >= maxEntries || wantBytes > maxBytes-incomingBytes {
			if len(candidates) == 0 {
				break
			}
			next := candidates[0]
			candidates = candidates[1:]
			wantEvictions = append(wantEvictions, next.name)
			projectedEntries--
			wantBytes -= next.bytes
		}
		wantErr := projectedEntries >= maxEntries || wantBytes > maxBytes-incomingBytes
		if wantErr {
			if gotErr == nil {
				t.Fatalf("trial %d: expected infeasible plan, got evictions=%v bytes=%d", trial, gotEvictions, gotBytes)
			}
			continue
		}
		if gotErr != nil {
			t.Fatalf("trial %d: unexpected planner error: %v", trial, gotErr)
		}
		if !reflect.DeepEqual(gotEvictions, wantEvictions) || gotBytes != wantBytes {
			t.Fatalf("trial %d: heap plan=(%v,%d), sorted oracle=(%v,%d)", trial, gotEvictions, gotBytes, wantEvictions, wantBytes)
		}
	}
}
