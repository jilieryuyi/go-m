package runtime

import "fmt"

// ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1 checks
// the structural invariants for publishing a checkpoint-authorized prefix
// retention. It performs no I/O and grants no deletion authority by itself.
// Callers must hold the retention fence, recompute the proof against the
// authoritative coordination snapshot, and then use a generation-CAS store.
func ValidateResourceRecoveryTaskConsumerWALRetentionManifestTransitionV1(
	current, next ResourceRecoveryTaskConsumerWALManifestV1,
	intent ResourceRecoveryTaskConsumerWALRetentionIntentV1,
) error {
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(current); err != nil {
		return fmt.Errorf("invalid current WAL manifest: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(next); err != nil {
		return fmt.Errorf("invalid next WAL manifest: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		return fmt.Errorf("invalid WAL retention intent: %w", err)
	}
	if intent.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		return fmt.Errorf("WAL retention manifest publication requires Prepared intent")
	}
	if current.Generation != intent.SourceManifestGeneration ||
		next.Generation != intent.TargetManifestGeneration {
		return fmt.Errorf("WAL retention transition generations do not match intent")
	}
	if current.Generation == ^uint64(0) || next.Generation != current.Generation+1 {
		return fmt.Errorf("WAL retention manifest generation must advance exactly once")
	}
	if len(intent.Segments) == 0 || len(intent.Segments) > len(current.Segments) {
		return fmt.Errorf("WAL retention intent is not a non-empty current manifest prefix")
	}
	for i, selected := range intent.Segments {
		if !equalResourceRecoveryTaskConsumerWALSegmentV1(current.Segments[i], selected) {
			return fmt.Errorf("WAL retention segment %q is not the exact current manifest prefix at index %d", selected.ID, i)
		}
	}
	remaining := current.Segments[len(intent.Segments):]
	if len(next.Segments) != len(remaining) {
		return fmt.Errorf("WAL retention transition must preserve every non-retained sealed segment")
	}
	for i := range remaining {
		if !equalResourceRecoveryTaskConsumerWALSegmentV1(next.Segments[i], remaining[i]) {
			return fmt.Errorf("WAL retention transition modified or reordered remaining segment %q", remaining[i].ID)
		}
	}
	if next.ActiveSegmentID != current.ActiveSegmentID ||
		next.ActiveFileName != current.ActiveFileName ||
		next.ActiveFirstSequence != current.ActiveFirstSequence {
		return fmt.Errorf("WAL retention transition must preserve active segment identity")
	}
	if len(next.Segments) > 0 {
		last := next.Segments[len(next.Segments)-1]
		if last.LastSequence == ^uint64(0) || next.ActiveFirstSequence != last.LastSequence+1 {
			return fmt.Errorf("remaining sealed history does not connect to the unchanged active segment")
		}
	} else if next.ActiveSegmentID != "" && next.ActiveFirstSequence == 0 {
		return fmt.Errorf("active segment has an invalid first sequence after retention")
	}
	return nil
}
