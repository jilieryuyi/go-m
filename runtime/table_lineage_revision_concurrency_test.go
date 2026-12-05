package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestTableLineageRevisionCoordinatorConcurrentBeginHasSinglePublisher(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 96
	revisions := make([]*TableLineageRevision, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			revisions[i], errs[i] = coordinator.Begin(context.Background(), "concurrent-begin")
		}(i)
	}
	wg.Wait()
	var newest *TableLineageRevision
	for i, revision := range revisions {
		if errs[i] != nil {
			t.Errorf("Begin[%d]: %v", i, errs[i])
			continue
		}
		if newest == nil || revision.Generation() > newest.Generation() {
			newest = revision
		}
	}
	if newest == nil {
		t.Fatal("no revision was created")
	}
	current, ok := cache.CurrentRevisionGeneration("concurrent-begin")
	if !ok || current != newest.Generation() {
		t.Fatalf("current generation = (%d,%v), want %d", current, ok, newest.Generation())
	}
	for i, revision := range revisions {
		if revision == nil || revision == newest {
			continue
		}
		if err := revision.Publish([]TableLineageCacheEntry{{Key: fmt.Sprintf("stale-%d", i), Value: i}}); err == nil {
			t.Errorf("superseded revision %d unexpectedly published", revision.Generation())
		}
	}
	if err := newest.Publish([]TableLineageCacheEntry{{Key: "winner", Value: newest.Generation()}}); err != nil {
		t.Fatalf("newest revision failed to publish: %v", err)
	}
	if value, ok := cache.Get("winner"); !ok || value != newest.Generation() {
		t.Fatalf("winner cache value = (%v,%v)", value, ok)
	}
}

func TestTableLineageRevisionSharedCacheConcurrentCoordinatorsFenceAllButNewest(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	const workers = 64
	revisions := make([]*TableLineageRevision, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var beginErrors []error
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			coordinator, err := NewTableLineageRevisionCoordinator(cache)
			if err != nil {
				mu.Lock()
				beginErrors = append(beginErrors, err)
				mu.Unlock()
				return
			}
			revision, err := coordinator.Begin(context.Background(), "shared-coordinator-race")
			if err != nil {
				mu.Lock()
				beginErrors = append(beginErrors, err)
				mu.Unlock()
				return
			}
			revisions[i] = revision
		}(i)
	}
	wg.Wait()
	if len(beginErrors) != 0 {
		t.Fatalf("concurrent Begin errors: %v", beginErrors)
	}
	var newest *TableLineageRevision
	for _, revision := range revisions {
		if newest == nil || revision.Generation() > newest.Generation() {
			newest = revision
		}
	}
	if newest == nil {
		t.Fatal("no revision was created")
	}
	current, ok := cache.CurrentRevisionGeneration("shared-coordinator-race")
	if !ok || current != newest.Generation() {
		t.Fatalf("current generation = (%d,%v), want %d", current, ok, newest.Generation())
	}
	successes := 0
	for i, revision := range revisions {
		err := revision.Publish([]TableLineageCacheEntry{{Key: fmt.Sprintf("shared-%d", i), Value: revision.Generation()}})
		if revision.Generation() == newest.Generation() {
			if err != nil {
				t.Fatalf("newest generation publish failed: %v", err)
			}
			successes++
			continue
		}
		if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
			t.Errorf("stale generation %d publish error = %v, want superseded", revision.Generation(), err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful publishers = %d, want 1", successes)
	}
	if stats := cache.Stats(); stats.Entries != 1 {
		t.Fatalf("stale publishers changed cache: %#v", stats)
	}
}

func TestTableLineageRevisionCheckpointSaveRacesCancellationWithoutCorruption(t *testing.T) {
	for iteration := 0; iteration < 128; iteration++ {
		cache := NewMemoryTableLineageResultCache()
		coordinator, err := NewTableLineageRevisionCoordinator(cache)
		if err != nil {
			t.Fatal(err)
		}
		revision, err := coordinator.Begin(context.Background(), fmt.Sprintf("checkpoint-cancel-%d", iteration))
		if err != nil {
			t.Fatal(err)
		}
		store := NewMemoryTableLineageRevisionCheckpointStore()
		start := make(chan struct{})
		var saveErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			saveErr = revision.SaveCheckpoint(store, TableLineageRevisionCheckpointPrepared, map[string]string{"iteration": fmt.Sprint(iteration)})
		}()
		go func() {
			defer wg.Done()
			<-start
			revision.Cancel()
		}()
		close(start)
		wg.Wait()
		checkpoint, found, err := store.Load(revision.ExecutionContext(), revision.Generation())
		if err != nil {
			t.Fatalf("iteration %d: Load: %v", iteration, err)
		}
		if saveErr == nil {
			if !found || checkpoint.State != TableLineageRevisionCheckpointPrepared {
				t.Fatalf("iteration %d: successful save not persisted: %#v, found=%v", iteration, checkpoint, found)
			}
		} else {
			if !errors.Is(saveErr, context.Canceled) && !errors.Is(saveErr, ErrTableLineageRevisionClosed) {
				t.Fatalf("iteration %d: unexpected SaveCheckpoint error: %v", iteration, saveErr)
			}
			if found {
				t.Fatalf("iteration %d: failed save partially persisted checkpoint: %#v", iteration, checkpoint)
			}
		}
	}
}

func TestTableLineageRevisionResumeAndBeginRaceNeverAllowsStalePublication(t *testing.T) {
	for iteration := 0; iteration < 128; iteration++ {
		cache := NewMemoryTableLineageResultCache()
		firstCoordinator, err := NewTableLineageRevisionCoordinator(cache)
		if err != nil {
			t.Fatal(err)
		}
		secondCoordinator, err := NewTableLineageRevisionCoordinator(cache)
		if err != nil {
			t.Fatal(err)
		}
		old, err := firstCoordinator.Begin(context.Background(), fmt.Sprintf("resume-begin-%d", iteration))
		if err != nil {
			t.Fatal(err)
		}
		checkpoint, err := old.Checkpoint(TableLineageRevisionCheckpointPrepared, nil)
		if err != nil {
			t.Fatal(err)
		}
		old.Cancel()
		start := make(chan struct{})
		var resumed *TableLineageRevision
		var resumeErr, beginErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			resumed, resumeErr = firstCoordinator.Resume(context.Background(), checkpoint)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, beginErr = secondCoordinator.Begin(context.Background(), checkpoint.ExecutionContext)
		}()
		close(start)
		wg.Wait()
		if beginErr != nil {
			t.Fatalf("iteration %d: Begin: %v", iteration, beginErr)
		}
		if resumeErr == nil {
			err := resumed.Publish([]TableLineageCacheEntry{{Key: "race-winner", Value: true}})
			if err == nil {
				// Resume may linearize before Begin; Begin then advances the
				// generation, and subsequent writes must be fenced.
				if err := resumed.Publish([]TableLineageCacheEntry{{Key: "race-after-begin", Value: true}}); !errors.Is(err, ErrTableLineageRevisionSuperseded) {
					t.Fatalf("iteration %d: resumed stale publisher error = %v", iteration, err)
				}
			} else if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
				t.Fatalf("iteration %d: unexpected resumed publish error: %v", iteration, err)
			}
		} else if !errors.Is(resumeErr, ErrTableLineageRevisionCheckpointStale) {
			t.Fatalf("iteration %d: Resume error = %v", iteration, resumeErr)
		}
	}
}
