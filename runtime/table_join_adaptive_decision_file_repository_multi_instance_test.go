package runtime

import (
	"errors"
	"fmt"
	"os"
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
	requireCrossInstanceWriterGate(t)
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
	var first, second JoinAdaptiveDecisionRecord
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
	appendGateRequested := make(chan struct{})
	appendRepository := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(dir string) (func() error, error) {
			close(appendGateRequested)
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
		appendResult <- appendRepository.Append(second)
	}()
	<-appendGateRequested // the append is now attempting the gate held by recovery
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

func TestFileJoinAdaptiveDecisionRepositoryConcurrentMultiWorkloadInstances(t *testing.T) {
	requireCrossInstanceWriterGate(t)
	path := filepath.Join(t.TempDir(), "concurrent-multi-workload.jsonl")
	const workloadCount = 3
	const recordsPerWorkload = 36
	const retainPerWorkload = 7

	writers := make([]*FileJoinAdaptiveDecisionRepository, workloadCount)
	records := make([][]JoinAdaptiveDecisionRecord, workloadCount)
	now := time.Date(2026, 12, 11, 0, 10, 0, 0, time.UTC)
	for workload := 0; workload < workloadCount; workload++ {
		var err error
		writers[workload], err = NewFileJoinAdaptiveDecisionRepository(path)
		if err != nil {
			t.Fatal(err)
		}
		journal := &JoinAdaptiveDecisionJournal{}
		records[workload] = make([]JoinAdaptiveDecisionRecord, recordsPerWorkload)
		policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: recordsPerWorkload + 1}
		for i := 0; i < recordsPerWorkload; i++ {
			base := outcomeTestReport(fmt.Sprintf("multi-base-%d", workload), fmt.Sprintf("base-%d-%d", workload, i), []int{0, 1, 2}, []uint64{100, 0})
			candidate := outcomeTestReport(fmt.Sprintf("multi-candidate-%d", workload), fmt.Sprintf("candidate-%d-%d", workload, i), []int{2, 0, 1}, []uint64{80, 0})
			record, err := journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Second), policy)
			if err != nil {
				t.Fatalf("prepare workload %d record %d: %v", workload, i, err)
			}
			records[workload][i] = record
			if i > 0 && (record.WorkloadID != records[workload][0].WorkloadID || record.Sequence != records[workload][i-1].Sequence+1) {
				t.Fatalf("prepared workload %d sequence discontinuity at %d", workload, i)
			}
		}
	}

	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	writersDone := make(chan struct{})
	errs := make(chan error, workloadCount+2)
	var writerGroup sync.WaitGroup
	writerGroup.Add(workloadCount)
	for workload := 0; workload < workloadCount; workload++ {
		workload := workload
		go func() {
			defer writerGroup.Done()
			<-start
			for i, record := range records[workload] {
				if err := writers[workload].Append(record); err != nil {
					errs <- fmt.Errorf("workload %d append sequence %d: %w", workload, record.Sequence, err)
					return
				}
				if i%9 == 0 {
					if _, err := observer.Snapshot(record.WorkloadID); err != nil {
						errs <- fmt.Errorf("workload %d snapshot after sequence %d: %w", workload, record.Sequence, err)
						return
					}
				}
			}
		}()
	}
	go func() {
		writerGroup.Wait()
		close(writersDone)
	}()

	var maintenance sync.WaitGroup
	maintenance.Add(2)
	go func() {
		defer maintenance.Done()
		<-start
		for {
			select {
			case <-writersDone:
				return
			default:
				if _, err := compactor.Compact(retainPerWorkload); err != nil {
					errs <- fmt.Errorf("multi-workload compact: %w", err)
					return
				}
			}
		}
	}()
	go func() {
		defer maintenance.Done()
		<-start
		for {
			select {
			case <-writersDone:
				return
			default:
				for workload := 0; workload < workloadCount; workload++ {
					if _, err := observer.Snapshot(records[workload][0].WorkloadID); err != nil {
						errs <- fmt.Errorf("observe workload %d: %w", workload, err)
						return
					}
				}
			}
		}
	}()

	close(start)
	allDone := make(chan struct{})
	go func() {
		writerGroup.Wait()
		maintenance.Wait()
		close(allDone)
	}()
	select {
	case <-allDone:
	case <-time.After(30 * time.Second):
		t.Fatal("concurrent multi-workload append/compact/snapshot exceeded 30s")
	}
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for workload := 0; workload < workloadCount; workload++ {
		workloadID := records[workload][0].WorkloadID
		history, err := reopened.Snapshot(workloadID)
		if err != nil {
			t.Fatalf("reopen workload %d: %v", workload, err)
		}
		if len(history) == 0 || len(history) > retainPerWorkload {
			t.Fatalf("workload %d retained %d records, want 1..%d", workload, len(history), retainPerWorkload)
		}
		if history[len(history)-1] != records[workload][recordsPerWorkload-1] {
			t.Fatalf("workload %d latest record=%+v, want sequence %d", workload, history[len(history)-1], recordsPerWorkload)
		}
		for i := 1; i < len(history); i++ {
			if history[i].Sequence != history[i-1].Sequence+1 {
				t.Fatalf("workload %d retained suffix is discontinuous: %+v", workload, history)
			}
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendWaitsForRecoveryBarrierFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-sync-failure-append-race.jsonl")
	journal := &JoinAdaptiveDecisionJournal{}
	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	base := outcomeTestReport("barrier-race-base", "barrier-race-base-1", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("barrier-race-candidate", "barrier-race-candidate-1", []int{2, 0, 1}, []uint64{80, 0})
	first, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}
	base.ExecutionID = "barrier-race-base-2"
	candidate.ExecutionID = "barrier-race-candidate-2"
	second, err := journal.Observe(base, candidate, now.Add(time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
	if err != nil {
		t.Fatal(err)
	}

	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(first); err != nil {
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

	barrierFailure := errors.New("injected recovery file-sync failure")
	recoveryEntered := make(chan struct{})
	releaseRecovery := make(chan struct{})
	recovery := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncFile: func(*os.File) error {
			close(recoveryEntered)
			<-releaseRecovery
			return barrierFailure
		},
	}
	appendGateRequested := make(chan struct{})
	appender := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(dir string) (func() error, error) {
			close(appendGateRequested)
			return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		},
	}

	recoveryResult := make(chan error, 1)
	go func() {
		repaired, err := recovery.RecoverInterruptedAppend()
		if !repaired || !errors.Is(err, barrierFailure) {
			err = fmt.Errorf("recovery=(%v, %v), want repaired=true and injected sync failure", repaired, err)
		} else {
			// The injected barrier failure is the expected outcome; only a
			// mismatch must reach the caller.
			err = nil
		}
		recoveryResult <- err
	}()
	<-recoveryEntered

	appendResult := make(chan error, 1)
	go func() { appendResult <- appender.Append(second) }()
	<-appendGateRequested // append is queued behind recovery's held lifecycle gate
	close(releaseRecovery)

	if err := <-recoveryResult; err != nil {
		t.Fatalf("recovery result: %v", err)
	}
	if err := <-appendResult; err != nil {
		t.Fatalf("append after failed recovery barrier: %v", err)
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
		t.Fatalf("final history=%+v, want first and second records in order", history)
	}
}
