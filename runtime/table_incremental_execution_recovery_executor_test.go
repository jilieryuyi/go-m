package runtime

import (
	"errors"
	"os"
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
	if report.AppliedOperations==0 || !report.CheckpointSaved { t.Fatalf("unexpected retry report: %#v",report) }
}

func TestRecoveryExecutorRejectsMissingOrCorruptSinkEvidenceForExistingReceipt(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-executor-corrupt-sink", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	receipts:=NewMemoryTableIncrementalExecutionActionReceiptStore()
	executor:=TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:receipts}
	if _,err:=executor.Execute(plan,time.Now().UTC());err!=nil{t.Fatal(err)}
	action:=plan.Actions[0]
	// Removing the durable sink record must not allow a receipt alone to claim
	// that the external output is still present.
	switch sink:=coordinator.Sink.(type) {
	case *MemoryTableIncrementalTransactionalSink:
		sink.mu.Lock(); delete(sink.records,action.IdempotencyKey); sink.mu.Unlock()
	default:
		t.Skip("fixture does not expose memory sink")
	}
	if _,err:=executor.Execute(plan,time.Now().Add(time.Second));err==nil{t.Fatal("receipt without sink evidence accepted")}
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
