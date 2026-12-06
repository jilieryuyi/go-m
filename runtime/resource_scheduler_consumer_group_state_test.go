package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConsumerGroupStateMemoryCASAndDetachedSnapshots(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	state := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, UpdatedAt:time.Now(), Members:map[string]ResourceRecoveryTaskConsumerGroupMember{
		"c1": {ConsumerID:"c1", Generation:1, JoinedAt:time.Now(), HeartbeatAt:time.Now(), ExpiresAt:time.Now().Add(time.Minute)},
	}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"c1":{"t1"}}}}
	if err := store.CompareAndSwap(ctx, 0, state); err != nil { t.Fatal(err) }
	loaded, ok, err := store.Load(ctx, "g")
	if err != nil || !ok { t.Fatalf("Load=(%v,%v,%v)", loaded,ok,err) }
	loaded.Members["c1"] = ResourceRecoveryTaskConsumerGroupMember{}
	loaded.Assignment.TasksByConsumer["c1"][0] = "mutated"
	again, _, err := store.Load(ctx, "g")
	if err != nil { t.Fatal(err) }
	if again.Members["c1"].Generation != 1 || again.Assignment.TasksByConsumer["c1"][0] != "t1" { t.Fatal("Load returned mutable internal state") }
	state.Revision = 2
	if err := store.CompareAndSwap(ctx, 0, state); err == nil { t.Fatal("stale revision CAS succeeded") }
}

func TestConsumerGroupStateFilePersistsAndRestores(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "groups.json")
	store, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	state := ResourceRecoveryTaskConsumerGroupState{GroupID:"persisted", Revision:1, Epoch:7, UpdatedAt:time.Now(), Members:map[string]ResourceRecoveryTaskConsumerGroupMember{
		"worker": {ConsumerID:"worker", Generation:3, JoinedAt:time.Now(), HeartbeatAt:time.Now(), ExpiresAt:time.Now().Add(time.Minute)},
	}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"persisted", Epoch:7, TasksByConsumer:map[string][]string{"worker":{"a","b"}}}}
	if err := store.CompareAndSwap(ctx, 0, state); err != nil { t.Fatal(err) }
	reopened, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Load(ctx, "persisted")
	if err != nil || !ok { t.Fatalf("restored Load=(%v,%v,%v)",got,ok,err) }
	if got.Epoch != 7 || got.Members["worker"].Generation != 3 || !reflect.DeepEqual(got.Assignment.TasksByConsumer["worker"], []string{"a","b"}) { t.Fatalf("restored state=%+v",got) }
	state.Revision = 2
	state.Epoch = 6
	if err := reopened.CompareAndSwap(ctx, 1, state); err == nil { t.Fatal("epoch rollback accepted") }
}

func TestConsumerGroupStateConcurrentCASHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"race", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i:=0;i<16;i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := ResourceRecoveryTaskConsumerGroupState{GroupID:"race", Revision:2, Epoch:2, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}}
			if err := store.CompareAndSwap(ctx, 1, next); err == nil { mu.Lock(); wins++; mu.Unlock() }
		}()
	}
	wg.Wait()
	if wins != 1 { t.Fatalf("CAS winners=%d, want exactly one", wins) }
}


func TestConsumerGroupStateStoresRejectRevisionOverflow(t *testing.T) {
	maxRevision := ^uint64(0)
	next := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "overflow",
		Revision: 0,
		Epoch: 1,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{},
	}

	t.Run("memory", func(t *testing.T) {
		store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
		current := cloneResourceRecoveryTaskConsumerGroupState(next)
		current.Revision = maxRevision
		store.groups[current.GroupID] = current

		err := store.CompareAndSwap(context.Background(), maxRevision, next)
		if err == nil || !strings.Contains(err.Error(), "revision overflow") {
			t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
		}
		got, ok, err := store.Load(context.Background(), current.GroupID)
		if err != nil || !ok {
			t.Fatalf("Load = (%v, %v, %v)", got, ok, err)
		}
		if got.Revision != maxRevision {
			t.Fatalf("revision = %d, want %d", got.Revision, maxRevision)
		}
	})

	t.Run("file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "groups.json")
		current := cloneResourceRecoveryTaskConsumerGroupState(next)
		current.Revision = maxRevision
		data, err := json.Marshal(resourceRecoveryTaskConsumerGroupStateFile{
			Version: 1,
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{
				current.GroupID: current,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		store, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
		if err != nil {
			t.Fatal(err)
		}
		err = store.CompareAndSwap(context.Background(), maxRevision, next)
		if err == nil || !strings.Contains(err.Error(), "revision overflow") {
			t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
		}
		reopened, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := reopened.Load(context.Background(), current.GroupID)
		if err != nil || !ok {
			t.Fatalf("reopened Load = (%v, %v, %v)", got, ok, err)
		}
		if got.Revision != maxRevision {
			t.Fatalf("persisted revision = %d, want %d", got.Revision, maxRevision)
		}
	})
}


func TestConsumerGroupStateDirectorySyncReportsOpenFailure(t *testing.T) {
	err := syncConsumerGroupStateDirectory(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "open consumer group state directory") {
		t.Fatalf("directory sync error = %v, want explicit open failure", err)
	}
}
