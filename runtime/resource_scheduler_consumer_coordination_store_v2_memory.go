package runtime

import (
	"context"
	"fmt"
	"sync"
)

// ResourceRecoveryTaskConsumerCoordinationStoreV2 provides an atomic CAS
// boundary for the multi-consumer lease snapshot schema.
type ResourceRecoveryTaskConsumerCoordinationStoreV2 interface {
	Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error)
	CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error
}

// MemoryResourceRecoveryTaskConsumerCoordinationStoreV2 is the process-local
// reference implementation of the v2 coordination store contract.
type MemoryResourceRecoveryTaskConsumerCoordinationStoreV2 struct {
	mu sync.RWMutex
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2
}

func NewMemoryResourceRecoveryTaskConsumerCoordinationStoreV2() *MemoryResourceRecoveryTaskConsumerCoordinationStoreV2 {
	return &MemoryResourceRecoveryTaskConsumerCoordinationStoreV2{
		snapshot: ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
			Groups: map[string]ResourceRecoveryTaskConsumerGroupState{},
			Leases: map[string]map[string]ResourceRecoveryTaskEventConsumerLease{},
			Owners: []ResourceRecoveryTaskConsumerOwnershipToken{},
			Effects: []ResourceRecoveryTaskConsumerFencedEffect{},
			Outbox: []ResourceRecoveryTaskConsumerOutboxRecord{},
		},
	}
}

func (s *MemoryResourceRecoveryTaskConsumerCoordinationStoreV2) Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error) {
	if s == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil coordination store v2") }
	if ctx == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil coordination context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	s.mu.RLock()
	defer s.mu.RUnlock()
	return CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(s.snapshot), nil
}

func (s *MemoryResourceRecoveryTaskConsumerCoordinationStoreV2) CompareAndSwap(ctx context.Context, expected uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error {
	if s == nil { return fmt.Errorf("nil coordination store v2") }
	if ctx == nil { return fmt.Errorf("nil coordination context") }
	if err := ctx.Err(); err != nil { return err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(next); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if s.snapshot.Revision != expected {
		return fmt.Errorf("coordination revision conflict: expected %d, actual %d", expected, s.snapshot.Revision)
	}
	if expected == ^uint64(0) {
		return fmt.Errorf("coordination revision overflow: cannot advance beyond %d", expected)
	}
	if next.Revision != expected+1 {
		return fmt.Errorf("next coordination revision must equal expected revision plus one")
	}
	s.snapshot = CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(next)
	return nil
}

var (
	_ ResourceRecoveryTaskConsumerCoordinationStoreV2 = (*MemoryResourceRecoveryTaskConsumerCoordinationStoreV2)(nil)
	_ ResourceRecoveryTaskConsumerCoordinationStoreV2 = (*FileResourceRecoveryTaskConsumerCoordinationStoreV2)(nil)
)
