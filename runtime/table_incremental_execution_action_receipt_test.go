package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func validTestActionReceipt() TableIncrementalExecutionActionReceipt {
	key := "operation-key"
	payload := []byte("committed-output")
	hash := sinkPayloadHash(payload)
	return TableIncrementalExecutionActionReceipt{
		Version: 1, RunID: "receipt-test-run",
		PlanID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PlanNodeID: "node-1", IdempotencyKey: key, PayloadHash: hash,
		Sink: TableIncrementalSinkReceipt{IdempotencyKey:key, FencingToken:7, PayloadHash:hash, Applied:true},
		RecordedAt: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
	}
}

func TestMemoryActionReceiptStoreIsImmutableAndDetached(t *testing.T) {
	store := NewMemoryTableIncrementalExecutionActionReceiptStore()
	receipt := validTestActionReceipt()
	if err := store.SaveActionReceipt(receipt); err != nil { t.Fatal(err) }
	if err := store.SaveActionReceipt(receipt); err != nil { t.Fatalf("idempotent save: %v", err) }
	loaded, err := store.LoadActionReceipt(receipt.RunID, receipt.PlanID, receipt.IdempotencyKey)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(loaded, receipt) { t.Fatalf("loaded receipt differs: %#v", loaded) }
	changed := receipt
	changed.Sink.FencingToken++
	if err := store.SaveActionReceipt(changed); err == nil { t.Fatal("mutable receipt accepted") }
	if _, err := store.LoadActionReceipt(receipt.RunID, receipt.PlanID, "other"); err == nil { t.Fatal("unknown receipt accepted") }
}

func TestActionReceiptRejectsMismatchedSinkEvidence(t *testing.T) {
	receipt := validTestActionReceipt()
	receipt.Sink.PayloadHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := validateActionReceipt(receipt); err == nil { t.Fatal("mismatched sink payload accepted") }
}

func TestFileActionReceiptStoreRoundTripImmutableAndCorruptionChecked(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileTableIncrementalExecutionActionReceiptStore(dir)
	if err != nil { t.Fatal(err) }
	receipt := validTestActionReceipt()
	if err := store.SaveActionReceipt(receipt); err != nil { t.Fatal(err) }
	if err := store.SaveActionReceipt(receipt); err != nil { t.Fatalf("idempotent save: %v", err) }
	loaded, err := store.LoadActionReceipt(receipt.RunID, receipt.PlanID, receipt.IdempotencyKey)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(loaded, receipt) { t.Fatalf("round trip differs: %#v", loaded) }
	path := store.receiptPath(receipt.RunID, receipt.PlanID, receipt.IdempotencyKey)
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil { t.Fatal(err) }
	if _, err := store.LoadActionReceipt(receipt.RunID, receipt.PlanID, receipt.IdempotencyKey); err == nil { t.Fatal("corrupt receipt accepted") }
	if filepath.Dir(path) != filepath.Join(dir, "recovery-action-receipts") { t.Fatalf("unexpected receipt path: %s", path) }
}

func TestFileActionReceiptStoreRejectsImmutableConflict(t *testing.T) {
	store, err := NewFileTableIncrementalExecutionActionReceiptStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	receipt := validTestActionReceipt()
	if err := store.SaveActionReceipt(receipt); err != nil { t.Fatal(err) }
	receipt.Sink.FencingToken++
	if err := store.SaveActionReceipt(receipt); err == nil { t.Fatal("immutable receipt conflict accepted") }
}
