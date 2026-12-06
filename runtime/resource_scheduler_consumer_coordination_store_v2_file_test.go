package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileCoordinationStoreV2MigratesV1OnReadAndWritesV2(t *testing.T) {
	now := time.Now()
	v1 := ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision: 8,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1, UpdatedAt: now,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"worker-a": {ConsumerID: "worker-a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {GroupID: "g", ConsumerID: "worker-a", Generation: 4, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	path := filepath.Join(t.TempDir(), "coordination.json")
	data, err := json.Marshal(resourceRecoveryTaskConsumerCoordinationFile{Version: 1, Snapshot: v1})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }

	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	loaded, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if loaded.Revision != 8 || loaded.Leases["g"]["worker-a"].Generation != 4 {
		t.Fatalf("unexpected migrated snapshot: revision=%d leases=%+v", loaded.Revision, loaded.Leases)
	}
	loaded.Revision++
	if err := store.CompareAndSwap(context.Background(), 8, loaded); err != nil { t.Fatal(err) }

	var envelope struct { Version int `json:"version"` }
	written, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := json.Unmarshal(written, &envelope); err != nil { t.Fatal(err) }
	if envelope.Version != 2 { t.Fatalf("persisted version = %d, want 2", envelope.Version) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("file permissions = %o, want 600", info.Mode().Perm()) }
}

func TestFileCoordinationStoreV2RoundTripsMultipleConsumerLeases(t *testing.T) {
	now := time.Now()
	path := filepath.Join(t.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	next := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
			"g": {
				GroupID: "g", Revision: 1, Epoch: 1,
				Members: map[string]ResourceRecoveryTaskConsumerGroupMember{
					"a": {ConsumerID: "a", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
					"b": {ConsumerID: "b", Generation: 1, JoinedAt: now, HeartbeatAt: now, ExpiresAt: now.Add(time.Hour)},
				},
			},
		},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{
			"g": {
				"a": {GroupID: "g", ConsumerID: "a", Generation: 2, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
				"b": {GroupID: "g", ConsumerID: "b", Generation: 5, ExpiresAt: now.Add(time.Hour), UpdatedAt: now},
			},
		},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
	}
	if err := store.CompareAndSwap(context.Background(), 0, next); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil { t.Fatal(err) }
	got, err := reopened.Load(context.Background())
	if err != nil { t.Fatal(err) }
	if len(got.Leases["g"]) != 2 || got.Leases["g"]["b"].Generation != 5 {
		t.Fatalf("multi-consumer leases did not round-trip: %+v", got.Leases)
	}
}

func TestFileCoordinationStoreV2RejectsUnknownVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coordination.json")
	if err := os.WriteFile(path, []byte("{\"version\":99,\"snapshot\":{}}"), 0600); err != nil { t.Fatal(err) }
	if _, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path); err == nil {
		t.Fatal("unknown snapshot version accepted")
	}
}
