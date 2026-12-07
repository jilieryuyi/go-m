package runtime

import (
	"context"
	"fmt"
	"time"
)

type ResourceRecoveryTaskConsumerWALStreamStateV1 string

const (
	ResourceRecoveryTaskConsumerWALStreamStateActiveV1 ResourceRecoveryTaskConsumerWALStreamStateV1 = "active"
	ResourceRecoveryTaskConsumerWALStreamStateClosedV1 ResourceRecoveryTaskConsumerWALStreamStateV1 = "closed"
)

// ResourceRecoveryTaskConsumerWALStreamV1 is the durable, immutable identity
// and lifecycle record for one named WAL stream.
type ResourceRecoveryTaskConsumerWALStreamV1 struct {
	StreamID string `json:"stream_id"`
	State ResourceRecoveryTaskConsumerWALStreamStateV1 `json:"state"`
	Generation uint64 `json:"generation"`
	WALInstanceID string `json:"wal_instance_id,omitempty"`
	WALPath string `json:"wal_path,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	ClosedAt time.Time `json:"closed_at,omitempty"`
}

// GetWALStream returns the lifecycle record for a stream, if it has been
// claimed by a stream-aware commit.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetWALStream(
	ctx context.Context, streamID string,
) (ResourceRecoveryTaskConsumerWALStreamV1, bool, error) {
	var zero ResourceRecoveryTaskConsumerWALStreamV1
	if s == nil || s.store == nil { return zero, false, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return zero, false, fmt.Errorf("nil WAL stream context") }
	if err := ctx.Err(); err != nil { return zero, false, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return zero, false, err }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return zero, false, err }
	stream, ok := snapshot.WALStreams[streamID]
	return stream, ok, nil
}

// CloseWALStream permanently closes a claimed stream. The transition is
// serialized by the coordination snapshot CAS, so concurrent commits either
// precede closure or observe the closed state and are rejected. Closed IDs
// are tombstoned and cannot be reopened.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CloseWALStream(
	ctx context.Context, streamID string, closedAt time.Time,
) error {
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return err }
	if closedAt.IsZero() { return fmt.Errorf("WAL stream close time must not be zero") }
	closedAt = closedAt.UTC()
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		stream, ok := snapshot.WALStreams[streamID]
		if !ok { return false, fmt.Errorf("WAL stream %q has not been claimed", streamID) }
		if stream.State == ResourceRecoveryTaskConsumerWALStreamStateClosedV1 {
			if stream.ClosedAt.Equal(closedAt) { return false, nil }
			return false, fmt.Errorf("WAL stream %q is already closed", streamID)
		}
		if stream.State != ResourceRecoveryTaskConsumerWALStreamStateActiveV1 {
			return false, fmt.Errorf("WAL stream %q has invalid lifecycle state %q", streamID, stream.State)
		}
		if closedAt.Before(stream.CreatedAt) || closedAt.Before(stream.UpdatedAt) {
			return false, fmt.Errorf("WAL stream close time precedes its creation or last update")
		}
		stream.State = ResourceRecoveryTaskConsumerWALStreamStateClosedV1
		stream.UpdatedAt = closedAt
		stream.ClosedAt = closedAt
		snapshot.WALStreams[streamID] = stream
		return true, nil
	})
}
