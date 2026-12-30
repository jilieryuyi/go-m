package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestFileJoinAdaptiveDecisionRecoverySerializesConcurrentCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-compact-concurrent.jsonl")
	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "recovery-compact-concurrent", 3)
	if err := compactor.AppendBatch(records); err != nil {
		t.Fatal(err)
	}
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	workloadID := records[0].WorkloadID
	if history, err := recovery.Snapshot(workloadID); err != nil || len(history) != 3 {
		t.Fatalf("recovery initial history=%+v, err=%v; want 3 records", history, err)
	}

	compactionAtBarrier := make(chan struct{})
	releaseCompaction := make(chan struct{})
	compactor.compactionHooks.beforeDirectorySync = func() error {
		close(compactionAtBarrier)
		<-releaseCompaction
		return nil
	}
	compactDone := make(chan error, 1)
	go func() {
		dropped, compactErr := compactor.Compact(1)
		if compactErr == nil && dropped != 2 {
			compactErr = fmt.Errorf("compaction dropped %d records, want 2", dropped)
		}
		compactDone <- compactErr
	}()

	// Compaction has already renamed the compacted journal but still owns the
	// lifecycle gate while waiting at the directory durability barrier.
	<-compactionAtBarrier
	recoveryGateAttempted := make(chan struct{})
	var recoveryGateAttemptOnce sync.Once
	recovery.acquireGate = func(dir string) (func() error, error) {
		recoveryGateAttemptOnce.Do(func() { close(recoveryGateAttempted) })
		return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	}
	recoveryDone := make(chan error, 1)
	go func() {
		repaired, recoverErr := recovery.RecoverInterruptedAppend()
		if recoverErr == nil && repaired {
			recoverErr = fmt.Errorf("recovery unexpectedly repaired a clean compacted journal")
		}
		recoveryDone <- recoverErr
	}()
	<-recoveryGateAttempted

	// Recovery cannot inspect or refresh the replacement until compaction has
	// completed its directory barrier and released the shared lifecycle gate.
	close(releaseCompaction)
	if err := <-compactDone; err != nil {
		t.Fatalf("compact: %v", err)
	}
	if err := <-recoveryDone; err != nil {
		t.Fatalf("recovery after concurrent compaction: %v", err)
	}

	history, err := recovery.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[2] {
		t.Fatalf("recovery snapshot after compact=%+v, want latest checkpoint %+v", history, records[2])
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen compacted journal: %v", err)
	}
	history, err = reopened.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[2] {
		t.Fatalf("reopened history=%+v, want latest checkpoint %+v", history, records[2])
	}
	finalBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(finalBytes); got != 1 {
		t.Fatalf("compacted journal has %d rows, want 1", got)
	}
}
