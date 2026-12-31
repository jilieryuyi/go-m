package runtime

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

type faultOnceReceiptStore struct {
	inner TableIncrementalExecutionActionReceiptStore
	fail bool
}
func (s *faultOnceReceiptStore) SaveActionReceipt(r TableIncrementalExecutionActionReceipt) error {
	if s.fail { s.fail = false; return errors.New("injected receipt persistence failure") }
	return s.inner.SaveActionReceipt(r)
}
func (s *faultOnceReceiptStore) LoadActionReceipt(runID, planID, key string) (TableIncrementalExecutionActionReceipt,error) {
	return s.inner.LoadActionReceipt(runID,planID,key)
}

func TestRecoveryExecutorAppliesAllOperationsAndCheckpointsAfterTaskCompletion(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-executor-success", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalExecutionActionReceiptStore()
	executor := TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:store}
	report, err := executor.Execute(plan,time.Date(2026,12,5,1,0,0,0,time.UTC))
	if err != nil { t.Fatal(err) }
	if report.AppliedOperations != len(plan.Actions) || !report.CheckpointSaved || len(report.CompletedTasks) != 1 {
		t.Fatalf("unexpected execution report: %#v",report)
	}
	for _, action := range plan.Actions {
		if _,err := store.LoadActionReceipt(plan.RunID,plan.PlanID,action.IdempotencyKey); err != nil { t.Fatalf("missing receipt: %v",err) }
	}
}

func TestRecoveryExecutorRecoversSinkCommitBeforeReceiptCrash(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-executor-crash-window", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	inner := NewMemoryTableIncrementalExecutionActionReceiptStore()
	fault := &faultOnceReceiptStore{inner:inner,fail:true}
	executor := TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:fault}
	now:=time.Date(2026,12,5,1,0,0,0,time.UTC)
	if _,err := executor.Execute(plan,now); err == nil { t.Fatal("injected receipt failure was ignored") }
	// A retry uses the same immutable plan and same sink key. The sink reports
	// duplicate application, after which the missing receipt is durably stored.
	report,err:=executor.Execute(plan,now.Add(time.Second))
	if err!=nil { t.Fatal(err) }
	if report.ReplayedOperations == 0 || !report.CheckpointSaved { t.Fatalf("unexpected retry report: %#v",report) }
}

func TestRecoveryExecutorRejectsMissingOrCorruptSinkEvidenceForExistingReceipt(t *testing.T) {
	coordinator, results, _, _ := prepareAuditFixture(t, "recovery-executor-corrupt-sink", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	receipts := NewMemoryTableIncrementalExecutionActionReceiptStore()
	action := plan.Actions[0]
	record, err := results.Load(action.IdempotencyKey)
	if err != nil { t.Fatal(err) }
	sinkReceipt, err := coordinator.Sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
	if err != nil { t.Fatal(err) }
	receipt := TableIncrementalExecutionActionReceipt{
		Version:1, RunID:plan.RunID, PlanID:plan.PlanID, PlanNodeID:action.PlanNodeID,
		IdempotencyKey:action.IdempotencyKey, PayloadHash:sinkPayloadHash(record.Result),
		Sink:sinkReceipt, RecordedAt:time.Now().UTC(),
	}
	if err := receipts.SaveActionReceipt(receipt); err != nil { t.Fatal(err) }
	sink, ok := coordinator.Sink.(*MemoryTableIncrementalTransactionalSink)
	if !ok { t.Skip("fixture does not expose memory sink") }
	sink.mu.Lock()
	delete(sink.records, action.IdempotencyKey)
	sink.mu.Unlock()

	executor := TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:receipts}
	if _, err := executor.Execute(plan,time.Now().Add(time.Second)); err == nil {
		t.Fatal("receipt without durable sink evidence accepted")
	}
}

func TestRecoveryExecutorRejectsStalePlanBeforeAnySinkWrite(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-executor-stale-plan", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	plan.Actions[0].Kind="tampered"
	sink:=coordinator.Sink.(*MemoryTableIncrementalTransactionalSink)
	executor:=TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:NewMemoryTableIncrementalExecutionActionReceiptStore()}
	if _,err:=executor.Execute(plan,time.Now().UTC());err==nil{t.Fatal("tampered plan accepted")}
	sink.mu.Lock();defer sink.mu.Unlock()
	if len(sink.records)!=0{t.Fatalf("sink side effect occurred before validation: %d",len(sink.records))}
}

func TestRecoveryExecutorFileReceiptStoreCanBeReopened(t *testing.T) {
	dir:=t.TempDir()
	store,err:=NewFileTableIncrementalExecutionActionReceiptStore(dir)
	if err!=nil{t.Fatal(err)}
	receipt:=validTestActionReceipt()
	if err:=store.SaveActionReceipt(receipt);err!=nil{t.Fatal(err)}
	reopened,err:=NewFileTableIncrementalExecutionActionReceiptStore(dir)
	if err!=nil{t.Fatal(err)}
	got,err:=reopened.LoadActionReceipt(receipt.RunID,receipt.PlanID,receipt.IdempotencyKey)
	if err!=nil{t.Fatal(err)}
	if got.IdempotencyKey!=receipt.IdempotencyKey{t.Fatal("reopened receipt identity mismatch")}
	if _,err:=os.Stat(reopened.receiptPath(receipt.RunID,receipt.PlanID,receipt.IdempotencyKey));err!=nil{t.Fatal(err)}
}

func TestRecoveryExecutorSerializesConcurrentAttemptsForSameRun(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-executor-concurrent", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	executor := &TableIncrementalExecutionRecoveryExecutor{
		Coordinator: coordinator,
		Receipts: NewMemoryTableIncrementalExecutionActionReceiptStore(),
	}
	type outcome struct {
		report TableIncrementalExecutionRecoveryExecutionReport
		err error
	}
	outcomes := make(chan outcome, 2)
	var start sync.WaitGroup
	start.Add(1)
	var workers sync.WaitGroup
	for i:=0;i<2;i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			start.Wait()
			report, executeErr := executor.Execute(plan,time.Now().UTC())
			outcomes <- outcome{report:report,err:executeErr}
		}()
	}
	start.Done()
	workers.Wait()
	close(outcomes)
	successes, stale := 0, 0
	for result := range outcomes {
		if result.err == nil {
			successes++
			if !result.report.CheckpointSaved { t.Fatal("successful concurrent execution did not checkpoint") }
		} else {
			stale++
		}
	}
	if successes != 1 || stale != 1 {
		t.Fatalf("expected one execution and one stale-plan rejection; successes=%d stale=%d",successes,stale)
	}
}
