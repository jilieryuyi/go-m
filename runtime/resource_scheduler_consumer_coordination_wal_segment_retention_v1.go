package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

type resourceRecoveryTaskConsumerWALManifestReaderV1 interface {
	Load(context.Context) (ResourceRecoveryTaskConsumerWALManifestV1, error)
}

// resourceRecoveryTaskConsumerWALSegmentEffectKeyV1 identifies the one
// authoritative effect that may account for a frame in a sealed segment.
type resourceRecoveryTaskConsumerWALSegmentEffectKeyV1 struct {
	GroupID string
	TaskID string
	Sequence uint64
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
	manifestStore resourceRecoveryTaskConsumerWALManifestReaderV1,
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
	// Build the authoritative lookup once. The previous nested scan performed
	// O(frames*effects) comparisons for large sealed segments; this index keeps
	// the proof pass linear while retaining duplicate-claim detection.
	effectsByKey := make(map[resourceRecoveryTaskConsumerWALSegmentEffectKeyV1]*ResourceRecoveryTaskConsumerFencedEffect, len(snapshot.Effects))
	for i := range snapshot.Effects {
		effect := &snapshot.Effects[i]
		key := resourceRecoveryTaskConsumerWALSegmentEffectKeyV1{
			GroupID: effect.GroupID, TaskID: effect.TaskID, Sequence: effect.WALSequence,
		}
		if _, exists := effectsByKey[key]; exists {
			effectsByKey[key] = nil // nil marks an ambiguous duplicate claim.
			continue
		}
		effectsByKey[key] = effect
	}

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
		key := resourceRecoveryTaskConsumerWALSegmentEffectKeyV1{
			GroupID: target.Token.GroupID, TaskID: target.Token.TaskID, Sequence: frame.Sequence,
		}
		committed, exists := effectsByKey[key]
		if !exists { return proof, fmt.Errorf("sealed WAL sequence %d has no authoritative effect", frame.Sequence) }
		if committed == nil { return proof, fmt.Errorf("multiple effects claim sealed WAL sequence %d", frame.Sequence) }
		if committed.ConsumerID != target.Token.ConsumerID ||
			committed.AssignmentEpoch != target.Token.AssignmentEpoch ||
			committed.MemberGeneration != target.Token.MemberGeneration ||
			committed.LeaseGeneration != target.Token.LeaseGeneration ||
			committed.EffectID != target.EffectID || committed.PayloadHash != sha256.Sum256(frame.Payload) ||
			!bytes.Equal(committed.Payload, frame.Payload) {
			return proof, fmt.Errorf("sealed WAL sequence %d conflicts with authoritative effect", frame.Sequence)
		}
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
