package runtime

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryRefreshesAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-instances.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 55, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, first, "shared", now, 3)

	// The second instance was opened before the first wrote anything. Its
	// Snapshot must refresh from disk rather than return its empty cached index.
	history, err := second.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 3 || history[2].Sequence != 3 {
		t.Fatalf("second instance snapshot=%+v, want three refreshed records", history)
	}

	if dropped, err := first.Compact(1); err != nil || dropped != 2 {
		t.Fatalf("first instance compact dropped=%d, err=%v", dropped, err)
	}
	history, err = second.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0].Sequence != 3 {
		t.Fatalf("second instance did not observe compacted file: %+v", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsStaleConflictingAppendAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared-conflict.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 56, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("shared-base", "shared-base-exec", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("shared-candidate", "shared-candidate-exec", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil { t.Fatal(err) }
	if err := first.Append(record); err != nil { t.Fatal(err) }

	conflict := record
	conflict.Reason = "conflicting stale retry"
	if err := second.Append(conflict); err == nil {
		t.Fatal("expected stale second instance to detect conflicting sequence after refresh")
	}
	history, err := second.Snapshot(record.WorkloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0] != record {
		t.Fatalf("conflicting stale append mutated shared history: %+v", history)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryMultiInstanceAppendCompactSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-instance-append-compact.jsonl")
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	const count = 96
	now := time.Date(2026, 12, 10, 23, 50, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: count + 1}
	records := make([]JoinAdaptiveDecisionRecord, count)
	for i := range records {
		base := outcomeTestReport("multi-instance-base", fmt.Sprintf("base-%03d", i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("multi-instance-candidate", fmt.Sprintf("candidate-%03d", i), []int{2, 0, 1}, []uint64{80, 0})
		records[i], err = journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Second), policy)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && (records[i].WorkloadID != records[0].WorkloadID || records[i].Sequence != records[i-1].Sequence+1) {
			t.Fatalf("invalid fixture sequence at %d: previous=%+v current=%+v", i, records[i-1], records[i])
		}
	}
	if err := writer.Append(records[0]); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	writerDone := make(chan struct{})
	errs := make(chan error, 2)
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		defer close(writerDone)
		<-start
		for i := 1; i < len(records); i++ {
			if err := writer.Append(records[i]); err != nil {
				errs <- fmt.Errorf("append sequence %d: %w", records[i].Sequence, err)
				return
			}
		}
	}()
	go func() {
		defer workers.Done()
		<-start
		for {
			select {
			case <-writerDone:
				return
			default:
				if _, err := observer.Compact(5); err != nil {
					errs <- fmt.Errorf("compact from second repository: %w", err)
					return
				}
				if _, err := observer.Snapshot(records[0].WorkloadID); err != nil {
					errs <- fmt.Errorf("snapshot from second repository: %w", err)
					return
				}
			}
		}
	}()
	close(start)
	workers.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) == 0 || len(history) > 5 {
		t.Fatalf("retained history length=%d, want 1..5", len(history))
	}
	if history[len(history)-1] != records[len(records)-1] {
		t.Fatalf("latest retained record=%+v, want sequence %d", history[len(history)-1], records[len(records)-1].Sequence)
	}
	for i := 1; i < len(history); i++ {
		if history[i].Sequence != history[i-1].Sequence+1 {
			t.Fatalf("compacted suffix is discontinuous: %+v", history)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryRecoverySerializesWithAppendAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-append-race.jsonl")
	seed, first := makeJoinAdaptiveDecisionJournalLine(t)
	next, second := makeJoinAdaptiveDecisionJournalLine(t)
	// The helper creates valid records; use the journal to guarantee that the
	// appended event follows the seed in the same workload sequence.
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	base := outcomeTestReport("recovery-append-base", "recovery-append-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("recovery-append-candidate", "recovery-append-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	first, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "recovery-append-base-2"
	candidate.ExecutionID = "recovery-append-candidate-2"
	second, err = journal.Observe(base, candidate, now.Add(time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	if first.WorkloadID != second.WorkloadID || second.Sequence != first.Sequence+1 {
		t.Fatalf("fixture records are not consecutive: first=%+v second=%+v", first, second)
	}
	_ = seed
	_ = next

	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(first); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"interrupted\":")); err != nil {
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
	appendRepository := &FileJoinAdaptiveDecisionRepository{path: path}
	recoveryResult := make(chan error, 1)
	go func() {
		repaired, err := recovery.RecoverInterruptedAppend()
		if err == nil && !repaired {
			err = fmt.Errorf("expected recovery to repair torn tail")
		}
		recoveryResult <- err
	}()
	<-recoveryEntered

	appendStarted := make(chan struct{})
	appendResult := make(chan error, 1)
	go func() {
		close(appendStarted)
		appendResult <- appendRepository.Append(second)
	}()
	<-appendStarted
	close(releaseRecovery)

	if err := <-recoveryResult; err != nil {
		t.Fatalf("recover interrupted append: %v", err)
	}
	if err := <-appendResult; err != nil {
		t.Fatalf("append after serialized recovery: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(first.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != first || history[1] != second {
		t.Fatalf("recovered and appended history=%+v, want consecutive records", history)
	}
}
