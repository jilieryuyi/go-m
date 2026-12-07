package runtime

import (
	"context"
	"fmt"
	"reflect"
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
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return report, err }
	if checkpoints == nil || checkpoints.Store == nil {
		return report, fmt.Errorf("stream ID and anchored WAL checkpoint store are required")
	}
	if r == nil || r.Committer == nil || r.Committer.Coordination == nil || r.Resolver == nil {
		return report, fmt.Errorf("incomplete WAL recovery configuration")
	}
	if err := validateResourceRecoveryTaskConsumerWALRecoveryBindingV1(ctx, r.Committer); err != nil {
		return report, fmt.Errorf("validate anchored WAL recovery file identity: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil {
		return report, fmt.Errorf("validate retained WAL Anchor: %w", err)
	}
	if anchor.StreamID != streamID { return report, fmt.Errorf("retained WAL Anchor stream ID mismatch") }
	if anchor.WALInstanceID != r.Committer.WALInstanceID || anchor.WALPath != r.Committer.WALPath {
		return report, fmt.Errorf("retained WAL Anchor file identity does not match the live WAL committer")
	}
	if r.Committer.StreamID != "" && r.Committer.StreamID != streamID { return report, fmt.Errorf("WAL committer stream ID %q does not match Anchor stream %q", r.Committer.StreamID, streamID) }

	// Replay and checkpoint publication must share one concrete coordination
	// store instance. Merely matching revisions in two independent stores is
	// insufficient: replay could commit effects to one store while the
	// checkpoint CAS certifies another.
	committerValue := reflect.ValueOf(r.Committer.Coordination)
	storeValue := reflect.ValueOf(checkpoints.Store)
	if !committerValue.IsValid() || !storeValue.IsValid() ||
		committerValue.Kind() != reflect.Ptr || storeValue.Kind() != reflect.Ptr ||
		committerValue.IsNil() || storeValue.IsNil() ||
		committerValue.Pointer() != storeValue.Pointer() {
		return report, fmt.Errorf("anchored WAL replay and checkpoint must use the same coordination store instance")
	}

	// Reject a stale or substituted Anchor before replay can produce any
	// coordination side effects. CommitAnchored repeats this check at CAS time
	// to close the race between preflight and checkpoint publication.
	priorSnapshot, err := checkpoints.Store.Load(ctx)
	if err != nil { return report, fmt.Errorf("load coordination snapshot before anchored replay: %w", err) }
	if priorSnapshot.Revision < anchor.SnapshotRevision {
		return report, fmt.Errorf("retained WAL Anchor snapshot revision %d is ahead of current revision %d", anchor.SnapshotRevision, priorSnapshot.Revision)
	}
	through, verifiedFrames, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		anchor.ThroughSequence, anchor.AnchorHash, data,
	)
	if err != nil { return report, fmt.Errorf("verify retained WAL suffix: %w", err) }

	// If the checkpoint CAS committed but its acknowledgement was lost, the
	// current snapshot already contains the exact proof derived from this Anchor.
	// Verify the retained suffix and return success without replaying or
	// attempting to advance the checkpoint a second time.
	if published, ok := priorSnapshot.WALCheckpointChains[streamID]; ok &&
		published.DigestAlgorithm == resourceRecoveryTaskConsumerWALCheckpointDigestChainV1 &&
		published.BaseSequence == anchor.ThroughSequence &&
		published.BaseAnchorHash == anchor.AnchorHash &&
		published.ThroughSequence == through && published.ChainDigest == digest {
		if _, err := VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(published, anchor, data); err != nil {
			return report, fmt.Errorf("verify already-published WAL checkpoint: %w", err)
		}
		report.Frames = int(verifiedFrames)
		report.AlreadyCommitted = int(verifiedFrames)
		report.LastSequence = through
		report.CheckpointChain = &published
		return report, nil
	}

	var priorThrough uint64
	var priorDigest [32]byte
	var priorRevision uint64
	if prior, ok := priorSnapshot.WALCheckpointChains[streamID]; ok {
		priorThrough, priorDigest, priorRevision = prior.ThroughSequence, prior.ChainDigest, prior.CoordinationRevision
	} else if prior, ok := priorSnapshot.WALCheckpoints[streamID]; ok {
		priorThrough, priorDigest, priorRevision = prior.ThroughSequence, prior.WALPrefixHash, prior.CoordinationRevision
	} else {
		return report, fmt.Errorf("retained WAL Anchor has no authoritative prior checkpoint")
	}
	if priorThrough != anchor.ThroughSequence || priorDigest != anchor.WALPrefixHash ||
		priorRevision != anchor.CheckpointRevision {
		return report, fmt.Errorf("retained WAL Anchor does not match authoritative prior checkpoint")
	}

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
	checkpoint.WALInstanceID = r.Committer.WALInstanceID
	checkpoint.WALPath = r.Committer.WALPath
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint); err != nil { return report, err }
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
