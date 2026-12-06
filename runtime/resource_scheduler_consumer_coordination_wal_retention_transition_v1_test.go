package runtime

import (
	"testing"
	"time"
)

func retentionManifestForTransitionTestV1() (ResourceRecoveryTaskConsumerWALManifestV1, ResourceRecoveryTaskConsumerWALRetentionIntentV1) {
	now := time.Now().UTC()
	segments := []ResourceRecoveryTaskConsumerWALSegmentV1{
		{ID:"s1", FileName:"s1.wal", FirstSequence:1, LastSequence:2, FrameCount:2, ByteSize:64, SHA256:[32]byte{1}, SealedAt:now},
		{ID:"s2", FileName:"s2.wal", FirstSequence:3, LastSequence:4, FrameCount:2, ByteSize:64, SHA256:[32]byte{2}, SealedAt:now},
		{ID:"s3", FileName:"s3.wal", FirstSequence:5, LastSequence:6, FrameCount:2, ByteSize:64, SHA256:[32]byte{3}, SealedAt:now},
	}
	current := ResourceRecoveryTaskConsumerWALManifestV1{
		Version:resourceRecoveryTaskConsumerWALManifestVersionV1,
		Generation:9, Segments:segments,
		ActiveSegmentID:"active-4", ActiveFileName:"active-4.wal", ActiveFirstSequence:7,
	}
	intent := ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version:resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID:"retention-9", Phase:ResourceRecoveryTaskConsumerWALRetentionPreparedV1,
		StreamID:"stream", SourceManifestGeneration:9, TargetManifestGeneration:10,
		CheckpointThroughSequence:2, CheckpointRevision:11, SnapshotRevision:12,
		ProofHash:[32]byte{9}, Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{segments[0]},
		CreatedAt:now, UpdatedAt:now,
	}
	return current, intent
}

func TestWALRetentionManifestTransitionV1AllowsExactPrefix(t *testing.T) {
	current, intent := retentionManifestForTransitionTestV1()
	next := current
	next.Generation++
	next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1(current, next, intent); err != nil {
		t.Fatalf("valid prefix retention rejected: %v", err)
	}
}

func TestWALRetentionManifestTransitionV1RejectsNonPrefixAndMutation(t *testing.T) {
	current, intent := retentionManifestForTransitionTestV1()
	tests := []struct {
		name string
		mutate func(*ResourceRecoveryTaskConsumerWALManifestV1, *ResourceRecoveryTaskConsumerWALRetentionIntentV1)
	}{
		{"middle segment", func(_ *ResourceRecoveryTaskConsumerWALManifestV1, in *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { in.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{in.Segments[0], {ID:"s3", FileName:"s3.wal", FirstSequence:5, LastSequence:6, FrameCount:2, ByteSize:64, SHA256:[32]byte{3}, SealedAt:in.CreatedAt}} }},
		{"wrong generation", func(n *ResourceRecoveryTaskConsumerWALManifestV1, _ *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { n.Generation++ }},
		{"remaining segment reordered", func(n *ResourceRecoveryTaskConsumerWALManifestV1, c *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { n.Segments = []ResourceRecoveryTaskConsumerWALSegmentV1{ {ID:"s3", FileName:"s3.wal", FirstSequence:5, LastSequence:6, FrameCount:2, ByteSize:64, SHA256:[32]byte{3}, SealedAt:c.CreatedAt}, {ID:"s2", FileName:"s2.wal", FirstSequence:3, LastSequence:4, FrameCount:2, ByteSize:64, SHA256:[32]byte{2}, SealedAt:c.CreatedAt} } }},
		{"active identity changed", func(n *ResourceRecoveryTaskConsumerWALManifestV1, _ *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { n.ActiveSegmentID = "other" }},
		{"intent not exact prefix", func(_ *ResourceRecoveryTaskConsumerWALManifestV1, in *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { in.Segments[0].ID = "forged" }},
		{"intent phase advanced", func(_ *ResourceRecoveryTaskConsumerWALManifestV1, in *ResourceRecoveryTaskConsumerWALRetentionIntentV1) { in.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := current
			next.Generation++
			next.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), current.Segments[1:]...)
			in := intent
			in.Segments = append([]ResourceRecoveryTaskConsumerWALSegmentV1(nil), intent.Segments...)
			tt.mutate(&next, &in)
			if err := ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1(current, next, in); err == nil {
				t.Fatal("unsafe retention transition accepted")
			}
		})
	}
}

func TestWALRetentionManifestTransitionV1RejectsDroppingUnselectedSuffix(t *testing.T) {
	current, intent := retentionManifestForTransitionTestV1()
	next := current
	next.Generation++
	next.Segments = nil
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1(current, next, intent); err == nil {
		t.Fatal("retention removed segments beyond the authorized prefix")
	}
}
