package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

type benchmarkOutboxSnapshotStoreV2 struct {
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2
}

func (s *benchmarkOutboxSnapshotStoreV2) Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error) {
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err
	}
	return CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(s.snapshot), nil
}

func (s *benchmarkOutboxSnapshotStoreV2) CompareAndSwap(context.Context, uint64, ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error {
	return fmt.Errorf("benchmark snapshot store is read-only")
}

func newBenchmarkOutboxSnapshotV2(size int) ResourceRecoveryTaskConsumerCoordinationSnapshotV2 {
	snapshot := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: 1,
		Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
		Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
		Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
		Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
		Outbox: make([]ResourceRecoveryTaskConsumerOutboxRecord, size),
	}
	payload := []byte("benchmark-outbox-payload-012345")
	for i := 0; i < size; i++ {
		id := fmt.Sprintf("outbox-%09d", i)
		snapshot.Outbox[i] = ResourceRecoveryTaskConsumerOutboxRecord{
			ID: id,
			Payload: append([]byte(nil), payload...),
			State: ResourceRecoveryTaskConsumerOutboxPending,
		}
	}
	rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&snapshot)
	return snapshot
}

func BenchmarkOutboxListPageBySnapshotSize(b *testing.B) {
	ctx := context.Background()
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			store := &benchmarkOutboxSnapshotStoreV2{snapshot: newBenchmarkOutboxSnapshotV2(size)}
			adapter := &ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2{store: store}
			cursor := fmt.Sprintf("outbox-%09d", size/2)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, cursor, 50); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOutboxSnapshotLoadBySnapshotSize(b *testing.B) {
	ctx := context.Background()
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			store := &benchmarkOutboxSnapshotStoreV2{snapshot: newBenchmarkOutboxSnapshotV2(size)}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := store.Load(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOutboxIndexRebuildBySnapshotSize(b *testing.B) {
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			base := newBenchmarkOutboxSnapshotV2(size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				snapshot := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(base)
				rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&snapshot)
			}
		})
	}
}

func newBenchmarkFileOutboxStoreV2(b *testing.B, size int) *FileResourceRecoveryTaskConsumerCoordinationStoreV2 {
	b.Helper()
	ctx := context.Background()
	memory, _, token := newOutboxFixture(b)
	snapshot, err := memory.Load(ctx)
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < size; i++ {
		id := fmt.Sprintf("file-outbox-%09d", i)
		effectID := "file-effect-" + id
		payload := []byte("file-benchmark-payload")
		hash := sha256.Sum256(payload)
		snapshot.Effects = append(snapshot.Effects, ResourceRecoveryTaskConsumerFencedEffect{
			GroupID: token.GroupID, TaskID: token.TaskID, EffectID: effectID,
			ConsumerID: token.ConsumerID, AssignmentEpoch: token.AssignmentEpoch,
			MemberGeneration: token.MemberGeneration, LeaseGeneration: token.LeaseGeneration,
			Payload: append([]byte(nil), payload...), PayloadHash: hash, CommittedAt: now,
		})
		snapshot.Outbox = append(snapshot.Outbox, ResourceRecoveryTaskConsumerOutboxRecord{
			ID: id, GroupID: token.GroupID, TaskID: token.TaskID, EffectID: effectID,
			AssignmentEpoch: token.AssignmentEpoch, ConsumerID: token.ConsumerID,
			MemberGeneration: token.MemberGeneration, LeaseGeneration: token.LeaseGeneration,
			Payload: append([]byte(nil), payload...), PayloadHash: hash,
			State: ResourceRecoveryTaskConsumerOutboxPending,
			AvailableAt: now, CreatedAt: now, UpdatedAt: now,
		})
	}
	rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&snapshot)
	snapshot.Revision = 1
	path := filepath.Join(b.TempDir(), "coordination.json")
	store, err := NewFileResourceRecoveryTaskConsumerCoordinationStoreV2(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := store.CompareAndSwap(ctx, 0, snapshot); err != nil {
		b.Fatalf("seed file snapshot with %d records: %v", size, err)
	}
	return store
}

func BenchmarkOutboxFileStorePageBySnapshotSize(b *testing.B) {
	ctx := context.Background()
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			store := newBenchmarkFileOutboxStoreV2(b, size)
			adapter, err := NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(store)
			if err != nil {
				b.Fatal(err)
			}
			cursor := fmt.Sprintf("file-outbox-%09d", size/2)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, cursor, 50); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkOutboxFileStoreLoadBySnapshotSize(b *testing.B) {
	ctx := context.Background()
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			store := newBenchmarkFileOutboxStoreV2(b, size)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := store.Load(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func BenchmarkOutboxBatchIDResolution(b *testing.B) {
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			snapshot := newBenchmarkOutboxSnapshotV2(size)
			ids := make(map[string]uint64, 32)
			for i := 0; i < 32; i++ {
				ids[fmt.Sprintf("outbox-%09d", size-1-i*17)] = 1
			}
			b.Run("indexed_binary_search", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := findResourceRecoveryTaskConsumerOutboxPositionsV1(&snapshot, ids); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("linear_scan_reference", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					found := make(map[string]int, len(ids))
					for position := range snapshot.Outbox {
						id := snapshot.Outbox[position].ID
						if _, wanted := ids[id]; wanted {
							found[id] = position
						}
					}
					if len(found) != len(ids) {
						b.Fatalf("resolved %d IDs, want %d", len(found), len(ids))
					}
				}
			})
		})
	}
}

func BenchmarkOutboxIncrementalStateIndexTransition(b *testing.B) {
	for _, size := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			base := newBenchmarkOutboxSnapshotV2(size)
			batch := make(map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1, 32)
			for i := 0; i < 32; i++ {
				id := fmt.Sprintf("outbox-%09d", size-1-i*17)
				batch[id] = resourceRecoveryTaskConsumerOutboxStateChangeV1{
					From: ResourceRecoveryTaskConsumerOutboxPending,
					To: ResourceRecoveryTaskConsumerOutboxDelivered,
				}
			}
			positions, err := findResourceRecoveryTaskConsumerOutboxPositionsV1(&base, mapIDsForOutboxBatchV2(batch))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				snapshot := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(base)
				for id, position := range positions {
					snapshot.Outbox[position].State = batch[id].To
				}
				if err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(&snapshot, batch); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func mapIDsForOutboxBatchV2(changes map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1) map[string]uint64 {
	ids := make(map[string]uint64, len(changes))
	for id := range changes {
		ids[id] = 1
	}
	return ids
}


// BenchmarkOutboxMillionRecordPageLookup isolates indexed page retrieval at
// one million canonical records. Snapshot construction is outside the timer.
func BenchmarkOutboxMillionRecordPageLookup(b *testing.B) {
	ctx := context.Background()
	snapshot := newBenchmarkOutboxSnapshotV2(1_000_000)
	store := &benchmarkOutboxSnapshotStoreV2{snapshot: snapshot}
	adapter := &ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2{store: store}
	cursor := "outbox-000500000"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, cursor, 50); err != nil {
			b.Fatal(err)
		}
	}
}


var benchmarkCoordinationSnapshotJSONSinkV2 []byte

// BenchmarkCoordinationSnapshotJSONEncodingByOutboxSize measures the current
// full-snapshot serialization cost independently from filesystem latency.
func BenchmarkCoordinationSnapshotJSONEncodingByOutboxSize(b *testing.B) {
	for _, size := range []int{1000, 10000, 100000, 1000000} {
		b.Run(fmt.Sprintf("records_%d", size), func(b *testing.B) {
			snapshot := newBenchmarkOutboxSnapshotV2(size)
			envelope := resourceRecoveryTaskConsumerCoordinationFileV2{
				Version: 2,
				Snapshot: snapshot,
			}
			b.Run("direct_encode", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					encoded, err := json.Marshal(envelope)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkCoordinationSnapshotJSONSinkV2 = encoded
				}
				b.SetBytes(int64(len(benchmarkCoordinationSnapshotJSONSinkV2)))
			})
			b.Run("deep_clone_then_encode", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					cloned := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
					encoded, err := json.Marshal(resourceRecoveryTaskConsumerCoordinationFileV2{
						Version: 2,
						Snapshot: cloned,
					})
					if err != nil {
						b.Fatal(err)
					}
					benchmarkCoordinationSnapshotJSONSinkV2 = encoded
				}
				b.SetBytes(int64(len(benchmarkCoordinationSnapshotJSONSinkV2)))
			})
		})
	}
}
