package runtime

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

type failingIncrementalRunStore struct { err error; saved int }
func (s *failingIncrementalRunStore) Save(snapshot TableIncrementalExecutionRunSnapshot)error{
	if s.err!=nil{return s.err};s.saved++;return nil
}
func (s *failingIncrementalRunStore) Load(runID string)(TableIncrementalExecutionRunSnapshot,error){
	return TableIncrementalExecutionRunSnapshot{},errors.New("not implemented")
}

func prepareCommittedRecovery(t *testing.T, runID string)(*TableIncrementalExecutionRun,*MemoryTableIncrementalTaskResultStore,TableIncrementalTaskLease,time.Time){
	t.Helper()
	run,err:=NewTableIncrementalExecutionRun(runID,incrementalTestSchedule());if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC()
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Minute);if err!=nil||!ok{t.Fatalf("claim=%#v ok=%v err=%v",lease,ok,err)}
	results:=NewMemoryTableIncrementalTaskResultStore()
	if _,replay,err:=run.BeginTaskExecutionResult(results,lease,"write-output",now);err!=nil||replay{t.Fatalf("begin replay=%v err=%v",replay,err)}
	if _,err:=run.CommitTaskExecutionResult(results,lease,"write-output",[]byte("durable-output"),now.Add(time.Second));err!=nil{t.Fatal(err)}
	return run,results,lease,now
}

func TestRecoveryCoordinatorPublishesThenCheckpointsAndReplays(t *testing.T){
	run,results,lease,now:=prepareCommittedRecovery(t,"coordinator-replay")
	sink:=NewMemoryTableIncrementalTransactionalSink()
	checkpoints:=NewTableIncrementalExecutionMemoryStore()
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints}
	first,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(2*time.Second))
	if err!=nil||!first.TaskMarkedSucceeded||!first.CheckpointSaved||!first.Sink.Applied{t.Fatalf("first=%#v err=%v",first,err)}
	second,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(3*time.Second))
	if err!=nil||!second.Sink.Duplicate||!second.CheckpointSaved{t.Fatalf("second=%#v err=%v",second,err)}
	snapshot,err:=checkpoints.Load("coordinator-replay");if err!=nil{t.Fatal(err)}
	found:=false
	for _,task:=range snapshot.Tasks{if task.PlanNodeID==lease.PlanNodeID{found=true;if task.State!=TableIncrementalTaskSucceeded{t.Fatalf("checkpoint task=%#v",task)}}}
	if !found{t.Fatal("task missing from checkpoint")}
}

func TestRecoveryCoordinatorRetriesCheckpointFailureWithoutReapplyingOutput(t *testing.T){
	run,results,lease,now:=prepareCommittedRecovery(t,"coordinator-checkpoint-retry")
	sink:=NewMemoryTableIncrementalTransactionalSink()
	checkpoints:=&failingIncrementalRunStore{err:errors.New("checkpoint unavailable")}
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints}
	first,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(2*time.Second))
	if err==nil||first.CheckpointSaved||!first.TaskMarkedSucceeded||!first.Sink.Applied{t.Fatalf("first=%#v err=%v",first,err)}
	checkpoints.err=nil
	second,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(3*time.Second))
	if err!=nil||!second.Sink.Duplicate||!second.CheckpointSaved{t.Fatalf("second=%#v err=%v",second,err)}
}

func TestRecoveryCoordinatorRejectsUncommittedResultBeforeSink(t *testing.T){
	run,err:=NewTableIncrementalExecutionRun("coordinator-uncommitted",incrementalTestSchedule());if err!=nil{t.Fatal(err)}
	now:=time.Now().UTC();lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Minute);if err!=nil||!ok{t.Fatal("claim failed")}
	results:=NewMemoryTableIncrementalTaskResultStore()
	if _,_,err:=run.BeginTaskExecutionResult(results,lease,"write-output",now);err!=nil{t.Fatal(err)}
	sink:=NewMemoryTableIncrementalTransactionalSink()
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:NewTableIncrementalExecutionMemoryStore()}
	if _,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now);err==nil{t.Fatal("uncommitted result accepted")}
	if _,_,err:=sink.Load(TableIncrementalTaskIdempotencyKeyMustForTest(t,lease,"write-output"));!errors.Is(err,os.ErrNotExist){t.Fatalf("sink unexpectedly contains output: %v",err)}
}

func TableIncrementalTaskIdempotencyKeyMustForTest(t *testing.T,lease TableIncrementalTaskLease,operation string)string{
	t.Helper();key,err:=TableIncrementalTaskIdempotencyKey(lease.RunID,lease.PlanNodeID,operation);if err!=nil{t.Fatal(err)};return key
}


func TestRecoveryCoordinatorValidatesCompletedSharedLeaseBeforePublishing(t *testing.T) {
	run, results, taskLease, now := prepareCommittedRecovery(t, "coordinator-shared-lease-valid")
	shared := NewMemoryTableIncrementalTaskLeaseStore()
	sharedLease, err := shared.Acquire(taskLease.RunID, taskLease.PlanNodeID, taskLease.WorkerID, now, time.Minute)
	if err != nil { t.Fatal(err) }
	if sharedLease.Token != taskLease.Token { t.Fatalf("shared token=%d, result token=%d", sharedLease.Token, taskLease.Token) }
	if err := shared.Complete(sharedLease, now.Add(2*time.Second)); err != nil { t.Fatal(err) }
	sink := NewMemoryTableIncrementalTransactionalSink()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run, Results: results, Sink: sink,
		Checkpoints: NewTableIncrementalExecutionMemoryStore(),
		LeaseRecords: shared,
	}
	receipt, err := coordinator.ReconcileCommittedTask(taskLease.PlanNodeID, "write-output", now.Add(3*time.Second))
	if err != nil { t.Fatal(err) }
	if !receipt.TaskMarkedSucceeded || !receipt.Sink.Applied { t.Fatalf("receipt=%#v", receipt) }
}

func TestRecoveryCoordinatorRejectsStaleFencingTokenBeforeSinkWrite(t *testing.T) {
	run, results, taskLease, now := prepareCommittedRecovery(t, "coordinator-shared-lease-stale")
	shared := NewMemoryTableIncrementalTaskLeaseStore()
	first, err := shared.Acquire(taskLease.RunID, taskLease.PlanNodeID, taskLease.WorkerID, now, time.Second)
	if err != nil { t.Fatal(err) }
	if _, err := shared.Acquire(taskLease.RunID, taskLease.PlanNodeID, "replacement-worker", first.ExpiresAt, time.Minute); err != nil { t.Fatal(err) }
	sink := NewMemoryTableIncrementalTransactionalSink()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run, Results: results, Sink: sink,
		Checkpoints: NewTableIncrementalExecutionMemoryStore(),
		LeaseRecords: shared,
	}
	if _, err := coordinator.ReconcileCommittedTask(taskLease.PlanNodeID, "write-output", now.Add(2*time.Second)); !errors.Is(err, ErrTableIncrementalTaskLeaseFenced) {
		t.Fatalf("stale committed result error=%v; want lease fenced", err)
	}
	key := TableIncrementalTaskIdempotencyKeyMustForTest(t, taskLease, "write-output")
	if _, _, err := sink.Load(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale result reached sink: %v", err)
	}
}

func TestRecoveryCoordinatorRejectsMissingSharedLeaseRecord(t *testing.T) {
	run, results, taskLease, now := prepareCommittedRecovery(t, "coordinator-shared-lease-missing")
	shared := NewMemoryTableIncrementalTaskLeaseStore()
	sink := NewMemoryTableIncrementalTransactionalSink()
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{
		Run: run, Results: results, Sink: sink,
		Checkpoints: NewTableIncrementalExecutionMemoryStore(),
		LeaseRecords: shared,
	}
	if _, err := coordinator.ReconcileCommittedTask(taskLease.PlanNodeID, "write-output", now.Add(2*time.Second)); err == nil {
		t.Fatal("committed result without shared lease record was accepted")
	}
	key := TableIncrementalTaskIdempotencyKeyMustForTest(t, taskLease, "write-output")
	if _, _, err := sink.Load(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("result without lease record reached sink: %v", err)
	}
}


type blockingTransactionalSink struct {
	inner TableIncrementalTransactionalSink
	entered chan struct{}
	release chan struct{}
	once sync.Once
}
func (s *blockingTransactionalSink) Apply(key string, token uint64, payload []byte)(TableIncrementalSinkReceipt,error){
	s.once.Do(func(){close(s.entered)})
	<-s.release
	return s.inner.Apply(key,token,payload)
}
func (s *blockingTransactionalSink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){return s.inner.Load(key)}

func TestRecoveryCoordinatorHoldsLeaseGuardAcrossSinkPublication(t *testing.T) {
	run,results,taskLease,now:=prepareCommittedRecovery(t,"coordinator-lease-publication-guard")
	shared:=NewMemoryTableIncrementalTaskLeaseStore()
	lease,err:=shared.Acquire(taskLease.RunID,taskLease.PlanNodeID,taskLease.WorkerID,now,time.Minute);if err!=nil{t.Fatal(err)}
	if lease.Token!=taskLease.Token{t.Fatalf("shared token=%d result token=%d",lease.Token,taskLease.Token)}
	sink:=&blockingTransactionalSink{inner:NewMemoryTableIncrementalTransactionalSink(),entered:make(chan struct{}),release:make(chan struct{})}
	coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:NewTableIncrementalExecutionMemoryStore(),LeaseRecords:shared}
	reconcileDone:=make(chan error,1)
	go func(){_,err:=coordinator.ReconcileCommittedTask(taskLease.PlanNodeID,"write-output",now.Add(2*time.Second));reconcileDone<-err}()
	<-sink.entered
	acquireStarted:=make(chan struct{})
	acquireDone:=make(chan error,1)
	go func(){close(acquireStarted);_,err:=shared.Acquire(lease.RunID,lease.PlanNodeID,"replacement-worker",lease.ExpiresAt,time.Minute);acquireDone<-err}()
	<-acquireStarted
	select{case err:=<-acquireDone:t.Fatalf("replacement Acquire crossed sink publication: %v",err);case <-time.After(25*time.Millisecond):}
	close(sink.release)
	if err:=<-reconcileDone;err!=nil{t.Fatal(err)}
	if err:=<-acquireDone;err!=nil{t.Fatalf("replacement Acquire after publication: %v",err)}
}


// ambiguousApplySink simulates a lost response: the durable write succeeds,
// but the caller receives an error before it can observe the receipt.
type ambiguousApplySink struct {
	inner TableIncrementalTransactionalSink
	failAfterApply bool
}
func (s *ambiguousApplySink) Apply(key string, token uint64, payload []byte)(TableIncrementalSinkReceipt,error){
	receipt,err:=s.inner.Apply(key,token,payload)
	if err!=nil{return receipt,err}
	if s.failAfterApply { s.failAfterApply=false; return TableIncrementalSinkReceipt{},errors.New("simulated lost sink response") }
	return receipt,nil
}
func (s *ambiguousApplySink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){return s.inner.Load(key)}

func TestRecoveryCoordinatorRetriesAmbiguousSinkCommitWithSameKey(t *testing.T) {
	factories:=[]struct{
		name string
		new func(*testing.T) TableIncrementalTransactionalSink
	}{
		{name:"memory",new:func(t *testing.T)TableIncrementalTransactionalSink{return NewMemoryTableIncrementalTransactionalSink()}},
		{name:"file",new:func(t *testing.T)TableIncrementalTransactionalSink{
			sink,err:=NewFileTableIncrementalTransactionalSink(t.TempDir());if err!=nil{t.Fatal(err)};return sink
		}},
	}
	for _,factory:=range factories { t.Run(factory.name,func(t *testing.T){
		run,results,lease,now:=prepareCommittedRecovery(t,"ambiguous-sink-"+factory.name)
		inner:=factory.new(t)
		sink:=&ambiguousApplySink{inner:inner,failAfterApply:true}
		checkpoints:=NewTableIncrementalExecutionMemoryStore()
		coordinator:=&TableIncrementalExecutionRecoveryCoordinator{Run:run,Results:results,Sink:sink,Checkpoints:checkpoints}
		key:=TableIncrementalTaskIdempotencyKeyMustForTest(t,lease,"write-output")
		first,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(2*time.Second))
		if err==nil||first.CheckpointSaved{t.Fatalf("first=%#v err=%v; want ambiguous sink error before checkpoint",first,err)}
		persisted,payload,loadErr:=inner.Load(key)
		if loadErr!=nil||persisted.FencingToken!=lease.Token||string(payload)!="durable-output"{
			t.Fatalf("sink did not retain ambiguous committed output: receipt=%#v payload=%q err=%v",persisted,payload,loadErr)
		}
		second,err:=coordinator.ReconcileCommittedTask(lease.PlanNodeID,"write-output",now.Add(3*time.Second))
		if err!=nil{t.Fatal(err)}
		if !second.Sink.Duplicate||!second.TaskMarkedSucceeded||!second.CheckpointSaved{
			t.Fatalf("retry did not reconcile duplicate commit: %#v",second)
		}
		if second.Sink.IdempotencyKey!=key{t.Fatalf("retry changed idempotency key %q; want %q",second.Sink.IdempotencyKey,key)}
		snapshot,err:=checkpoints.Load(lease.RunID);if err!=nil{t.Fatal(err)}
		found:=false
		for _,task:=range snapshot.Tasks{if task.PlanNodeID==lease.PlanNodeID{found=true;if task.State!=TableIncrementalTaskSucceeded{t.Fatalf("checkpoint task state=%q",task.State)}}}
		if !found{t.Fatal("recovered task missing from checkpoint")}
	})}
}
