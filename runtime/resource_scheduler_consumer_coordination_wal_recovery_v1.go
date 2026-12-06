package runtime

import (
	"bytes"
	"context"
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
}

// ResourceRecoveryTaskConsumerWALRecoveryV1 scans and reconciles a WAL against
// the authoritative coordination store. It never truncates or rewrites the WAL.
type ResourceRecoveryTaskConsumerWALRecoveryV1 struct {
	Committer *ResourceRecoveryTaskConsumerWALCommitterV1
	Resolver ResourceRecoveryTaskConsumerWALReplayResolverV1
}

// RecoverBytes validates the entire WAL byte stream before applying any replay.
// A torn tail or corrupt frame aborts the pass; callers must use the file WAL's
// open/recovery path to repair an incomplete tail before invoking this method.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) RecoverBytes(
	ctx context.Context,
	data []byte,
) (ResourceRecoveryTaskConsumerWALRecoveryReportV1, error) {
	var report ResourceRecoveryTaskConsumerWALRecoveryReportV1
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return report, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if ctx == nil { return report, fmt.Errorf("nil WAL recovery context") }
	if err := ctx.Err(); err != nil { return report, err }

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
		target, err := r.Resolver(frame)
		if err != nil { return report, fmt.Errorf("resolve WAL sequence %d: %w", frame.Sequence, err) }
		if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(target.Token); err != nil {
			return report, fmt.Errorf("resolve WAL sequence %d: invalid ownership token: %w", frame.Sequence, err)
		}
		if target.EffectID == "" { return report, fmt.Errorf("resolve WAL sequence %d: empty effect ID", frame.Sequence) }

		existing, found, err := coordinationWALCommitLookup(ctx, r.Committer.Coordination, target.Token.GroupID, target.Token.TaskID, frame.Sequence)
		if err != nil { return report, fmt.Errorf("lookup WAL sequence %d: %w", frame.Sequence, err) }
		if found {
			if existing.EffectID != target.EffectID || !bytes.Equal(existing.Payload, frame.Payload) {
				return report, fmt.Errorf("WAL sequence %d conflicts with committed effect %q", frame.Sequence, existing.EffectID)
			}
			report.AlreadyCommitted++
		} else {
			if err := r.Committer.ReplayFrame(ctx, target.Token, frame, target.EffectID); err != nil {
				return report, fmt.Errorf("replay WAL sequence %d: %w", frame.Sequence, err)
			}
			report.Replayed++
		}
		report.LastSequence = frame.Sequence
	}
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
	groupID, taskID string,
	sequence uint64,
) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	lookup, ok := committer.(resourceRecoveryTaskConsumerWALCommitLookupV1)
	if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("coordination committer does not support WAL commit lookup") }
	return lookup.GetWALCommit(ctx, groupID, taskID, sequence)
}
