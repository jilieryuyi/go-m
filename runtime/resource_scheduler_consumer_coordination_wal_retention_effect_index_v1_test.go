package runtime

import "testing"

func TestWALRetentionEffectIndexV1FindsExactEffect(t *testing.T) {
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		{GroupID: "group-a", TaskID: "task-a", WALSequence: 7, EffectID: "effect-7"},
		{GroupID: "group-a", TaskID: "task-a", WALSequence: 8, EffectID: "effect-8"},
		{GroupID: "group-b", TaskID: "task-a", WALSequence: 7, EffectID: "other-group"},
		{GroupID: "group-a", TaskID: "task-b", WALSequence: 7, EffectID: "other-task"},
	}
	index := newResourceRecoveryTaskConsumerWALEffectIndexV1(effects)

	got, duplicate := index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-a", TaskID: "task-a"}, 8)
	if duplicate || got == nil || got.EffectID != "effect-8" {
		t.Fatalf("lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-b", TaskID: "task-a"}, 7)
	if duplicate || got == nil || got.EffectID != "other-group" {
		t.Fatalf("group-scoped lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-a", TaskID: "task-b"}, 7)
	if duplicate || got == nil || got.EffectID != "other-task" {
		t.Fatalf("task-scoped lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	if got, duplicate = index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "missing", TaskID: "task-a"}, 7); got != nil || duplicate {
		t.Fatalf("missing lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
}

func TestWALRetentionEffectIndexV1PreservesDuplicateDetection(t *testing.T) {
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		{GroupID: "group", TaskID: "task", WALSequence: 9, EffectID: "first"},
		{GroupID: "group", TaskID: "task", WALSequence: 9, EffectID: "second"},
		{GroupID: "group", TaskID: "other", WALSequence: 9, EffectID: "unrelated"},
	}
	index := newResourceRecoveryTaskConsumerWALEffectIndexV1(effects)

	got, duplicate := index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group", TaskID: "task"}, 9)
	if got != nil || !duplicate {
		t.Fatalf("duplicate key lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup("", ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group", TaskID: "other"}, 9)
	if duplicate || got == nil || got.EffectID != "unrelated" {
		t.Fatalf("unrelated key was affected by duplicate: effect=%+v duplicate=%v", got, duplicate)
	}
}


func TestWALReverseEffectAuditV1RejectsOrphanedCoordinationEffect(t *testing.T) {
	task := resourceRecoveryTaskConsumerTaskKey{groupID: "g", taskID: "task-a"}
	observed := map[resourceRecoveryTaskConsumerTaskKey]struct{}{task: {}}
	matched := map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{}{
		{streamID: "", groupID: "g", taskID: "task-a", sequence: 1}: {},
	}
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		{GroupID: "g", TaskID: "task-a", EffectID: "present", WALSequence: 1},
		{GroupID: "g", TaskID: "task-a", EffectID: "orphan", WALSequence: 2},
	}
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(effects, observed, matched, "", 0, 2); err == nil {
		t.Fatal("reverse audit accepted a coordination WAL effect with no matching frame")
	}
}

func TestWALReverseEffectAuditV1ScopesTasksAndAnchoredSequenceRange(t *testing.T) {
	task := resourceRecoveryTaskConsumerTaskKey{groupID: "g", taskID: "task-a"}
	observed := map[resourceRecoveryTaskConsumerTaskKey]struct{}{task: {}}
	matched := map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{}{
		{streamID: "", groupID: "g", taskID: "task-a", sequence: 12}: {},
	}
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		// The compacted prefix is covered by the Anchor, not by this suffix.
		{GroupID: "g", TaskID: "task-a", EffectID: "anchored-prefix", WALSequence: 10},
		{GroupID: "g", TaskID: "task-a", EffectID: "suffix-frame", WALSequence: 12},
		// Other tasks and legacy non-WAL effects are outside this stream audit.
		{GroupID: "g", TaskID: "other-task", EffectID: "other-stream", WALSequence: 11},
		{GroupID: "g", TaskID: "task-a", EffectID: "legacy", WALSequence: 0},
	}
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(effects, observed, matched, "", 10, 12); err != nil {
		t.Fatalf("reverse audit rejected valid anchored suffix scope: %v", err)
	}
}


func TestWALRetentionEffectIndexV1SeparatesStreamNamespaces(t *testing.T) {
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		{GroupID: "g", TaskID: "t", WALStreamID: "alpha", WALSequence: 1, EffectID: "alpha-1"},
		{GroupID: "g", TaskID: "t", WALStreamID: "beta", WALSequence: 1, EffectID: "beta-1"},
	}
	index := newResourceRecoveryTaskConsumerWALEffectIndexV1(effects)
	token := ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "g", TaskID: "t"}
	for _, tc := range []struct{ stream, effect string }{
		{"alpha", "alpha-1"},
		{"beta", "beta-1"},
	} {
		got, duplicate := index.lookup(tc.stream, token, 1)
		if duplicate || got == nil || got.EffectID != tc.effect {
			t.Fatalf("stream %q lookup returned effect=%+v duplicate=%v", tc.stream, got, duplicate)
		}
	}
	if got, duplicate := index.lookup("", token, 1); got != nil || duplicate {
		t.Fatalf("legacy namespace unexpectedly matched stream-scoped effects: %+v duplicate=%v", got, duplicate)
	}
}


func TestWALSegmentRetentionReverseAuditV1RejectsOrphanWithinSegmentRange(t *testing.T) {
	task := resourceRecoveryTaskConsumerTaskKey{groupID: "g", taskID: "task-a"}
	observed := map[resourceRecoveryTaskConsumerTaskKey]struct{}{task: {}}
	matched := map[resourceRecoveryTaskConsumerWALEffectKeyV1]struct{}{
		{streamID: "stream-a", groupID: "g", taskID: "task-a", sequence: 5}: {},
	}
	effects := []ResourceRecoveryTaskConsumerFencedEffect{
		{WALStreamID: "stream-a", GroupID: "g", TaskID: "task-a", WALSequence: 4, EffectID: "orphan-in-segment"},
		{WALStreamID: "stream-a", GroupID: "g", TaskID: "task-a", WALSequence: 5, EffectID: "matched-frame"},
		{WALStreamID: "stream-a", GroupID: "g", TaskID: "task-a", WALSequence: 6, EffectID: "outside-segment"},
	}
	if err := validateResourceRecoveryTaskConsumerWALReverseEffectsV1(effects, observed, matched, "stream-a", 3, 5); err == nil {
		t.Fatal("segment reverse audit accepted an orphan coordination effect inside the sealed segment range")
	}
}
