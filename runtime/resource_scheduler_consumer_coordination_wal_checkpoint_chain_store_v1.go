package runtime

import (
	"context"
	"fmt"
)

// ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1 persists versioned
// WAL checkpoints in the same coordination snapshot CAS as all other
// coordination state. It is the authoritative checkpoint boundary for
// anchor-based suffix recovery.
type ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1 struct {
	Store ResourceRecoveryTaskConsumerCoordinationStoreV2
}

func NewResourceRecoveryTaskConsumerWALCheckpointChainStoreV1(
	store ResourceRecoveryTaskConsumerCoordinationStoreV2,
) (*ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1, error) {
	if store == nil { return nil, fmt.Errorf("nil WAL checkpoint chain coordination store") }
	return &ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1{Store: store}, nil
}

// Load returns a versioned checkpoint. Legacy snapshots that have not yet
// materialized the chain map are exposed through a lossless in-memory wrapper.
func (s *ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1) Load(
	ctx context.Context, streamID string,
) (ResourceRecoveryTaskConsumerWALCheckpointChainV1, bool, error) {
	var zero ResourceRecoveryTaskConsumerWALCheckpointChainV1
	if s == nil || s.Store == nil { return zero, false, fmt.Errorf("incomplete WAL checkpoint chain store") }
	if ctx == nil { return zero, false, fmt.Errorf("nil WAL checkpoint chain context") }
	if err := ctx.Err(); err != nil { return zero, false, err }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return zero, false, err }
	snapshot, err := s.Store.Load(ctx)
	if err != nil { return zero, false, err }
	if checkpoint, ok := snapshot.WALCheckpointChains[streamID]; ok {
		return checkpoint, true, nil
	}
	legacy, ok := snapshot.WALCheckpoints[streamID]
	if !ok { return zero, false, nil }
	checkpoint, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
		legacy.StreamID, legacy.ThroughSequence, legacy.WALPrefixHash,
		legacy.CoordinationRevision, legacy.CreatedAt,
	)
	if err != nil { return zero, false, fmt.Errorf("wrap legacy WAL checkpoint: %w", err) }
	return checkpoint, true, nil
}

// CommitAnchored atomically replaces the stream's prior checkpoint with an
// Anchor-based suffix checkpoint. The checkpoint must extend the exact digest
// and sequence certified by the supplied durable retention Anchor.
func (s *ResourceRecoveryTaskConsumerWALCheckpointChainStoreV1) CommitAnchored(
	ctx context.Context,
	expectedRevision uint64,
	checkpoint ResourceRecoveryTaskConsumerWALCheckpointChainV1,
	anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
) error {
	if s == nil || s.Store == nil { return fmt.Errorf("incomplete WAL checkpoint chain store") }
	if ctx == nil { return fmt.Errorf("nil WAL checkpoint chain context") }
	if err := ctx.Err(); err != nil { return err }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil {
		return fmt.Errorf("invalid WAL retention Anchor: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint); err != nil { return err }
	if checkpoint.DigestAlgorithm != resourceRecoveryTaskConsumerWALCheckpointDigestChainV1 ||
		checkpoint.StreamID != anchor.StreamID ||
		checkpoint.WALInstanceID != anchor.WALInstanceID || checkpoint.WALPath != anchor.WALPath ||
		checkpoint.BaseSequence != anchor.ThroughSequence ||
		checkpoint.BaseAnchorHash != anchor.AnchorHash || checkpoint.ThroughSequence <= anchor.ThroughSequence ||
		checkpoint.CoordinationRevision <= anchor.SnapshotRevision ||
		!checkpoint.CreatedAt.UTC().After(anchor.CreatedAt.UTC()) {
		return fmt.Errorf("anchored WAL checkpoint does not advance the supplied Anchor")
	}
	snapshot, err := s.Store.Load(ctx)
	if err != nil { return err }
	stream, streamRegistered := snapshot.WALStreams[checkpoint.StreamID]
	if checkpoint.WALInstanceID != "" || (streamRegistered && stream.WALInstanceID != "") {
		if !streamRegistered || stream.WALInstanceID != checkpoint.WALInstanceID || stream.WALPath != checkpoint.WALPath {
			return fmt.Errorf("anchored WAL checkpoint file identity does not match the registered stream")
		}
	}

	// A CAS may have reached durable storage even when its acknowledgement was
	// lost. Treat an exact checkpoint already present as successful publication;
	// never advance the coordination revision a second time for the same proof.
	if persisted, ok := snapshot.WALCheckpointChains[checkpoint.StreamID]; ok && persisted == checkpoint {
		return nil
	}
	if snapshot.Revision != expectedRevision {
		return fmt.Errorf("WAL checkpoint coordination revision conflict: expected %d, actual %d", expectedRevision, snapshot.Revision)
	}
	if expectedRevision == ^uint64(0) { return fmt.Errorf("coordination revision overflow") }

	// The durable Anchor is only accepted if the current authoritative
	// checkpoint is exactly the checkpoint from which that Anchor was made.
	var priorThrough uint64
	var priorDigest [32]byte
	var priorRevision uint64
	if prior, ok := snapshot.WALCheckpointChains[anchor.StreamID]; ok {
		priorThrough, priorDigest, priorRevision = prior.ThroughSequence, prior.ChainDigest, prior.CoordinationRevision
	} else if prior, ok := snapshot.WALCheckpoints[anchor.StreamID]; ok {
		priorThrough, priorDigest, priorRevision = prior.ThroughSequence, prior.WALPrefixHash, prior.CoordinationRevision
	} else {
		return fmt.Errorf("WAL Anchor has no corresponding authoritative prior checkpoint")
	}
	if priorThrough != anchor.ThroughSequence || priorDigest != anchor.WALPrefixHash ||
		priorRevision != anchor.CheckpointRevision {
		return fmt.Errorf("WAL Anchor does not match the authoritative prior checkpoint")
	}

	nextRevision := expectedRevision + 1
	if checkpoint.CoordinationRevision != nextRevision {
		return fmt.Errorf("anchored checkpoint revision must equal next coordination revision %d", nextRevision)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(checkpoint, nextRevision); err != nil {
		return err
	}
	if snapshot.WALCheckpointChains == nil { snapshot.WALCheckpointChains = make(map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1) }
	if snapshot.WALCheckpoints != nil { delete(snapshot.WALCheckpoints, anchor.StreamID) }
	snapshot.WALCheckpointChains[anchor.StreamID] = checkpoint
	snapshot.Revision = nextRevision
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot); err != nil {
		return fmt.Errorf("anchored WAL checkpoint would make coordination snapshot invalid: %w", err)
	}
	if err := ctx.Err(); err != nil { return err }
	return s.Store.CompareAndSwap(ctx, expectedRevision, snapshot)
}
