package runtime

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestJoinStatisticsCatalogBatchPublicationIsAtomicForConcurrentReaders(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	const initialVersion uint64 = 1
	revision, err := catalog.Publish("events", initialVersion, deltaFixture())
	if err != nil {
		t.Fatal(err)
	}

	var visibleVersion atomic.Uint64
	visibleVersion.Store(initialVersion)
	const publications = 240
	const readers = 10
	start := make(chan struct{})
	stop := make(chan struct{})
	var workers sync.WaitGroup
	readerErrors := make(chan error, readers)

	for reader := 0; reader < readers; reader++ {
		workers.Add(1)
		go func(readerID int) {
			defer workers.Done()
			<-start
			for {
				select {
				case <-stop:
					return
				default:
				}
				version := visibleVersion.Load()
				snapshot, ok := catalog.Get("events", version)
				if !ok {
					// A writer may publish between loading the version and Get.
					continue
				}
				if snapshot.SourceVersion != version {
					readerErrors <- fmt.Errorf("reader %d: requested source version %d, received %d", readerID, version, snapshot.SourceVersion)
					return
				}
				if err := ValidateTableJoinStatistics(snapshot.Statistics); err != nil {
					readerErrors <- fmt.Errorf("reader %d: observed invalid published snapshot at version %d: %w", readerID, version, err)
					return
				}
				wantRows := uint64(3) + (version-initialVersion)*2
				if snapshot.Statistics.Relation.Rows != wantRows {
					readerErrors <- fmt.Errorf("reader %d: version %d exposed %d rows, want %d", readerID, version, snapshot.Statistics.Relation.Rows, wantRows)
					return
				}
				for _, vector := range snapshot.Statistics.CompleteKeyVectors {
					key := joinOrderKeyName(vector)
					buckets := snapshot.Statistics.Relation.KeyFrequencyByValue[key]
					var total uint64
					for _, count := range buckets { total += count }
					if total != wantRows {
						readerErrors <- fmt.Errorf("reader %d: version %d vector %q has %d frequencies for %d rows", readerID, version, key, total, wantRows)
						return
					}
				}
				// Returned values are detached: mutate this reader's copy and
				// verify that a later read cannot observe the mutation.
				key := joinOrderKeyName([]string{"key"})
				snapshot.Statistics.Relation.KeyFrequencyByValue[key]["reader-corruption"] = 1
				if current, ok := catalog.Get("events", version); ok {
					if _, corrupted := current.Statistics.Relation.KeyFrequencyByValue[key]["reader-corruption"]; corrupted {
						readerErrors <- fmt.Errorf("reader %d: detached read mutated catalog snapshot at version %d", readerID, version)
						return
					}
				}
			}
		}(reader)
	}

	close(start)
	for index := 0; index < publications; index++ {
		nextVersion := initialVersion + uint64(index) + 1
		deltas := []TableJoinStatisticsDelta{
			batchDeltaForTest(fmt.Sprintf("batch-%03d-a", index)),
			batchDeltaForTest(fmt.Sprintf("batch-%03d-b", index)),
		}
		nextRevision, published, err := catalog.ApplyDeltasAndPublish("events", revision, nextVersion, deltas)
		if err != nil {
			close(stop)
			workers.Wait()
			t.Fatalf("publication %d failed: %v", index, err)
		}
		if !published {
			close(stop)
			workers.Wait()
			t.Fatalf("publication %d unexpectedly lost expected-revision guard", index)
		}
		revision = nextRevision
		visibleVersion.Store(nextVersion)
	}
	close(stop)
	workers.Wait()
	close(readerErrors)
	for err := range readerErrors {
		t.Error(err)
	}
	final, ok := catalog.Get("events", initialVersion+publications)
	if !ok {
		t.Fatal("final published snapshot is missing")
	}
	if want := uint64(3 + publications*2); final.Statistics.Relation.Rows != want {
		t.Fatalf("final row count = %d, want %d", final.Statistics.Relation.Rows, want)
	}
	if err := ValidateTableJoinStatistics(final.Statistics); err != nil {
		t.Fatalf("final snapshot is invalid: %v", err)
	}
}
