package runtime

import (
	"fmt"
	"sync"
	"testing"
)

// A delayed invalidation and a replacement publication are allowed to race.
// Exactly one of the following states is valid:
//   - invalidation wins and the old revision is absent; publication loses CAS.
//   - publication wins and the old-revision invalidation is a no-op.
func TestJoinStatisticsCatalogConcurrentReplacementAndRevisionInvalidation(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		catalog, err := NewJoinStatisticsCatalog(3, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		oldRevision, err := catalog.Publish("orders", 10, catalogFixtureStatistics("orders", "old", 3))
		if err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var workers sync.WaitGroup
		var nextRevision uint64
		var published bool
		var publishErr error
		var invalidated bool
		workers.Add(2)
		go func() {
			defer workers.Done()
			<-start
			nextRevision, published, publishErr = catalog.PublishIfRevision(
				"orders", oldRevision, 11, catalogFixtureStatistics("orders", "new", 5),
			)
		}()
		go func() {
			defer workers.Done()
			<-start
			invalidated = catalog.InvalidateRevision("orders", oldRevision)
		}()
		close(start)
		workers.Wait()

		if publishErr != nil {
			t.Fatalf("round %d: replacement failed: %v", round, publishErr)
		}
		if published {
			if nextRevision <= oldRevision {
				t.Fatalf("round %d: revision did not advance: old=%d new=%d", round, oldRevision, nextRevision)
			}
			if invalidated {
				t.Fatalf("round %d: stale invalidation removed a newer publication", round)
			}
			current, ok := catalog.Get("orders", 11)
			if !ok || current.Revision != nextRevision || current.Statistics.Relation.Rows != 5 {
				t.Fatalf("round %d: replacement snapshot corrupted: ok=%v snapshot=%+v", round, ok, current)
			}
		} else {
			if nextRevision != 0 || !invalidated {
				t.Fatalf("round %d: losing publication state inconsistent: revision=%d invalidated=%v", round, nextRevision, invalidated)
			}
			if _, ok := catalog.Get("orders", 10); ok {
				t.Fatalf("round %d: invalidated old snapshot remains visible", round)
			}
			// A failed CAS must not consume a revision: a fresh publication
			// after invalidation must become the next globally allocated revision.
			retryRevision, retryErr := catalog.Publish("orders", 11, catalogFixtureStatistics("orders", "retry", 7))
			if retryErr != nil {
				t.Fatalf("round %d: retry after invalidation failed: %v", round, retryErr)
			}
			if retryRevision != oldRevision+1 {
				t.Fatalf("round %d: failed CAS consumed a revision: retry revision=%d, want %d", round, retryRevision, oldRevision+1)
			}
		}

		assertJoinStatisticsCatalogAccounting(t, catalog, round)
	}
}

func TestJoinStatisticsCatalogConcurrentPublishInvalidateRemoveAndEvictionAccounting(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(5, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 8
	const iterations = 100
	start := make(chan struct{})
	var wg sync.WaitGroup
	errors := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			name := fmt.Sprintf("relation-%d", worker)
			for version := uint64(1); version <= iterations; version++ {
				revision, publishErr := catalog.Publish(name, version, catalogFixtureStatistics(name, name, version))
				if publishErr != nil {
					errors <- fmt.Errorf("worker %d publish version %d: %w", worker, version, publishErr)
					return
				}
				if revision == 0 {
					errors <- fmt.Errorf("worker %d received zero revision", worker)
					return
				}
				// Delayed operations intentionally target older source versions
				// and revisions. They must not remove a newer replacement.
				catalog.Invalidate(name, version-1)
				catalog.InvalidateRevision(name, revision-1)
				if version%3 == 0 {
					catalog.Get(name, version)
				}
				if version%17 == 0 {
					catalog.Usage()
					catalog.SortedNames()
				}
				if version%29 == 0 {
					catalog.Remove(name)
				}
			}
		}(worker)
	}
	close(start)
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	assertJoinStatisticsCatalogAccounting(t, catalog, -1)
}

func assertJoinStatisticsCatalogAccounting(t *testing.T, catalog *JoinStatisticsCatalog, round int) {
	t.Helper()
	catalog.mu.RLock()
	defer catalog.mu.RUnlock()
	var retained int64
	for name, entry := range catalog.entries {
		if entry.snapshot.Name != name {
			t.Errorf("round %d: map key %q differs from snapshot name %q", round, name, entry.snapshot.Name)
		}
		if entry.snapshot.Revision == 0 || entry.order == 0 {
			t.Errorf("round %d: invalid revision/order for %q: %+v", round, name, entry)
		}
		retained += entry.snapshot.EstimatedBytes
	}
	if retained != catalog.retainedBytes {
		t.Errorf("round %d: retained byte accounting mismatch: entries=%d catalog=%d", round, retained, catalog.retainedBytes)
	}
	if len(catalog.entries) > catalog.maxEntries || retained > catalog.maxBytes {
		t.Errorf("round %d: capacity exceeded: entries=%d/%d bytes=%d/%d", round, len(catalog.entries), catalog.maxEntries, retained, catalog.maxBytes)
	}
}
