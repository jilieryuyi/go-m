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

	got, duplicate := index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-a", TaskID: "task-a"}, 8)
	if duplicate || got == nil || got.EffectID != "effect-8" {
		t.Fatalf("lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-b", TaskID: "task-a"}, 7)
	if duplicate || got == nil || got.EffectID != "other-group" {
		t.Fatalf("group-scoped lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group-a", TaskID: "task-b"}, 7)
	if duplicate || got == nil || got.EffectID != "other-task" {
		t.Fatalf("task-scoped lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	if got, duplicate = index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "missing", TaskID: "task-a"}, 7); got != nil || duplicate {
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

	got, duplicate := index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group", TaskID: "task"}, 9)
	if got != nil || !duplicate {
		t.Fatalf("duplicate key lookup returned effect=%+v duplicate=%v", got, duplicate)
	}
	got, duplicate = index.lookup(ResourceRecoveryTaskConsumerOwnershipToken{GroupID: "group", TaskID: "other"}, 9)
	if duplicate || got == nil || got.EffectID != "unrelated" {
		t.Fatalf("unrelated key was affected by duplicate: effect=%+v duplicate=%v", got, duplicate)
	}
}
