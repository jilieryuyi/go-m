package runtime

import (
	"context"
	"testing"
	"time"
)

func prepareMultiOperationRecovery(t *testing.T, runID string) (*TableIncrementalExecutionRun,*MemoryTableIncrementalTaskResultStore,*MemoryTableIncrementalTransactionalSink,*TableIncrementalExecutionMemoryStore,*MemoryTableIncrementalTaskCompletionManifestStore) {
	t.Helper()
	now:=time.Unix(1200,0).UTC()
	run,err:=NewTableIncrementalExecutionRun(runID,incrementalTestSchedule()); if err!=nil{t.Fatal(err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	keys:=[]string{"op-a","op-b"}
	for i,key:=range keys {
		lease:=TableIncrementalTaskLease{RunID:runID,PlanNodeID:"source",WorkerID:"worker",Token:uint64(i+1),ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=results.Begin(lease,key,now);err!=nil{t.Fatal(err)}
		if _,err:=results.Commit(lease,key,[]byte(key),now.Add(time.Second));err!=nil{t.Fatal(err)}
	}
	manifests:=NewMemoryTableIncrementalTaskCompletionManifestStore()
	if err:=manifests.PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest{RunID:runID,PlanNodeID:"source",OperationKeys:keys,CompletedAt:now.Add(2*time.Second)});err!=nil{t.Fatal(err)}
	return run,results,NewMemoryTableIncrementalTransactionalSink(),NewTableIncrementalExecutionMemoryStore(),manifests
}

func TestReconcileCommittedRunRecoversAllOperationsBeforeTaskSuccess(t *testing.T) {
	now:=time.Unix(1200,0).UTC()
	run,results,sink,checkpoints,manifests:=prepareMultiOperationRecovery(t,"run-multi-sequential")
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints,CompletionManifests:manifests}
	receipts,err:=coordinator.ReconcileCommittedRun(now.Add(3*time.Second));if err!=nil{t.Fatal(err)}
	if len(receipts)!=2{t.Fatalf("receipts=%d, want 2",len(receipts))}
	if got:=run.Snapshot().Tasks[0].State;got!=TableIncrementalTaskSucceeded{t.Fatalf("source state=%q",got)}
	for _,key:=range []string{"op-a","op-b"}{if _,_,err:=sink.Load(key);err!=nil{t.Fatalf("operation %q was not applied: %v",key,err)}}
}

func TestReconcileCommittedRunRejectsUnsealedMultiOperationTask(t *testing.T) {
	now:=time.Unix(1200,0).UTC()
	run,results,sink,checkpoints,_:=prepareMultiOperationRecovery(t,"run-multi-unsealed")
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints}
	if _,err:=coordinator.ReconcileCommittedRun(now.Add(3*time.Second));err==nil{t.Fatal("expected missing completion manifest rejection")}
	if got:=run.Snapshot().Tasks[0].State;got==TableIncrementalTaskSucceeded{t.Fatal("unsealed task must not be marked succeeded")}
}

func TestReconcileCommittedRunConcurrentRecoversOperationGroups(t *testing.T) {
	now:=time.Unix(1200,0).UTC()
	run,results,sink,checkpoints,manifests:=prepareMultiOperationRecovery(t,"run-multi-concurrent")
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints,CompletionManifests:manifests}
	receipts,err:=coordinator.ReconcileCommittedRunConcurrent(context.Background(),now.Add(3*time.Second),2);if err!=nil{t.Fatal(err)}
	if len(receipts)!=2{t.Fatalf("receipts=%d, want 2",len(receipts))}
	if got:=run.Snapshot().Tasks[0].State;got!=TableIncrementalTaskSucceeded{t.Fatalf("source state=%q",got)}
	for _,key:=range []string{"op-a","op-b"}{if _,_,err:=sink.Load(key);err!=nil{t.Fatalf("operation %q was not applied: %v",key,err)}}
}
