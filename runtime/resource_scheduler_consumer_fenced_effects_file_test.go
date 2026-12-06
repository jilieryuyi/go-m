package runtime

import (
	"context"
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
	if info.Mode().Perm()!=0600 { t.Fatalf("file permissions=%o, want 600",info.Mode().Perm()) }
}
