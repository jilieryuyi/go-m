package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type applyAfterCommitFailureSink struct {
	inner TableIncrementalTransactionalSink
	failKey string
	mu sync.Mutex
	failed bool
}
func (s *applyAfterCommitFailureSink) Apply(key string, token uint64, payload []byte) (TableIncrementalSinkReceipt,error) {
	receipt,err:=s.inner.Apply(key,token,payload)
	if err!=nil{return receipt,err}
	s.mu.Lock()
	defer s.mu.Unlock()
	if key==s.failKey&&!s.failed {
		s.failed=true
		return TableIncrementalSinkReceipt{},errors.New("injected acknowledgement loss after durable sink apply")
	}
	return receipt,nil
}
func (s *applyAfterCommitFailureSink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){return s.inner.Load(key)}

func TestConcurrentRecoveryReplaysSinkWriteAfterLostAcknowledgement(t *testing.T) {
	now:=time.Unix(1800,0).UTC()
	run,err:=NewTableIncrementalExecutionRun("run-lost-ack",incrementalTestSchedule())
	if err!=nil{t.Fatal(err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	lease:=TableIncrementalTaskLease{RunID:"run-lost-ack",PlanNodeID:"source",WorkerID:"worker",Token:1,ExpiresAt:now.Add(time.Hour)}
	if _,_,err:=results.Begin(lease,"z-source",now);err!=nil{t.Fatal(err)}
	if _,err:=results.Commit(lease,"z-source",[]byte("source-output"),now);err!=nil{t.Fatal(err)}
	inner:=NewMemoryTableIncrementalTransactionalSink()
	sink:=&applyAfterCommitFailureSink{inner:inner,failKey:"z-source"}
	checkpoints:=NewTableIncrementalExecutionMemoryStore()
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints}

	if _,err:=coordinator.ReconcileCommittedRunConcurrentWithOptions(context.Background(),now.Add(time.Second),TableIncrementalConcurrentRecoveryOptions{MaxConcurrency:2,CheckpointEachWave:true});err==nil {
		t.Fatal("expected injected acknowledgement-loss error")
	}
	status:=run.Snapshot().Tasks[run.taskIndex["source"]]
	if status.State==TableIncrementalTaskSucceeded {
		t.Fatal("scheduler advanced despite an unacknowledged wave")
	}
	receipt,payload,err:=inner.Load("z-source")
	if err!=nil{t.Fatalf("sink side effect was not durable: %v",err)}
	if string(payload)!="source-output"||receipt.IdempotencyKey!="z-source"{t.Fatalf("unexpected durable sink state: %#v %q",receipt,payload)}

	recovered,err:=coordinator.ReconcileCommittedRunConcurrentWithOptions(context.Background(),now.Add(2*time.Second),TableIncrementalConcurrentRecoveryOptions{MaxConcurrency:2,CheckpointEachWave:true})
	if err!=nil{t.Fatalf("idempotent retry failed: %v",err)}
	if len(recovered)==0{t.Fatal("retry did not reconcile the committed task")}
	status=run.Snapshot().Tasks[run.taskIndex["source"]]
	if status.State!=TableIncrementalTaskSucceeded{t.Fatalf("task state after retry=%q",status.State)}
	receipt,_,err=inner.Load("z-source")
	if err!=nil{t.Fatal(err)}
	if !receipt.Duplicate{t.Fatal("retry did not deduplicate the already-applied sink write")}
}
