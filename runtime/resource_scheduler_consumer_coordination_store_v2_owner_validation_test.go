package runtime

import (
	"context"
	"testing"
)

func TestCoordinationSnapshotV2RejectsOwnerOutsideCommittedAssignment(t *testing.T) {
	store, _, _, _ := newV2HandoffFixture(t)
	snapshot, err := store.Load(context.Background())
	if err != nil { t.Fatal(err) }
	future := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
	future.Owners[0].AssignmentEpoch = future.Groups["g"].Epoch + 1
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(future); err == nil {
		t.Fatal("owner from a future assignment epoch was accepted")
	}
	absent := CloneResourceRecoveryTaskConsumerCoordinationSnapshotV2(snapshot)
	absent.Groups["g"] = cloneResourceRecoveryTaskConsumerGroupState(absent.Groups["g"])
	absent.Groups["g"].Assignment.TasksByConsumer["a"] = []string{"different"}
	if err := ValidateResourceRecoveryTaskConsumerCoordinationSnapshotV2(absent); err == nil {
		t.Fatal("current-epoch owner absent from committed assignment was accepted")
	}
}
