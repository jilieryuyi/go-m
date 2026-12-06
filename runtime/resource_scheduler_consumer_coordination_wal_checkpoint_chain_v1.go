package runtime

import (
	"fmt"
	"time"
)

const (
	resourceRecoveryTaskConsumerWALCheckpointChainVersionV1 = 1
	resourceRecoveryTaskConsumerWALCheckpointDigestLegacyV1 = "sha256-full-prefix-v1"
	resourceRecoveryTaskConsumerWALCheckpointDigestChainV1 = "sha256-frame-chain-v1"
)

// ResourceRecoveryTaskConsumerWALCheckpointChainV1 is the versioned proof
// identity required before a checkpoint can be verified from a retained
// suffix. It deliberately coexists with the legacy checkpoint type.
type ResourceRecoveryTaskConsumerWALCheckpointChainV1 struct {
	Version int `json:"version"`
	StreamID string `json:"stream_id"`
	DigestAlgorithm string `json:"digest_algorithm"`
	ThroughSequence uint64 `json:"through_sequence"`
	BaseSequence uint64 `json:"base_sequence"`
	BaseAnchorHash [32]byte `json:"base_anchor_hash"`
	ChainDigest [32]byte `json:"chain_digest"`
	CoordinationRevision uint64 `json:"coordination_revision"`
	CreatedAt time.Time `json:"created_at"`
}

// New...LegacyCheckpoint wraps an existing full-prefix checkpoint without
// changing its meaning. A legacy checkpoint has no anchor and base sequence 0.
func NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
	streamID string, through uint64, fullPrefixHash [32]byte, revision uint64, createdAt time.Time,
) (ResourceRecoveryTaskConsumerWALCheckpointChainV1,error) {
	out:=ResourceRecoveryTaskConsumerWALCheckpointChainV1{
		Version:resourceRecoveryTaskConsumerWALCheckpointChainVersionV1,
		StreamID:streamID,DigestAlgorithm:resourceRecoveryTaskConsumerWALCheckpointDigestLegacyV1,
		ThroughSequence:through,ChainDigest:fullPrefixHash,CoordinationRevision:revision,CreatedAt:createdAt,
	}
	return out,ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(out)
}

// New...AnchoredCheckpoint binds a chain digest to the exact retained-prefix
// boundary. It rejects zero/missing anchor identity; callers still must prove
// the checkpoint against the coordination snapshot before committing it.
func NewResourceRecoveryTaskConsumerWALCheckpointAnchoredV1(
	streamID string, through, baseSequence uint64, anchorHash, chainDigest [32]byte,
	revision uint64, createdAt time.Time,
) (ResourceRecoveryTaskConsumerWALCheckpointChainV1,error) {
	out:=ResourceRecoveryTaskConsumerWALCheckpointChainV1{
		Version:resourceRecoveryTaskConsumerWALCheckpointChainVersionV1,
		StreamID:streamID,DigestAlgorithm:resourceRecoveryTaskConsumerWALCheckpointDigestChainV1,
		ThroughSequence:through,BaseSequence:baseSequence,BaseAnchorHash:anchorHash,
		ChainDigest:chainDigest,CoordinationRevision:revision,CreatedAt:createdAt,
	}
	return out,ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(out)
}

func ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint ResourceRecoveryTaskConsumerWALCheckpointChainV1) error {
	if checkpoint.Version!=resourceRecoveryTaskConsumerWALCheckpointChainVersionV1{return fmt.Errorf("unsupported WAL chain checkpoint version %d",checkpoint.Version)}
	if checkpoint.StreamID==""||checkpoint.ThroughSequence==0||checkpoint.ChainDigest==([32]byte{})||
		checkpoint.CoordinationRevision==0||checkpoint.CreatedAt.IsZero(){return fmt.Errorf("incomplete WAL chain checkpoint")}
	switch checkpoint.DigestAlgorithm {
	case resourceRecoveryTaskConsumerWALCheckpointDigestLegacyV1:
		if checkpoint.BaseSequence!=0||checkpoint.BaseAnchorHash!=([32]byte{}){return fmt.Errorf("legacy full-prefix checkpoint must not declare an anchor base")}
	case resourceRecoveryTaskConsumerWALCheckpointDigestChainV1:
		if checkpoint.BaseSequence==0||checkpoint.BaseSequence>=checkpoint.ThroughSequence||
			checkpoint.BaseAnchorHash==([32]byte{}){return fmt.Errorf("anchored WAL checkpoint has invalid base sequence or anchor hash")}
	default:
		return fmt.Errorf("unsupported WAL checkpoint digest algorithm %q",checkpoint.DigestAlgorithm)
	}
	return nil
}

// Validate...ForSnapshot additionally binds the checkpoint to a single
// coordination revision. A checkpoint may refer to the snapshot revision at
// which it was produced, but never a future revision.
func ValidateResourceRecoveryTaskConsumerWALCheckpointChainForSnapshotV1(
	checkpoint ResourceRecoveryTaskConsumerWALCheckpointChainV1, snapshotRevision uint64,
) error {
	if err:=ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint);err!=nil{return err}
	if checkpoint.CoordinationRevision>snapshotRevision{return fmt.Errorf("WAL checkpoint revision %d exceeds snapshot revision %d",checkpoint.CoordinationRevision,snapshotRevision)}
	return nil
}


// MigrateResourceRecoveryTaskConsumerWALCheckpointsV1 converts every legacy
// full-prefix checkpoint into its versioned equivalent without changing its
// digest, timestamp, sequence or coordination revision. It does not persist
// the result; callers must include it in the same snapshot CAS as related state.
func MigrateResourceRecoveryTaskConsumerWALCheckpointsV1(
	legacy map[string]ResourceRecoveryTaskConsumerWALCheckpointV1,
) (map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1, error) {
	out := make(map[string]ResourceRecoveryTaskConsumerWALCheckpointChainV1, len(legacy))
	for streamID, checkpoint := range legacy {
		if streamID == "" || checkpoint.StreamID != streamID {
			return nil, fmt.Errorf("legacy WAL checkpoint stream key mismatch %q", streamID)
		}
		converted, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(
			checkpoint.StreamID, checkpoint.ThroughSequence, checkpoint.WALPrefixHash,
			checkpoint.CoordinationRevision, checkpoint.CreatedAt,
		)
		if err != nil { return nil, fmt.Errorf("migrate legacy WAL checkpoint %q: %w", streamID, err) }
		out[streamID] = converted
	}
	return out, nil
}
