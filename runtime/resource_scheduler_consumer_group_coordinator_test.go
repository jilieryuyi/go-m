package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func coordinatorTestPlan(t *testing.T) ResourceRecoveryTaskConsumerAssignmentPlan {
	t.Helper()
	previous := &ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}
	plan, err := PlanResourceRecoveryTaskConsumerAssignment("g", 2, []string{"a","b"}, []string{"t1","t2"}, previous)
	if err != nil { t.Fatal(err) }
	return plan
}

func TestDurableRebalanceSurvivesRestartAndCommitsAfterRevokes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "groups.json")
	store, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if started.Revision != 2 || started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalancePreparing { t.Fatalf("started=%+v",started) }
	if _, err := coordinator.Grants(ctx, "g", "b", 2); err == nil { t.Fatal("grants visible before commit") }

	// Simulate process restart by reopening the durable file and coordinator.
	reopened, err := NewFileResourceRecoveryTaskConsumerGroupStateStore(path)
	if err != nil { t.Fatal(err) }
	coordinator, _ = NewResourceRecoveryTaskConsumerGroupCoordinator(reopened)
	pending := started.Rebalance.PendingRevocations
	if countResourceRecoveryTaskConsumerPending(*started.Rebalance) == 0 { t.Fatal("test plan expected a revoke") }
	for member, tasks := range pending {
		for _, task := range tasks {
			started, err = coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", member, task, 2)
			if err != nil { t.Fatal(err) }
		}
	}
	if started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("phase=%v",started.Rebalance.Phase) }
	started, err = coordinator.Commit(ctx, started.Revision, "g", 2)
	if err != nil { t.Fatal(err) }
	if started.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceCommitted || started.Assignment.Epoch != 2 { t.Fatalf("committed=%+v",started) }
	grants, err := coordinator.Grants(ctx, "g", "b", 2)
	if err != nil { t.Fatal(err) }
	if len(grants) != 1 || grants[0] != "t2" { t.Fatalf("grants=%v, want [t2]", grants) }
	if _, err := coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", "a", "invented", 2); err == nil { t.Fatal("unknown revoke acknowledgment accepted") }
}

func TestDurableRebalanceCASConflictAndAbort(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if _, err := coordinator.Abort(ctx, started.Revision-1, "g", 2); err == nil { t.Fatal("stale revision abort accepted") }
	aborted, err := coordinator.Abort(ctx, started.Revision, "g", 2)
	if err != nil { t.Fatal(err) }
	if aborted.Rebalance.Phase != ResourceRecoveryTaskConsumerRebalanceAborted { t.Fatalf("phase=%v",aborted.Rebalance.Phase) }
	if _, err := coordinator.Commit(ctx, aborted.Revision, "g", 2); err == nil { t.Fatal("aborted rebalance committed") }
}

func TestDurableRebalanceRejectsConcurrentBeginAndStaleEpoch(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator, _ := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	initial := ResourceRecoveryTaskConsumerGroupState{GroupID:"g", Revision:1, Epoch:1, Members:map[string]ResourceRecoveryTaskConsumerGroupMember{}, Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g", Epoch:1, TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	if _, err := coordinator.Begin(ctx, started.Revision, coordinatorTestPlan(t)); err == nil { t.Fatal("overlapping rebalance accepted") }
	if _, err := coordinator.Commit(ctx, started.Revision, "g", 1); err == nil { t.Fatal("stale epoch accepted") }
	if !started.UpdatedAt.IsZero() && started.UpdatedAt.Before(time.Time{}) { t.Fatal("unreachable timestamp check") }
}


type failingConsumerOwnershipActivator struct{}
func (failingConsumerOwnershipActivator) ActivateOwnership(context.Context, ResourceRecoveryTaskConsumerOwnershipToken) error {
	return context.DeadlineExceeded
}

func TestDurableRebalanceCommitFencesOwnersBeforePublishingGrants(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator,_:=NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	now:=time.Now()
	members:=map[string]ResourceRecoveryTaskConsumerGroupMember{
		"a":{ConsumerID:"a",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
		"b":{ConsumerID:"b",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
	}
	initial:=ResourceRecoveryTaskConsumerGroupState{GroupID:"g",Revision:1,Epoch:1,Members:members,Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g",Epoch:1,TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err:=store.CompareAndSwap(ctx,0,initial); err!=nil { t.Fatal(err) }
	started,err:=coordinator.Begin(ctx,1,coordinatorTestPlan(t)); if err!=nil { t.Fatal(err) }
	for member,tasks:=range started.Rebalance.PendingRevocations {
		for _,task:=range tasks {
			started,err=coordinator.AcknowledgeRevoke(ctx,started.Revision,"g",member,task,2)
			if err!=nil { t.Fatal(err) }
		}
	}
	fences:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	oldToken:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"a",TaskID:"t2",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=fences.ActivateOwnership(ctx,oldToken); err!=nil { t.Fatal(err) }
	var tokens []ResourceRecoveryTaskConsumerOwnershipToken
	for consumer,tasks:=range started.Rebalance.Assignment.TasksByConsumer {
		for _,task:=range tasks {
			tokens=append(tokens,ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:consumer,TaskID:task,AssignmentEpoch:2,MemberGeneration:members[consumer].Generation,LeaseGeneration:2})
		}
	}
	committed,err:=coordinator.CommitFenced(ctx,started.Revision,"g",2,tokens,fences)
	if err!=nil { t.Fatal(err) }
	if committed.Assignment.Epoch!=2 || committed.Rebalance.Phase!=ResourceRecoveryTaskConsumerRebalanceCommitted { t.Fatalf("not committed: %+v",committed) }
	if _,err:=coordinator.Grants(ctx,"g","b",2); err!=nil { t.Fatalf("grants unavailable after fenced commit: %v",err) }
	if err:=fences.CommitFenced(ctx,oldToken,"late",[]byte("stale")); err==nil { t.Fatal("old owner committed after fenced assignment commit") }
	for _,token:=range tokens {
		if err:=fences.CommitFenced(ctx,token,"current-"+token.TaskID,[]byte("current")); err!=nil { t.Fatalf("new owner could not commit task %s: %v",token.TaskID,err) }
	}
}

func TestDurableRebalanceFencedCommitRejectsInvalidTokenSetBeforeActivation(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator,_:=NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	now:=time.Now()
	members:=map[string]ResourceRecoveryTaskConsumerGroupMember{
		"a":{ConsumerID:"a",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
		"b":{ConsumerID:"b",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
	}
	initial:=ResourceRecoveryTaskConsumerGroupState{GroupID:"g",Revision:1,Epoch:1,Members:members,Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g",Epoch:1,TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err:=store.CompareAndSwap(ctx,0,initial); err!=nil { t.Fatal(err) }
	started,err:=coordinator.Begin(ctx,1,coordinatorTestPlan(t)); if err!=nil { t.Fatal(err) }
	for member,tasks:=range started.Rebalance.PendingRevocations { for _,task:=range tasks { started,err=coordinator.AcknowledgeRevoke(ctx,started.Revision,"g",member,task,2); if err!=nil { t.Fatal(err) } } }
	fences:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	bad:=[]ResourceRecoveryTaskConsumerOwnershipToken{{GroupID:"g",ConsumerID:"a",TaskID:"not-assigned",AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:1}}
	if _,err:=coordinator.CommitFenced(ctx,started.Revision,"g",2,bad,fences); err==nil { t.Fatal("invalid token set accepted") }
	if _,ok:=fences.GetEffect("g","t1","none"); ok { t.Fatal("unexpected effect") }
	state,ok,err:=store.Load(ctx,"g"); if err!=nil || !ok { t.Fatalf("load state: %v %v",ok,err) }
	if state.Rebalance.Phase!=ResourceRecoveryTaskConsumerRebalanceReady { t.Fatalf("invalid token set changed phase: %v",state.Rebalance.Phase) }
}

func TestDurableRebalanceFencedCommitStopsWhenActivationFails(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator,_:=NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	now:=time.Now()
	members:=map[string]ResourceRecoveryTaskConsumerGroupMember{
		"a":{ConsumerID:"a",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
		"b":{ConsumerID:"b",Generation:1,JoinedAt:now,HeartbeatAt:now,ExpiresAt:now.Add(time.Hour)},
	}
	initial:=ResourceRecoveryTaskConsumerGroupState{GroupID:"g",Revision:1,Epoch:1,Members:members,Assignment:ResourceRecoveryTaskConsumerAssignment{GroupID:"g",Epoch:1,TasksByConsumer:map[string][]string{"a":{"t1","t2"}}}}
	if err:=store.CompareAndSwap(ctx,0,initial); err!=nil { t.Fatal(err) }
	started,err:=coordinator.Begin(ctx,1,coordinatorTestPlan(t)); if err!=nil { t.Fatal(err) }
	for member,tasks:=range started.Rebalance.PendingRevocations { for _,task:=range tasks { started,err=coordinator.AcknowledgeRevoke(ctx,started.Revision,"g",member,task,2); if err!=nil { t.Fatal(err) } } }
	var tokens []ResourceRecoveryTaskConsumerOwnershipToken
	for consumer,tasks:=range started.Rebalance.Assignment.TasksByConsumer { for _,task:=range tasks { tokens=append(tokens,ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:consumer,TaskID:task,AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:1}) } }
	if _,err:=coordinator.CommitFenced(ctx,started.Revision,"g",2,tokens,failingConsumerOwnershipActivator{}); err==nil { t.Fatal("activation failure ignored") }
	state,ok,err:=store.Load(ctx,"g"); if err!=nil || !ok { t.Fatalf("load state: %v %v",ok,err) }
	if state.Rebalance.Phase!=ResourceRecoveryTaskConsumerRebalanceReady || state.Assignment.Epoch!=1 { t.Fatalf("assignment published despite activation failure: %+v",state) }
}


// A lost response after the durable CAS must not turn a retry of the same
// revoke acknowledgement into a revision-conflict failure.
func TestDurableRebalanceDuplicateAckWithStaleRevisionIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryResourceRecoveryTaskConsumerGroupStateStore()
	coordinator, err := NewResourceRecoveryTaskConsumerGroupCoordinator(store)
	if err != nil { t.Fatal(err) }
	initial := ResourceRecoveryTaskConsumerGroupState{
		GroupID: "g", Revision: 1, Epoch: 1,
		Members: map[string]ResourceRecoveryTaskConsumerGroupMember{},
		Assignment: ResourceRecoveryTaskConsumerAssignment{
			GroupID: "g", Epoch: 1,
			TasksByConsumer: map[string][]string{"a": {"t1", "t2"}},
		},
	}
	if err := store.CompareAndSwap(ctx, 0, initial); err != nil { t.Fatal(err) }
	started, err := coordinator.Begin(ctx, 1, coordinatorTestPlan(t))
	if err != nil { t.Fatal(err) }
	var memberID, taskID string
	for member, tasks := range started.Rebalance.PendingRevocations {
		if len(tasks) > 0 { memberID, taskID = member, tasks[0]; break }
	}
	if memberID == "" { t.Fatal("test plan has no pending revoke") }

	committed, err := coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", memberID, taskID, 2)
	if err != nil { t.Fatal(err) }
	revisionAfterAck := committed.Revision
	retried, err := coordinator.AcknowledgeRevoke(ctx, started.Revision, "g", memberID, taskID, 2)
	if err != nil { t.Fatalf("duplicate acknowledgement with stale revision: %v", err) }
	if retried.Revision != revisionAfterAck {
		t.Fatalf("duplicate acknowledgement advanced revision to %d, want unchanged %d", retried.Revision, revisionAfterAck)
	}
	acknowledged := retried.Rebalance.AcknowledgedRevocations[memberID]
	found := false
	for _, id := range acknowledged { if id == taskID { found = true } }
	if !found { t.Fatalf("durable snapshot acknowledgements for %q = %v, want %q", memberID, acknowledged, taskID) }

	// Returned snapshots must remain detached from the durable store.
	acknowledged[0] = "caller-corruption"
	reloaded, ok, err := coordinator.Load(ctx, "g")
	if err != nil || !ok { t.Fatalf("reload state: ok=%t err=%v", ok, err) }
	for _, id := range reloaded.Rebalance.AcknowledgedRevocations[memberID] {
		if id == "caller-corruption" { t.Fatal("mutating returned acknowledgement snapshot changed stored state") }
	}
}
