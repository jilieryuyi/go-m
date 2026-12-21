package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoveryAppendCompactThreeWay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-append-compact-three-way.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	base := outcomeTestReport("three-way-base", "three-way-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("three-way-candidate", "three-way-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 10}
	records := make([]JoinAdaptiveDecisionRecord, 3)
	for i := range records {
		if i > 0 {
			base.ExecutionID = fmt.Sprintf("three-way-base-%d", i+1)
			candidate.ExecutionID = fmt.Sprintf("three-way-candidate-%d", i+1)
		}
		record, err := journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		records[i] = record
	}
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(records[1]); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"torn\":")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	recoveryEntered := make(chan struct{})
	releaseRecovery := make(chan struct{})
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncFile: func(file *os.File) error {
			close(recoveryEntered)
			<-releaseRecovery
			return file.Sync()
		},
	}
	appendGateRequested := make(chan struct{})
	appendDone := make(chan struct{})
	appender := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(dir string) (func() error, error) {
			close(appendGateRequested)
			return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		},
	}
	compactGateRequested := make(chan struct{})
	compactor := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(dir string) (func() error, error) {
			close(compactGateRequested)
			<-appendDone
			return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		},
	}

	recoveryResult := make(chan error, 1)
	go func() {
		repaired, err := recovery.RecoverInterruptedAppend()
		if err == nil && !repaired {
			err = fmt.Errorf("expected recovery to repair torn tail")
		}
		recoveryResult <- err
	}()
	<-recoveryEntered

	appendResult := make(chan error, 1)
	go func() {
		appendResult <- appender.Append(records[2])
		close(appendDone)
	}()
	<-appendGateRequested

	compactResult := make(chan error, 1)
	go func() {
		dropped, err := compactor.Compact(1)
		if err == nil && dropped != 2 {
			err = fmt.Errorf("compaction dropped %d records, want 2", dropped)
		}
		compactResult <- err
	}()
	<-compactGateRequested
	close(releaseRecovery)

	if err := <-recoveryResult; err != nil {
		t.Fatalf("recover interrupted append: %v", err)
	}
	if err := <-appendResult; err != nil {
		t.Fatalf("append after recovery: %v", err)
	}
	if err := <-compactResult; err != nil {
		t.Fatalf("compact after append: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != records[2] {
		t.Fatalf("three-way final history=%+v, want only sequence %d", history, records[2].Sequence)
	}
}
