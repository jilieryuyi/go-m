package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
)

// ResourceRecoveryTaskConsumerCoordinationSnapshotV2 is the multi-lease
// coordination schema. Leases are indexed by group and consumer so multiple
// consumers in one group can hold independent fenced leases.
type ResourceRecoveryTaskConsumerCoordinationSnapshotV2 struct {
	Revision uint64 `json:"revision"`
	Groups map[string]ResourceRecoveryTaskConsumerGroupState `json:"groups"`
	Leases map[string]map[string]ResourceRecoveryTaskEventConsumerLease `json:"leases"`
	Owners []ResourceRecoveryTaskConsumerOwnershipToken `json:"owners"`
	Effects []ResourceRecoveryTaskConsumerFencedEffect `json:"effects"`
	Outbox []ResourceRecoveryTaskConsumerOutboxRecord `json:"outbox,omitempty"`
	OutboxIndex *ResourceRecoveryTaskConsumerOutboxIndexV1 `json:"outbox_index,omitempty"`
	WALCheckpoints map[string]ResourceRecoveryTaskConsumerWALCheckpointV1 `json:"wal_checkpoints,omitempty"`
	WALCheckpointChains map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1 `json:"wal_checkpoint_chains,omitempty"`
	WALStreams map[string]ResourceRecoveryTaskConsumerWALStreamV1 `json:"wal_streams,omitempty"`
}

// MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1 converts a v1
// single-lease snapshot without changing its revision or dropping history.
func MigrateResourceRecoveryTaskConsumerCoordinationSnapshotV1(
	in ResourceRecoveryTaskConsumerCoordinationSnapshot,
) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error) {
	if err := validateResourceRecoveryTaskConsumerCoordinationSnapshot(in); err != nil {
		return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("invalid v1 coordination snapshot: %w", err)
	}
	out := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{
		Revision: in.Revision,
		Groups: make(map[string]ResourceRecoveryTaskConsumerGroupState, len(in.Groups)),
		Leases: make(map[string]map[string]ResourceRecoveryTaskEventConsumerLease, len(in.Leases)),
		Owners: append([]ResourceRecoveryTaskConsumerOwnershipToken(nil), in.Owners...),
		Effects: make([]ResourceRecoveryTaskConsumerFencedEffect, len(in.Effects)),
		Outbox: []ResourceRecoveryTaskConsumerOutboxRecord{},
		WALCheckpoints: map[string]ResourceRecoveryTaskConsumerWALCheckpointV1{},
	}
	for id, group := range in.Groups {
		out.Groups[id] = cloneResourceRecoveryTaskConsumerGroupState(group)
	}
	for groupID, lease := range in.Leases {
		out.Leases[groupID] = map[string]ResourceRecoveryTaskEventConsumerLease{
			lease.ConsumerID: lease,
		}
	}
	for i, effect := range in.Effects {
		out.Effects[i] = cloneResourceRecoveryTaskConsumerFencedEffect(effect)
	}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(out); err != nil {
		return ResourceRecoveryTaskConsumerCoordinationSnapshotV2{}, fmt.Errorf("migrated v2 snapshot is invalid: %w", err)
	}
	return out, nil
}

// ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2 validates the
// multi-consumer lease identity and the owner-to-lease/member fencing links.
func ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
) error {
	if snapshot.Groups == nil || snapshot.Leases == nil {
		return fmt.Errorf("v2 coordination groups and leases maps must not be nil")
	}
	for groupID, group := range snapshot.Groups {
		if groupID == "" || group.GroupID != groupID {
			return fmt.Errorf("v2 coordination group key mismatch %q", groupID)
		}
		if err := validateResourceRecoveryTaskConsumerGroupState(group); err != nil {
			return fmt.Errorf("invalid v2 group %q: %w", groupID, err)
		}
	}
	for groupID, leases := range snapshot.Leases {
		if groupID == "" {
			return fmt.Errorf("v2 coordination lease group ID must not be empty")
		}
		if _, ok := snapshot.Groups[groupID]; !ok {
			return fmt.Errorf("v2 lease references missing group %q", groupID)
		}
		for consumerID, lease := range leases {
			if consumerID == "" || lease.GroupID != groupID || lease.ConsumerID != consumerID || lease.Generation == 0 {
				return fmt.Errorf("invalid v2 lease identity for group %q consumer %q", groupID, consumerID)
			}
		}
	}
	owners := make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken, len(snapshot.Owners))
	for _, token := range snapshot.Owners {
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
			return fmt.Errorf("invalid v2 owner: %w", err)
		}
		key := resourceRecoveryTaskConsumerTaskKey{groupID: token.GroupID, taskID: token.TaskID}
		if _, exists := owners[key]; exists {
			return fmt.Errorf("duplicate v2 owner for group %q task %q", token.GroupID, token.TaskID)
		}
		owners[key] = token
		group, exists := snapshot.Groups[token.GroupID]
		if !exists {
			return fmt.Errorf("v2 owner references missing group %q", token.GroupID)
		}
		if token.AssignmentEpoch > group.Epoch {
			return fmt.Errorf("v2 owner assignment epoch exceeds current group epoch")
		}
		if token.AssignmentEpoch == group.Epoch {
			if group.Assignment.Epoch != token.AssignmentEpoch {
				return fmt.Errorf("v2 current-epoch owner has no matching committed assignment")
			}
			assigned := false
			for _, taskID := range group.Assignment.TasksByConsumer[token.ConsumerID] {
				if taskID == token.TaskID { assigned = true; break }
			}
			if !assigned {
				return fmt.Errorf("v2 current-epoch owner task is absent from committed assignment")
			}
		}
		member, exists := group.Members[token.ConsumerID]
		if !exists || member.Generation != token.MemberGeneration {
			return fmt.Errorf("v2 owner references missing or stale member %q", token.ConsumerID)
		}
		lease, exists := snapshot.Leases[token.GroupID][token.ConsumerID]
		if !exists || lease.Generation != token.LeaseGeneration {
			return fmt.Errorf("v2 owner references missing or stale lease for consumer %q", token.ConsumerID)
		}
	}
	effects := make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect, len(snapshot.Effects))
	type walSequenceScope struct { task resourceRecoveryTaskConsumerTaskKey; streamID string }
	walSequences := make(map[walSequenceScope]map[uint64]struct{})
	for _, effect := range snapshot.Effects {
		token := ResourceRecoveryTaskConsumerOwnershipToken{
			GroupID: effect.GroupID, ConsumerID: effect.ConsumerID, TaskID: effect.TaskID,
			AssignmentEpoch: effect.AssignmentEpoch, MemberGeneration: effect.MemberGeneration,
			LeaseGeneration: effect.LeaseGeneration,
		}
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil || effect.EffectID == "" {
			return fmt.Errorf("invalid v2 effect identity")
		}
		if sha256.Sum256(effect.Payload) != effect.PayloadHash {
			return fmt.Errorf("v2 effect payload hash mismatch")
		}
		if effect.WALStreamID != "" {
			if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(effect.WALStreamID, false); err != nil {
				return fmt.Errorf("invalid v2 effect WAL stream identity: %w", err)
			}
		}
		if effect.WALSequence == 0 && effect.WALStreamID != "" {
			return fmt.Errorf("v2 effect has WAL stream identity without a WAL sequence")
		}
		if effect.WALSequence > 0 {
			taskKey := resourceRecoveryTaskConsumerTaskKey{groupID: effect.GroupID, taskID: effect.TaskID}
			scope := walSequenceScope{task: taskKey, streamID: effect.WALStreamID}
			seen := walSequences[scope]
			if seen == nil {
				seen = make(map[uint64]struct{})
				walSequences[scope] = seen
			}
			if _, exists := seen[effect.WALSequence]; exists {
				return fmt.Errorf("duplicate v2 WAL effect sequence %d for stream %q group %q task %q", effect.WALSequence, effect.WALStreamID, effect.GroupID, effect.TaskID)
			}
			seen[effect.WALSequence] = struct{}{}
		}
		key := resourceRecoveryTaskConsumerEffectKey{groupID: effect.GroupID, taskID: effect.TaskID, effectID: effect.EffectID}
		if _, exists := effects[key]; exists {
			return fmt.Errorf("duplicate v2 effect %q", effect.EffectID)
		}
		effects[key] = effect
		owner, exists := owners[resourceRecoveryTaskConsumerTaskKey{groupID: effect.GroupID, taskID: effect.TaskID}]
		if !exists || owner.AssignmentEpoch < effect.AssignmentEpoch ||
			(owner.AssignmentEpoch == effect.AssignmentEpoch &&
				(owner.ConsumerID != effect.ConsumerID || owner.MemberGeneration < effect.MemberGeneration || owner.LeaseGeneration < effect.LeaseGeneration)) {
			return fmt.Errorf("v2 effect has no compatible owner history")
		}
	}

	outboxIDs := make(map[string]struct{}, len(snapshot.Outbox))
	for _, record := range snapshot.Outbox {
		if err := validateResourceRecoveryTaskConsumerOutboxRecord(record); err != nil {
			return fmt.Errorf("invalid v2 outbox record: %w", err)
		}
		if _, exists := outboxIDs[record.ID]; exists {
			return fmt.Errorf("duplicate v2 outbox record %q", record.ID)
		}
		outboxIDs[record.ID] = struct{}{}
		owner, exists := owners[resourceRecoveryTaskConsumerTaskKey{groupID: record.GroupID, taskID: record.TaskID}]
		if !exists || owner.AssignmentEpoch < record.AssignmentEpoch ||
			(owner.AssignmentEpoch == record.AssignmentEpoch &&
				(owner.ConsumerID != record.ConsumerID || owner.MemberGeneration < record.MemberGeneration || owner.LeaseGeneration < record.LeaseGeneration)) {
			return fmt.Errorf("v2 outbox record has no compatible owner history")
		}
		effectKey := resourceRecoveryTaskConsumerEffectKey{
			groupID: record.GroupID, taskID: record.TaskID, effectID: record.EffectID,
		}
		effect, effectFound := effects[effectKey]
		if !effectFound || effect.PayloadHash != record.PayloadHash ||
			effect.ConsumerID != record.ConsumerID || effect.AssignmentEpoch != record.AssignmentEpoch ||
			effect.MemberGeneration != record.MemberGeneration || effect.LeaseGeneration != record.LeaseGeneration {
			return fmt.Errorf("v2 outbox record has no matching fenced effect")
		}
	}
	for streamID, stream := range snapshot.WALStreams {
		if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil {
			return fmt.Errorf("invalid v2 WAL stream key: %w", err)
		}
		if (stream.WALInstanceID == "") != (stream.WALPath == "") {
			return fmt.Errorf("WAL stream %q has incomplete file identity binding", streamID)
		}
		if stream.WALInstanceID != "" {
			decoded, err := hex.DecodeString(stream.WALInstanceID)
			if err != nil || len(decoded) != 32 || stream.WALInstanceID != strings.ToLower(stream.WALInstanceID) {
				return fmt.Errorf("WAL stream %q has malformed file instance identity", streamID)
			}
		}
		if stream.WALPath != "" && (!filepath.IsAbs(stream.WALPath) || filepath.Clean(stream.WALPath) != stream.WALPath) {
			return fmt.Errorf("WAL stream %q has non-canonical WAL path", streamID)
		}
		if stream.StreamID != streamID || stream.Generation != 1 || stream.CreatedAt.IsZero() ||
			stream.UpdatedAt.IsZero() || stream.UpdatedAt.Before(stream.CreatedAt) {
			return fmt.Errorf("invalid v2 WAL stream registry entry %q", streamID)
		}
		switch stream.State {
		case ResourceRecoveryTaskConsumerWALStreamStateActiveV1:
			if !stream.ClosedAt.IsZero() { return fmt.Errorf("active WAL stream %q has a close timestamp", streamID) }
		case ResourceRecoveryTaskConsumerWALStreamStateClosedV1:
			if stream.ClosedAt.IsZero() || stream.ClosedAt.Before(stream.CreatedAt) ||
				!stream.UpdatedAt.Equal(stream.ClosedAt) {
				return fmt.Errorf("closed WAL stream %q has invalid close metadata", streamID)
			}
		default:
			return fmt.Errorf("WAL stream %q has unsupported lifecycle state %q", streamID, stream.State)
		}
	}
	for streamID, checkpoint := range snapshot.WALCheckpoints {
		if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil {
			return fmt.Errorf("invalid v2 WAL checkpoint stream key: %w", err)
		}
		if checkpoint.StreamID != streamID || checkpoint.ThroughSequence == 0 ||
			checkpoint.CoordinationRevision == 0 || checkpoint.CoordinationRevision > snapshot.Revision ||
			checkpoint.WALPrefixHash == ([32]byte{}) || checkpoint.CreatedAt.IsZero() {
			return fmt.Errorf("invalid v2 WAL checkpoint for stream %q", streamID)
		}
	}
	for streamID, checkpoint := range snapshot.WALCheckpointChains {
		if streamID == "" || checkpoint.StreamID != streamID {
			return fmt.Errorf("v2 WAL chain checkpoint stream key mismatch %q", streamID)
		}
		if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(checkpoint, snapshot.Revision); err != nil {
			return fmt.Errorf("invalid v2 WAL chain checkpoint for stream %q: %w", streamID, err)
		}
		stream, streamExists := snapshot.WALStreams[streamID]
		if checkpoint.WALInstanceID != "" ||
			(checkpoint.DigestAlgorithm == resourceRecoveryTaskConsumerWALCheckpointDigestChainV1 && streamExists && stream.WALInstanceID != "") {
			if !streamExists || stream.WALInstanceID != checkpoint.WALInstanceID || stream.WALPath != checkpoint.WALPath {
				return fmt.Errorf("WAL chain checkpoint %q has no matching registered file identity", streamID)
			}
		}
		legacy, exists := snapshot.WALCheckpoints[streamID]
		switch checkpoint.DigestAlgorithm {
		case resourceRecoveryTaskConsumerWALCheckpointDigestLegacyV1:
			if !exists || legacy.ThroughSequence != checkpoint.ThroughSequence ||
				legacy.WALPrefixHash != checkpoint.ChainDigest ||
				legacy.CoordinationRevision != checkpoint.CoordinationRevision ||
				!legacy.CreatedAt.Equal(checkpoint.CreatedAt) {
				return fmt.Errorf("v2 WAL checkpoint representations diverge for stream %q", streamID)
			}
		case resourceRecoveryTaskConsumerWALCheckpointDigestChainV1:
			// Anchored checkpoints supersede the legacy full-prefix record.
			// Keeping both would create two competing authorities for one stream.
			if exists {
				return fmt.Errorf("anchored WAL checkpoint %q must not coexist with a legacy full-prefix checkpoint", streamID)
			}
		default:
			return fmt.Errorf("unsupported WAL checkpoint digest algorithm %q", checkpoint.DigestAlgorithm)
		}
	}
	if err := validateResourceRecoveryTaskConsumerOutboxIndexV1(snapshot); err != nil {
		return fmt.Errorf("invalid v2 outbox index: %w", err)
	}
	return nil
}

// CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2 returns a fully
// detached snapshot, including nested lease maps and effect payloads.
func CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(
	in ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
) ResourceRecoveryTaskConsumerCoordinationSnapshotV2 {
	out := in
	out.Groups = make(map[string]ResourceRecoveryTaskConsumerGroupState, len(in.Groups))
	for id, group := range in.Groups {
		out.Groups[id] = cloneResourceRecoveryTaskConsumerGroupState(group)
	}
	out.Leases = make(map[string]map[string]ResourceRecoveryTaskEventConsumerLease, len(in.Leases))
	for groupID, leases := range in.Leases {
		out.Leases[groupID] = make(map[string]ResourceRecoveryTaskEventConsumerLease, len(leases))
		for consumerID, lease := range leases {
			out.Leases[groupID][consumerID] = lease
		}
	}
	out.Owners = append([]ResourceRecoveryTaskConsumerOwnershipToken(nil), in.Owners...)
	out.Effects = make([]ResourceRecoveryTaskConsumerFencedEffect, len(in.Effects))
	for i, effect := range in.Effects {
		out.Effects[i] = cloneResourceRecoveryTaskConsumerFencedEffect(effect)
	}
	out.Outbox = make([]ResourceRecoveryTaskConsumerOutboxRecord, len(in.Outbox))
	for i, record := range in.Outbox {
		out.Outbox[i] = cloneResourceRecoveryTaskConsumerOutboxRecord(record)
	}
	out.OutboxIndex = cloneResourceRecoveryTaskConsumerOutboxIndexV1(in.OutboxIndex)
	out.WALCheckpoints = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointV1, len(in.WALCheckpoints))
	for streamID, checkpoint := range in.WALCheckpoints {
		out.WALCheckpoints[streamID] = checkpoint
	}
	out.WALCheckpointChains = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1, len(in.WALCheckpointChains))
	for streamID, checkpoint := range in.WALCheckpointChains {
		out.WALCheckpointChains[streamID] = checkpoint
	}
	out.WALStreams = make(map[string]ResourceRecoveryTaskConsumerWALStreamV1, len(in.WALStreams))
	for streamID, stream := range in.WALStreams {
		out.WALStreams[streamID] = stream
	}
	return out
}
