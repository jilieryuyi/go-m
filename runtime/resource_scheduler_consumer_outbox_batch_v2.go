package runtime

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// ClaimOutboxBatch atomically claims up to limit eligible records in one
// coordination update. The persisted state index excludes terminal records
// from candidate selection; record positions restore canonical snapshot order.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ClaimOutboxBatch(
	ctx context.Context, workerID string, lease time.Duration, limit int,
) ([]ResourceRecoveryTaskConsumerOutboxRecord, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if workerID == "" || lease <= 0 {
		return nil, fmt.Errorf("worker ID and positive delivery lease are required")
	}
	if limit <= 0 || limit > 1000 {
		return nil, fmt.Errorf("outbox batch limit must be between 1 and 1000")
	}
	claimed := make([]ResourceRecoveryTaskConsumerOutboxRecord, 0, limit)
	err := s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		claimed = claimed[:0]
		now := time.Now()
		if snapshot.OutboxIndex == nil {
			rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
		}

		// Only Pending, Retryable, and Delivering records can be claimed.
		// Merge their positions into canonical record order so the externally
		// observable selection order remains unchanged from the scan-based path.
		candidates := make([]int, 0,
			len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxPending])+
				len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxRetryable])+
				len(snapshot.OutboxIndex.ByState[ResourceRecoveryTaskConsumerOutboxDelivering]))
		for _, state := range []ResourceRecoveryTaskConsumerOutboxState{
			ResourceRecoveryTaskConsumerOutboxPending,
			ResourceRecoveryTaskConsumerOutboxRetryable,
			ResourceRecoveryTaskConsumerOutboxDelivering,
		} {
			for _, entry := range snapshot.OutboxIndex.ByState[state] {
				if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
					return false, fmt.Errorf("outbox state index position %d is out of range", entry.Position)
				}
				record := snapshot.Outbox[entry.Position]
				if record.ID != entry.ID || record.State != state {
					return false, fmt.Errorf("outbox state index entry %q no longer matches canonical record", entry.ID)
				}
				candidates = append(candidates, entry.Position)
			}
		}
		sort.Ints(candidates)

		changed := false
		stateChanges := make(map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1, limit)
		for _, position := range candidates {
			if len(claimed) == limit {
				break
			}
			record := &snapshot.Outbox[position]
			eligible := (record.State == ResourceRecoveryTaskConsumerOutboxPending ||
				record.State == ResourceRecoveryTaskConsumerOutboxRetryable) && !record.AvailableAt.After(now)
			expired := record.State == ResourceRecoveryTaskConsumerOutboxDelivering &&
				!record.DeliveryLeaseUntil.After(now)
			if !eligible && !expired {
				continue
			}
			if record.Attempts == ^uint64(0) {
				return false, fmt.Errorf("outbox attempt counter overflow for %q", record.ID)
			}
			if record.DeliveryGeneration == ^uint64(0) {
				return false, fmt.Errorf("outbox delivery generation overflow for %q", record.ID)
			}
			previousState := record.State
			record.State = ResourceRecoveryTaskConsumerOutboxDelivering
			stateChanges[record.ID] = resourceRecoveryTaskConsumerOutboxStateChangeV1{From: previousState, To: record.State}
			record.DeliveryOwner = workerID
			record.DeliveryGeneration++
			record.DeliveryLeaseUntil = now.Add(lease)
			record.Attempts++
			record.UpdatedAt = now
			claimed = append(claimed, cloneResourceRecoveryTaskConsumerOutboxRecord(*record))
			changed = true
		}
		if changed {
			if err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(snapshot, stateChanges); err != nil {
				return false, err
			}
		}
		return changed, nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

// AckOutboxBatch acknowledges a set of records in one atomic coordination
// update. Validation is completed for the entire set before any record changes.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) AckOutboxBatch(
	ctx context.Context, workerID string, generations map[string]uint64,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if workerID == "" || len(generations) == 0 || len(generations) > 1000 {
		return fmt.Errorf("worker ID and 1–1000 delivery generations are required")
	}
	for id, generation := range generations {
		if id == "" || generation == 0 {
			return fmt.Errorf("outbox IDs and delivery generations must be non-zero")
		}
	}
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		now := time.Now()
		indices, lookupErr := findResourceRecoveryTaskConsumerOutboxPositionsV1(snapshot, generations)
		if lookupErr != nil {
			return false, lookupErr
		}
		for id, generation := range generations {
			index, ok := indices[id]
			if !ok {
				return false, fmt.Errorf("outbox record %q not found", id)
			}
			record := &snapshot.Outbox[index]
			if record.State != ResourceRecoveryTaskConsumerOutboxDelivering ||
				record.DeliveryOwner != workerID || record.DeliveryGeneration != generation ||
				!record.DeliveryLeaseUntil.After(now) {
				return false, fmt.Errorf("outbox delivery lease lost for %q", id)
			}
		}
		stateChanges := make(map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1, len(generations))
		for id := range generations {
			record := &snapshot.Outbox[indices[id]]
			previousState := record.State
			record.State = ResourceRecoveryTaskConsumerOutboxDelivered
			stateChanges[id] = resourceRecoveryTaskConsumerOutboxStateChangeV1{From: previousState, To: record.State}
			record.DeliveryOwner = ""
			record.DeliveryLeaseUntil = time.Time{}
			record.LastError = ""
			record.UpdatedAt = now
		}
		if err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(snapshot, stateChanges); err != nil {
			return false, err
		}
		return true, nil
	})
}

// RetryOutboxBatch atomically reschedules or dead-letters a set of deliveries.
// A single stale lease rejects the complete batch without partial mutation.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) RetryOutboxBatch(
	ctx context.Context, workerID string, generations map[string]uint64,
	reason string, availableAt time.Time, maxAttempts uint64,
) (map[string]ResourceRecoveryTaskConsumerOutboxState, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if workerID == "" || len(generations) == 0 || len(generations) > 1000 {
		return nil, fmt.Errorf("worker ID and 1–1000 delivery generations are required")
	}
	for id, generation := range generations {
		if id == "" || generation == 0 {
			return nil, fmt.Errorf("outbox IDs and delivery generations must be non-zero")
		}
	}
	states := make(map[string]ResourceRecoveryTaskConsumerOutboxState, len(generations))
	err := s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		states = make(map[string]ResourceRecoveryTaskConsumerOutboxState, len(generations))
		now := time.Now()
		indices, lookupErr := findResourceRecoveryTaskConsumerOutboxPositionsV1(snapshot, generations)
		if lookupErr != nil {
			return false, lookupErr
		}
		for id, generation := range generations {
			index, ok := indices[id]
			if !ok {
				return false, fmt.Errorf("outbox record %q not found", id)
			}
			record := &snapshot.Outbox[index]
			if record.State != ResourceRecoveryTaskConsumerOutboxDelivering ||
				record.DeliveryOwner != workerID || record.DeliveryGeneration != generation ||
				!record.DeliveryLeaseUntil.After(now) {
				return false, fmt.Errorf("outbox delivery lease lost for %q", id)
			}
		}
		stateChanges := make(map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1, len(generations))
		for id := range generations {
			record := &snapshot.Outbox[indices[id]]
			previousState := record.State
			record.DeliveryOwner = ""
			record.DeliveryLeaseUntil = time.Time{}
			record.LastError = reason
			record.UpdatedAt = now
			if maxAttempts > 0 && record.Attempts >= maxAttempts {
				record.State = ResourceRecoveryTaskConsumerOutboxDeadLetter
			} else {
				record.State = ResourceRecoveryTaskConsumerOutboxRetryable
				record.AvailableAt = availableAt
			}
			states[id] = record.State
			stateChanges[id] = resourceRecoveryTaskConsumerOutboxStateChangeV1{From: previousState, To: record.State}
		}
		if err := applyResourceRecoveryTaskConsumerOutboxStateChangesV1(snapshot, stateChanges); err != nil {
			return false, err
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return states, nil
}

// RenewOutboxBatch extends the leases for a complete in-flight batch. It
// preserves delivery generations and rejects the whole renewal if any member
// is missing, expired, owned by another worker, or fenced by a newer claim.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) RenewOutboxBatch(
	ctx context.Context, workerID string, generations map[string]uint64, lease time.Duration,
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if workerID == "" || lease <= 0 || len(generations) == 0 || len(generations) > 1000 {
		return fmt.Errorf("worker ID, positive lease, and 1–1000 delivery generations are required")
	}
	for id, generation := range generations {
		if id == "" || generation == 0 {
			return fmt.Errorf("outbox IDs and delivery generations must be non-zero")
		}
	}
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		now := time.Now()
		indices, lookupErr := findResourceRecoveryTaskConsumerOutboxPositionsV1(snapshot, generations)
		if lookupErr != nil {
			return false, lookupErr
		}
		for id, generation := range generations {
			index, ok := indices[id]
			if !ok {
				return false, fmt.Errorf("outbox record %q not found", id)
			}
			record := &snapshot.Outbox[index]
			if record.State != ResourceRecoveryTaskConsumerOutboxDelivering ||
				record.DeliveryOwner != workerID || record.DeliveryGeneration != generation ||
				!record.DeliveryLeaseUntil.After(now) {
				return false, fmt.Errorf("outbox delivery lease lost for %q", id)
			}
		}
		for id := range generations {
			record := &snapshot.Outbox[indices[id]]
			record.DeliveryLeaseUntil = now.Add(lease)
			record.UpdatedAt = now
		}
		return true, nil
	})
}
