package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableLineageRevisionCoordinatorResumeAdoptsCurrentGeneration(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	original, err := coordinator.Begin(context.Background(), "resume-current")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := original.Checkpoint(TableLineageRevisionCheckpointPrepared, map[string]string{"cursor": "row-25"})
	if err != nil {
		t.Fatal(err)
	}
	original.Cancel()

	resumed, err := coordinator.Resume(context.Background(), checkpoint)
	if err != nil {
		t.Fatalf("Resume() failed: %v", err)
	}
	if resumed.Generation() != original.Generation() || resumed.ExecutionContext() != original.ExecutionContext() {
		t.Fatalf("resumed identity = (%s,%d), want (%s,%d)", resumed.ExecutionContext(), resumed.Generation(), original.ExecutionContext(), original.Generation())
	}
	if err := resumed.Publish([]TableLineageCacheEntry{{Key: "resume-result", Value: "ok"}}); err != nil {
		t.Fatalf("resumed revision could not publish: %v", err)
	}
	if value, ok := cache.Get("resume-result"); !ok || value != "ok" {
		t.Fatalf("resumed publication = (%v,%v), want (ok,true)", value, ok)
	}
}

func TestTableLineageRevisionCoordinatorResumeRejectsStaleCheckpoint(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	old, err := coordinator.Begin(context.Background(), "resume-stale")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := old.Checkpoint(TableLineageRevisionCheckpointPrepared, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Begin(context.Background(), "resume-stale"); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Resume(context.Background(), checkpoint); !errors.Is(err, ErrTableLineageRevisionCheckpointStale) {
		t.Fatalf("Resume(stale) error = %v, want stale checkpoint", err)
	}
}

func TestTableLineageRevisionCoordinatorResumeRejectsTerminalCheckpoint(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "resume-terminal")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []TableLineageRevisionCheckpointState{
		TableLineageRevisionCheckpointCommitted,
		TableLineageRevisionCheckpointCancelled,
	} {
		checkpoint := TableLineageRevisionCheckpoint{
			ExecutionContext: revision.ExecutionContext(),
			Generation:       revision.Generation(),
			State:            state,
		}
		if _, err := coordinator.Resume(context.Background(), checkpoint); !errors.Is(err, ErrTableLineageRevisionCheckpointNotResumable) {
			t.Fatalf("Resume(%s) error = %v, want not resumable", state, err)
		}
	}
}

func TestTableLineageRevisionCoordinatorResumeCheckpointLoadsStore(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "resume-store")
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableLineageRevisionCheckpointStore()
	if err := revision.SaveCheckpoint(store, TableLineageRevisionCheckpointRunning, map[string]string{"offset": "42"}); err != nil {
		t.Fatal(err)
	}
	resumed, found, err := coordinator.ResumeCheckpoint(context.Background(), store, revision.ExecutionContext(), revision.Generation())
	if err != nil || !found {
		t.Fatalf("ResumeCheckpoint() = (%v,%v), want revision", found, err)
	}
	if resumed.Generation() != revision.Generation() {
		t.Fatalf("resumed generation = %d, want %d", resumed.Generation(), revision.Generation())
	}
}

func TestTableLineageRevisionCoordinatorResumeCheckpointMissing(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableLineageRevisionCheckpointStore()
	revision, found, err := coordinator.ResumeCheckpoint(context.Background(), store, "missing", 1)
	if err != nil || found || revision != nil {
		t.Fatalf("ResumeCheckpoint(missing) = (%v,%v,%v), want (nil,false,nil)", revision, found, err)
	}
}
