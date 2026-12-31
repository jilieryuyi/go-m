package runtime

import (
	"fmt"
	"encoding/hex"
	"path/filepath"
	"strings"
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
	WALInstanceID string `json:"wal_instance_id,omitempty"`
	WALPath string `json:"wal_path,omitempty"`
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
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(checkpoint.StreamID, false); err != nil { return err }
	if (checkpoint.WALInstanceID == "") != (checkpoint.WALPath == "") {
		return fmt.Errorf("WAL chain checkpoint has incomplete file identity binding")
	}
	if checkpoint.WALInstanceID != "" {
		decoded, err := hex.DecodeString(checkpoint.WALInstanceID)
		if err != nil || len(decoded) != 32 || checkpoint.WALInstanceID != strings.ToLower(checkpoint.WALInstanceID) {
			return fmt.Errorf("WAL chain checkpoint has malformed file instance identity")
		}
		if !filepath.IsAbs(checkpoint.WALPath) || filepath.Clean(checkpoint.WALPath) != checkpoint.WALPath {
			return fmt.Errorf("WAL chain checkpoint has non-canonical WAL path")
		}
	}
	if checkpoint.ThroughSequence==0||checkpoint.ChainDigest==([32]byte{})||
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


// BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1 verifies a
// contiguous suffix beginning immediately after baseSequence. It delegates
// to the repository-wide WAL chain state algorithm so every WAL digest uses
// the same canonical frame encoding and domain separator.
func BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
	baseSequence uint64, baseAnchorHash [32]byte, data []byte,
) (uint64, uint64, [32]byte, error) {
	if baseSequence == 0 || baseAnchorHash == ([32]byte{}) {
		return 0, 0, [32]byte{}, fmt.Errorf("invalid WAL checkpoint chain base")
	}
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return 0, 0, [32]byte{}, fmt.Errorf("decode WAL checkpoint suffix: %w", err) }
	if consumed != len(data) { return 0, 0, [32]byte{}, fmt.Errorf("WAL checkpoint suffix consumed %d of %d bytes", consumed, len(data)) }
	if len(frames) == 0 { return 0, 0, [32]byte{}, fmt.Errorf("empty WAL checkpoint suffix") }
	state := ResourceRecoveryTaskConsumerWALChainStateV1{
		StreamID: "anchored-checkpoint", ThroughSequence: baseSequence, Digest: baseAnchorHash,
	}
	for _, frame := range frames {
		state, err = AdvanceResourceRecoveryTaskConsumerWALChainStateV1(state, frame)
		if err != nil { return 0, 0, [32]byte{}, err }
	}
	return state.ThroughSequence, uint64(len(frames)), state.Digest, nil
}

// VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1 binds a suffix to
// the exact Anchor and checkpoint metadata before accepting its chain digest.
func VerifyResourceRecoveryTaskConsumerWALCheckpointChainV1(
	checkpoint ResourceRecoveryTaskConsumerWALCheckpointChainV1,
	anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	data []byte,
) (uint64, error) {
	if err := ValidateResourceRecoveryTaskConsumerWALCheckpointChainV1(checkpoint); err != nil { return 0, err }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil { return 0, fmt.Errorf("invalid WAL checkpoint base anchor: %w", err) }
	if checkpoint.DigestAlgorithm != resourceRecoveryTaskConsumerWALCheckpointDigestChainV1 {
		return 0, fmt.Errorf("WAL checkpoint is not an anchored chain digest")
	}
	if checkpoint.StreamID != anchor.StreamID ||
		checkpoint.WALInstanceID != anchor.WALInstanceID || checkpoint.WALPath != anchor.WALPath ||
		checkpoint.BaseSequence != anchor.ThroughSequence ||
		checkpoint.BaseAnchorHash != anchor.AnchorHash || checkpoint.ThroughSequence <= anchor.ThroughSequence {
		return 0, fmt.Errorf("WAL checkpoint base does not match retained-history Anchor")
	}
	if checkpoint.CoordinationRevision <= anchor.SnapshotRevision ||
		!checkpoint.CreatedAt.UTC().After(anchor.CreatedAt.UTC()) {
		return 0, fmt.Errorf("WAL checkpoint does not advance the Anchor snapshot revision and transaction time")
	}
	through, verified, digest, err := BuildResourceRecoveryTaskConsumerWALCheckpointChainDigestV1(
		checkpoint.BaseSequence, checkpoint.BaseAnchorHash, data,
	)
	if err != nil { return 0, err }
	if through != checkpoint.ThroughSequence || digest != checkpoint.ChainDigest {
		return 0, fmt.Errorf("WAL checkpoint suffix digest or through-sequence mismatch")
	}
	return verified, nil
}
