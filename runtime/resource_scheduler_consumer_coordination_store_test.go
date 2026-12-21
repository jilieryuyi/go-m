package runtime

import (
	"context"
	"encoding/json"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func coordinationFixture() ResourceRecoveryTaskConsumerCoordinationSnapshot {
	token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:"g",ConsumerID:"c",TaskID:"task",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1}
	payload:=[]byte("committed")
	return ResourceRecoveryTaskConsumerCoordinationSnapshot{
		Revision:1,
		Groups:map[string]ResourceRecoveryTaskConsumerGroupState{
			"g":{GroupID:"g",Revision:1,Epoch:1,UpdatedAt:time.Now(),Members:map[string]ResourceRecoveryTaskConsumerGroupMember{"c":{ConsumerID:"c",Generation:1,JoinedAt:time.Now(),HeartbeatAt:time.Now(),ExpiresAt:time.Now().Add(time.Hour)}}},
		},
		Leases:map[string]ResourceRecoveryTaskEventConsumerLease{"g":{GroupID:"g",ConsumerID:"c",Generation:1,ExpiresAt:time.Now().Add(time.Hour),UpdatedAt:time.Now()}},
		Owners:[]ResourceRecoveryTaskConsumerOwnershipToken{token},
		Effects:[]ResourceRecoveryTaskConsumerFencedEffect{{GroupID:"g",TaskID:"task",EffectID:"e1",ConsumerID:"c",AssignmentEpoch:1,MemberGeneration:1,LeaseGeneration:1,Payload:payload,PayloadHash:sha256.Sum256(payload),CommittedAt:time.Now()}},
	}
}

func TestMemoryConsumerCoordinationStoreCommitsAllDomainsAtomically(t *testing.T) {
	ctx:=context.Background()
	store:=NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	next:=coordinationFixture()
	if err:=store.CompareAndSwap(ctx,0,next); err!=nil { t.Fatal(err) }
	got,err:=store.Load(ctx); if err!=nil { t.Fatal(err) }
	if got.Revision!=1 || len(got.Groups)!=1 || len(got.Leases)!=1 || len(got.Owners)!=1 || len(got.Effects)!=1 { t.Fatalf("incomplete atomic snapshot: %+v",got) }
	got.Effects[0].Payload[0]='X'
	got.Groups["g"].Members["c"]=ResourceRecoveryTaskConsumerGroupMember{}
	again,err:=store.Load(ctx); if err!=nil { t.Fatal(err) }
	if string(again.Effects[0].Payload)!="committed" || again.Groups["g"].Members["c"].Generation!=1 { t.Fatal("loaded snapshot aliases internal state") }
}

func TestFileConsumerCoordinationStoreCASAcrossInstances(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"coordination.json")
	first,err:=NewFileResourceRecoveryTaskConsumerCoordinationStore(path); if err!=nil { t.Fatal(err) }
	second,err:=NewFileResourceRecoveryTaskConsumerCoordinationStore(path); if err!=nil { t.Fatal(err) }
	base,err:=first.Load(ctx); if err!=nil { t.Fatal(err) }
	nextA:=coordinationFixture()
	nextB:=coordinationFixture()
	nextB.Groups["g"]=cloneResourceRecoveryTaskConsumerGroupState(nextB.Groups["g"])
	nextB.Groups["g"].Members["other"]=ResourceRecoveryTaskConsumerGroupMember{ConsumerID:"other",Generation:1}
	var wg sync.WaitGroup
	start:=make(chan struct{})
	errA,errB:=make(chan error,1),make(chan error,1)
	wg.Add(2)
	go func(){ defer wg.Done(); <-start; errA<-first.CompareAndSwap(ctx,base.Revision,nextA) }()
	go func(){ defer wg.Done(); <-start; errB<-second.CompareAndSwap(ctx,base.Revision,nextB) }()
	close(start); wg.Wait()
	a,b:=<-errA,<-errB
	if (a==nil)==(b==nil) { t.Fatalf("expected exactly one CAS winner, got %v / %v",a,b) }
	latest,err:=second.Load(ctx); if err!=nil { t.Fatal(err) }
	if latest.Revision!=1 || len(latest.Groups)!=1 || len(latest.Owners)!=1 || len(latest.Effects)!=1 { t.Fatalf("partial or stale commit: %+v",latest) }
	info,err:=os.Stat(path); if err!=nil { t.Fatal(err) }; if hostEnforcesPosixFileModes() && info.Mode().Perm()!=0600 { t.Fatalf("snapshot mode=%o",info.Mode().Perm()) }
}

func TestConsumerCoordinationStoreRejectsInvalidCrossDomainEffect(t *testing.T) {
	store:=NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	next:=coordinationFixture()
	next.Effects[0].ConsumerID="different-owner"
	if err:=store.CompareAndSwap(context.Background(),0,next); err==nil { t.Fatal("effect from a non-current owner accepted") }
	got,err:=store.Load(context.Background()); if err!=nil { t.Fatal(err) }
	if got.Revision!=0 || len(got.Groups)!=0 { t.Fatal("invalid transaction changed store") }
}

func TestFileConsumerCoordinationStoreReopensWholeSnapshot(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"coordination.json")
	store,err:=NewFileResourceRecoveryTaskConsumerCoordinationStore(path); if err!=nil { t.Fatal(err) }
	if err:=store.CompareAndSwap(ctx,0,coordinationFixture()); err!=nil { t.Fatal(err) }
	reopened,err:=NewFileResourceRecoveryTaskConsumerCoordinationStore(path); if err!=nil { t.Fatal(err) }
	got,err:=reopened.Load(ctx); if err!=nil { t.Fatal(err) }
	if got.Revision!=1 || got.Groups["g"].Epoch!=1 || got.Leases["g"].Generation!=1 || got.Owners[0].TaskID!="task" || string(got.Effects[0].Payload)!="committed" { t.Fatalf("snapshot did not recover all domains: %+v",got) }
}


func TestConsumerCoordinationStoreRejectsStaleOwnerLeaseAndMember(t *testing.T) {
	store:=NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
	for name,mutate:=range map[string]func(*ResourceRecoveryTaskConsumerCoordinationSnapshot){
		"lease generation":func(s *ResourceRecoveryTaskConsumerCoordinationSnapshot){ lease:=s.Leases["g"]; lease.Generation++; s.Leases["g"]=lease },
		"member generation":func(s *ResourceRecoveryTaskConsumerCoordinationSnapshot){ group:=s.Groups["g"]; member:=group.Members["c"]; member.Generation++; group.Members["c"]=member; s.Groups["g"]=group },
	} {
		t.Run(name,func(t *testing.T){
			next:=coordinationFixture(); mutate(&next)
			if err:=store.CompareAndSwap(context.Background(),0,next); err==nil { t.Fatal("stale owner relationship accepted") }
		})
	}
}


func TestLegacyConsumerCoordinationStoresRejectRevisionOverflow(t *testing.T) {
	maxRevision := ^uint64(0)
	current := coordinationFixture()
	current.Revision = maxRevision
	next := coordinationFixture()
	next.Revision = 1 // Keep the candidate snapshot structurally valid; overflow guard follows CAS validation.

	t.Run("memory", func(t *testing.T) {
		store := NewMemoryResourceRecoveryTaskConsumerCoordinationStore()
		store.snapshot = cloneResourceRecoveryTaskConsumerCoordinationSnapshot(current)
		err := store.CompareAndSwap(context.Background(), maxRevision, next)
		if err == nil || !strings.Contains(err.Error(), "revision overflow") {
			t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
		}
		got, err := store.Load(context.Background())
		if err != nil { t.Fatal(err) }
		if got.Revision != maxRevision { t.Fatalf("revision = %d, want %d", got.Revision, maxRevision) }
	})

	t.Run("file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "coordination.json")
		data, err := json.Marshal(resourceRecoveryTaskConsumerCoordinationFile{Version: 1, Snapshot: current})
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
		store, err := NewFileResourceRecoveryTaskConsumerCoordinationStore(path)
		if err != nil { t.Fatal(err) }
		err = store.CompareAndSwap(context.Background(), maxRevision, next)
		if err == nil || !strings.Contains(err.Error(), "revision overflow") {
			t.Fatalf("CompareAndSwap error = %v, want revision overflow", err)
		}
		reopened, err := NewFileResourceRecoveryTaskConsumerCoordinationStore(path)
		if err != nil { t.Fatal(err) }
		got, err := reopened.Load(context.Background())
		if err != nil { t.Fatal(err) }
		if got.Revision != maxRevision { t.Fatalf("persisted revision = %d, want %d", got.Revision, maxRevision) }
	})
}

func TestLegacyConsumerCoordinationDirectorySyncReportsOpenFailure(t *testing.T) {
	err := syncResourceRecoveryTaskConsumerCoordinationDirectory(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "open coordination snapshot directory") {
		t.Fatalf("directory sync error = %v, want explicit open failure", err)
	}
}
