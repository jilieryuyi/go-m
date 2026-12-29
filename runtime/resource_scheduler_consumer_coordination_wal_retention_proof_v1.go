package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// ResourceRecoveryTaskConsumerWALRetentionProofV1 is an immutable audit result.
// It proves both that every frame in the audited WAL range has a matching
// authoritative fenced effect and that observed tasks have no orphan WAL-backed
// effects in that range, using one coordination snapshot revision.
// It does not itself authorize deletion or truncation.
type ResourceRecoveryTaskConsumerWALRetentionProofV1 struct {
	StreamID string
	WALInstanceID string
	WALPath string
	ThroughSequence uint64
	VerifiedFrames uint64
	WALPrefixHash [32]byte
	CheckpointRevision uint64
	SnapshotRevision uint64
	ProofHash [32]byte
}

type resourceRecoveryTaskConsumerCoordinationSnapshotReaderV1 interface {
	LoadSnapshot(context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshotV2, error)
}

// WAL retention proofs repeatedly resolve WAL frames to committed effects.
// Index one immutable coordination snapshot once so proof verification is
// O(effects + frames), rather than rescanning every effect for every frame.
type resourceRecoveryTaskConsumerWALEffectKeyV1 struct {
	streamID string
	groupID string
	taskID string
	sequence uint64
}

type resourceRecoveryTaskConsumerWALEffectIndexV1 struct {
	byKey      map[resourceRecoveryTaskConsumerWALEffectKeyV1]*ResourceRecoveryTaskConsumerFencedEffect
	duplicates map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{}
}

func newResourceRecoveryTaskConsumerWALEffectIndexV1(
	effects []ResourceRecoveryTaskConsumerFencedEffect,
) resourceRecoveryTaskConsumerWALEffectIndexV1 {
	index := resourceRecoveryTaskConsumerWALEffectIndexV1{
		byKey: make(map[resourceRecoveryTaskConsumerWALEffectKeyV1]*ResourceRecoveryTaskConsumerFencedEffect, len(effects)),
	}
	for i := range effects {
		effect := &effects[i]
		key := resourceRecoveryTaskConsumerWALEffectKeyV1{
			streamID: effect.WALStreamID,
			groupID: effect.GroupID,
			taskID: effect.TaskID,
			sequence: effect.WALSequence,
		}
		if _, exists := index.byKey[key]; exists {
			if index.duplicates == nil {
				index.duplicates = make(map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{})
			}
			index.duplicates[key] = struct{}{}
			continue
		}
		index.byKey[key] = effect
	}
	return index
}

func (index resourceRecoveryTaskConsumerWALEffectIndexV1) lookup(
	streamID string,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	sequence uint64,
) (*ResourceRecoveryTaskConsumerFencedEffect, bool) {
	key := resourceRecoveryTaskConsumerWALEffectKeyV1{
		streamID: streamID,
		groupID: token.GroupID,
		taskID: token.TaskID,
		sequence: sequence,
	}
	if _, duplicate := index.duplicates[key]; duplicate {
		return nil, true
	}
	return index.byKey[key], false
}


// validateResourceRecoveryTaskConsumerWALReverseEffectsV1 checks the reverse
// direction: every checkpoint-range WAL effect for a task observed in this
// stream must have a corresponding frame in the supplied prefix/suffix.
// Legacy non-WAL effects (WALSequence == 0) are intentionally excluded.
func validateResourceRecoveryTaskConsumerWALReverseEffectsV1(
	effects []ResourceRecoveryTaskConsumerFencedEffect,
	observedTasks map[resourceRecoveryTaskConsumerTaskKey]struct{},
	matched map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{},
	streamID string,
	afterSequence, throughSequence uint64,
) error {
	for i := range effects {
		effect := &effects[i]
		if effect.WALStreamID != streamID || effect.WALSequence == 0 || effect.WALSequence <= afterSequence ||
			effect.WALSequence > throughSequence {
			continue
		}
		task := resourceRecoveryTaskConsumerTaskKey{groupID: effect.GroupID, taskID: effect.TaskID}
		if _, observed := observedTasks[task]; !observed {
			continue
		}
		key := resourceRecoveryTaskConsumerWALEffectKeyV1{
			streamID: streamID, groupID: effect.GroupID, taskID: effect.TaskID, sequence: effect.WALSequence,
		}
		if _, exists := matched[key]; !exists {
			return fmt.Errorf(
				"coordination WAL effect %q for task %q at sequence %d has no matching frame in the supplied WAL range",
				effect.EffectID, effect.TaskID, effect.WALSequence,
			)
		}
	}
	return nil
}

// BuildRetentionProof audits the exact checkpointed prefix against one
// consistent coordination snapshot. It is deliberately read-only: callers
// must not infer that a successful proof makes concurrent WAL deletion safe.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) BuildRetentionProof(
	ctx context.Context, streamID string, data []byte,
) (ResourceRecoveryTaskConsumerWALRetentionProofV1, error) {
	var proof ResourceRecoveryTaskConsumerWALRetentionProofV1
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return proof, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return proof, fmt.Errorf("nil WAL retention proof context") }
	if err := ctx.Err(); err != nil { return proof, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return proof, err }
	if r.Committer.StreamID != "" && r.Committer.StreamID != streamID { return proof, fmt.Errorf("WAL committer stream ID %q does not match proof stream %q", r.Committer.StreamID, streamID) }
	if err := validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(ctx, r.Committer); err != nil {
		return proof, fmt.Errorf("validate WAL retention proof file identity: %w", err)
	}

	reader, ok := r.Committer.Coordination.(resourceRecoveryTaskConsumerCoordinationSnapshotReaderV1)
	if !ok { return proof, fmt.Errorf("coordination committer does not expose consistent snapshots") }
	snapshot, err := reader.LoadSnapshot(ctx)
	if err != nil { return proof, err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return proof, fmt.Errorf("invalid coordination snapshot for WAL retention proof: %w", err)
	}
	effectIndex := newResourceRecoveryTaskConsumerWALEffectIndexV1(snapshot.Effects)
	stream, streamExists := snapshot.WALStreams[streamID]
	if r.Committer.WALInstanceID != "" {
		if !streamExists || stream.WALInstanceID != r.Committer.WALInstanceID || stream.WALPath != r.Committer.WALPath {
			return proof, fmt.Errorf("WAL retention proof file identity does not match the registered stream")
		}
	}
	checkpoint, ok := snapshot.WALCheckpoints[streamID]
	if !ok { return proof, fmt.Errorf("WAL stream %q has no committed checkpoint", streamID) }
	if checkpoint.CoordinationRevision == 0 || checkpoint.CoordinationRevision > snapshot.Revision {
		return proof, fmt.Errorf("WAL checkpoint revision %d is invalid for snapshot revision %d", checkpoint.CoordinationRevision, snapshot.Revision)
	}

	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return proof, fmt.Errorf("decode WAL for retention proof: %w", err) }
	if consumed != len(data) { return proof, fmt.Errorf("WAL retention scan consumed %d of %d bytes", consumed, len(data)) }

	offset := 0
	checkpointFound := false
	var verified uint64
	observedTasks := make(map[resourceRecoveryTaskConsumerTaskKey]struct{})
	matchedEffects := make(map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{})
	for i, frame := range frames {
		if err := ctx.Err(); err != nil { return proof, err }
		if frame.Sequence > checkpoint.ThroughSequence { break }
		if i > 0 {
			previous := frames[i-1].Sequence
			if previous > checkpoint.ThroughSequence || previous == ^uint64(0) || frame.Sequence != previous+1 {
				return proof, fmt.Errorf("WAL retention prefix sequence is not contiguous")
			}
		}
		offset += resourceRecoveryTaskConsumerWALHeaderSizeV1 + len(frame.Payload)

		target, err := r.Resolver(frame)
		if err != nil { return proof, fmt.Errorf("resolve WAL sequence %d for retention proof: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return proof, fmt.Errorf("invalid owner for WAL sequence %d: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return proof, fmt.Errorf("empty effect ID for WAL sequence %d", frame.Sequence) }
		taskKey := resourceRecoveryTaskConsumerTaskKey{groupID: target.Token.GroupID, taskID: target.Token.TaskID}
		observedTasks[taskKey] = struct{}{}

		committed, duplicate := effectIndex.lookup(r.Committer.StreamID, target.Token, frame.Sequence)
		if duplicate {
			return proof, fmt.Errorf("multiple coordination effects claim WAL sequence %d for task %q", frame.Sequence, target.Token.TaskID)
		}
		if committed == nil { return proof, fmt.Errorf("WAL sequence %d has no authoritative committed effect", frame.Sequence) }
		payloadHash := sha256.Sum256(frame.Payload)
		if committed.ConsumerID != target.Token.ConsumerID ||
			committed.AssignmentEpoch != target.Token.AssignmentEpoch ||
			committed.MemberGeneration != target.Token.MemberGeneration ||
			committed.LeaseGeneration != target.Token.LeaseGeneration ||
			committed.EffectID != target.EffectID || committed.PayloadHash != payloadHash ||
			!bytes.Equal(committed.Payload, frame.Payload) {
			return proof, fmt.Errorf("WAL sequence %d does not match its authoritative effect", frame.Sequence)
		}
		matchedEffects[resourceRecoveryTaskConsumerWALEffectKeyV1{streamID: r.Committer.StreamID, groupID: target.Token.GroupID, taskID: target.Token.TaskID, sequence: frame.Sequence}] = struct{}{}
		verified++
		if frame.Sequence == checkpoint.ThroughSequence {
			checkpointFound = true
			if sha256.Sum256(data[:offset]) != checkpoint.WALPrefixHash {
				return proof, fmt.Errorf("WAL prefix digest does not match checkpoint at sequence %d", checkpoint.ThroughSequence)
			}
		}
	}
	if !checkpointFound { return proof, fmt.Errorf("WAL does not contain checkpoint sequence %d", checkpoint.ThroughSequence) }
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(snapshot.Effects, observedTasks, matchedEffects, r.Committer.StreamID, 0, checkpoint.ThroughSequence); err != nil {
		return proof, fmt.Errorf("reverse-audit coordination effects against WAL prefix: %w", err)
	}

	proof = ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: streamID,
		WALInstanceID: r.Committer.WALInstanceID,
		WALPath: r.Committer.WALPath,
		ThroughSequence: checkpoint.ThroughSequence,
		VerifiedFrames: verified,
		WALPrefixHash: checkpoint.WALPrefixHash,
		CheckpointRevision: checkpoint.CoordinationRevision,
		SnapshotRevision: snapshot.Revision,
	}
	var canonical bytes.Buffer
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(streamID)))
	canonical.WriteString(streamID)
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(proof.WALInstanceID)))
	canonical.WriteString(proof.WALInstanceID)
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(proof.WALPath)))
	canonical.WriteString(proof.WALPath)
	_ = binary.Write(&canonical, binary.BigEndian, proof.ThroughSequence)
	_ = binary.Write(&canonical, binary.BigEndian, proof.VerifiedFrames)
	canonical.Write(proof.WALPrefixHash[:])
	_ = binary.Write(&canonical, binary.BigEndian, proof.CheckpointRevision)
	_ = binary.Write(&canonical, binary.BigEndian, proof.SnapshotRevision)
	proof.ProofHash = sha256.Sum256(canonical.Bytes())
	return proof, nil
}


// BuildRetentionProofFromAnchor verifies a retained WAL suffix against the
// current anchored checkpoint and one authoritative coordination snapshot.
// Unlike BuildRetentionProof, it never expects deleted full-prefix bytes.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) BuildRetentionProofFromAnchor(
	ctx context.Context,
	streamID string,
	data []byte,
	anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
) (ResourceRecoveryTaskConsumerWALRetentionProofV1, error) {
	var proof ResourceRecoveryTaskConsumerWALRetentionProofV1
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return proof, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return proof, fmt.Errorf("nil anchored WAL retention proof context") }
	if err := ctx.Err(); err != nil { return proof, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return proof, err }
	if anchor.StreamID != streamID { return proof, fmt.Errorf("anchored WAL retention proof stream mismatch") }
	if err := validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(ctx, r.Committer); err != nil {
		return proof, fmt.Errorf("validate anchored WAL retention proof file identity: %w", err)
	}
	if r.Committer.StreamID != "" && r.Committer.StreamID != streamID { return proof, fmt.Errorf("WAL committer stream ID %q does not match proof stream %q", r.Committer.StreamID, streamID) }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil {
		return proof, fmt.Errorf("invalid retained-history Anchor: %w", err)
	}
	reader, ok := r.Committer.Coordination.(resourceRecoveryTaskConsumerCoordinationSnapshotReaderV1)
	if !ok { return proof, fmt.Errorf("coordination committer does not expose consistent snapshots") }
	snapshot, err := reader.LoadSnapshot(ctx)
	if err != nil { return proof, err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return proof, fmt.Errorf("invalid coordination snapshot for anchored retention proof: %w", err)
	}
	effectIndex := newResourceRecoveryTaskConsumerWALEffectIndexV1(snapshot.Effects)
	stream, streamExists := snapshot.WALStreams[streamID]
	if r.Committer.WALInstanceID != "" {
		if !streamExists || stream.WALInstanceID != r.Committer.WALInstanceID || stream.WALPath != r.Committer.WALPath ||
			anchor.WALInstanceID != r.Committer.WALInstanceID || anchor.WALPath != r.Committer.WALPath {
			return proof, fmt.Errorf("anchored WAL retention proof identity does not match the registered stream and Anchor")
		}
	}
	checkpoint, ok := snapshot.WALCheckpointChains[streamID]
	if !ok { return proof, fmt.Errorf("WAL stream %q has no versioned checkpoint", streamID) }
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(checkpoint, snapshot.Revision); err != nil {
		return proof, err
	}
	if _, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint, anchor, data); err != nil {
		return proof, fmt.Errorf("verify anchored WAL checkpoint: %w", err)
	}
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return proof, fmt.Errorf("decode WAL suffix for retention proof: %w", err) }
	if consumed != len(data) { return proof, fmt.Errorf("WAL suffix scan consumed %d of %d bytes", consumed, len(data)) }
	if uint64(len(frames)) == 0 { return proof, fmt.Errorf("anchored WAL retention proof has no frames") }

	observedTasks := make(map[resourceRecoveryTaskConsumerTaskKey]struct{})
	matchedEffects := make(map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{})
	for _, frame := range frames {
		if err := ctx.Err(); err != nil { return proof, err }
		target, err := r.Resolver(frame)
		if err != nil { return proof, fmt.Errorf("resolve WAL sequence %d for anchored retention proof: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return proof, fmt.Errorf("invalid owner for WAL sequence %d: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return proof, fmt.Errorf("empty effect ID for WAL sequence %d", frame.Sequence) }
		taskKey := resourceRecoveryTaskConsumerTaskKey{groupID: target.Token.GroupID, taskID: target.Token.TaskID}
		observedTasks[taskKey] = struct{}{}
		committed, duplicate := effectIndex.lookup(r.Committer.StreamID, target.Token, frame.Sequence)
		if duplicate {
			return proof, fmt.Errorf("multiple coordination effects claim WAL sequence %d for task %q", frame.Sequence, target.Token.TaskID)
		}
		if committed == nil { return proof, fmt.Errorf("WAL sequence %d has no authoritative committed effect", frame.Sequence) }
		if committed.ConsumerID != target.Token.ConsumerID ||
			committed.AssignmentEpoch != target.Token.AssignmentEpoch ||
			committed.MemberGeneration != target.Token.MemberGeneration ||
			committed.LeaseGeneration != target.Token.LeaseGeneration ||
			committed.EffectID != target.EffectID ||
			committed.PayloadHash != sha256.Sum256(frame.Payload) ||
			!bytes.Equal(committed.Payload, frame.Payload) {
			return proof, fmt.Errorf("WAL sequence %d does not match its authoritative effect", frame.Sequence)
		}
		matchedEffects[resourceRecoveryTaskConsumerWALEffectKeyV1{streamID: r.Committer.StreamID, groupID: target.Token.GroupID, taskID: target.Token.TaskID, sequence: frame.Sequence}] = struct{}{}
	}
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(snapshot.Effects, observedTasks, matchedEffects, r.Committer.StreamID, anchor.ThroughSequence, checkpoint.ThroughSequence); err != nil {
		return proof, fmt.Errorf("reverse-audit coordination effects against retained WAL suffix: %w", err)
	}
	proof = ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: streamID, WALInstanceID: r.Committer.WALInstanceID, WALPath: r.Committer.WALPath,
		ThroughSequence: checkpoint.ThroughSequence,
		VerifiedFrames: uint64(len(frames)), WALPrefixHash: checkpoint.ChainDigest,
		CheckpointRevision: checkpoint.CoordinationRevision, SnapshotRevision: snapshot.Revision,
	}
	var canonical bytes.Buffer
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(streamID)))
	canonical.WriteString(streamID)
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(proof.WALInstanceID)))
	canonical.WriteString(proof.WALInstanceID)
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(proof.WALPath)))
	canonical.WriteString(proof.WALPath)
	_ = binary.Write(&canonical, binary.BigEndian, proof.ThroughSequence)
	_ = binary.Write(&canonical, binary.BigEndian, proof.VerifiedFrames)
	canonical.Write(proof.WALPrefixHash[:])
	_ = binary.Write(&canonical, binary.BigEndian, proof.CheckpointRevision)
	_ = binary.Write(&canonical, binary.BigEndian, proof.SnapshotRevision)
	proof.ProofHash = sha256.Sum256(canonical.Bytes())
	return proof, nil
}
