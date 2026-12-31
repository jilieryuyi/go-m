package runtime

import (
	"context"
	"sync"
	"testing"
	"time"
)

type countingRunStore struct {
	inner *TableIncrementalExecutionMemoryStore
	mu sync.Mutex
	saves int
}
func (s *countingRunStore) Save(snapshot TableIncrementalExecutionRunSnapshot) error {
	if err:=s.inner.Save(snapshot);err!=nil{return err}
	s.mu.Lock();s.saves++;s.mu.Unlock()
	return nil
}
func (s *countingRunStore) Load(runID string)(TableIncrementalExecutionRunSnapshot,error){return s.inner.Load(runID)}
func (s *countingRunStore) SaveCount()int{s.mu.Lock();defer s.mu.Unlock();return s.saves}

func TestReconcileCommittedRunConcurrentCheckpointsEachDependencyWave(t *testing.T){
	now:=time.Unix(1200,0).UTC()
	run,err:=NewTableIncrementalExecutionRun("run-wave-checkpoints",incrementalTestSchedule())
	if err!=nil{t.Fatal(err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	for _,item:=range []struct{node,key string}{{"join","a-join"},{"right","x-right"},{"source","z-source"},{"left","y-left"}}{
		lease:=TableIncrementalTaskLease{RunID:"run-wave-checkpoints",PlanNodeID:item.node,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=results.Begin(lease,item.key,now);err!=nil{t.Fatal(err)}
		if _,err:=results.Commit(lease,item.key,[]byte(item.node),now);err!=nil{t.Fatal(err)}
	}
	checkpoints:=&countingRunStore{inner:NewTableIncrementalExecutionMemoryStore()}
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:NewMemoryTableIncrementalTransactionalSink(),Checkpoints:checkpoints}
	receipts,err:=coordinator.ReconcileCommittedRunConcurrentWithOptions(context.Background(),now.Add(time.Second),TableIncrementalConcurrentRecoveryOptions{MaxConcurrency:2,CheckpointEachWave:true})
	if err!=nil{t.Fatal(err)}
	if len(receipts)!=4{t.Fatalf("recovered %d tasks, want 4",len(receipts))}
	if checkpoints.SaveCount()<2{t.Fatalf("checkpoint saves=%d, want one or more per DAG wave",checkpoints.SaveCount())}
	snapshot,err:=checkpoints.Load("run-wave-checkpoints")
	if err!=nil{t.Fatal(err)}
	if snapshot.State!=TableIncrementalRunSucceeded{t.Fatalf("checkpoint state=%q",snapshot.State)}
}

func TestReconcileCommittedRunConcurrentOptionsRejectZeroWorkers(t *testing.T){
	run,err:=NewTableIncrementalExecutionRun("run-zero-workers",incrementalTestSchedule())
	if err!=nil{t.Fatal(err)}
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:NewMemoryTableIncrementalTaskResultStore(),Sink:NewMemoryTableIncrementalTransactionalSink(),Checkpoints:NewTableIncrementalExecutionMemoryStore()}
	_,err=coordinator.ReconcileCommittedRunConcurrentWithOptions(context.Background(),time.Now(),TableIncrementalConcurrentRecoveryOptions{})
	if err==nil{t.Fatal("expected zero-worker validation")}
}
