package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func prepareMultiOperationRecovery(t *testing.T, runID string) (*TableIncrementalExecutionRun,*MemoryTableIncrementalTaskResultStore,*MemoryTableIncrementalTransactionalSink,*TableIncrementalExecutionMemoryStore,*MemoryTableIncrementalTaskCompletionManifestStore) {
	t.Helper()
	now:=time.Unix(1200,0).UTC()
	run,err:=NewTableIncrementalExecutionRun(runID,incrementalTestSchedule()); if err!=nil{t.Fatal(err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	keys:=[]string{"op-a","op-b"}
	for _,key:=range keys {
		lease:=TableIncrementalTaskLease{RunID:runID,PlanNodeID:"source",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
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


func TestGroupCommittedTaskOperationsRejectsMixedFencingGenerations(t *testing.T) {
	now := time.Unix(1300, 0).UTC()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	if err := manifests.PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest{
		RunID: "run-mixed-generation", PlanNodeID: "source",
		OperationKeys: []string{"op-a", "op-b"}, CompletedAt: now,
	}); err != nil { t.Fatal(err) }
	records := []TableIncrementalTaskExecutionResult{
		{RunID:"run-mixed-generation", PlanNodeID:"source", IdempotencyKey:"op-a", State:TableIncrementalTaskResultCommitted, WorkerID:"worker-a", FencingToken:7, Result:[]byte("a")},
		{RunID:"run-mixed-generation", PlanNodeID:"source", IdempotencyKey:"op-b", State:TableIncrementalTaskResultCommitted, WorkerID:"worker-a", FencingToken:8, Result:[]byte("b")},
	}
	if _, err := groupCommittedTaskOperations(records, "run-mixed-generation", manifests); !errors.Is(err, ErrTableIncrementalTaskResultMixedFencingGeneration) {
		t.Fatalf("mixed token error=%v; want ErrTableIncrementalTaskResultMixedFencingGeneration", err)
	}
	records[1].FencingToken = 7
	records[1].WorkerID = "worker-b"
	if _, err := groupCommittedTaskOperations(records, "run-mixed-generation", manifests); !errors.Is(err, ErrTableIncrementalTaskResultMixedFencingGeneration) {
		t.Fatalf("mixed worker error=%v; want ErrTableIncrementalTaskResultMixedFencingGeneration", err)
	}
}

func TestGroupCommittedTaskOperationsAcceptsOneFencingGeneration(t *testing.T) {
	now := time.Unix(1300, 0).UTC()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	if err := manifests.PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest{
		RunID:"run-one-generation", PlanNodeID:"source", OperationKeys:[]string{"op-a","op-b"}, CompletedAt:now,
	}); err != nil { t.Fatal(err) }
	records := []TableIncrementalTaskExecutionResult{
		{RunID:"run-one-generation",PlanNodeID:"source",IdempotencyKey:"op-b",State:TableIncrementalTaskResultCommitted,WorkerID:"worker",FencingToken:3},
		{RunID:"run-one-generation",PlanNodeID:"source",IdempotencyKey:"op-a",State:TableIncrementalTaskResultCommitted,WorkerID:"worker",FencingToken:3},
	}
	groups, err := groupCommittedTaskOperations(records,"run-one-generation",manifests)
	if err != nil { t.Fatal(err) }
	if len(groups)!=1 || len(groups[0].Operations)!=2 { t.Fatalf("groups=%#v",groups) }
}
