package runtime

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func newLeaseIndexTestRun(t *testing.T, ids ...string) *TableIncrementalExecutionRun {
	t.Helper()
	tasks:=make([]TableIncrementalExecutionTask,len(ids))
	for i,id:=range ids { tasks[i]=TableIncrementalExecutionTask{PlanNodeID:id} }
	run,err:=NewTableIncrementalExecutionRun("lease-expiry-index",TableIncrementalExecutionSchedule{
		UniqueTaskCount:len(tasks),Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}},
	})
	if err!=nil { t.Fatal(err) }
	return run
}

func TestLeaseExpiryIndexSelectsLexicalMinimumAcrossExpiredPrefix(t *testing.T) {
	run:=newLeaseIndexTestRun(t,"zeta","beta","alpha","ready")
	now:=time.Now().UTC()
	run.mu.Lock()
	for i,id:=range []string{"zeta","beta","alpha"} {
		status:=&run.snapshot.Tasks[run.taskIndex[id]]
		status.State=TableIncrementalTaskRunning
		status.Attempt=1
		status.LeaseOwner="worker"
		status.LeaseToken=1
		expires:=now.Add(-time.Duration(i+1)*time.Second)
		status.LeaseExpiresAt=&expires
		run.pushLeaseExpiryLocked(status)
	}
	run.rebuildTaskStateCountsLocked()
	run.rebuildReadyIndexLocked()
	got:=run.expiredLeaseTaskIndicesLocked(now,2)
	if len(got)!=2 { run.mu.Unlock(); t.Fatalf("got %d expired candidates, want 2",len(got)) }
	ids:=[]string{run.snapshot.Tasks[got[0]].PlanNodeID,run.snapshot.Tasks[got[1]].PlanNodeID}
	run.mu.Unlock()
	if want:=[]string{"alpha","beta"};!reflect.DeepEqual(ids,want) { t.Fatalf("expired lexical minima=%v, want %v",ids,want) }
}

func TestLeaseExpiryIndexDiscardsRenewedStaleEntries(t *testing.T) {
	run:=newLeaseIndexTestRun(t,"task")
	now:=time.Now().UTC()
	run.mu.Lock()
	status:=&run.snapshot.Tasks[0]
	status.State=TableIncrementalTaskRunning
	status.Attempt=1
	status.LeaseOwner="worker"
	status.LeaseToken=1
	oldExpiry:=now.Add(time.Minute)
	status.LeaseExpiresAt=&oldExpiry
	run.pushLeaseExpiryLocked(status)
	newExpiry:=now.Add(2*time.Minute)
	status.LeaseExpiresAt=&newExpiry
	status.LeaseToken=2
	run.pushLeaseExpiryLocked(status)
	run.rebuildTaskStateCountsLocked()
	run.mu.Unlock()

	run.mu.Lock()
	if got:=run.expiredLeaseTaskIndicesLocked(oldExpiry.Add(time.Second),1);len(got)!=0 {
		t.Fatalf("renewed lease appeared expired before new deadline: %v",got)
	}
	if got:=run.expiredLeaseTaskIndicesLocked(newExpiry.Add(time.Second),1);len(got)!=1||got[0]!=0 {
		t.Fatalf("renewed lease missing at new deadline: %v",got)
	}
	run.mu.Unlock()
}

func TestLeaseExpiryIndexTracksClaimRenewalAndCompletion(t *testing.T) {
	run:=newLeaseIndexTestRun(t,"task")
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Hour)
	if err!=nil||!ok { t.Fatalf("claim ok=%v err=%v",ok,err) }
	run.mu.Lock()
	if run.leaseExpiry.Len()!=1 { t.Fatalf("heap entries after claim=%d, want 1",run.leaseExpiry.Len()) }
	run.mu.Unlock()

	renewed,err:=run.RenewTaskLease(lease,2*time.Hour)
	if err!=nil { t.Fatal(err) }
	run.mu.Lock()
	if run.leaseExpiry.Len()!=2 { t.Fatalf("heap entries after renewal=%d, want stale+current entries",run.leaseExpiry.Len()) }
	run.mu.Unlock()

	if err:=run.CompleteTaskWithLease(renewed,nil);err!=nil { t.Fatal(err) }
	run.mu.Lock()
	got:=run.expiredLeaseTaskIndicesLocked(time.Now().UTC().Add(3*time.Hour),1)
	run.mu.Unlock()
	if len(got)!=0 { t.Fatalf("completed lease remained reclaimable: %v",got) }
}

func TestLeaseExpiryIndexRebuildsOnCheckpointRestore(t *testing.T) {
	run:=newLeaseIndexTestRun(t,"a","b")
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Hour)
	if err!=nil||!ok { t.Fatalf("claim ok=%v err=%v",ok,err) }
	store:=NewTableIncrementalExecutionMemoryStore()
	if err:=run.Checkpoint(store);err!=nil { t.Fatal(err) }
	snapshot,err:=store.Load("lease-expiry-index")
	if err!=nil { t.Fatal(err) }
	restored,err:=RestoreTableIncrementalExecutionRun(snapshot,run.schedule,TableIncrementalExecutionRecoveryOptions{RecoverRunningTasks:true})
	if err!=nil { t.Fatal(err) }
	restored.mu.Lock()
	if restored.leaseExpiry.Len()!=0 { t.Fatalf("recovered running task should be Ready; expiry heap has %d entries",restored.leaseExpiry.Len()) }
	restored.mu.Unlock()
	next,ok,err:=restored.ClaimReadyTaskWithLease("worker-2",time.Hour)
	if err!=nil||!ok||next.PlanNodeID!=lease.PlanNodeID { t.Fatalf("restored claim=%#v ok=%v err=%v",next,ok,err) }
	restored.mu.Lock()
	if restored.leaseExpiry.Len()!=1 { t.Fatalf("expiry heap after post-restore claim=%d, want 1",restored.leaseExpiry.Len()) }
	restored.mu.Unlock()
}

func BenchmarkExpiredLeaseIndexLookup(b *testing.B) {
	for _, count := range []int{256,4096,16384} {
		b.Run(fmt.Sprintf("running-%d/one-expired",count),func(b *testing.B) {
			tasks:=make([]TableIncrementalExecutionTask,count)
			for i:=range tasks { tasks[i]=TableIncrementalExecutionTask{PlanNodeID:fmt.Sprintf("task-%06d",i)} }
			run,err:=NewTableIncrementalExecutionRun(fmt.Sprintf("expiry-index-bench-%d",count),TableIncrementalExecutionSchedule{
				UniqueTaskCount:count,Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}},
			})
			if err!=nil { b.Fatal(err) }
			now:=time.Now().UTC()
			run.mu.Lock()
			for i:=range run.snapshot.Tasks {
				status:=&run.snapshot.Tasks[i]
				run.setTaskStateLocked(i,TableIncrementalTaskRunning)
				status.Attempt=1
				status.LeaseOwner="worker"
				status.LeaseToken=1
				expires:=now.Add(time.Hour)
				if i==count/2 { expires=now.Add(-time.Second) }
				status.LeaseExpiresAt=&expires
				run.pushLeaseExpiryLocked(status)
			}
			run.mu.Unlock()
			b.ReportAllocs()
			b.ResetTimer()
			for i:=0;i<b.N;i++ {
				run.mu.Lock()
				_ = run.firstExpiredLeaseTaskIDLocked(now)
				run.mu.Unlock()
			}
		})
	}
}

func TestLeaseExpiryIndexCompactsRepeatedRenewals(t *testing.T) {
	run:=newLeaseIndexTestRun(t,"task")
	now:=time.Now().UTC()
	run.mu.Lock()
	status:=&run.snapshot.Tasks[0]
	run.setTaskStateLocked(0,TableIncrementalTaskRunning)
	status.LeaseOwner="worker"
	for token:=uint64(1);token<=128;token++ {
		status.Attempt=int(token)
		status.LeaseToken=token
		expires:=now.Add(time.Duration(token)*time.Hour)
		status.LeaseExpiresAt=&expires
		run.pushLeaseExpiryLocked(status)
	}
	if got:=run.leaseExpiry.Len();got>4*len(run.snapshot.Tasks)+64 {
		run.mu.Unlock()
		t.Fatalf("stale expiry heap grew to %d entries; bound is %d",got,4*len(run.snapshot.Tasks)+64)
	}
	lastExpiry:=*status.LeaseExpiresAt
	got:=run.expiredLeaseTaskIndicesLocked(lastExpiry.Add(time.Second),1)
	run.mu.Unlock()
	if len(got)!=1||got[0]!=0 { t.Fatalf("current renewed lease candidate=%v, want task index 0",got) }
}
