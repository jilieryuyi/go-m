package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestMemoryTableLineageRevisionCheckpointStoreRoundTripAndIsolation(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	original := TableLineageRevisionCheckpoint{
		ExecutionContext: "tenant-a",
		Generation:       7,
		State:            TableLineageRevisionCheckpointPrepared,
		Metadata:         map[string]string{"query": "orders", "cursor": "page-4"},
	}
	if err := store.Save(original); err != nil {
		t.Fatal(err)
	}
	original.Metadata["query"] = "mutated-after-save"
	loaded, ok, err := store.Load("tenant-a", 7)
	if err != nil || !ok {
		t.Fatalf("Load() = (%v, %v), want checkpoint", loaded, ok)
	}
	if loaded.Metadata["query"] != "orders" {
		t.Fatalf("stored metadata aliased caller map: %q", loaded.Metadata["query"])
	}
	loaded.Metadata["cursor"] = "mutated-after-load"
	again, ok, err := store.Load("tenant-a", 7)
	if err != nil || !ok {
		t.Fatalf("second Load() = (%v, %v), want checkpoint", again, ok)
	}
	if again.Metadata["cursor"] != "page-4" {
		t.Fatalf("loaded metadata aliases store: %q", again.Metadata["cursor"])
	}
}

func TestMemoryTableLineageRevisionCheckpointStoreIdentityAndListOrder(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	checkpoints := []TableLineageRevisionCheckpoint{
		{ExecutionContext: "z", Generation: 1, State: TableLineageRevisionCheckpointRunning},
		{ExecutionContext: "a", Generation: 2, State: TableLineageRevisionCheckpointCommitted},
		{ExecutionContext: "a", Generation: 1, State: TableLineageRevisionCheckpointPrepared},
	}
	for _, checkpoint := range checkpoints {
		if err := store.Save(checkpoint); err != nil {
			t.Fatal(err)
		}
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	want := []TableLineageRevisionCheckpoint{checkpoints[2], checkpoints[1], checkpoints[0]}
	if len(list) != len(want) {
		t.Fatalf("List() returned %d checkpoints, want %d", len(list), len(want))
	}
	for i := range want {
		if list[i].ExecutionContext != want[i].ExecutionContext || list[i].Generation != want[i].Generation {
			t.Fatalf("List()[%d] identity = (%q,%d), want (%q,%d)", i, list[i].ExecutionContext, list[i].Generation, want[i].ExecutionContext, want[i].Generation)
		}
	}
	deleted, err := store.Delete("a", 1)
	if err != nil || !deleted {
		t.Fatalf("Delete() = (%v,%v), want (true,nil)", deleted, err)
	}
	if _, ok, err := store.Load("a", 1); err != nil || ok {
		t.Fatalf("deleted checkpoint Load() = (%v,%v), want absent", ok, err)
	}
	if _, ok, err := store.Load("a", 2); err != nil || !ok {
		t.Fatalf("deleting one generation affected another: (%v,%v)", ok, err)
	}
}

func TestMemoryTableLineageRevisionCheckpointStoreRejectsInvalidInput(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	invalid := []TableLineageRevisionCheckpoint{
		{ExecutionContext: "", Generation: 1, State: TableLineageRevisionCheckpointRunning},
		{ExecutionContext: "tenant", Generation: 0, State: TableLineageRevisionCheckpointRunning},
		{ExecutionContext: "tenant", Generation: 1, State: "unknown"},
		{ExecutionContext: "tenant", Generation: 1, State: TableLineageRevisionCheckpointRunning, Metadata: map[string]string{"": "bad"}},
	}
	for _, checkpoint := range invalid {
		if err := store.Save(checkpoint); err == nil {
			t.Fatalf("Save(%#v) unexpectedly succeeded", checkpoint)
		}
	}
	if _, _, err := store.Load("", 1); err == nil {
		t.Fatal("Load accepted empty execution context")
	}
	if _, _, err := store.Load("tenant", 0); err == nil {
		t.Fatal("Load accepted zero generation")
	}
}

func TestTableLineageRevisionCheckpointCapturesRevisionIdentity(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryTableLineageRevisionCheckpointStore()
	metadata := map[string]string{"query-hash": "abc123"}
	if err := revision.SaveCheckpoint(store, TableLineageRevisionCheckpointPrepared, metadata); err != nil {
		t.Fatal(err)
	}
	metadata["query-hash"] = "changed"
	checkpoint, ok, err := store.Load(revision.ExecutionContext(), revision.Generation())
	if err != nil || !ok {
		t.Fatalf("Load revision checkpoint = (%v,%v), want checkpoint", ok, err)
	}
	if checkpoint.State != TableLineageRevisionCheckpointPrepared || checkpoint.Metadata["query-hash"] != "abc123" {
		t.Fatalf("unexpected checkpoint snapshot: %#v", checkpoint)
	}
	if checkpoint.Generation != revision.Generation() || checkpoint.ExecutionContext != revision.ExecutionContext() {
		t.Fatalf("checkpoint identity does not match revision: %#v", checkpoint)
	}
}

func TestTableLineageRevisionCheckpointRejectsOpenStateAfterFinish(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-finished-checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	if err := revision.Finish(); err != nil {
		t.Fatal(err)
	}
	if _, err := revision.Checkpoint(TableLineageRevisionCheckpointRunning, nil); err != ErrTableLineageRevisionClosed {
		t.Fatalf("checkpoint after finish = %v, want ErrTableLineageRevisionClosed", err)
	}
	if _, err := revision.Checkpoint(TableLineageRevisionCheckpointCommitted, nil); err != nil {
		t.Fatalf("committed terminal checkpoint after finish failed: %v", err)
	}
}

func TestMemoryTableLineageRevisionCheckpointStoreListIsDetached(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	if err := store.Save(TableLineageRevisionCheckpoint{
		ExecutionContext: "tenant-list",
		Generation:       1,
		State:            TableLineageRevisionCheckpointRunning,
		Metadata:         map[string]string{"k": "v"},
	}); err != nil {
		t.Fatal(err)
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	list[0].Metadata["k"] = "changed"
	again, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again[0].Metadata, map[string]string{"k": "v"}) {
		t.Fatalf("List returned aliased metadata: %#v", again[0].Metadata)
	}
}


func TestTableLineageRevisionCheckpointPreservesCancelledTerminalState(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-cancelled-checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	revision.Cancel()
	checkpoint, err := revision.Checkpoint(TableLineageRevisionCheckpointCancelled, map[string]string{"reason": "superseded"})
	if err != nil {
		t.Fatalf("cancelled terminal checkpoint failed: %v", err)
	}
	if checkpoint.State != TableLineageRevisionCheckpointCancelled {
		t.Fatalf("checkpoint state = %q, want cancelled", checkpoint.State)
	}
	if _, err := revision.Checkpoint(TableLineageRevisionCheckpointCommitted, nil); err != ErrTableLineageRevisionClosed && err != context.Canceled {
		t.Fatalf("cancelled revision accepted committed checkpoint: %v", err)
	}
}

func TestTableLineageRevisionCheckpointRejectsWrongTerminalStateAfterCommit(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	coordinator, err := NewTableLineageRevisionCoordinator(cache)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := coordinator.Begin(context.Background(), "tenant-committed-checkpoint")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := revision.Commit([]TableLineageCacheEntry{{Key: "committed", Value: true}}, nil, "commit"); err != nil {
		t.Fatal(err)
	}
	if _, err := revision.Checkpoint(TableLineageRevisionCheckpointCancelled, nil); err != ErrTableLineageRevisionClosed {
		t.Fatalf("committed revision accepted cancelled checkpoint: %v", err)
	}
	checkpoint, err := revision.Checkpoint(TableLineageRevisionCheckpointCommitted, nil)
	if err != nil || checkpoint.State != TableLineageRevisionCheckpointCommitted {
		t.Fatalf("committed terminal checkpoint = (%#v,%v)", checkpoint, err)
	}
}


func TestMemoryTableLineageRevisionCheckpointStoreEnforcesMonotonicTransitions(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	checkpoint := TableLineageRevisionCheckpoint{
		ExecutionContext: "tenant-transition",
		Generation:       9,
		State:            TableLineageRevisionCheckpointRunning,
	}
	if err := store.Save(checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.State = TableLineageRevisionCheckpointPrepared
	if err := store.Save(checkpoint); err != nil {
		t.Fatalf("running -> prepared failed: %v", err)
	}
	checkpoint.State = TableLineageRevisionCheckpointCommitted
	if err := store.Save(checkpoint); err != nil {
		t.Fatalf("prepared -> committed failed: %v", err)
	}
	checkpoint.State = TableLineageRevisionCheckpointPrepared
	if err := store.Save(checkpoint); !errors.Is(err, ErrTableLineageRevisionCheckpointTransition) {
		t.Fatalf("committed -> prepared error = %v, want transition error", err)
	}
	checkpoint.State = TableLineageRevisionCheckpointCancelled
	if err := store.Save(checkpoint); !errors.Is(err, ErrTableLineageRevisionCheckpointTransition) {
		t.Fatalf("committed -> cancelled error = %v, want transition error", err)
	}
}

func TestMemoryTableLineageRevisionCheckpointStoreAllowsCancellationBeforeCommit(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	checkpoint := TableLineageRevisionCheckpoint{
		ExecutionContext: "tenant-cancel-transition",
		Generation:       3,
		State:            TableLineageRevisionCheckpointRunning,
	}
	if err := store.Save(checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.State = TableLineageRevisionCheckpointPrepared
	if err := store.Save(checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.State = TableLineageRevisionCheckpointCancelled
	if err := store.Save(checkpoint); err != nil {
		t.Fatalf("prepared -> cancelled failed: %v", err)
	}
	checkpoint.State = TableLineageRevisionCheckpointCommitted
	if err := store.Save(checkpoint); !errors.Is(err, ErrTableLineageRevisionCheckpointTransition) {
		t.Fatalf("cancelled -> committed error = %v, want transition error", err)
	}
}


func TestMemoryTableLineageRevisionCheckpointStoreAllowsDirectCommit(t *testing.T) {
	store := NewMemoryTableLineageRevisionCheckpointStore()
	checkpoint := TableLineageRevisionCheckpoint{
		ExecutionContext: "tenant-direct-commit",
		Generation:       11,
		State:            TableLineageRevisionCheckpointRunning,
	}
	if err := store.Save(checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.State = TableLineageRevisionCheckpointCommitted
	if err := store.Save(checkpoint); err != nil {
		t.Fatalf("running -> committed failed: %v", err)
	}
}
