package runtime

import (
	"context"
	"fmt"
	"time"
)

// RecoverAndCheckpointFromAnchor reconciles a retained WAL suffix and commits
// its chain checkpoint in the coordination snapshot CAS. The supplied Anchor
// must be the exact durable boundary left by the preceding retention round.
func (r *ResourceRecoveryTaskConsumerWALRecoveryV1) RecoverAndCheckpointFromAnchor(
	ctx context.Context,
	streamID string,
	data []byte,
	anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	checkpoints *ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1,
) (ResourceRecoveryTaskConsumerWALRecoveryReportV1, error) {
	var report ResourceRecoveryTaskConsumerWALRecoveryReportV1
	if ctx == nil { return report, fmt.Errorf("nil anchored WAL recovery context") }
	if err := ctx.Err(); err != nil { return report, err }
	if streamID == "" || checkpoints == nil || checkpoints.Store == nil {
		return report, fmt.Errorf("stream ID and anchored WAL checkpoint store are required")
	}
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return report, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil {
		return report, fmt.Errorf("validate retained WAL Anchor: %w", err)
	}
	if anchor.StreamID != streamID { return report, fmt.Errorf("retained WAL Anchor stream ID mismatch") }

	through, verifiedFrames, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		anchor.ThroughSequence, anchor.AnchorHash, data,
	)
	if err != nil { return report, fmt.Errorf("verify retained WAL suffix: %w", err) }

	// The suffix proof is complete before replay begins. Replay is idempotent
	// against exact effect identity and payload; a failed replay leaves the
	// previous checkpoint authoritative and can safely be retried.
	report, err = r.recoverBytes(ctx, data, anchor.ThroughSequence)
	if err != nil { return report, err }
	if uint64(report.Frames) != verifiedFrames || report.LastSequence != through {
		return report, fmt.Errorf("WAL replay scan does not match the verified suffix boundary")
	}

	snapshot, err := checkpoints.Store.Load(ctx)
	if err != nil { return report, fmt.Errorf("load coordination snapshot before anchored checkpoint: %w", err) }
	if snapshot.Revision == ^uint64(0) { return report, fmt.Errorf("coordination revision overflow") }
	nextRevision := snapshot.Revision + 1
	now := time.Now().UTC()
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
		streamID, through, anchor.ThroughSequence, anchor.AnchorHash, digest, nextRevision, now,
	)
	if err != nil { return report, err }
	if err := checkpoints.CommitAnchored(ctx, snapshot.Revision, checkpoint, anchor); err != nil {
		return report, fmt.Errorf("commit anchored WAL checkpoint through sequence %d: %w", through, err)
	}
	persisted, found, err := checkpoints.Load(ctx, streamID)
	if err != nil { return report, err }
	if !found || persisted != checkpoint {
		return report, fmt.Errorf("anchored WAL checkpoint verification failed after commit")
	}
	report.CheckpointChain = &persisted
	return report, nil
}
