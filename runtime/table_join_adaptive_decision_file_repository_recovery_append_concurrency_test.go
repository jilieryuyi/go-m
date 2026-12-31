package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoverySerializesConcurrentMultiWorkloadAppendBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-append-concurrent.jsonl")
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 4, 0, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadFixture struct {
		name string
		id string
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadFixture{{name: "alpha"}, {name: "beta"}}
	for wi := range workloads {
		workload := &workloads[wi]
		relations := []int{0, 1, 2}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			relations = []int{0, 1, 3}
			candidateOrder = []int{3, 0, 1}
		}
		journal := &JoinAdaptiveDecisionJournal{}
		for sequence := 0; sequence < 2; sequence++ {
			base := outcomeTestReport("concurrent-recovery-base-"+workload.name, fmtDecisionID("concurrent-recovery-base-"+workload.name, sequence), relations, []uint64{100, 0})
			candidate := outcomeTestReport("concurrent-recovery-candidate-"+workload.name, fmtDecisionID("concurrent-recovery-candidate-"+workload.name, sequence), candidateOrder, []uint64{80, 0})
			record, observeErr := journal.Observe(base, candidate, now.Add(time.Duration(sequence)*time.Minute), policy)
			if observeErr != nil {
				t.Fatalf("observe %s sequence %d: %v", workload.name, sequence+1, observeErr)
			}
			workload.records = append(workload.records, record)
			workload.id = record.WorkloadID
		}
		if err := writer.Append(workload.records[0]); err != nil {
			t.Fatalf("seed %s sequence one: %v", workload.name, err)
		}
	}

	// The appender caches the committed prefix before the interrupted tail is
	// introduced. Recovery's instance likewise retains its earlier view.
	appender, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, workload := range workloads {
		if history, snapshotErr := appender.Snapshot(workload.id); snapshotErr != nil || len(history) != 1 {
			t.Fatalf("appender initial %s history=%+v, err=%v; want sequence one", workload.name, history, snapshotErr)
		}
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(append([]byte(nil), committed...), []byte("{\"interrupted\":")...), 0600); err != nil {
		t.Fatal(err)
	}

	// Pause after the repair's file Sync but before its directory Sync. At
	// this point recovery still owns the shared writer lifecycle gate.
	recoveryAtBarrier := make(chan struct{})
	releaseRecovery := make(chan struct{})
	appendGateAttempted := make(chan struct{})
	appender.acquireGate = func(dir string) (func() error, error) {
		close(appendGateAttempted)
		return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	}
	recovery.recoverySyncDir = func(string) error {
		close(recoveryAtBarrier)
		<-releaseRecovery
		return nil
	}
	recoveryDone := make(chan error, 1)
	go func() {
		repaired, recoverErr := recovery.RecoverInterruptedAppend()
		if recoverErr == nil && !repaired {
			recoverErr = errors.New("recovery did not report repairing the interrupted tail")
		}
		recoveryDone <- recoverErr
	}()

	<-recoveryAtBarrier
	next := []JoinAdaptiveDecisionRecord{workloads[0].records[1], workloads[1].records[1]}
	appendStarted := make(chan struct{})
	appendDone := make(chan error, 1)
	go func() {
		close(appendStarted)
		appendDone <- appender.AppendBatch(next)
	}()
	<-appendStarted
	<-appendGateAttempted

	// Releasing the barrier lets recovery refresh its cache and release the
	// lifecycle gate. AppendBatch must then refresh its own stale cache before
	// validating and appending both independent workload continuations.
	close(releaseRecovery)
	if err := <-recoveryDone; err != nil {
		t.Fatalf("recover interrupted append: %v", err)
	}
	if err := <-appendDone; err != nil {
		t.Fatalf("append batch after concurrent recovery: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after concurrent recovery and append: %v", err)
	}
	for _, workload := range workloads {
		history, snapshotErr := reopened.Snapshot(workload.id)
		if snapshotErr != nil {
			t.Fatalf("snapshot %s: %v", workload.name, snapshotErr)
		}
		if len(history) != 2 {
			t.Fatalf("%s history length=%d, want 2: %+v", workload.name, len(history), history)
		}
		for i, want := range workload.records {
			if history[i] != want {
				t.Fatalf("%s history[%d]=%+v, want %+v", workload.name, i, history[i], want)
			}
		}
	}
	finalBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(finalBytes); got != 4 {
		t.Fatalf("journal has %d JSONL records, want 4", got)
	}
}
