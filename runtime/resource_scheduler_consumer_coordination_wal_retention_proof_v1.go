package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// ResourceRecoveryTaskConsumerWALRetentionProofV1 is an immutable audit result.
// It proves that every frame in one checkpointed WAL prefix has a matching
// authoritative fenced effect in one coordination snapshot revision.
// It does not itself authorize deletion or truncation.
type ResourceRecoveryTaskConsumerWALRetentionProofV1 struct {
	StreamID string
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
	if streamID == "" { return proof, fmt.Errorf("WAL retention proof stream ID must not be empty") }

	reader, ok := r.Committer.Coordination.(resourceRecoveryTaskConsumerCoordinationSnapshotReaderV1)
	if !ok { return proof, fmt.Errorf("coordination committer does not expose consistent snapshots") }
	snapshot, err := reader.LoadSnapshot(ctx)
	if err != nil { return proof, err }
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

		var committed *ResourceRecoveryTaskConsumerFencedEffect
		for i := range snapshot.Effects {
			effect := &snapshot.Effects[i]
			if effect.GroupID == target.Token.GroupID && effect.TaskID == target.Token.TaskID && effect.WALSequence == frame.Sequence {
				if committed != nil { return proof, fmt.Errorf("multiple coordination effects claim WAL sequence %d for task %q", frame.Sequence, target.Token.TaskID) }
				committed = effect
			}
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
		verified++
		if frame.Sequence == checkpoint.ThroughSequence {
			checkpointFound = true
			if sha256.Sum256(data[:offset]) != checkpoint.WALPrefixHash {
				return proof, fmt.Errorf("WAL prefix digest does not match checkpoint at sequence %d", checkpoint.ThroughSequence)
			}
		}
	}
	if !checkpointFound { return proof, fmt.Errorf("WAL does not contain checkpoint sequence %d", checkpoint.ThroughSequence) }

	proof = ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: streamID,
		ThroughSequence: checkpoint.ThroughSequence,
		VerifiedFrames: verified,
		WALPrefixHash: checkpoint.WALPrefixHash,
		CheckpointRevision: checkpoint.CoordinationRevision,
		SnapshotRevision: snapshot.Revision,
	}
	var canonical bytes.Buffer
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(streamID)))
	canonical.WriteString(streamID)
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
	if streamID == "" || anchor.StreamID != streamID { return proof, fmt.Errorf("anchored WAL retention proof stream mismatch") }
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

	for _, frame := range frames {
		if err := ctx.Err(); err != nil { return proof, err }
		target, err := r.Resolver(frame)
		if err != nil { return proof, fmt.Errorf("resolve WAL sequence %d for anchored retention proof: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return proof, fmt.Errorf("invalid owner for WAL sequence %d: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return proof, fmt.Errorf("empty effect ID for WAL sequence %d", frame.Sequence) }
		var committed *ResourceRecoveryTaskConsumerFencedEffect
		for i := range snapshot.Effects {
			effect := &snapshot.Effects[i]
			if effect.GroupID == target.Token.GroupID && effect.TaskID == target.Token.TaskID && effect.WALSequence == frame.Sequence {
				if committed != nil { return proof, fmt.Errorf("multiple coordination effects claim WAL sequence %d for task %q", frame.Sequence, target.Token.TaskID) }
				committed = effect
			}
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
	}
	proof = ResourceRecoveryTaskConsumerWALRetentionProofV1{
		StreamID: streamID, ThroughSequence: checkpoint.ThroughSequence,
		VerifiedFrames: uint64(len(frames)), WALPrefixHash: checkpoint.ChainDigest,
		CheckpointRevision: checkpoint.CoordinationRevision, SnapshotRevision: snapshot.Revision,
	}
	var canonical bytes.Buffer
	_ = binary.Write(&canonical, binary.BigEndian, uint64(len(streamID)))
	canonical.WriteString(streamID)
	_ = binary.Write(&canonical, binary.BigEndian, proof.ThroughSequence)
	_ = binary.Write(&canonical, binary.BigEndian, proof.VerifiedFrames)
	canonical.Write(proof.WALPrefixHash[:])
	_ = binary.Write(&canonical, binary.BigEndian, proof.CheckpointRevision)
	_ = binary.Write(&canonical, binary.BigEndian, proof.SnapshotRevision)
	proof.ProofHash = sha256.Sum256(canonical.Bytes())
	return proof, nil
}
