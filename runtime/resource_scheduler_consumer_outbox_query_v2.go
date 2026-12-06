package runtime

import (
	"context"
	"fmt"
	"sort"
)

// ResourceRecoveryTaskConsumerOutboxPage is a stable, detached page of outbox
// records. NextCursor is the last returned ID and is empty when no more records
// are available.
type ResourceRecoveryTaskConsumerOutboxPage struct {
	Revision   uint64
	Records    []ResourceRecoveryTaskConsumerOutboxRecord
	NextCursor string
	HasMore    bool
}

// ListOutboxPage returns records in ascending ID order. State may be empty to
// include every state. The cursor is exclusive, so callers can resume without
// receiving the last record of the previous page again.
//
// Pagination bounds the returned payload, not the underlying snapshot read:
// the current coordination store still loads a complete snapshot.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ListOutboxPage(
	ctx context.Context,
	state ResourceRecoveryTaskConsumerOutboxState,
	afterID string,
	limit int,
) (ResourceRecoveryTaskConsumerOutboxPage, error) {
	if limit <= 0 || limit > 1000 {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox page limit must be between 1 and 1000")
	}
	if state != "" {
		switch state {
		case ResourceRecoveryTaskConsumerOutboxPending,
			ResourceRecoveryTaskConsumerOutboxDelivering,
			ResourceRecoveryTaskConsumerOutboxDelivered,
			ResourceRecoveryTaskConsumerOutboxRetryable,
			ResourceRecoveryTaskConsumerOutboxDeadLetter:
		default:
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("unknown outbox state %q", state)
		}
	}
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, err
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("invalid coordination snapshot: %w", err)
	}
	if snapshot.OutboxIndex == nil {
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&snapshot)
	}
	ids := snapshot.OutboxIndex.ByID
	if state != "" {
		ids = snapshot.OutboxIndex.ByState[state]
	}
	start := 0
	if afterID != "" {
		start = sort.Search(len(ids), func(i int) bool { return ids[i].ID > afterID })
	}
	end := start + limit + 1
	if end > len(ids) {
		end = len(ids)
	}
	filtered := make([]ResourceRecoveryTaskConsumerOutboxRecord, 0, end-start)
	for _, entry := range ids[start:end] {
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox index position %d is out of range", entry.Position)
		}
		record := snapshot.Outbox[entry.Position]
		if record.ID != entry.ID {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox index entry %q points to record %q", entry.ID, record.ID)
		}
		filtered = append(filtered, cloneResourceRecoveryTaskConsumerOutboxRecord(record))
	}
	page := ResourceRecoveryTaskConsumerOutboxPage{Revision: snapshot.Revision}
	if len(filtered) > limit {
		page.HasMore = true
		filtered = filtered[:limit]
		page.NextCursor = filtered[len(filtered)-1].ID
	}
	page.Records = filtered
	return page, nil
}
