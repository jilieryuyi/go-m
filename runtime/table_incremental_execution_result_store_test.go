package runtime

import (
	"bytes"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func resultTestLease(worker string, token uint64, now time.Time) TableIncrementalTaskLease {
	return TableIncrementalTaskLease{
		RunID:"result-run", PlanNodeID:"node-1", WorkerID:worker,
		Token:token, ExpiresAt:now.Add(time.Minute),
	}
}

func TestMemoryTaskResultStoreCommitReplayAndFencing(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	now:=time.Now().UTC()
	first:=resultTestLease("worker-a",1,now)
	record,replay,err:=store.Begin(first,"stable-key",now)
	if err!=nil||replay||record.State!=TableIncrementalTaskResultExecuting { t.Fatalf("begin=%#v replay=%v err=%v",record,replay,err) }
	committed,err:=store.Commit(first,"stable-key",[]byte("result-v1"),now.Add(time.Second))
	if err!=nil||committed.State!=TableIncrementalTaskResultCommitted { t.Fatalf("commit=%#v err=%v",committed,err) }
	if _,err:=store.Commit(first,"stable-key",[]byte("result-v1"),now.Add(time.Second));!errors.Is(err,ErrTableIncrementalTaskResultAlreadyCommitted){
		t.Fatalf("duplicate commit error=%v, want already committed",err)
	}
	retry:=resultTestLease("worker-b",2,now.Add(2*time.Second))
	replayed,replay,err:=store.Begin(retry,"stable-key",now.Add(2*time.Second))
	if err!=nil||!replay||!bytes.Equal(replayed.Result,[]byte("result-v1")) { t.Fatalf("replay=%#v replayFlag=%v err=%v",replayed,replay,err) }
	if replayed.WorkerID!="worker-b"||replayed.FencingToken!=retry.Token { t.Fatalf("replayed fencing owner=%q/%d, want worker-b/%d",replayed.WorkerID,replayed.FencingToken,retry.Token) }
	if _,err:=store.Commit(first,"stable-key",[]byte("stale"),now.Add(2*time.Second)); !errors.Is(err,ErrTableIncrementalTaskResultFenced) {
		t.Fatalf("stale commit error=%v, want fenced",err)
	}
}

func TestMemoryTaskResultStoreRetryableThenNewAttempt(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	now:=time.Now().UTC()
	first:=resultTestLease("worker-a",7,now)
	if _,_,err:=store.Begin(first,"retry-key",now);err!=nil{t.Fatal(err)}
	if err:=store.MarkRetryable(first,"retry-key","temporary failure",now.Add(time.Second));err!=nil{t.Fatal(err)}
	record,err:=store.Load("retry-key")
	if err!=nil||record.State!=TableIncrementalTaskResultRetryable||record.Error!="temporary failure"{t.Fatalf("record=%#v err=%v",record,err)}
	second:=resultTestLease("worker-b",8,now.Add(2*time.Second))
	if _,replay,err:=store.Begin(second,"retry-key",now.Add(2*time.Second));err!=nil||replay{t.Fatalf("retry begin replay=%v err=%v",replay,err)}
	if _,err:=store.Commit(first,"retry-key",[]byte("stale"),now.Add(3*time.Second));!errors.Is(err,ErrTableIncrementalTaskResultFenced){t.Fatalf("old worker commit=%v",err)}
	if _,err:=store.Commit(second,"retry-key",[]byte("success"),now.Add(3*time.Second));err!=nil{t.Fatal(err)}
}

func TestTaskResultStoreRejectsExpiredLease(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	now:=time.Now().UTC()
	lease:=resultTestLease("worker",1,now)
	expiredAt:=lease.ExpiresAt
	if _,_,err:=store.Begin(lease,"expired-key",expiredAt);!errors.Is(err,ErrTableIncrementalTaskLeaseExpired){t.Fatalf("expired begin=%v",err)}
}

func TestFileTaskResultStorePersistsAndReplaysCommittedResult(t *testing.T) {
	dir:=t.TempDir()
	firstStore,err:=NewFileTableIncrementalTaskResultStore(dir);if err!=nil{t.Fatal(err)}
	secondStore,err:=NewFileTableIncrementalTaskResultStore(dir);if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease:=resultTestLease("worker-a",3,now)
	if _,replay,err:=firstStore.Begin(lease,"durable-key",now);err!=nil||replay{t.Fatalf("begin replay=%v err=%v",replay,err)}
	if _,err:=firstStore.Commit(lease,"durable-key",[]byte("durable-result"),now.Add(time.Second));err!=nil{t.Fatal(err)}
	record,err:=secondStore.Load("durable-key")
	if err!=nil||record.State!=TableIncrementalTaskResultCommitted||!bytes.Equal(record.Result,[]byte("durable-result")){t.Fatalf("loaded=%#v err=%v",record,err)}
	newLease:=resultTestLease("worker-b",4,now.Add(2*time.Second))
	replayed,replay,err:=secondStore.Begin(newLease,"durable-key",now.Add(2*time.Second))
	if err!=nil||!replay||!bytes.Equal(replayed.Result,[]byte("durable-result")){t.Fatalf("replay=%#v replayFlag=%v err=%v",replayed,replay,err)}
	if replayed.WorkerID!="worker-b"||replayed.FencingToken!=newLease.Token{t.Fatalf("replayed fencing owner=%q/%d, want worker-b/%d",replayed.WorkerID,replayed.FencingToken,newLease.Token)}
	if _,err:=firstStore.Commit(lease,"durable-key",[]byte("stale"),now.Add(3*time.Second));!errors.Is(err,ErrTableIncrementalTaskResultFenced){t.Fatalf("stale file-store commit=%v, want fenced",err)}
}

func TestFileTaskResultStoreConcurrentBeginHasOneOwner(t *testing.T) {
	dir:=t.TempDir()
	stores:=make([]*FileTableIncrementalTaskResultStore,2)
	for i:=range stores{store,err:=NewFileTableIncrementalTaskResultStore(dir);if err!=nil{t.Fatal(err)};stores[i]=store}
	now:=time.Now().UTC()
	var wg sync.WaitGroup
	errs:=make(chan error,24)
	for i:=0;i<24;i++{
		wg.Add(1)
		go func(i int){defer wg.Done();lease:=resultTestLease(string(rune('a'+i)),1,now);_,_,err:=stores[i%2].Begin(lease,"one-key",now);errs<-err}(i)
	}
	wg.Wait();close(errs)
	success:=0
	for err:=range errs{if err==nil{success++}else if !errors.Is(err,ErrTableIncrementalTaskResultFenced){t.Fatalf("unexpected begin error: %v",err)}}
	if success!=1{t.Fatalf("successful Begin calls=%d, want 1",success)}
}

func TestFileTaskResultStoreFailsClosedOnCorruption(t *testing.T) {
	dir:=t.TempDir()
	store,err:=NewFileTableIncrementalTaskResultStore(dir);if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC();lease:=resultTestLease("worker",1,now)
	if _,_,err:=store.Begin(lease,"corrupt-key",now);err!=nil{t.Fatal(err)}
	path:=store.recordPath("corrupt-key")
	if err:=os.WriteFile(path,[]byte("{bad"),0600);err!=nil{t.Fatal(err)}
	if _,_,err:=store.Begin(lease,"corrupt-key",now);err==nil{t.Fatal("corrupt result journal must fail closed")}
}

func TestTaskResultStoreRejectsIdempotencyKeyRebinding(t *testing.T) {
	store:=NewMemoryTableIncrementalTaskResultStore()
	now:=time.Now().UTC()
	lease:=resultTestLease("worker",1,now)
	if _,_,err:=store.Begin(lease,"same-key",now);err!=nil{t.Fatal(err)}
	other:=lease;other.PlanNodeID="different-node"
	if _,_,err:=store.Begin(other,"same-key",now);err==nil{t.Fatal("idempotency key rebinding must fail")}
}


func TestCommittedTaskResultRepairsSchedulerCrashWindow(t *testing.T) {
	schedule:=incrementalTestSchedule()
	run,err:=NewTableIncrementalExecutionRun("result-recovery",schedule)
	if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker-a",time.Minute)
	if err!=nil||!ok{t.Fatalf("claim=%#v ok=%v err=%v",lease,ok,err)}
	store:=NewMemoryTableIncrementalTaskResultStore()
	if _,replay,err:=run.BeginTaskExecutionResult(store,lease,"publish-output",now);err!=nil||replay{t.Fatalf("begin replay=%v err=%v",replay,err)}
	if _,err:=run.CommitTaskExecutionResult(store,lease,"publish-output",[]byte("published"),now.Add(time.Second));err!=nil{t.Fatal(err)}

	// Simulate process loss after the durable result commit but before the
	// scheduler's task-success checkpoint was written.
	checkpoint:=run.Snapshot()
	restored,err:=RestoreTableIncrementalExecutionRun(checkpoint,schedule,TableIncrementalExecutionRecoveryOptions{RecoverRunningTasks:true})
	if err!=nil{t.Fatal(err)}
	if err:=validateIncrementalRunSnapshot(restored.Snapshot());err!=nil{t.Fatalf("recovered snapshot invalid: %v",err)}
	if err:=restored.ApplyCommittedTaskExecutionResult(store,lease.PlanNodeID,"publish-output",now.Add(2*time.Second));err!=nil{t.Fatal(err)}
	for _,task:=range restored.Snapshot().Tasks{
		if task.PlanNodeID==lease.PlanNodeID{
			if task.State!=TableIncrementalTaskSucceeded||task.LeaseOwner!=""||task.LeaseToken!=0||task.LeaseExpiresAt!=nil{t.Fatalf("reconciled task=%#v",task)}
		}
	}
	if err:=validateIncrementalRunSnapshot(restored.Snapshot());err!=nil{t.Fatalf("reconciled snapshot invalid: %v",err)}
	if err:=restored.ApplyCommittedTaskExecutionResult(store,lease.PlanNodeID,"publish-output",now.Add(3*time.Second));err!=nil{t.Fatalf("reconciliation should be idempotent: %v",err)}
}

func TestApplyCommittedTaskResultRejectsUncommittedAndWrongOperation(t *testing.T) {
	schedule:=incrementalTestSchedule()
	run,err:=NewTableIncrementalExecutionRun("result-guard",schedule)
	if err!=nil{t.Fatal(err)}
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Minute)
	if err!=nil||!ok{t.Fatalf("claim=%#v ok=%v err=%v",lease,ok,err)}
	store:=NewMemoryTableIncrementalTaskResultStore()
	if _,_,err:=run.BeginTaskExecutionResult(store,lease,"operation-a",time.Now().UTC());err!=nil{t.Fatal(err)}
	if err:=run.ApplyCommittedTaskExecutionResult(store,lease.PlanNodeID,"operation-a",time.Now().UTC());err==nil{t.Fatal("executing result must not complete scheduler task")}
	if err:=run.ApplyCommittedTaskExecutionResult(store,lease.PlanNodeID,"operation-b",time.Now().UTC());err==nil{t.Fatal("different operation key must not be accepted")}
}
