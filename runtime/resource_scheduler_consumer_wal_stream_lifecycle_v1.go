package runtime

import (
	"context"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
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

// ClaimWALStreamIdentity atomically reserves a stream for one file-backed WAL
// before the first append. Competing processes using another file identity lose
// the Coordination CAS race and cannot append into the claimed namespace.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ClaimWALStreamIdentity(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	streamID, walInstanceID, walPath string,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return err }
	if len(walInstanceID) != 64 { return fmt.Errorf("WAL instance ID must be a 256-bit hexadecimal identity") }
	if _, err := hex.DecodeString(walInstanceID); err != nil { return fmt.Errorf("invalid WAL instance ID: %w", err) }
	if walInstanceID != strings.ToLower(walInstanceID) { return fmt.Errorf("WAL instance ID must use lowercase hexadecimal") }
	if !filepath.IsAbs(walPath) || filepath.Clean(walPath) != walPath { return fmt.Errorf("WAL path must be canonical and absolute") }
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil { return false, err }
		index, ok := findResourceRecoveryTaskConsumerOwnerV2(snapshot, resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID})
		if !ok || snapshot.Owners[index] != token { return false, fmt.Errorf("stale task ownership token") }
		stream, exists := snapshot.WALStreams[streamID]
		if exists {
			if stream.State != ResourceRecoveryTaskConsumerWALStreamStateActiveV1 { return false, fmt.Errorf("WAL stream %q is closed", streamID) }
			if stream.WALInstanceID != walInstanceID || stream.WALPath != walPath {
				return false, fmt.Errorf("WAL stream %q is already claimed by a different file instance", streamID)
			}
			return false, nil
		}
		for _, previous := range snapshot.Effects {
			if previous.WALStreamID == streamID && previous.WALSequence > 0 {
				return false, fmt.Errorf("WAL stream %q has legacy effects and cannot be claimed without explicit migration", streamID)
			}
		}
		if _, exists := snapshot.WALCheckpoints[streamID]; exists {
			return false, fmt.Errorf("WAL stream %q has legacy checkpoint history and cannot be claimed without explicit migration", streamID)
		}
		if _, exists := snapshot.WALCheckpointChains[streamID]; exists {
			return false, fmt.Errorf("WAL stream %q has checkpoint-chain history and cannot be claimed without explicit migration", streamID)
		}
		if snapshot.WALStreams == nil { snapshot.WALStreams = make(map[string]ResourceRecoveryTaskConsumerWALStreamV1) }
		now := time.Now().UTC()
		snapshot.WALStreams[streamID] = ResourceRecoveryTaskConsumerWALStreamV1{
			StreamID: streamID, State: ResourceRecoveryTaskConsumerWALStreamStateActiveV1,
			Generation: 1, WALInstanceID: walInstanceID, WALPath: walPath,
			CreatedAt: now, UpdatedAt: now,
		}
		return true, nil
	})
}

// ValidateWALStreamIdentity checks that a caller's file identity matches
// the durable registry. Closed streams remain readable for recovery, but an
// unregistered stream with prior effects/checkpoints cannot be adopted silently.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ValidateWALStreamIdentity(
	ctx context.Context, streamID, walInstanceID, walPath string,
) error {
	if s == nil || s.store == nil { return fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return fmt.Errorf("nil WAL stream context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return err }
	if len(walInstanceID) != 64 { return fmt.Errorf("WAL instance ID must be a 256-bit hexadecimal identity") }
	if _, err := hex.DecodeString(walInstanceID); err != nil { return fmt.Errorf("invalid WAL instance ID: %w", err) }
	if !filepath.IsAbs(walPath) || filepath.Clean(walPath) != walPath { return fmt.Errorf("WAL path must be canonical and absolute") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return err }
	if stream, ok := snapshot.WALStreams[streamID]; ok {
		if stream.WALInstanceID != walInstanceID || stream.WALPath != walPath {
			return fmt.Errorf("WAL stream %q is bound to a different file instance", streamID)
		}
		return nil
	}
	for _, effect := range snapshot.Effects {
		if effect.WALStreamID == streamID && effect.WALSequence > 0 {
			return fmt.Errorf("WAL stream %q has legacy effects but no file identity binding", streamID)
		}
	}
	if _, ok := snapshot.WALCheckpoints[streamID]; ok { return fmt.Errorf("WAL stream %q has checkpoint history but no file identity binding", streamID) }
	if _, ok := snapshot.WALCheckpointChains[streamID]; ok { return fmt.Errorf("WAL stream %q has checkpoint-chain history but no file identity binding", streamID) }
	return nil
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
