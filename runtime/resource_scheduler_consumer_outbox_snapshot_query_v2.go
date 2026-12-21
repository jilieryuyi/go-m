package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
)

type resourceRecoveryTaskConsumerOutboxSnapshotCursorV1 struct {
	Version  uint8                              `json:"v"`
	Revision uint64                             `json:"r"`
	State    ResourceRecoveryTaskConsumerOutboxState `json:"s"`
	LastID   string                             `json:"i"`
}

// ListOutboxSnapshotPage reads one revision-bound page. A continuation cursor
// is rejected after any coordination snapshot mutation, preventing callers
// from silently combining pages from different revisions.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ListOutboxSnapshotPage(
	ctx context.Context,
	state ResourceRecoveryTaskConsumerOutboxState,
	cursor string,
	limit int,
) (ResourceRecoveryTaskConsumerOutboxPage, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if limit <= 0 || limit > 1000 {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox page limit must be between 1 and 1000")
	}
	if err := validateOutboxQueryState(state); err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, err
	}

	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, err
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("invalid coordination snapshot: %w", err)
	}

	lastID := ""
	if cursor != "" {
		raw, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("invalid outbox cursor encoding: %w", decodeErr)
		}
		var decoded resourceRecoveryTaskConsumerOutboxSnapshotCursorV1
		if decodeErr := json.Unmarshal(raw, &decoded); decodeErr != nil {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("invalid outbox cursor: %w", decodeErr)
		}
		if decoded.Version != 1 || decoded.Revision == 0 || decoded.LastID == "" {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("invalid outbox cursor fields")
		}
		if decoded.State != state {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox cursor state does not match query")
		}
		if decoded.Revision != snapshot.Revision {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox snapshot changed: cursor revision %d, current revision %d", decoded.Revision, snapshot.Revision)
		}
		lastID = decoded.LastID
	}

	// Legacy snapshots without an index are served through a temporary
	// derived index; the next successful mutation persists it atomically.
	if snapshot.OutboxIndex == nil {
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&snapshot)
	}
	ids := snapshot.OutboxIndex.ByID
	if state != "" {
		ids = snapshot.OutboxIndex.ByState[state]
	}
	start := 0
	if lastID != "" {
		start = sort.Search(len(ids), func(i int) bool { return ids[i].ID > lastID })
	}
	end := start + limit + 1
	if end > len(ids) {
		end = len(ids)
	}
	records := make([]ResourceRecoveryTaskConsumerOutboxRecord, 0, end-start)
	for _, entry := range ids[start:end] {
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox index position %d is out of range", entry.Position)
		}
		record := snapshot.Outbox[entry.Position]
		if record.ID != entry.ID {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("outbox index entry %q points to record %q", entry.ID, record.ID)
		}
		records = append(records, cloneResourceRecoveryTaskConsumerOutboxRecord(record))
	}

	page := ResourceRecoveryTaskConsumerOutboxPage{Records: records, Revision: snapshot.Revision}
	if len(records) > limit {
		page.HasMore = true
		page.Records = records[:limit]
		next := resourceRecoveryTaskConsumerOutboxSnapshotCursorV1{
			Version: 1, Revision: snapshot.Revision, State: state,
			LastID: page.Records[len(page.Records)-1].ID,
		}
		raw, encodeErr := json.Marshal(next)
		if encodeErr != nil {
			return ResourceRecoveryTaskConsumerOutboxPage{}, fmt.Errorf("encode outbox cursor: %w", encodeErr)
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return page, nil
}

func validateOutboxQueryState(state ResourceRecoveryTaskConsumerOutboxState) error {
	if state == "" {
		return nil
	}
	switch state {
	case ResourceRecoveryTaskConsumerOutboxPending,
		ResourceRecoveryTaskConsumerOutboxDelivering,
		ResourceRecoveryTaskConsumerOutboxDelivered,
		ResourceRecoveryTaskConsumerOutboxRetryable,
		ResourceRecoveryTaskConsumerOutboxDeadLetter:
		return nil
	default:
		return fmt.Errorf("unknown outbox state %q", state)
	}
}
