package runtime

import (
	"context"
	"sync"
	"testing"
	"time"
)

type concurrencyTrackingSink struct {
	inner TableIncrementalTransactionalSink
	mu sync.Mutex
	active int
	maxActive int
}
func (s *concurrencyTrackingSink) Apply(key string, token uint64, payload []byte)(TableIncrementalSinkReceipt,error){
	s.mu.Lock();s.active++;if s.active>s.maxActive{s.maxActive=s.active};s.mu.Unlock()
	// Yield to allow independent wave members to overlap.
	time.Sleep(10*time.Millisecond)
	receipt,err:=s.inner.Apply(key,token,payload)
	s.mu.Lock();s.active--;s.mu.Unlock()
	return receipt,err
}
func (s *concurrencyTrackingSink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){return s.inner.Load(key)}

func TestReconcileCommittedRunConcurrentRespectsDAGAndUsesWorkers(t *testing.T){
	now:=time.Unix(900,0).UTC()
	run,err:=NewTableIncrementalExecutionRun("run-concurrent",incrementalTestSchedule())
	if err!=nil{t.Fatal(err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	for _,item:=range []struct{node,key string}{{"join","a-join"},{"right","x-right"},{"source","z-source"},{"left","y-left"}}{
		lease:=TableIncrementalTaskLease{RunID:"run-concurrent",PlanNodeID:item.node,WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
		if _,_,err:=results.Begin(lease,item.key,now);err!=nil{t.Fatal(err)}
		if _,err:=results.Commit(lease,item.key,[]byte(item.node),now);err!=nil{t.Fatal(err)}
	}
	tracker:=&concurrencyTrackingSink{inner:NewMemoryTableIncrementalTransactionalSink()}
	checkpoints:=NewTableIncrementalExecutionMemoryStore()
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:tracker,Checkpoints:checkpoints}
	receipts,err:=coordinator.ReconcileCommittedRunConcurrent(context.Background(),now.Add(time.Second),3)
	if err!=nil{t.Fatal(err)}
	if len(receipts)!=4{t.Fatalf("recovered %d tasks, want 4",len(receipts))}
	if tracker.maxActive<2{t.Fatalf("independent tasks did not overlap; max active=%d",tracker.maxActive)}
	if got:=run.Snapshot().State;got!=TableIncrementalRunSucceeded{t.Fatalf("run state=%q",got)}
	if _,err:=checkpoints.Load("run-concurrent");err!=nil{t.Fatal(err)}
}

func TestReconcileCommittedRunConcurrentRejectsInvalidConcurrency(t *testing.T){
	run,err:=NewTableIncrementalExecutionRun("run-invalid-workers",incrementalTestSchedule())
	if err!=nil{t.Fatal(err)}
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:NewMemoryTableIncrementalTaskResultStore(),Sink:NewMemoryTableIncrementalTransactionalSink(),Checkpoints:NewTableIncrementalExecutionMemoryStore()}
	if _,err:=coordinator.ReconcileCommittedRunConcurrent(context.Background(),time.Now(),0);err==nil{t.Fatal("expected non-positive concurrency rejection")}
}
