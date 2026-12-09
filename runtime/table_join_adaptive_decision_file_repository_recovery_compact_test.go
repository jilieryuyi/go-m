package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRecoverySerializesWithCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-compact-serialization.jsonl")
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, writer, "recovery-compact", now, 3)
	before, err := os.Stat(path)
	if err != nil {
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
	compactGateRequested := make(chan struct{})
	compactor := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(dir string) (func() error, error) {
			close(compactGateRequested)
			return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		},
	}

	recoveryResult := make(chan error, 1)
	go func() {
		repaired, err := recovery.RecoverInterruptedAppend()
		if err == nil && !repaired {
			err = os.ErrInvalid
		}
		recoveryResult <- err
	}()
	<-recoveryEntered

	compactResult := make(chan error, 1)
	go func() {
		dropped, err := compactor.Compact(1)
		if err == nil && dropped != 2 {
			err = os.ErrInvalid
		}
		compactResult <- err
	}()
	<-compactGateRequested
	close(releaseRecovery)

	if err := <-recoveryResult; err != nil {
		t.Fatalf("recover interrupted append: %v", err)
	}
	if err := <-compactResult; err != nil {
		t.Fatalf("compact after serialized recovery: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Sequence != 3 {
		t.Fatalf("post-recovery compacted history=%+v, want only sequence 3", history)
	}
	if after, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if after.Size() >= before.Size()+int64(len("{\"torn\":")) {
		t.Fatalf("journal size after recovery and compaction=%d, expected torn tail removed and history compacted", after.Size())
	}
}
