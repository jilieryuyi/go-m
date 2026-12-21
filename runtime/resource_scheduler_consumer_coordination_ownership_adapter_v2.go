package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// coordinationOwnershipConflictRetryLimit bounds optimistic-concurrency
// retries for a single ownership update. Contending workers each win a CAS
// race with probability ~1/N, so a small fixed limit starves under bursts.
const coordinationOwnershipConflictRetryLimit = 512

// ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2 persists owner
// fences and immutable effects in the same v2 snapshot as per-consumer leases.
type ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2 struct {
	store ResourceRecoveryTaskConsumerCoordinationStoreV2
}

func NewResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2, error) {
	if store == nil {
		return nil, fmt.Errorf("nil v2 consumer coordination store")
	}
	return &ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2{store: store}, nil
}

func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) update(
	ctx context.Context,
	change func(*ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error),
) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if ctx == nil {
		return fmt.Errorf("nil v2 coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for attempt := 0; attempt < coordinationOwnershipConflictRetryLimit; attempt++ {
		snapshot, err := s.store.Load(ctx)
		if err != nil {
			return err
		}
		next := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
		changed, err := change(&next)
		if err != nil || !changed {
			return err
		}
		if snapshot.Revision == ^uint64(0) {
			return fmt.Errorf("consumer coordination revision overflow")
		}
		next.Revision = snapshot.Revision + 1
		err = s.store.CompareAndSwap(ctx, snapshot.Revision, next)
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !isResourceRecoveryTaskConsumerCoordinationRevisionConflict(err) {
			return err
		}
		runtime.Gosched()
	}
	return fmt.Errorf("v2 coordination ownership update exceeded conflict retry limit")
}

func findResourceRecoveryTaskConsumerOwnerV2(
	snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	key resourceRecoveryTaskConsumerTaskKey,
) (int, bool) {
	for i := range snapshot.Owners {
		owner := snapshot.Owners[i]
		if owner.GroupID == key.groupID && owner.TaskID == key.taskID {
			return i, true
		}
	}
	return 0, false
}

func validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	now time.Time,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	group, ok := snapshot.Groups[token.GroupID]
	if !ok {
		return fmt.Errorf("consumer group %q does not exist", token.GroupID)
	}
	if group.Epoch != token.AssignmentEpoch || group.Assignment.Epoch != token.AssignmentEpoch {
		return fmt.Errorf("stale assignment epoch")
	}
	if group.Rebalance == nil || group.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted ||
		group.Rebalance.Epoch != group.Epoch || group.Rebalance.Assignment.GroupID != group.GroupID ||
		group.Rebalance.Assignment.Epoch != group.Epoch {
		return fmt.Errorf("consumer group assignment is not committed at the current epoch")
	}
	if group.Assignment.GroupID != group.GroupID {
		return fmt.Errorf("consumer group assignment identity mismatch")
	}
	member, ok := group.Members[token.ConsumerID]
	if !ok || member.Generation != token.MemberGeneration || !member.ExpiresAt.After(now) {
		return fmt.Errorf("stale or expired consumer member generation")
	}
	lease, ok := snapshot.Leases[token.GroupID][token.ConsumerID]
	if !ok || lease.Generation != token.LeaseGeneration || !lease.ExpiresAt.After(now) {
		return ErrResourceRecoveryConsumerLeaseLost
	}
	assigned := false
	for _, taskID := range group.Assignment.TasksByConsumer[token.ConsumerID] {
		if taskID == token.TaskID {
			assigned = true
			break
		}
	}
	if !assigned {
		return fmt.Errorf("consumer %q does not own task %q in committed assignment", token.ConsumerID, token.TaskID)
	}
	return nil
}

// ActivateOwnership installs the active task fence after verifying the
// current committed assignment, live member and that consumer's live lease.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ActivateOwnership(
	ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil {
			return false, err
		}
		key := resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID}
		index, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot, key)
		if exists {
			current := snapshot.Owners[index]
			if token.AssignmentEpoch < current.AssignmentEpoch {
				return false, fmt.Errorf("ownership assignment epoch cannot move backwards")
			}
			if token.AssignmentEpoch == current.AssignmentEpoch {
				if token.ConsumerID != current.ConsumerID {
					return false, fmt.Errorf("task owner cannot change within assignment epoch %d", token.AssignmentEpoch)
				}
				if token.MemberGeneration < current.MemberGeneration || token.LeaseGeneration < current.LeaseGeneration {
					return false, fmt.Errorf("ownership generation cannot move backwards")
				}
				if token.MemberGeneration == current.MemberGeneration && token.LeaseGeneration == current.LeaseGeneration {
					return false, nil
				}
			}
			snapshot.Owners[index] = token
		} else {
			snapshot.Owners = append(snapshot.Owners, token)
		}
		return true, nil
	})
}

// CommitFenced verifies the current token and records the effect in the same
// global CAS operation. Effect IDs are immutable and idempotent per task.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitFenced(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID string,
	payload []byte,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	if effectID == "" {
		return fmt.Errorf("effect ID must not be empty")
	}
	hash := sha256.Sum256(payload)
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil {
			return false, err
		}
		index, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot,
			resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID})
		if !exists || snapshot.Owners[index] != token {
			return false, fmt.Errorf("stale task ownership token")
		}
		for _, previous := range snapshot.Effects {
			if previous.GroupID == token.GroupID && previous.TaskID == token.TaskID && previous.EffectID == effectID {
				if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) {
					return false, fmt.Errorf("effect ID %q was already committed with different payload", effectID)
				}
				return false, nil
			}
		}
		snapshot.Effects = append(snapshot.Effects, ResourceRecoveryTaskConsumerFencedEffect{
			GroupID: token.GroupID, TaskID: token.TaskID, EffectID: effectID,
			ConsumerID: token.ConsumerID, AssignmentEpoch: token.AssignmentEpoch,
			MemberGeneration: token.MemberGeneration, LeaseGeneration: token.LeaseGeneration,
			Payload: append([]byte(nil), payload...), PayloadHash: hash, CommittedAt: time.Now(),
		})
		return true, nil
	})
}

// CommitWALFenced commits a WAL-backed effect at the same authoritative
// snapshot CAS that verifies the current owner token. WALSequence is monotonic
// per group/task and is persisted with the immutable effect so recovery can
// distinguish durable frames already reflected in coordination state.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitWALFenced(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	walSequence uint64,
	effectID string,
	payload []byte,
) error {
	return s.CommitWALFencedStream(ctx, token, "", walSequence, effectID, payload)
}

// CommitWALFencedStream persists the WAL stream identity with the immutable
// effect. Sequence monotonicity and idempotency are scoped to stream + task.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitWALFencedStream(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	streamID string,
	walSequence uint64,
	effectID string,
	payload []byte,
) error {
	return s.CommitWALFencedStreamIdentity(ctx, token, streamID, "", "", walSequence, effectID, payload)
}

// CommitWALFencedStreamIdentity binds a stream to one durable WAL instance and
// canonical path. The binding is immutable and committed atomically with the
// first effect in the stream.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitWALFencedStreamIdentity(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	streamID, walInstanceID, walPath string,
	walSequence uint64,
	effectID string,
	payload []byte,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, true); err != nil { return err }
	if (walInstanceID == "") != (walPath == "") { return fmt.Errorf("WAL instance ID and path must be supplied together") }
	if streamID == "" && walInstanceID != "" { return fmt.Errorf("legacy WAL namespace cannot carry a named file identity") }
	if walInstanceID != "" {
		if len(walInstanceID) != 64 { return fmt.Errorf("WAL instance ID must be a 256-bit hexadecimal identity") }
		if _, err := hex.DecodeString(walInstanceID); err != nil { return fmt.Errorf("invalid WAL instance ID: %w", err) }
		if walInstanceID != strings.ToLower(walInstanceID) { return fmt.Errorf("WAL instance ID must use lowercase hexadecimal") }
		if !filepath.IsAbs(walPath) || filepath.Clean(walPath) != walPath { return fmt.Errorf("WAL path must be canonical and absolute") }
	}
	if walSequence == 0 { return fmt.Errorf("WAL sequence must be greater than zero") }
	if effectID == "" { return fmt.Errorf("effect ID must not be empty") }
	hash := sha256.Sum256(payload)
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, time.Now()); err != nil { return false, err }
		index, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot,
			resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID})
		if !exists || snapshot.Owners[index] != token { return false, fmt.Errorf("stale task ownership token") }
		if streamID != "" {
			registered, registeredOK := snapshot.WALStreams[streamID]
			if !registeredOK && walInstanceID != "" {
				for _, previous := range snapshot.Effects {
					if previous.WALStreamID == streamID && previous.WALSequence > 0 {
						return false, fmt.Errorf("WAL stream %q has legacy effects and cannot be silently bound to a new file identity", streamID)
					}
				}
			}
			if registeredOK {
				if registered.WALInstanceID != walInstanceID || registered.WALPath != walPath {
					return false, fmt.Errorf("WAL stream %q is bound to a different WAL file instance", streamID)
				}
				if registered.WALInstanceID == "" && walInstanceID != "" {
					for _, previous := range snapshot.Effects {
						if previous.WALStreamID == streamID && previous.WALSequence > 0 {
							return false, fmt.Errorf("WAL stream %q has legacy effects and cannot be silently bound to a new file identity", streamID)
						}
					}
				}
			}
		}
		var lastSequence uint64
		for _, previous := range snapshot.Effects {
			if previous.GroupID != token.GroupID || previous.TaskID != token.TaskID || previous.WALStreamID != streamID {
				continue
			}
			if previous.EffectID == effectID {
				if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) ||
					previous.WALSequence != walSequence || previous.WALStreamID != streamID {
					return false, fmt.Errorf("effect ID %q was already committed with different payload or WAL identity", effectID)
				}
				return false, nil
			}
			if previous.WALSequence > lastSequence { lastSequence = previous.WALSequence }
		}
		if walSequence <= lastSequence {
			return false, fmt.Errorf("WAL sequence %d is not greater than committed sequence %d for stream %q task %q", walSequence, lastSequence, streamID, token.TaskID)
		}
		if streamID != "" {
			if snapshot.WALStreams == nil { snapshot.WALStreams = make(map[string]ResourceRecoveryTaskConsumerWALStreamV1) }
			stream, exists := snapshot.WALStreams[streamID]
			now := time.Now().UTC()
			if !exists {
				if walInstanceID != "" {
					for _, previous := range snapshot.Effects {
						if previous.WALStreamID == streamID && previous.WALSequence > 0 {
							return false, fmt.Errorf("WAL stream %q has legacy effects and cannot be silently bound to a new file identity", streamID)
						}
					}
				}
				stream = ResourceRecoveryTaskConsumerWALStreamV1{
					StreamID: streamID, State: ResourceRecoveryTaskConsumerWALStreamStateActiveV1,
					Generation: 1, CreatedAt: now, UpdatedAt: now,
				}
			} else {
				if stream.State != ResourceRecoveryTaskConsumerWALStreamStateActiveV1 {
					return false, fmt.Errorf("WAL stream %q is closed and cannot accept new commits", streamID)
				}
				if stream.WALInstanceID == "" && walInstanceID != "" {
					for _, previous := range snapshot.Effects {
						if previous.WALStreamID == streamID && previous.WALSequence > 0 {
							return false, fmt.Errorf("WAL stream %q has legacy effects and cannot be silently bound to a new file identity", streamID)
						}
					}
				}
				if stream.WALInstanceID != walInstanceID || stream.WALPath != walPath {
					return false, fmt.Errorf("WAL stream %q is bound to a different WAL file instance", streamID)
				}
				if now.Before(stream.UpdatedAt) { now = stream.UpdatedAt }
				stream.UpdatedAt = now
			}
			if walInstanceID != "" {
				stream.WALInstanceID = walInstanceID
				stream.WALPath = walPath
			}
			snapshot.WALStreams[streamID] = stream
		}
		snapshot.Effects = append(snapshot.Effects, ResourceRecoveryTaskConsumerFencedEffect{
			GroupID: token.GroupID, TaskID: token.TaskID, EffectID: effectID,
			ConsumerID: token.ConsumerID, AssignmentEpoch: token.AssignmentEpoch,
			MemberGeneration: token.MemberGeneration, LeaseGeneration: token.LeaseGeneration,
			WALSequence: walSequence, WALStreamID: streamID,
			Payload: append([]byte(nil), payload...), PayloadHash: hash, CommittedAt: time.Now(),
		})
		return true, nil
	})
}

// CommitWALCheckpoint atomically records a fully reconciled WAL prefix in
// the coordination snapshot. The caller must only invoke this after a complete
// scan has verified/replayed every frame through sequence.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) commitWALCheckpoint(
	ctx context.Context, streamID string, sequence uint64, prefixHash [32]byte,
) error {
	if streamID == "" || sequence == 0 { return fmt.Errorf("WAL checkpoint stream and sequence must be non-zero") }
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		if snapshot.WALCheckpoints == nil { snapshot.WALCheckpoints = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointV1) }
		if previous, exists := snapshot.WALCheckpoints[streamID]; exists {
			if sequence < previous.ThroughSequence {
				return false, fmt.Errorf("WAL checkpoint cannot move backwards from %d to %d", previous.ThroughSequence, sequence)
			}
			if sequence == previous.ThroughSequence {
				if prefixHash != previous.WALPrefixHash {
					return false, fmt.Errorf("WAL checkpoint sequence %d has a different prefix hash", sequence)
				}
				if versioned, exists := snapshot.WALCheckpointChains[streamID]; exists {
					if versioned.ThroughSequence != previous.ThroughSequence ||
						versioned.ChainDigest != previous.WALPrefixHash ||
						versioned.CoordinationRevision != previous.CoordinationRevision ||
						!versioned.CreatedAt.Equal(previous.CreatedAt) {
						return false, fmt.Errorf("versioned WAL checkpoint diverges at sequence %d", sequence)
					}
					return false, nil
				}
				// Backfill the versioned identity for a legacy-only snapshot. Keep
				// the original checkpoint revision/time; the enclosing CAS revision
				// advances independently and does not rewrite checkpoint provenance.
				versioned, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
					streamID, previous.ThroughSequence, previous.WALPrefixHash,
					previous.CoordinationRevision, previous.CreatedAt,
				)
				if err != nil { return false, err }
				if snapshot.WALCheckpointChains == nil {
					snapshot.WALCheckpointChains = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1)
				}
				snapshot.WALCheckpointChains[streamID] = versioned
				return true, nil
			}
		}
		if snapshot.Revision == ^uint64(0) { return false, fmt.Errorf("coordination revision overflow") }
		createdAt := time.Now()
		legacy := ResourceRecoveryTaskConsumerWALCheckpointV1{
			StreamID: streamID, ThroughSequence: sequence, WALPrefixHash: prefixHash,
			CoordinationRevision: snapshot.Revision + 1, CreatedAt: createdAt,
		}
		versioned, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
			streamID, sequence, prefixHash, snapshot.Revision+1, createdAt,
		)
		if err != nil { return false, err }
		snapshot.WALCheckpoints[streamID] = legacy
		if snapshot.WALCheckpointChains == nil {
			snapshot.WALCheckpointChains = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1)
		}
		snapshot.WALCheckpointChains[streamID] = versioned
		return true, nil
	})
}

// GetWALCheckpoint returns the persisted checkpoint for one WAL stream.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetWALCheckpoint(
	ctx context.Context, streamID string,
) (ResourceRecoveryTaskConsumerWALCheckpointV1, bool, error) {
	if s == nil || s.store == nil { return ResourceRecoveryTaskConsumerWALCheckpointV1{}, false, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return ResourceRecoveryTaskConsumerWALCheckpointV1{}, false, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerWALCheckpointV1{}, false, err }
	if streamID == "" { return ResourceRecoveryTaskConsumerWALCheckpointV1{}, false, fmt.Errorf("WAL checkpoint stream ID must not be empty") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerWALCheckpointV1{}, false, err }
	checkpoint, ok := snapshot.WALCheckpoints[streamID]
	return checkpoint, ok, nil
}

// GetWALCommit returns the immutable effect associated with one task WAL
// sequence. It is intended for replay scanners deciding whether a durable
// frame has already crossed the coordination commit boundary.
// LoadSnapshot returns one consistent, detached coordination snapshot for
// recovery audits and retention-proof construction.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) LoadSnapshot(
	ctx context.Context,
) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error) {
	if s == nil || s.store == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, err }
	return s.store.Load(ctx)
}

func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetWALCommit(
	ctx context.Context, groupID, taskID string, sequence uint64,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil || s.store == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	if groupID == "" || taskID == "" || sequence == 0 { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("WAL commit lookup identity and sequence must be non-zero") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	for _, effect := range snapshot.Effects {
		if effect.GroupID == groupID && effect.TaskID == taskID &&
			effect.WALStreamID == "" && effect.WALSequence == sequence {
			return cloneResourceRecoveryTaskConsumerFencedEffect(effect), true, nil
		}
	}
	return ResourceRecoveryTaskConsumerFencedEffect{}, false, nil
}

// GetWALCommitStream resolves a frame using its explicit WAL stream identity.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetWALCommitStream(
	ctx context.Context, groupID, taskID, streamID string, sequence uint64,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil || s.store == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	if groupID == "" || taskID == "" || sequence == 0 {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("WAL stream commit lookup identity and sequence must be non-zero")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	var found *ResourceRecoveryTaskConsumerFencedEffect
	for i := range snapshot.Effects {
		effect := &snapshot.Effects[i]
		if effect.GroupID != groupID || effect.TaskID != taskID ||
			effect.WALStreamID != streamID || effect.WALSequence != sequence { continue }
		if found != nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("duplicate WAL stream commit identity") }
		copy := cloneResourceRecoveryTaskConsumerFencedEffect(*effect)
		found = &copy
	}
	if found == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, nil }
	return *found, true, nil
}

// LastCommittedWALSequence returns the largest committed WAL sequence for one
// task. It is a coordination watermark, not proof that all earlier frames were
// committed; callers must still handle sequence gaps during replay.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) LastCommittedWALSequence(
	ctx context.Context, groupID, taskID string,
) (uint64, error) {
	if s == nil || s.store == nil { return 0, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return 0, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return 0, err }
	if groupID == "" || taskID == "" { return 0, fmt.Errorf("WAL commit lookup identity must not be empty") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return 0, err }
	var last uint64
	for _, effect := range snapshot.Effects {
		if effect.GroupID == groupID && effect.TaskID == taskID &&
			effect.WALStreamID == "" && effect.WALSequence > last {
			last = effect.WALSequence
		}
	}
	return last, nil
}

// LastCommittedWALSequenceForStream returns the highest committed sequence
// in one explicit stream namespace for a task.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) LastCommittedWALSequenceForStream(
	ctx context.Context, groupID, taskID, streamID string,
) (uint64, error) {
	if s == nil || s.store == nil { return 0, fmt.Errorf("nil v2 coordination ownership adapter") }
	if ctx == nil { return 0, fmt.Errorf("nil v2 coordination ownership context") }
	if err := ctx.Err(); err != nil { return 0, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return 0, err }
	if groupID == "" || taskID == "" { return 0, fmt.Errorf("WAL stream watermark identity must not be empty") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return 0, err }
	var last uint64
	for _, effect := range snapshot.Effects {
		if effect.GroupID == groupID && effect.TaskID == taskID &&
			effect.WALStreamID == streamID && effect.WALSequence > last {
			last = effect.WALSequence
		}
	}
	return last, nil
}

// GetEffect returns a detached copy of an immutable effect record.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) GetEffect(
	ctx context.Context, groupID, taskID, effectID string,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil || s.store == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership adapter")
	}
	if ctx == nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil v2 coordination ownership context")
	}
	if err := ctx.Err(); err != nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, err
	}
	if groupID == "" || taskID == "" || effectID == "" {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("effect lookup identity must not be empty")
	}
	snapshot, err := s.store.Load(ctx)
	if err != nil {
		return ResourceRecoveryTaskConsumerFencedEffect{}, false, err
	}
	for _, effect := range snapshot.Effects {
		if effect.GroupID == groupID && effect.TaskID == taskID && effect.EffectID == effectID {
			return cloneResourceRecoveryTaskConsumerFencedEffect(effect), true, nil
		}
	}
	return ResourceRecoveryTaskConsumerFencedEffect{}, false, nil
}

var (
	_ ResourceRecoveryTaskConsumerOwnershipActivator = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2)(nil)
	_ ResourceRecoveryTaskConsumerFencedEffectStore = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2)(nil)
)
