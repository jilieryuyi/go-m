package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

type catalogModelEntry struct {
	sourceVersion uint64
	revision uint64
	order uint64
	bytes int64
}

func TestJoinStatisticsCatalogRandomizedLifecycleMatchesModel(t *testing.T) {
	const (
		maxEntries = 7
		maxBytes = int64(9000)
		steps = 12000
	)
	catalog, err := NewJoinStatisticsCatalog(maxEntries, maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1511))
	model := make(map[string]catalogModelEntry)
	var nextRevision, nextOrder uint64
	var modelBytes int64

	check := func(step int) {
		t.Helper()
		catalog.mu.RLock()
		defer catalog.mu.RUnlock()
		if len(catalog.entries) != len(model) {
			t.Fatalf("step %d: entry count got=%d want=%d", step, len(catalog.entries), len(model))
		}
		var summed int64
		for name, expected := range model {
			actual, ok := catalog.entries[name]
			if !ok {
				t.Fatalf("step %d: model entry %q missing", step, name)
			}
			if actual.snapshot.Name != name ||
				actual.snapshot.SourceVersion != expected.sourceVersion ||
				actual.snapshot.Revision != expected.revision ||
				actual.order != expected.order ||
				actual.snapshot.EstimatedBytes != expected.bytes {
				t.Fatalf("step %d: entry %q got=(source=%d revision=%d order=%d bytes=%d), want=%+v",
					step, name, actual.snapshot.SourceVersion, actual.snapshot.Revision,
					actual.order, actual.snapshot.EstimatedBytes, expected)
			}
			if err := ValidateTableJoinStatistics(actual.snapshot.Statistics); err != nil {
				t.Fatalf("step %d: invalid retained statistics for %q: %v", step, name, err)
			}
			summed += actual.snapshot.EstimatedBytes
		}
		if summed != modelBytes || catalog.retainedBytes != modelBytes {
			t.Fatalf("step %d: byte accounting catalog=%d summed=%d model=%d",
				step, catalog.retainedBytes, summed, modelBytes)
		}
		if len(model) > maxEntries || modelBytes > maxBytes {
			t.Fatalf("step %d: model exceeded configured budget: entries=%d bytes=%d", step, len(model), modelBytes)
		}
	}

	for step := 0; step < steps; step++ {
		name := fmt.Sprintf("relation-%02d", rng.Intn(16))
		current, exists := model[name]
		switch rng.Intn(6) {
		case 0, 1, 2:
			version := uint64(1 + rng.Intn(1000))
			if exists {
				version = current.sourceVersion + uint64(1+rng.Intn(4))
			}
			value := fmt.Sprintf("value-%02d-%04d", rng.Intn(20), rng.Intn(10000))
			frequency := uint64(1 + rng.Intn(100))
			statistics := catalogFixtureStatistics(name, value, frequency)
			estimated, estimateErr := estimateTableJoinStatisticsBytes(name, statistics)
			if estimateErr != nil {
				t.Fatalf("step %d: estimate: %v", step, estimateErr)
			}
			_, publishErr := catalog.Publish(name, version, statistics)
			if estimated > maxBytes {
				if publishErr == nil {
					t.Fatalf("step %d: oversized publish unexpectedly succeeded", step)
				}
				break
			}
			if publishErr != nil {
				t.Fatalf("step %d: publish %q version %d: %v", step, name, version, publishErr)
			}

			if exists {
				modelBytes -= current.bytes
				delete(model, name)
			}
			candidates := make([]struct {
				name string
				entry catalogModelEntry
			}, 0, len(model))
			for candidateName, entry := range model {
				candidates = append(candidates, struct {
					name string
					entry catalogModelEntry
				}{candidateName, entry})
			}
			sort.Slice(candidates, func(i, j int) bool {
				if candidates[i].entry.order != candidates[j].entry.order {
					return candidates[i].entry.order < candidates[j].entry.order
				}
				return candidates[i].name < candidates[j].name
			})
			for len(model) >= maxEntries || modelBytes > maxBytes-estimated {
				if len(candidates) == 0 {
					t.Fatalf("step %d: model cannot satisfy capacity although publish succeeded", step)
				}
				victim := candidates[0]
				candidates = candidates[1:]
				delete(model, victim.name)
				modelBytes -= victim.entry.bytes
			}
			nextRevision++
			nextOrder++
			model[name] = catalogModelEntry{
				sourceVersion: version,
				revision: nextRevision,
				order: nextOrder,
				bytes: estimated,
			}
			modelBytes += estimated

		case 3:
			version := uint64(rng.Intn(1005))
			got := catalog.Invalidate(name, version)
			want := exists && current.sourceVersion == version
			if got != want {
				t.Fatalf("step %d: Invalidate(%q,%d)=%v want %v", step, name, version, got, want)
			}
			if want {
				delete(model, name)
				modelBytes -= current.bytes
			}

		case 4:
			revision := uint64(rng.Intn(int(nextRevision + 3)))
			got := catalog.InvalidateRevision(name, revision)
			want := exists && current.revision == revision
			if got != want {
				t.Fatalf("step %d: InvalidateRevision(%q,%d)=%v want %v", step, name, revision, got, want)
			}
			if want {
				delete(model, name)
				modelBytes -= current.bytes
			}

		case 5:
			got := catalog.Remove(name)
			if got != exists {
				t.Fatalf("step %d: Remove(%q)=%v want %v", step, name, got, exists)
			}
			if exists {
				delete(model, name)
				modelBytes -= current.bytes
			}
		}
		check(step)
	}

	// Verify stable sorted-name output against the final reference model.
	wantNames := make([]string, 0, len(model))
	for name := range model {
		wantNames = append(wantNames, name)
	}
	sort.Strings(wantNames)
	if got := catalog.SortedNames(); !reflect.DeepEqual(got, wantNames) {
		t.Fatalf("final SortedNames=%v want %v", got, wantNames)
	}
}
