package runtime

import (
	"context"
	"testing"
	"time"
)

func ownershipTestState(consumer string, memberGeneration, epoch uint64) ResourceRecoveryTaskConsumerGroupState {
	return ResourceRecoveryTaskConsumerGroupState{
		GroupID:"fenced", Revision:4, Epoch:epoch,
		Members:map[string]ResourceRecoveryTaskConsumerGroupMember{
			consumer:{ConsumerID:consumer, Generation:memberGeneration, JoinedAt:time.Now(), HeartbeatAt:time.Now(), ExpiresAt:time.Now().Add(time.Minute)},
		},
		Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"fenced", Epoch:epoch, TasksByConsumer:map[string][]string{consumer:{"task-1"}}},
		Rebalance:&ResourceRecoveryTaskConsumerRebalanceSnapshot{GroupID:"fenced", Epoch:epoch, Phase:ResourceRecoveryTaskConsumerRebalanceCommitted, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"fenced", Epoch:epoch, TasksByConsumer:map[string][]string{consumer:{"task-1"}}}},
	}
}

func TestOwnershipTokenValidatesCommittedAssignmentAndLease(t *testing.T) {
	ctx:=context.Background()
	groups:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	leases:=NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	state:=ownershipTestState("worker",3,8)
	if err:=groups.CompareAndSwap(ctx,0,state); err!=nil { t.Fatal(err) }
	lease,err:=leases.Acquire(ctx,"fenced","worker",time.Minute)
	if err!=nil { t.Fatal(err) }
	token,err:=NewResourceRecoveryTaskConsumerOwnershipToken(state,lease,"task-1")
	if err!=nil { t.Fatal(err) }
	if err:=ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx,groups,leases,token); err!=nil { t.Fatal(err) }
	if _,err:=NewResourceRecoveryTaskConsumerOwnershipToken(state,lease,"not-owned"); err==nil { t.Fatal("token issued for unowned task") }
}

func TestOwnershipTokenRejectsStaleEpochMemberAndLeaseGeneration(t *testing.T) {
	ctx:=context.Background()
	groups:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	leases:=NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	state:=ownershipTestState("worker",3,8)
	if err:=groups.CompareAndSwap(ctx,0,state); err!=nil { t.Fatal(err) }
	lease,err:=leases.Acquire(ctx,"fenced","worker",time.Minute)
	if err!=nil { t.Fatal(err) }
	token,err:=NewResourceRecoveryTaskConsumerOwnershipToken(state,lease,"task-1")
	if err!=nil { t.Fatal(err) }

	staleEpoch:=ownershipTestState("worker",3,9)
	staleEpoch.Revision=5
	if err:=groups.CompareAndSwap(ctx,4,staleEpoch); err!=nil { t.Fatal(err) }
	if err:=ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx,groups,leases,token); err==nil { t.Fatal("stale epoch accepted") }

	if err:=groups.CompareAndSwap(ctx,5,stateWithRevision(ownershipTestState("worker",4,8),6)); err!=nil { t.Fatal(err) }
	if err:=ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx,groups,leases,token); err==nil { t.Fatal("stale member generation accepted") }
}

func stateWithRevision(state ResourceRecoveryTaskConsumerGroupState, revision uint64) ResourceRecoveryTaskConsumerGroupState {
	state.Revision=revision
	return state
}

func TestOwnershipTokenRejectsReacquiredLeaseGeneration(t *testing.T) {
	ctx:=context.Background()
	groups:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	leases:=NewMemoryResourceRecoveryTaskEventConsumerLeaseStore()
	state:=ownershipTestState("worker",1,2)
	if err:=groups.CompareAndSwap(ctx,0,state); err!=nil { t.Fatal(err) }
	old,err:=leases.Acquire(ctx,"fenced","worker",time.Millisecond)
	if err!=nil { t.Fatal(err) }
	token,err:=NewResourceRecoveryTaskConsumerOwnershipToken(state,old,"task-1")
	if err!=nil { t.Fatal(err) }
	time.Sleep(3*time.Millisecond)
	newLease,err:=leases.Acquire(ctx,"fenced","replacement",time.Minute)
	if err!=nil { t.Fatal(err) }
	if newLease.Generation<=old.Generation { t.Fatalf("generation did not advance: old=%d new=%d",old.Generation,newLease.Generation) }
	if err:=ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx,groups,leases,token); err==nil { t.Fatal("stale lease generation accepted") }
}
