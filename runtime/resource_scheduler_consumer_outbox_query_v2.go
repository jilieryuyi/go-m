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
	records, err := s.ListOutbox(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, err
	}
	filtered := make([]ResourceRecoveryTaskConsumerOutboxRecord, 0, len(records))
	for _, record := range records {
		if state != "" && record.State != state {
			continue
		}
		if afterID != "" && record.ID <= afterID {
			continue
		}
		filtered = append(filtered, record)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].ID < filtered[j].ID
	})
	page := ResourceRecoveryTaskConsumerOutboxPage{}
	if len(filtered) > limit {
		page.HasMore = true
		filtered = filtered[:limit]
		page.NextCursor = filtered[len(filtered)-1].ID
	}
	page.Records = filtered
	return page, nil
}
