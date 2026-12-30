package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableLineageRevisionCoordinatorSupersedesAndCancelsPrevious(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	first, err := coordinator.Begin(context.Background(), "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "shared", Value: "old"}}); err != nil {
		t.Fatal(err)
	}
	second, err := coordinator.Begin(context.Background(), "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if first.Context().Err() != context.Canceled {
		t.Fatalf("superseded revision context error = %v, want context.Canceled", first.Context().Err())
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "shared", Value: "stale"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("superseded publish error = %v, want context.Canceled", err)
	}
	if err := second.Publish([]TableLineageCacheEntry{{Key: "shared", Value: "new"}}); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get("shared"); !ok || value != "new" {
		t.Fatalf("new revision value = %v, present=%v", value, ok)
	}
}

func TestTableLineageRevisionCoordinatorCancellationBlocksCleanup(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "keep", Value: 7}}); err != nil {
		t.Fatal(err)
	}
	revision.Cancel()
	result, err := revision.Cleanup([]string{"keep"}, "cancelled")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cleanup error = %v, want context.Canceled", err)
	}
	if result.Removed != 0 {
		t.Fatalf("cancelled cleanup removed %d entries", result.Removed)
	}
	if value, ok := cache.Get("keep"); !ok || value != 7 {
		t.Fatalf("cancelled cleanup changed cache: %v, present=%v", value, ok)
	}
}

func TestTableLineageRevisionCoordinatorParentCancellation(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	parent, cancel := context.WithCancel(context.Background())
	revision, err := coordinator.Begin(parent, "tenant-c")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if revision.Context().Err() != context.Canceled {
		t.Fatalf("parent cancellation error = %v, want context.Canceled", revision.Context().Err())
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "blocked", Value: true}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("publish after parent cancellation = %v, want context.Canceled", err)
	}
}


func TestTableLineageRevisionCoordinatorRejectsTypedNilCache(t *testing.T) {
	var cache *MemoryTableLineageResultCache
	if _, err := NewTableLineageRevisionCoordinator(cache); err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}

func TestTableLineageRevisionCoordinatorKeepsContextsIndependent(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	first, err := coordinator.Begin(context.Background(), "tenant-one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := coordinator.Begin(context.Background(), "tenant-two")
	if err != nil {
		t.Fatal(err)
	}
	if first.Context().Err() != nil {
		t.Fatalf("starting another context cancelled first revision: %v", first.Context().Err())
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "one", Value: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := second.Publish([]TableLineageCacheEntry{{Key: "two", Value: 2}}); err != nil {
		t.Fatal(err)
	}
}


func TestTableLineageRevisionFinishClosesAndReleasesActiveSlot(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	first, err := coordinator.Begin(context.Background(), "tenant-finish")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "finished", Value: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := first.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := first.Finish(); err != nil {
		t.Fatalf("second Finish should be idempotent: %v", err)
	}
	if first.Context().Err() != context.Canceled {
		t.Fatalf("finished revision context error = %v, want context.Canceled", first.Context().Err())
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "late", Value: 2}}); !errors.Is(err, ErrTableLineageRevisionClosed) {
		t.Fatalf("publish after Finish = %v, want ErrTableLineageRevisionClosed", err)
	}
	if _, err := first.Cleanup([]string{"finished"}, "late_cleanup"); !errors.Is(err, ErrTableLineageRevisionClosed) {
		t.Fatalf("cleanup after Finish = %v, want ErrTableLineageRevisionClosed", err)
	}
	second, err := coordinator.Begin(context.Background(), "tenant-finish")
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Publish([]TableLineageCacheEntry{{Key: "next", Value: 3}}); err != nil {
		t.Fatalf("new revision after Finish failed: %v", err)
	}
	if value, ok := cache.Get("finished"); !ok || value != 1 {
		t.Fatalf("Finish unexpectedly removed prior cached value: %v, present=%v", value, ok)
	}
}

func TestTableLineageRevisionFinishDoesNotRemoveNewerActiveRevision(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	first, err := coordinator.Begin(context.Background(), "tenant-race")
	if err != nil {
		t.Fatal(err)
	}
	second, err := coordinator.Begin(context.Background(), "tenant-race")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Finish(); err != nil {
		t.Fatal(err)
	}
	if err := second.Publish([]TableLineageCacheEntry{{Key: "latest", Value: "ok"}}); err != nil {
		t.Fatalf("finishing superseded revision affected newer revision: %v", err)
	}
}


func TestTableLineageRevisionCancelReleasesActiveSlot(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	first, err := coordinator.Begin(context.Background(), "tenant-cancel")
	if err != nil {
		t.Fatal(err)
	}
	first.Cancel()
	if first.Context().Err() != context.Canceled {
		t.Fatalf("cancelled revision context error = %v, want context.Canceled", first.Context().Err())
	}
	if err := first.Publish([]TableLineageCacheEntry{{Key: "blocked-after-cancel", Value: true}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("publish after cancel = %v, want context.Canceled", err)
	}
	second, err := coordinator.Begin(context.Background(), "tenant-cancel")
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Publish([]TableLineageCacheEntry{{Key: "after-cancel", Value: true}}); err != nil {
		t.Fatalf("new revision after cancellation failed: %v", err)
	}
}

func TestTableLineageRevisionCoordinatorCancelTargetsCurrentOnly(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	old, err := coordinator.Begin(context.Background(), "tenant-current")
	if err != nil {
		t.Fatal(err)
	}
	current, err := coordinator.Begin(context.Background(), "tenant-current")
	if err != nil {
		t.Fatal(err)
	}
	if coordinator.cancelRevision(old) {
		t.Fatal("cancelling a superseded revision should not report active cancellation")
	}
	if current.Context().Err() != nil {
		t.Fatalf("stale cancellation affected current revision: %v", current.Context().Err())
	}
	if !coordinator.Cancel("tenant-current") {
		t.Fatal("expected active revision to be cancelled")
	}
	if coordinator.Cancel("tenant-current") {
		t.Fatal("second cancellation should report no active revision")
	}
	if current.Context().Err() != context.Canceled {
		t.Fatalf("current revision context error = %v, want context.Canceled", current.Context().Err())
	}
}


func TestTableLineageRevisionCommitPublishesAndInvalidatesAtomically(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	cache.Set("obsolete-a", "old-a")
	cache.Set("obsolete-b", "old-b")
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-commit")
	if err != nil {
		t.Fatal(err)
	}
	invalidation, err := revision.Commit(
		[]TableLineageCacheEntry{{Key: "result-a", Value: 10}, {Key: "result-b", Value: 20}},
		[]string{"obsolete-a", "obsolete-b", "obsolete-a"},
		"revision_commit",
	)
	if err != nil {
		t.Fatal(err)
	}
	if invalidation.Requested != 3 || invalidation.Removed != 2 {
		t.Fatalf("unexpected invalidation result: %#v", invalidation)
	}
	for key, want := range map[string]any{"result-a": 10, "result-b": 20} {
		if got, ok := cache.Get(key); !ok || got != want {
			t.Fatalf("committed value %q = %v, present=%v; want %v", key, got, ok, want)
		}
	}
	for _, key := range []string{"obsolete-a", "obsolete-b"} {
		if _, ok := cache.Get(key); ok {
			t.Fatalf("obsolete key %q survived commit", key)
		}
	}
	if revision.Context().Err() != context.Canceled {
		t.Fatalf("committed revision context error = %v, want context.Canceled", revision.Context().Err())
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "late", Value: true}}); !errors.Is(err, ErrTableLineageRevisionClosed) {
		t.Fatalf("publish after commit = %v, want ErrTableLineageRevisionClosed", err)
	}
}

func TestTableLineageRevisionCommitRejectsInvalidBatchWithoutMutation(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	cache.Set("existing", "preserve")
	cache.Set("obsolete", "preserve-too")
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-invalid-commit")
	if err != nil {
		t.Fatal(err)
	}
	_, err = revision.Commit(
		[]TableLineageCacheEntry{{Key: "new", Value: "partial"}, {Key: "", Value: "invalid"}},
		[]string{"obsolete"},
		"invalid",
	)
	if err == nil {
		t.Fatal("expected invalid batch to fail")
	}
	for key, want := range map[string]any{"existing": "preserve", "obsolete": "preserve-too"} {
		if got, ok := cache.Get(key); !ok || got != want {
			t.Fatalf("failed commit mutated %q: got=%v present=%v want=%v", key, got, ok, want)
		}
	}
	if _, ok := cache.Get("new"); ok {
		t.Fatal("failed commit published a partial result")
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "still-active", Value: true}}); err != nil {
		t.Fatalf("failed commit should leave revision active: %v", err)
	}
}

func TestTableLineageRevisionCommitRejectsSupersededGeneration(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	cache.Set("obsolete", "keep")
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	old, err := coordinator.Begin(context.Background(), "tenant-stale-commit")
	if err != nil {
		t.Fatal(err)
	}
	current, err := coordinator.Begin(context.Background(), "tenant-stale-commit")
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Commit([]TableLineageCacheEntry{{Key: "stale", Value: true}}, []string{"obsolete"}, "stale")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("superseded commit error = %v, want context.Canceled", err)
	}
	if _, ok := cache.Get("stale"); ok {
		t.Fatal("superseded revision published a value")
	}
	if value, ok := cache.Get("obsolete"); !ok || value != "keep" {
		t.Fatalf("superseded revision removed obsolete value: %v, present=%v", value, ok)
	}
	if err := current.Publish([]TableLineageCacheEntry{{Key: "current", Value: true}}); err != nil {
		t.Fatalf("current revision was affected by stale commit: %v", err)
	}
}


func TestTableLineageRevisionCommitUsesSharedCacheGenerationFence(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	cache.Set("obsolete-shared", "retain")
	firstCoordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	secondCoordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	old, err := firstCoordinator.Begin(context.Background(), "tenant-shared-commit")
	if err != nil {
		t.Fatal(err)
	}
	_, err = secondCoordinator.Begin(context.Background(), "tenant-shared-commit")
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Commit([]TableLineageCacheEntry{{Key: "stale-shared", Value: true}}, []string{"obsolete-shared"}, "stale")
	if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
		t.Fatalf("shared-cache stale commit error = %v, want ErrTableLineageRevisionSuperseded", err)
	}
	if _, ok := cache.Get("stale-shared"); ok {
		t.Fatal("stale shared-cache commit published a value")
	}
	if value, ok := cache.Get("obsolete-shared"); !ok || value != "retain" {
		t.Fatalf("stale shared-cache commit removed obsolete value: %v, present=%v", value, ok)
	}
}


func TestTableLineageRevisionCommitRejectsPublishInvalidateKeyConflict(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	cache.Set("conflict", "original")
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-conflicting-keys")
	if err != nil {
		t.Fatal(err)
	}
	_, err = revision.Commit(
		[]TableLineageCacheEntry{{Key: "conflict", Value: "new"}},
		[]string{"conflict"},
		"conflict",
	)
	if err == nil {
		t.Fatal("expected publish/invalidate key conflict to fail")
	}
	if value, ok := cache.Get("conflict"); !ok || value != "original" {
		t.Fatalf("conflicting commit mutated cache: got=%v present=%v", value, ok)
	}
	if err := revision.Publish([]TableLineageCacheEntry{{Key: "still-open", Value: true}}); err != nil {
		t.Fatalf("conflicting commit should leave revision open: %v", err)
	}
}
