package runtime

import (
	"context"
	"sync"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestFencedEffectStoreRejectsStaleOwnerAfterHandoff(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	old:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"old",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	current:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"new",TaskID:"t",AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,old); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,old,"before",[]byte("old-result")); err!=nil { t.Fatal(err) }
	if err:=store.ActivateOwnership(ctx,current); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,old,"late",[]byte("stale-result")); err==nil { t.Fatal("old owner committed after handoff") }
	if err:=store.CommitFenced(ctx,current,"after",[]byte("new-result")); err!=nil { t.Fatal(err) }
	if _,ok:=store.GetEffect("g","t","late"); ok { t.Fatal("stale result was persisted") }
	got,ok:=store.GetEffect("g","t","after")
	if !ok || string(got.Payload)!="new-result" || got.ConsumerID!="new" { t.Fatalf("unexpected current result: %+v, exists=%v",got,ok) }
}

func TestFencedEffectStoreIdempotencyAndPayloadConflict(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:1,MemberGeneration:2,LeaseGeneration:3}
	if err:=store.ActivateOwnership(ctx,token); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,token,"result-1",[]byte("payload")); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,token,"result-1",[]byte("payload")); err!=nil { t.Fatalf("identical retry not idempotent: %v",err) }
	if err:=store.CommitFenced(ctx,token,"result-1",[]byte("different")); err==nil { t.Fatal("effect ID reused with different payload") }
	got,ok:=store.GetEffect("g","t","result-1")
	if !ok { t.Fatal("effect missing") }
	got.Payload[0]='X'
	again,_:=store.GetEffect("g","t","result-1")
	if string(again.Payload)!="payload" { t.Fatal("effect payload was not detached") }
}

func TestFencedEffectStoreOwnershipActivationIsMonotonic(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	base:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:4,MemberGeneration:2,LeaseGeneration:7}
	if err:=store.ActivateOwnership(ctx,base); err!=nil { t.Fatal(err) }
	if err:=store.ActivateOwnership(ctx,base); err!=nil { t.Fatalf("same activation should be idempotent: %v",err) }
	stale:=base; stale.AssignmentEpoch=3
	if err:=store.ActivateOwnership(ctx,stale); err==nil { t.Fatal("older epoch activated") }
	differentOwner:=base; differentOwner.ConsumerID="other"
	if err:=store.ActivateOwnership(ctx,differentOwner); err==nil { t.Fatal("different owner activated in same epoch") }
	newLease:=base; newLease.LeaseGeneration=8
	if err:=store.ActivateOwnership(ctx,newLease); err!=nil { t.Fatalf("newer lease generation rejected: %v",err) }
	if err:=store.CommitFenced(ctx,base,"stale",[]byte("old")); err==nil { t.Fatal("old lease token committed after lease generation advanced") }
}

func TestFencedEffectStoreConcurrentOldAndNewConsumer(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	old:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"old",TaskID:"task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	newer:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"new",TaskID:"task",AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:2}
	if err:=store.ActivateOwnership(ctx,old); err!=nil { t.Fatal(err) }
	if err:=store.ActivateOwnership(ctx,newer); err!=nil { t.Fatal(err) }
	var oldSuccess,newSuccess atomic.Int32
	var wg sync.WaitGroup
	for i:=0;i<100;i++ {
		wg.Add(2)
		go func(i int){ defer wg.Done(); if err:=store.CommitFenced(ctx,old,"old-"+strconv.Itoa(i),[]byte("stale")); err==nil { oldSuccess.Add(1) } }(i)
		go func(i int){ defer wg.Done(); if err:=store.CommitFenced(ctx,newer,"new-"+strconv.Itoa(i),[]byte("current")); err==nil { newSuccess.Add(1) } }(i)
	}
	wg.Wait()
	if oldSuccess.Load()!=0 { t.Fatalf("old consumer succeeded %d times",oldSuccess.Load()) }
	if newSuccess.Load()!=100 { t.Fatalf("new consumer succeeded %d times, want 100",newSuccess.Load()) }
}

func TestFencedEffectStoreRejectsInvalidInputs(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,ResourceRecoveryTaskConsumerOwnershipToken{}); err==nil { t.Fatal("empty token activated") }
	if err:=store.CommitFenced(ctx,token,"id",nil); err==nil { t.Fatal("commit succeeded without active owner") }
	if err:=store.ActivateOwnership(ctx,token); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,token,"",nil); err==nil { t.Fatal("empty effect ID accepted") }
	cancelled,cancel:=context.WithCancel(ctx); cancel()
	if err:=store.CommitFenced(cancelled,token,"cancelled",nil); err==nil { t.Fatal("cancelled commit accepted") }
}

func TestFencedEffectStoreScopesTaskIDsByGroup(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	one:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"group-a",ConsumerID:"worker-a",TaskID:"shared-task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	two:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"group-b",ConsumerID:"worker-b",TaskID:"shared-task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,one); err!=nil { t.Fatal(err) }
	if err:=store.ActivateOwnership(ctx,two); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,one,"same-effect",[]byte("a")); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,two,"same-effect",[]byte("b")); err!=nil { t.Fatal(err) }
	gotA,okA:=store.GetEffect("group-a","shared-task","same-effect")
	gotB,okB:=store.GetEffect("group-b","shared-task","same-effect")
	if !okA || !okB || string(gotA.Payload)!="a" || string(gotB.Payload)!="b" { t.Fatalf("group-scoped effects collided: A=%+v/%v B=%+v/%v",gotA,okA,gotB,okB) }
}

func TestFencedEffectStoreLeaseGenerationNeverRegressesAcrossMemberChange(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerFencedEffectStore()
	current:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:5,MemberGeneration:3,LeaseGeneration:9}
	if err:=store.ActivateOwnership(ctx,current); err!=nil { t.Fatal(err) }
	regressed:=current
	regressed.MemberGeneration=4
	regressed.LeaseGeneration=8
	if err:=store.ActivateOwnership(ctx,regressed); err==nil { t.Fatal("lease generation regressed while member generation advanced") }
}
