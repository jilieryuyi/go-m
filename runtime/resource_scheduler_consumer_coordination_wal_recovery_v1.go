package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
)

// ResourceRecoveryTaskConsumerWALReplayTargetV1 identifies the authoritative
// effect identity and ownership token associated with one durable WAL frame.
// The resolver is application-owned because v1 WAL frames intentionally store
// opaque payloads rather than duplicating mutable ownership metadata.
type ResourceRecoveryTaskConsumerWALReplayTargetV1 struct {
	Token ResourceRecoveryTaskConsumerOwnershipToken
	EffectID string
}

// ResourceRecoveryTaskConsumerWALReplayResolverV1 resolves an opaque WAL frame
// to its original effect identity and ownership token.
//
// The resolver MUST be deterministic across process restarts for a given
// durable frame. It must recover the original EffectID and ownership epoch,
// not substitute the currently active owner or generate a new effect identity.
// Applications should derive this information from immutable frame payload
// fields or a durable, versioned lookup keyed by the frame's stable identity.
// If this mapping changes after a commit, recovery detects the conflict; if it
// changes before the first commit, the application resolver is the authority
// and must preserve the original mapping itself.
type ResourceRecoveryTaskConsumerWALReplayResolverV1 func(
	ResourceRecoveryTaskConsumerWALFrameV1,
) (ResourceRecoveryTaskConsumerWALReplayTargetV1, error)

// ResourceRecoveryTaskConsumerWALRecoveryReportV1 summarizes a deterministic
// replay pass. Replayed counts newly committed frames; AlreadyCommitted counts
// frames whose exact sequence and payload were already present in coordination.
type ResourceRecoveryTaskConsumerWALRecoveryReportV1 struct {
	Frames int
	Replayed int
	AlreadyCommitted int
	LastSequence uint64
	Checkpoint *ResourceRecoveryTaskConsumerWALCheckpointV1
	CheckpointChain *ResourceRecoveryTaskConsumerWALCheckpointChainV1
}

// ResourceRecoveryTaskConsumerWALRecoveryV1 scans and reconciles a WAL against
// the authoritative coordination store. It never truncates or rewrites the WAL.
type ResourceRecoveryTaskConsumerWALRecoveryV1 struct {
	Committer *ResourceRecoveryTaskConsumerWALCommitterV1
	Resolver ResourceRecoveryTaskConsumerWALReplayResolverV1
}

func validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(
	ctx context.Context, committer *ResourceRecoveryTaskConsumerWALCommitterV1,
) error {
	if committer == nil { return fmt.Errorf("nil WAL committer") }
	if err := committer.validateStreamBinding(); err != nil { return err }
	if committer.StreamID == "" { return nil }
	validator, ok := committer.Coordination.(interface {
		ValidateWALStreamIdentity(context.Context, string, string, string) error
	})
	if !ok { return fmt.Errorf("coordination committer does not support WAL stream identity validation") }
	return validator.ValidateWALStreamIdentity(ctx, committer.StreamID, committer.WALInstanceID, committer.WALPath)
}

// RecoverBytes validates the entire WAL byte stream before applying any replay.
// A torn tail or corrupt frame aborts the pass; callers must use the file WAL's
// open/recovery path to repair an incomplete tail before invoking this method.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) RecoverBytes(
	ctx context.Context,
	data []byte,
) (ResourceRecoveryTaskConsumerWALRecoveryReportV1, error) {
	return r.recoverBytes(ctx, data, 0)
}

func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) recoverBytes(
	ctx context.Context,
	data []byte,
	skipThrough uint64,
) (ResourceRecoveryTaskConsumerWALRecoveryReportV1, error) {
	var report ResourceRecoveryTaskConsumerWALRecoveryReportV1
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return report, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return report, fmt.Errorf("nil WAL recovery context") }
	if err := ctx.Err(); err != nil { return report, err }
	if err := validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(ctx, r.Committer); err != nil {
		return report, fmt.Errorf("validate WAL recovery file identity: %w", err)
	}

	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil {
		return report, fmt.Errorf("scan WAL: %w", err)
	}
	if consumed != len(data) {
		return report, fmt.Errorf("scan WAL consumed %d of %d bytes", consumed, len(data))
	}
	report.Frames = len(frames)
	for _, frame := range frames {
		if err := ctx.Err(); err != nil { return report, err }
		report.LastSequence = frame.Sequence
		if frame.Sequence <= skipThrough {
			report.AlreadyCommitted++
			continue
		}
		target, err := r.Resolver(frame)
		if err != nil { return report, fmt.Errorf("resolve WAL sequence %d: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return report, fmt.Errorf("resolve WAL sequence %d: invalid ownership token: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return report, fmt.Errorf("resolve WAL sequence %d: empty effect ID", frame.Sequence) }

		existing, found, err := coordinationWALCommitLookup(ctx, r.Committer.Coordination, r.Committer.StreamID, target.Token.GroupID, target.Token.TaskID, frame.Sequence)
		if err != nil { return report, fmt.Errorf("lookup WAL sequence %d: %w", frame.Sequence, err) }
		if found {
			if existing.EffectID != target.EffectID || !bytes.Equal(existing.Payload, frame.Payload) {
				return report, fmt.Errorf("WAL sequence %d conflicts with committed effect %q", frame.Sequence, existing.EffectID)
			}
			// The effect record is the durable authority for the ownership epoch
			// that originally committed this frame. A resolver must not silently
			// rebind an old frame to the current owner after a rebalance.
			if existing.ConsumerID != target.Token.ConsumerID ||
				existing.AssignmentEpoch != target.Token.AssignmentEpoch ||
				existing.MemberGeneration != target.Token.MemberGeneration ||
				existing.LeaseGeneration != target.Token.LeaseGeneration {
				return report, fmt.Errorf("WAL sequence %d resolves to ownership different from its committed owner", frame.Sequence)
			}
			report.AlreadyCommitted++
		} else {
			if err := r.Committer.ReplayFrame(ctx, target.Token, frame, target.EffectID); err != nil {
				return report, fmt.Errorf("replay WAL sequence %d: %w", frame.Sequence, err)
			}
			report.Replayed++
		}
	}
	return report, nil
}

// RecoverAndCheckpoint performs a complete idempotent reconciliation first,
// then commits the exact WAL byte-prefix digest and last sequence in the same
// authoritative coordination snapshot. It never truncates the WAL.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) RecoverAndCheckpoint(
	ctx context.Context, streamID string, data []byte,
) (ResourceRecoveryTaskConsumerWALRecoveryReportV1, error) {
	var report ResourceRecoveryTaskConsumerWALRecoveryReportV1
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return report, err }
	if r != nil && r.Committer != nil && r.Committer.StreamID != "" && r.Committer.StreamID != streamID { return report, fmt.Errorf("WAL committer stream ID %q does not match checkpoint stream %q", r.Committer.StreamID, streamID) }
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return report, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return report, fmt.Errorf("nil WAL recovery context") }
	if err := ctx.Err(); err != nil { return report, err }
	if err := validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(ctx, r.Committer); err != nil {
		return report, fmt.Errorf("validate WAL checkpoint file identity: %w", err)
	}
	checkpointer, ok := r.Committer.Coordination.(interface {
		commitWALCheckpoint(context.Context, string, uint64, [32]byte) error
		GetWALCheckpoint(context.Context, string) (ResourceRecoveryTaskConsumerWALCheckpointV1, bool, error)
	})
	if !ok { return report, fmt.Errorf("coordination committer does not support WAL checkpoints") }
	var skipThrough uint64
	if previous, found, err := checkpointer.GetWALCheckpoint(ctx, streamID); err != nil {
		return report, err
	} else if found {
		frames, consumed, decodeErr := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
		if decodeErr != nil || consumed != len(data) {
			if decodeErr != nil { return report, fmt.Errorf("validate WAL against checkpoint: %w", decodeErr) }
			return report, fmt.Errorf("validate WAL against checkpoint: consumed %d of %d bytes", consumed, len(data))
		}
		offset := 0
		matched := false
		for _, frame := range frames {
			offset += resourceRecoveryTaskConsumerWALHeaderSizeV1 + len(frame.Payload)
			if frame.Sequence == previous.ThroughSequence {
				matched = true
				if sha256.Sum256(data[:offset]) != previous.WALPrefixHash {
					return report, fmt.Errorf("WAL prefix digest does not match checkpoint at sequence %d", previous.ThroughSequence)
				}
				break
			}
		}
		if !matched { return report, fmt.Errorf("WAL stream does not contain checkpoint sequence %d", previous.ThroughSequence) }
		skipThrough = previous.ThroughSequence
	}
	report, err := r.recoverBytes(ctx, data, skipThrough)
	if err != nil { return report, err }
	if report.Frames == 0 || report.LastSequence == 0 {
		return report, fmt.Errorf("cannot checkpoint an empty WAL stream")
	}
	prefixHash := sha256.Sum256(data)
	if err := checkpointer.commitWALCheckpoint(ctx, streamID, report.LastSequence, prefixHash); err != nil {
		return report, fmt.Errorf("commit WAL checkpoint through sequence %d: %w", report.LastSequence, err)
	}
	checkpoint, found, err := checkpointer.GetWALCheckpoint(ctx, streamID)
	if err != nil { return report, err }
	if !found || checkpoint.ThroughSequence != report.LastSequence || checkpoint.WALPrefixHash != prefixHash {
		return report, fmt.Errorf("WAL checkpoint verification failed after commit")
	}
	report.Checkpoint = &checkpoint
	return report, nil
}

// coordinationWALCommitLookup keeps recovery dependent on the query capability
// rather than a concrete v2 adapter type.
type resourceRecoveryTaskConsumerWALCommitLookupV1 interface {
	GetWALCommit(context.Context, string, string, uint64) (ResourceRecoveryTaskConsumerFencedEffect, bool, error)
}

func coordinationWALCommitLookup(
	ctx context.Context,
	committer ResourceRecoveryTaskConsumerWALFencedCommitterV1,
	streamID, groupID, taskID string,
	sequence uint64,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if streamID != "" {
		lookup, ok := committer.(interface {
			GetWALCommitStream(context.Context, string, string, string, uint64) (ResourceRecoveryTaskConsumerFencedEffect, bool, error)
		})
		if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("coordination committer does not support stream-aware WAL commit lookup") }
		return lookup.GetWALCommitStream(ctx, groupID, taskID, streamID, sequence)
	}
	lookup, ok := committer.(resourceRecoveryTaskConsumerWALCommitLookupV1)
	if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("coordination committer does not support WAL commit lookup") }
	return lookup.GetWALCommit(ctx, groupID, taskID, sequence)
}
