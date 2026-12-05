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
