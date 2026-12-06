package runtime

import (
	"context"
	"fmt"
	"testing"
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
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "outbox-000050000", 50); err != nil {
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
