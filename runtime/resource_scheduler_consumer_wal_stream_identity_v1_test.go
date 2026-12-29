package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestValidateResourceRecoveryTaskConsumerWALStreamIDV1(t *testing.T) {
	valid := []string{"orders", "tenant-42/events", "流-1", strings.Repeat("x", resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1)}
	for _, value := range valid {
		if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(value, false); err != nil {
			t.Errorf("valid stream ID %q rejected: %v", value, err)
		}
	}
	invalid := []string{
		"", " leading", "trailing ", "line\nbreak", "tab\tvalue",
		strings.Repeat("x", resourceRecoveryTaskConsumerWALStreamIDMaxBytesV1+1),
		string([]byte{0xff, 0xfe}),
	}
	for _, value := range invalid {
		if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(value, false); err == nil {
			t.Errorf("invalid stream ID %q accepted", value)
		}
	}
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1("", true); err != nil {
		t.Fatalf("legacy empty stream ID must remain accepted: %v", err)
	}
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1("named", true); err != nil {
		t.Fatalf("valid named stream ID rejected: %v", err)
	}
}

func TestWALCheckpointAndAnchorRejectNonCanonicalStreamID(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	if _, err := NewResourceRecoveryTaskConsumerWALCheckpointChainLegacyV1(" bad ", 1, [32]byte{1}, 1, now); err == nil {
		t.Fatal("checkpoint accepted non-canonical stream ID")
	}
	anchor := ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: "bad\nstream", ThroughSequence: 1, WALPrefixHash: [32]byte{1},
		CheckpointRevision: 1, SnapshotRevision: 1, ManifestGeneration: 1,
		CreatedAt: now, AnchorHash: [32]byte{1},
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err == nil {
		t.Fatal("retention anchor accepted control character in stream ID")
	}
}
