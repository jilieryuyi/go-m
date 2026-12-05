package runtime

import (
	"testing"
	"time"
)

func TestAuditActionReceiptsCrossChecksJournalManifestReceiptAndSink(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "receipt-audit-success", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalExecutionActionReceiptStore()
	executor := &TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:store}
	if _, err := executor.Execute(plan,time.Date(2026,12,5,2,0,0,0,time.UTC)); err != nil { t.Fatal(err) }

	report, err := executor.AuditActionReceipts(plan)
	if err != nil { t.Fatal(err) }
	if report.VerifiedOperations != len(plan.Actions) || len(report.VerifiedTasks) != 1 ||
		report.JournalDigest != plan.JournalDigest {
		t.Fatalf("unexpected receipt audit report: %#v",report)
	}
}

func TestAuditActionReceiptsRejectsMissingReceipt(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "receipt-audit-missing", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	executor := &TableIncrementalExecutionRecoveryExecutor{
		Coordinator:coordinator, Receipts:NewMemoryTableIncrementalExecutionActionReceiptStore(),
	}
	if _, err := executor.AuditActionReceipts(plan); err == nil {
		t.Fatal("missing action receipt accepted")
	}
}

func TestAuditActionReceiptsRejectsAmbiguousReceiptOutcome(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "receipt-audit-ambiguous", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalExecutionActionReceiptStore()
	executor := &TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:store}
	if _, err := executor.Execute(plan,time.Now().UTC()); err != nil { t.Fatal(err) }

	key := actionReceiptKey(plan.RunID,plan.PlanID,plan.Actions[0].IdempotencyKey)
	store.mu.Lock()
	receipt := store.receipts[key]
	receipt.Sink.Duplicate = receipt.Sink.Applied
	store.receipts[key] = receipt
	store.mu.Unlock()

	if _, err := executor.AuditActionReceipts(plan); err == nil {
		t.Fatal("ambiguous sink receipt outcome accepted")
	}
}

func TestAuditActionReceiptsRejectsMissingSinkRecord(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "receipt-audit-sink-missing", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	store := NewMemoryTableIncrementalExecutionActionReceiptStore()
	executor := &TableIncrementalExecutionRecoveryExecutor{Coordinator:coordinator,Receipts:store}
	if _, err := executor.Execute(plan,time.Now().UTC()); err != nil { t.Fatal(err) }
	sink, ok := coordinator.Sink.(*MemoryTableIncrementalTransactionalSink)
	if !ok { t.Skip("fixture does not expose memory sink") }
	sink.mu.Lock()
	delete(sink.records,plan.Actions[0].IdempotencyKey)
	sink.mu.Unlock()
	if _, err := executor.AuditActionReceipts(plan); err == nil {
		t.Fatal("missing sink record accepted despite durable action receipt")
	}
}
