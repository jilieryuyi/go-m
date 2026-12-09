package runtime

import (
	"sync"
	"testing"
)

func TestJoinStatisticsCatalogApplyDeltasAndPublishConcurrentWritersHaveSingleWinner(t *testing.T) {
	initial := deltaFixture()
	catalog, err := NewJoinStatisticsCatalog(8, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := catalog.Publish("events", 70, initial)
	if err != nil {
		t.Fatal(err)
	}

	const writers = 8
	start := make(chan struct{})
	type outcome struct {
		revision uint64
		published bool
		err error
	}
	results := make(chan outcome, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			next, published, err := catalog.ApplyDeltasAndPublish(
				"events",
				revision,
				71,
				[]TableJoinStatisticsDelta{batchDeltaForTest("writer-token")},
			)
			results <- outcome{revision: next, published: published, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	var winningRevision uint64
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent batch returned error: %v", result.err)
		}
		if result.published {
			winners++
			winningRevision = result.revision
		} else if result.revision != 0 {
			t.Fatalf("losing writer returned unexpected revision %d", result.revision)
		}
	}
	if winners != 1 {
		t.Fatalf("expected exactly one CAS winner, got %d", winners)
	}
	final, ok := catalog.GetByRevision("events", winningRevision)
	if !ok || final.SourceVersion != 71 {
		t.Fatalf("winning snapshot is not readable: ok=%v snapshot=%+v", ok, final)
	}
	if err := ValidateTableJoinStatistics(final.Statistics); err != nil {
		t.Fatalf("winning snapshot is invalid: %v", err)
	}
}
