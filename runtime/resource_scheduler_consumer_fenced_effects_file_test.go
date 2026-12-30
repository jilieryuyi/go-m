package runtime
import (
	"encoding/json"
	"context"
	"fmt"
	"sync"
	"os"
	"path/filepath"
	"testing"
)

func TestFileFencedEffectStoreRestoresOwnershipAndEffects(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"fences.json")
	store,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	old:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"old",TaskID:"task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,old); err!=nil { t.Fatal(err) }
	if err:=store.CommitFenced(ctx,old,"result-1",[]byte("before handoff")); err!=nil { t.Fatal(err) }
	current:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"new",TaskID:"task",AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:2}
	if err:=store.ActivateOwnership(ctx,current); err!=nil { t.Fatal(err) }

	reopened,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	if err:=reopened.CommitFenced(ctx,old,"late",[]byte("stale")); err==nil { t.Fatal("stale owner committed after reopen") }
	if err:=reopened.CommitFenced(ctx,current,"result-2",[]byte("after handoff")); err!=nil { t.Fatalf("current owner rejected after reopen: %v",err) }
	if err:=reopened.CommitFenced(ctx,current,"result-2",[]byte("after handoff")); err!=nil { t.Fatalf("identical retry not idempotent: %v",err) }
	if err:=reopened.CommitFenced(ctx,current,"result-2",[]byte("different")); err==nil { t.Fatal("effect ID payload conflict accepted") }
	got,ok:=reopened.GetEffect("g","task","result-1")
	if !ok || string(got.Payload)!="before handoff" || got.ConsumerID!="old" { t.Fatalf("historical effect missing/corrupt: %+v %v",got,ok) }
	got.Payload[0]='X'
	again,_:=reopened.GetEffect("g","task","result-1")
	if string(again.Payload)!="before handoff" { t.Fatal("read payload aliases persisted state") }
}

func TestFileFencedEffectStorePersistsGenerationAndRejectsRegression(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"fences.json")
	store,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	current:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:7,MemberGeneration:4,LeaseGeneration:12}
	if err:=store.ActivateOwnership(ctx,current); err!=nil { t.Fatal(err) }
	reopened,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	regressed:=current
	regressed.LeaseGeneration=11
	if err:=reopened.ActivateOwnership(ctx,regressed); err==nil { t.Fatal("lease generation regression accepted after restart") }
	newer:=current
	newer.LeaseGeneration=13
	if err:=reopened.ActivateOwnership(ctx,newer); err!=nil { t.Fatalf("newer lease generation rejected: %v",err) }
}

func TestFileFencedEffectStoreUsesPrivateFilePermissions(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"fences.json")
	store,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,token); err!=nil { t.Fatal(err) }
	info,err:=os.Stat(path)
	if err!=nil { t.Fatal(err) }
	if hostEnforcesPosixFileModes() && info.Mode().Perm()!=0600 { t.Fatalf("file permissions=%o, want 600",info.Mode().Perm()) }
}


func TestFileFencedEffectStoreIndependentInstancesReloadBeforeMutation(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"shared.json")
	first,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	second,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	old:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"old",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	newOwner:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"new",TaskID:"t",AssignmentEpoch:2,MemberGeneration:1,LeaseGeneration:2}
	if err:=first.ActivateOwnership(ctx,old); err!=nil { t.Fatal(err) }
	if err:=second.ActivateOwnership(ctx,newOwner); err!=nil { t.Fatal(err) }
	if err:=first.CommitFenced(ctx,old,"stale",[]byte("no")); err==nil { t.Fatal("stale independent instance committed with cached owner") }
	if err:=first.CommitFenced(ctx,newOwner,"fresh",[]byte("yes")); err!=nil { t.Fatalf("first instance did not reload new owner: %v",err) }
	third,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	if got,ok:=third.GetEffect("g","t","fresh"); !ok || string(got.Payload)!="yes" { t.Fatalf("effect missing after independent instance write: %+v %v",got,ok) }
}

func TestFileFencedEffectStoreIndependentInstancesDoNotLoseUpdates(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"shared.json")
	const writers=8
	stores:=make([]*FileResourceRecoveryTaskConsumerFencedEffectStore,writers)
	for i:=range stores {
		var err error
		stores[i],err=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
		if err!=nil { t.Fatal(err) }
	}
	var wg sync.WaitGroup
	errCh:=make(chan error,writers)
	for i:=0;i<writers;i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:fmt.Sprintf("task-%d",i),AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
			errCh<-stores[i].ActivateOwnership(ctx,token)
		}(i)
	}
	wg.Wait(); close(errCh)
	for err:=range errCh { if err!=nil { t.Fatal(err) } }
	latest,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	for i:=0;i<writers;i++ {
		token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:fmt.Sprintf("task-%d",i),AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
		if err:=latest.CommitFenced(ctx,token,fmt.Sprintf("effect-%d",i),[]byte("ok")); err!=nil { t.Fatalf("task %d missing after concurrent independent writes: %v",i,err) }
	}
}



func TestFileFencedEffectStoreRevisionCASAcrossInstances(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"cas.json")
	first,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	second,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path); if err!=nil { t.Fatal(err) }
	r1,err:=first.Revision(ctx); if err!=nil { t.Fatal(err) }
	r2,err:=second.Revision(ctx); if err!=nil { t.Fatal(err) }
	if r1!=0 || r2!=0 { t.Fatalf("initial revisions = %d, %d",r1,r2) }
	tokenA:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"a",TaskID:"a-task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	tokenB:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"b",TaskID:"b-task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if revision,err:=first.ActivateOwnershipIfRevision(ctx,0,tokenA); err!=nil || revision!=1 { t.Fatalf("first CAS revision=%d err=%v",revision,err) }
	if revision,err:=second.ActivateOwnershipIfRevision(ctx,0,tokenB); err==nil || revision!=1 { t.Fatalf("stale CAS revision=%d err=%v",revision,err) }
	if revision,err:=second.Revision(ctx); err!=nil || revision!=1 { t.Fatalf("durable revision=%d err=%v",revision,err) }
	if err:=second.ActivateOwnership(ctx,tokenB); err!=nil { t.Fatalf("unconditional serialized activation failed: %v",err) }
	if revision,err:=first.Revision(ctx); err!=nil || revision!=2 { t.Fatalf("first instance did not refresh revision: %d %v",revision,err) }
}


func TestFileFencedEffectStoreRejectsRevisionOverflow(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"overflow.json")
	snapshot:=resourceRecoveryTaskConsumerFenceFile{Version:2,Revision:^uint64(0),Owners:[]resourceRecoveryTaskConsumerFenceOwnerRecord{},Effects:[]ResourceRecoveryTaskConsumerFencedEffect{}}
	data,err:=json.Marshal(snapshot)
	if err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(path,data,0600); err!=nil { t.Fatal(err) }
	store,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if err:=store.ActivateOwnership(ctx,token); err==nil { t.Fatal("ownership activation wrapped the maximum file revision") }
	if revision,err:=store.Revision(ctx); err!=nil || revision!=^uint64(0) { t.Fatalf("revision after rejected overflow = %d, %v",revision,err) }
}

func TestFileFencedEffectStoreContextLookupRefreshesIndependentInstance(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"lookup.json")
	reader,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	writer,err:=NewFileResourceRecoveryTaskConsumerFencedEffectStore(path)
	if err!=nil { t.Fatal(err) }
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"t",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	if _,ok,err:=reader.GetEffectContext(ctx,"g","t","effect"); err!=nil || ok { t.Fatalf("initial lookup = %v, %v",ok,err) }
	if err:=writer.ActivateOwnership(ctx,token); err!=nil { t.Fatal(err) }
	if err:=writer.CommitFenced(ctx,token,"effect",[]byte("durable")); err!=nil { t.Fatal(err) }
	got,ok,err:=reader.GetEffectContext(ctx,"g","t","effect")
	if err!=nil || !ok || string(got.Payload)!="durable" { t.Fatalf("refreshed lookup = %+v, %v, %v",got,ok,err) }
}
