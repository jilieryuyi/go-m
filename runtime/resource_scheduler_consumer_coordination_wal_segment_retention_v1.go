package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

type resourceRecoveryTaskConsumerWALManifestLoaderV1 interface {
	Load(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error)
}

// ResourceRecoveryTaskConsumerWALSegmentRetentionProofV1 binds one sealed
// segment to an immutable manifest generation and one authoritative snapshot.
type ResourceRecoveryTaskConsumerWALSegmentRetentionProofV1 struct {
	StreamID string
	SegmentID string
	ManifestGeneration uint64
	FirstSequence uint64
	LastSequence uint64
	FrameCount uint64
	SegmentSHA256 [32]byte
	CheckpointRevision uint64
	SnapshotRevision uint64
	ProofHash [32]byte
}

// BuildSegmentRetentionProof verifies a sealed segment's file digest, frame
// range and every corresponding fenced effect. It is read-only and does not
// remove the segment or grant deletion permission.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) BuildSegmentRetentionProof(
	ctx context.Context,
	streamID string,
	manifestStore resourceRecoveryTaskConsumerWALManifestLoaderV1,
	directory string,
	segmentID string,
) (ResourceRecoveryTaskConsumerWALSegmentRetentionProofV1, error) {
	var proof ResourceRecoveryTaskConsumerWALSegmentRetentionProofV1
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return proof, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return proof, fmt.Errorf("nil WAL segment retention context") }
	if err := ctx.Err(); err != nil { return proof, err }
	if streamID == "" || segmentID == "" || directory == "" || manifestStore == nil {
		return proof, fmt.Errorf("WAL segment retention arguments must not be empty")
	}
	if r.Committer.StreamID != "" && r.Committer.StreamID != streamID {
		return proof, fmt.Errorf("WAL committer stream ID %q does not match segment proof stream %q", r.Committer.StreamID, streamID)
	}
	manifest, err := manifestStore.Load(ctx)
	if err != nil { return proof, err }
	var segment *ResourceRecoveryTaskConsumerWALSegmentV1
	for i := range manifest.Segments {
		if manifest.Segments[i].ID == segmentID {
			segment = &manifest.Segments[i]
			break
		}
	}
	if segment == nil { return proof, fmt.Errorf("sealed WAL segment %q is absent from manifest", segmentID) }
	data, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentWithLeaseV1(directory, *segment)
	if err != nil { return proof, err }

	snapshotReader, ok := r.Committer.Coordination.(resourceRecoveryTaskConsumerCoordinationSnapshotReaderV1)
	if !ok { return proof, fmt.Errorf("coordination committer does not expose consistent snapshots") }
	snapshot, err := snapshotReader.LoadSnapshot(ctx)
	if err != nil { return proof, err }
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return proof, fmt.Errorf("invalid coordination snapshot for WAL segment retention proof: %w", err)
	}
	checkpoint, ok := snapshot.WALCheckpoints[streamID]
	if !ok { return proof, fmt.Errorf("WAL stream %q has no committed checkpoint", streamID) }
	if checkpoint.CoordinationRevision == 0 || checkpoint.CoordinationRevision > snapshot.Revision {
		return proof, fmt.Errorf("invalid checkpoint revision %d for snapshot revision %d", checkpoint.CoordinationRevision, snapshot.Revision)
	}
	if checkpoint.ThroughSequence < segment.LastSequence {
		return proof, fmt.Errorf("checkpoint sequence %d does not cover segment end %d", checkpoint.ThroughSequence, segment.LastSequence)
	}
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return proof, fmt.Errorf("decode sealed WAL segment: %w", err) }
	if consumed != len(data) { return proof, fmt.Errorf("sealed WAL segment consumed %d of %d bytes", consumed, len(data)) }
	if uint64(len(frames)) != segment.FrameCount || len(frames) == 0 {
		return proof, fmt.Errorf("sealed WAL segment frame count mismatch")
	}
	if frames[0].Sequence != segment.FirstSequence || frames[len(frames)-1].Sequence != segment.LastSequence {
		return proof, fmt.Errorf("sealed WAL segment sequence range mismatch")
	}
	// Use the same stream-scoped index as full-prefix retention proofs.
	// Group/task/sequence alone is not globally unique: independent WAL streams
	// may legitimately reuse sequence numbers for the same task.
	effectIndex := newResourceRecoveryTaskConsumerWALEffectIndexV1(snapshot.Effects)
	observedTasks := make(map[resourceRecoveryTaskConsumerTaskKey]struct{})
	matchedEffects := make(map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{})

	for i, frame := range frames {
		if err := ctx.Err(); err != nil { return proof, err }
		if i > 0 {
			previous := frames[i-1].Sequence
			if previous == ^uint64(0) || frame.Sequence != previous+1 {
				return proof, fmt.Errorf("sealed WAL segment sequence is not contiguous")
			}
		}
		target, err := r.Resolver(frame)
		if err != nil { return proof, fmt.Errorf("resolve sealed WAL sequence %d: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return proof, fmt.Errorf("invalid owner for sealed WAL sequence %d: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return proof, fmt.Errorf("empty effect ID for sealed WAL sequence %d", frame.Sequence) }
		taskKey := resourceRecoveryTaskConsumerTaskKey{groupID: target.Token.GroupID, taskID: target.Token.TaskID}
		observedTasks[taskKey] = struct{}{}
		committed, duplicate := effectIndex.lookup(streamID, target.Token, frame.Sequence)
		if duplicate { return proof, fmt.Errorf("multiple effects claim WAL stream %q sequence %d for task %q", streamID, frame.Sequence, target.Token.TaskID) }
		if committed == nil { return proof, fmt.Errorf("WAL stream %q sequence %d has no authoritative effect for task %q", streamID, frame.Sequence, target.Token.TaskID) }
		if committed.ConsumerID != target.Token.ConsumerID ||
			committed.AssignmentEpoch != target.Token.AssignmentEpoch ||
			committed.MemberGeneration != target.Token.MemberGeneration ||
			committed.LeaseGeneration != target.Token.LeaseGeneration ||
			committed.EffectID != target.EffectID || committed.PayloadHash != sha256.Sum256(frame.Payload) ||
			!bytes.Equal(committed.Payload, frame.Payload) {
			return proof, fmt.Errorf("sealed WAL sequence %d conflicts with authoritative effect", frame.Sequence)
		}
		matchedEffects[resourceRecoveryTaskConsumerWALEffectKeyV1{
			streamID: streamID, groupID: target.Token.GroupID, taskID: target.Token.TaskID, sequence: frame.Sequence,
		}] = struct{}{}
	}
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(
		snapshot.Effects, observedTasks, matchedEffects, streamID, segment.FirstSequence-1, segment.LastSequence,
	); err != nil {
		return proof, fmt.Errorf("reverse-audit coordination effects against sealed WAL segment: %w", err)
	}
	proof = ResourceRecoveryTaskConsumerWALSegmentRetentionProofV1{
		StreamID:streamID, SegmentID:segment.ID, ManifestGeneration:manifest.Generation,
		FirstSequence:segment.FirstSequence, LastSequence:segment.LastSequence,
		FrameCount:segment.FrameCount, SegmentSHA256:segment.SHA256,
		CheckpointRevision:checkpoint.CoordinationRevision, SnapshotRevision:snapshot.Revision,
	}
	h := sha256.New()
	writeString := func(value string) { _ = binary.Write(h, binary.BigEndian, uint64(len(value))); _, _ = h.Write([]byte(value)) }
	writeUint := func(value uint64) { _ = binary.Write(h, binary.BigEndian, value) }
	writeString(proof.StreamID)
	writeString(proof.SegmentID)
	writeUint(proof.ManifestGeneration)
	writeUint(proof.FirstSequence)
	writeUint(proof.LastSequence)
	writeUint(proof.FrameCount)
	_, _ = h.Write(proof.SegmentSHA256[:])
	writeUint(proof.CheckpointRevision)
	writeUint(proof.SnapshotRevision)
	copy(proof.ProofHash[:], h.Sum(nil))
	return proof, nil
}
