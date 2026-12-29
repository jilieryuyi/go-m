package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchPersistsMultipleWorkloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch-decisions.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	firstWorkload := makeAppendCloneFixture(t, "batch-workload-a", 3)
	secondWorkload := makeAppendCloneFixture(t, "batch-workload-b", 2)
	batch := []JoinAdaptiveDecisionRecord{
		firstWorkload[0], secondWorkload[0], firstWorkload[1],
		secondWorkload[1], firstWorkload[2],
	}
	if err := repository.AppendBatch(batch); err != nil {
		t.Fatalf("append batch: %v", err)
	}
	for workloadID, want := range map[string]int{
		firstWorkload[0].WorkloadID: 3,
		secondWorkload[0].WorkloadID: 2,
	} {
		history, err := repository.Snapshot(workloadID)
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != want {
			t.Fatalf("workload %q history length=%d, want %d", workloadID, len(history), want)
		}
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen batch journal: %v", err)
	}
	for workloadID, want := range map[string]int{
		firstWorkload[0].WorkloadID: 3,
		secondWorkload[0].WorkloadID: 2,
	} {
		history, err := reopened.Snapshot(workloadID)
		if err != nil || len(history) != want {
			t.Fatalf("reopened workload %q history length=%d, want %d; err=%v", workloadID, len(history), want, err)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendBatchAcrossInstancesWithObserver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch-multi-instance.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "batch-multi-instance", 24)
	workloadID := records[0].WorkloadID
	stop := make(chan struct{})
	observerErrors := make(chan error, 1)
	var observerGroup sync.WaitGroup
	observerGroup.Add(1)
	go func() {
		defer observerGroup.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := observer.Snapshot(workloadID); err != nil {
					select {
					case observerErrors <- err:
					default:
					}
					return
				}
			}
		}
	}()
	for start := 0; start < len(records); start += 8 {
		end := start + 8
		if end > len(records) {
			end = len(records)
		}
		writer := first
		if (start/8)%2 == 1 {
			writer = second
		}
		if err := writer.AppendBatch(records[start:end]); err != nil {
			close(stop)
			observerGroup.Wait()
			t.Fatalf("append batch [%d:%d]: %v", start, end, err)
		}
	}
	close(stop)
	observerGroup.Wait()
	select {
	case err := <-observerErrors:
		t.Fatalf("concurrent observer snapshot: %v", err)
	default:
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("reopened history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("reopened history[%d] differs from batch input", i)
		}
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchIsAtomicOnValidationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rejected-batch.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "batch-invalid", 2)
	conflict := records[1]
	conflict.Reason = "conflicting sequence in batch"
	if err := repository.AppendBatch([]JoinAdaptiveDecisionRecord{records[0], records[1], conflict}); err == nil {
		t.Fatal("expected conflicting record to reject entire batch")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation failure created or changed journal: stat err=%v", err)
	}
	history, err := repository.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Fatalf("validation failure published %d records", len(history))
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchSkipsExactRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retry-batch.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "batch-retry", 3)
	if err := repository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	if err := repository.Append(records[1]); err != nil {
		t.Fatal(err)
	}
	if err := repository.AppendBatch([]JoinAdaptiveDecisionRecord{
		records[0], records[2], records[2],
	}); err != nil {
		t.Fatalf("append mixed retry batch: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 3 {
		t.Fatalf("journal contains %d records, want 3", got)
	}
	history, err := repository.Snapshot(records[0].WorkloadID)
	if err != nil || len(history) != 3 {
		t.Fatalf("history length=%d, want 3; err=%v", len(history), err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchEmptyIsNoop(t *testing.T) {
	var nilRepository *FileJoinAdaptiveDecisionRepository
	if err := nilRepository.AppendBatch(nil); err == nil {
		t.Fatal("expected nil repository batch append error")
	}
	path := filepath.Join(t.TempDir(), "empty-batch.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.AppendBatch(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty batch created journal: stat err=%v", err)
	}
}



func TestFileJoinAdaptiveDecisionRepositoryAppendBatchRejectsCandidateAlreadyInBaseIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "base-candidate-duplicate.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "base-candidate-duplicate", 2)
	if err := repository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	repeated := records[1]
	repeated.CandidatePlanID = records[0].CandidatePlanID
	repeated.CandidateExecutionID = records[0].CandidateExecutionID
	repeated.Comparison.CandidatePlanID = repeated.CandidatePlanID
	repeated.Comparison.CandidateExecutionID = repeated.CandidateExecutionID
	other := makeAppendCloneFixture(t, "base-candidate-other", 1)[0]
	if err := repository.AppendBatch([]JoinAdaptiveDecisionRecord{repeated, other}); err == nil {
		t.Fatal("expected batch validation to detect candidate evidence in base index")
	}
	history, err := repository.Snapshot(records[0].WorkloadID)
	if err != nil || len(history) != 1 {
		t.Fatalf("base history length=%d, want 1; err=%v", len(history), err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchRejectsTooManyRecordsBeforeFileMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized-count.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := make([]JoinAdaptiveDecisionRecord, maxJoinAdaptiveDecisionBatchRecords+1)
	if err := repository.AppendBatch(records); err == nil {
		t.Fatal("expected oversized batch record count to be rejected")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized batch created journal: stat err=%v", err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchRejectsEncodedByteLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized-bytes.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	first := makeAppendCloneFixture(t, "oversized-bytes-a", 1)[0]
	second := makeAppendCloneFixture(t, "oversized-bytes-b", 1)[0]
	payload := strings.Repeat("x", maxJoinAdaptiveDecisionBatchBytes/2+1024)
	first.Reason = payload
	second.Reason = payload
	if err := repository.AppendBatch([]JoinAdaptiveDecisionRecord{first, second}); err == nil {
		t.Fatal("expected combined encoded batch byte limit to be enforced")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized batch created journal: stat err=%v", err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendRejectsOversizedRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized-record.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	record := makeAppendCloneFixture(t, "oversized-single", 1)[0]
	record.Reason = strings.Repeat("x", maxJoinAdaptiveDecisionRecordBytes+1)
	if err := repository.Append(record); err == nil {
		t.Fatal("expected oversized single record to be rejected")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized record created journal: stat err=%v", err)
	}
}

func countJoinAdaptiveDecisionJSONLLines(contents []byte) int {
	count := 0
	for _, value := range contents {
		if value == '\n' {
			count++
		}
	}
	return count
}

func BenchmarkFileJoinAdaptiveDecisionRepositoryAppendBatchVsSingle(b *testing.B) {
	const batchSize = 32
	records := makeAppendCloneFixture(b, "batch-benchmark", batchSize)
	dir := b.TempDir()
	b.Run("batch", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			path := filepath.Join(dir, fmt.Sprintf("batch-%d.jsonl", i))
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				b.Fatal(err)
			}
			if err := repository.AppendBatch(records); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("single", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			path := filepath.Join(dir, fmt.Sprintf("single-%d.jsonl", i))
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				b.Fatal(err)
			}
			for _, record := range records {
				if err := repository.Append(record); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

func BenchmarkFileJoinAdaptiveDecisionRepositoryAppendBatchSizes(b *testing.B) {
	for _, size := range []int{1, 8, 32, 128, maxJoinAdaptiveDecisionBatchRecords} {
		b.Run(fmt.Sprintf("records-%d", size), func(b *testing.B) {
			records := makeAppendCloneFixture(b, fmt.Sprintf("batch-size-%d", size), size)
			dir := b.TempDir()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				path := filepath.Join(dir, fmt.Sprintf("journal-%d.jsonl", i))
				repository, err := NewFileJoinAdaptiveDecisionRepository(path)
				if err != nil {
					b.Fatal(err)
				}
				if err := repository.AppendBatch(records); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestFileJoinAdaptiveDecisionRepositoryConcurrentBatchesRejectOutOfOrderAcrossInstances(t *testing.T) {
	requireCrossInstanceWriterGate(t)
	path := filepath.Join(t.TempDir(), "batch-ordering-race.jsonl")
	earlier, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	later, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "batch-ordering-race", 16)
	gateAcquired := make(chan struct{})
	allowLaterValidation := make(chan struct{})
	later.acquireGate = func(dir string) (func() error, error) {
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil {
			return nil, err
		}
		close(gateAcquired)
		<-allowLaterValidation
		return release, nil
	}

	laterResult := make(chan error, 1)
	go func() {
		laterResult <- later.AppendBatch(records[8:])
	}()
	<-gateAcquired

	earlierStarted := make(chan struct{})
	earlierResult := make(chan error, 1)
	go func() {
		close(earlierStarted)
		earlierResult <- earlier.AppendBatch(records[:8])
	}()
	<-earlierStarted
	close(allowLaterValidation)

	if err := <-laterResult; err == nil {
		t.Fatal("later sequence batch unexpectedly committed before its predecessor")
	}
	if err := <-earlierResult; err != nil {
		t.Fatalf("earlier sequence batch failed after later batch released gate: %v", err)
	}

	history, err := later.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 8 || history[0] != records[0] || history[7] != records[7] {
		t.Fatalf("history after ordered winner=%+v, want first eight records", history)
	}
	later.acquireGate = nil
	if err := later.AppendBatch(records[8:]); err != nil {
		t.Fatalf("retry later batch after predecessor committed: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err = reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("reopened history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d] differs from expected ordered record", i)
		}
	}
}



// joinAdaptiveDecisionAppendFaultFile injects failures at the descriptor boundary
// while preserving the real file's seek, sync, and close behavior.
type joinAdaptiveDecisionAppendFaultFile struct {
	joinAdaptiveDecisionAppendFile
	writeErr error
	truncateErr error
}

func (file *joinAdaptiveDecisionAppendFaultFile) Write(payload []byte) (int, error) {
	written := len(payload)
	if written > 7 {
		written = 7
	}
	n, err := file.joinAdaptiveDecisionAppendFile.Write(payload[:written])
	if err != nil {
		return n, err
	}
	return n, file.writeErr
}

func (file *joinAdaptiveDecisionAppendFaultFile) Truncate(size int64) error {
	if file.truncateErr != nil {
		return file.truncateErr
	}
	return file.joinAdaptiveDecisionAppendFile.Truncate(size)
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchReportsRollbackFailureAndCanRecover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch-rollback-failure.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	baseline := makeAppendCloneFixture(t, "rollback-failure", 1)[0]
	if err := repository.Append(baseline); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	writeFailure := fmt.Errorf("injected partial write failure")
	rollbackFailure := fmt.Errorf("injected truncate failure")
	repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, payload []byte) (os.FileInfo, error) {
		faultFile := &joinAdaptiveDecisionAppendFaultFile{
			joinAdaptiveDecisionAppendFile: file,
			writeErr: writeFailure,
			truncateErr: rollbackFailure,
		}
		return appendJoinAdaptiveDecisionBytesWithInfo(faultFile, payload)
	}
	next := makeAppendCloneFixture(t, "rollback-failure", 2)[1]
	if err := repository.AppendBatch([]JoinAdaptiveDecisionRecord{next, makeAppendCloneFixture(t, "rollback-failure-other", 1)[0]}); err == nil {
		t.Fatal("expected append and rollback failures to be reported")
	} else {
		if !strings.Contains(err.Error(), writeFailure.Error()) || !strings.Contains(err.Error(), rollbackFailure.Error()) {
			t.Fatalf("append error does not preserve both failure causes: %v", err)
		}
	}
	if _, err := repository.Snapshot(baseline.WorkloadID); err == nil {
		t.Fatal("snapshot unexpectedly accepted the unterminated partial journal tail")
	}
	partial, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(partial) <= len(before) || !strings.HasPrefix(string(partial), string(before)) {
		t.Fatalf("expected the injected rollback failure to leave only an appended tail; before=%d after=%d", len(before), len(partial))
	}

	repository.appendJournalBytes = nil
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("recover after reported rollback failure: %v", err)
	}
	if !repaired {
		t.Fatal("expected recovery to discard the incomplete appended tail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("recovery did not restore the original journal bytes: got %d bytes, want %d", len(after), len(before))
	}
	history, err := repository.Snapshot(baseline.WorkloadID)
	if err != nil || len(history) != 1 || history[0] != baseline {
		t.Fatalf("history after recovery=%+v, err=%v", history, err)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryRecoverySyncFailuresRemainRetryable(t *testing.T) {
	for _, failurePoint := range []string{"file-sync", "directory-sync"} {
		t.Run(failurePoint, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recovery-sync-failure.jsonl")
			repository, err := NewFileJoinAdaptiveDecisionRepository(path)
			if err != nil {
				t.Fatal(err)
			}
			baseline := makeAppendCloneFixture(t, "recovery-sync-"+failurePoint, 1)[0]
			if err := repository.Append(baseline); err != nil {
				t.Fatal(err)
			}
			committed, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			partial := []byte("{\"interrupted\":")
			if err := os.WriteFile(path, append(append([]byte(nil), committed...), partial...), 0600); err != nil {
				t.Fatal(err)
			}

			injected := fmt.Errorf("injected %s failure", failurePoint)
			if failurePoint == "file-sync" {
				repository.recoverySyncFile = func(*os.File) error { return injected }
			} else {
				repository.recoverySyncDir = func(string) error { return injected }
			}
			repaired, err := repository.RecoverInterruptedAppend()
			if !repaired || err == nil || !strings.Contains(err.Error(), injected.Error()) {
				t.Fatalf("recovery result repaired=%v err=%v; want repaired with injected sync error", repaired, err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(committed) {
				t.Fatalf("recovery did not truncate the incomplete tail before sync failure: got %d bytes, want %d", len(after), len(committed))
			}

			// The repair is already visible, but its durability was not confirmed.
			// Clear the fault and retry; recovery must reload the committed prefix.
			repository.recoverySyncFile = nil
			repository.recoverySyncDir = nil
			repaired, err = repository.RecoverInterruptedAppend()
			if err != nil {
				t.Fatalf("retry recovery after sync fault: %v", err)
			}
			if repaired {
				t.Fatal("retry unexpectedly performed a second repair")
			}
			history, err := repository.Snapshot(baseline.WorkloadID)
			if err != nil || len(history) != 1 || history[0] != baseline {
				t.Fatalf("history after retry=%+v, err=%v", history, err)
			}
		})
	}
}


// joinAdaptiveDecisionAppendLifecycleFaultFile injects sync and close errors
// while retaining the real descriptor's write, seek, and truncate behavior.
type joinAdaptiveDecisionAppendLifecycleFaultFile struct {
	joinAdaptiveDecisionAppendFile
	syncCalls int
	firstSyncErr error
	closeErr error
}

func (file *joinAdaptiveDecisionAppendLifecycleFaultFile) Sync() error {
	file.syncCalls++
	if file.syncCalls == 1 && file.firstSyncErr != nil {
		return file.firstSyncErr
	}
	return file.joinAdaptiveDecisionAppendFile.Sync()
}

func (file *joinAdaptiveDecisionAppendLifecycleFaultFile) Close() error {
	closeErr := file.joinAdaptiveDecisionAppendFile.Close()
	return errors.Join(closeErr, file.closeErr)
}

func TestFileJoinAdaptiveDecisionRepositoryAppendSyncFailureRollsBackBeforeReturning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "append-sync-failure.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	baseline := makeAppendCloneFixture(t, "append-sync-failure", 1)[0]
	if err := repository.Append(baseline); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	injected := fmt.Errorf("injected append sync failure")
	repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, payload []byte) (os.FileInfo, error) {
		fault := &joinAdaptiveDecisionAppendLifecycleFaultFile{
			joinAdaptiveDecisionAppendFile: file,
			firstSyncErr: injected,
		}
		return appendJoinAdaptiveDecisionBytesWithInfo(fault, payload)
	}
	next := makeAppendCloneFixture(t, "append-sync-failure", 2)[1]
	if err := repository.Append(next); err == nil || !strings.Contains(err.Error(), injected.Error()) {
		t.Fatalf("append error=%v, want injected sync failure", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("failed append changed journal bytes: got %d bytes, want %d", len(after), len(before))
	}
	history, err := repository.Snapshot(baseline.WorkloadID)
	if err != nil || len(history) != 1 || history[0] != baseline {
		t.Fatalf("history after sync rollback=%+v, err=%v", history, err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendCloseFailureCanBeRetried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "append-close-failure.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	record := makeAppendCloneFixture(t, "append-close-failure", 1)[0]
	injected := fmt.Errorf("injected append close failure")
	repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, payload []byte) (os.FileInfo, error) {
		fault := &joinAdaptiveDecisionAppendLifecycleFaultFile{
			joinAdaptiveDecisionAppendFile: file,
			closeErr: injected,
		}
		return appendJoinAdaptiveDecisionBytesWithInfo(fault, payload)
	}
	if err := repository.Append(record); err == nil || !strings.Contains(err.Error(), injected.Error()) {
		t.Fatalf("append error=%v, want injected close failure", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if countJoinAdaptiveDecisionJSONLLines(contents) != 1 {
		t.Fatalf("durable append line count=%d, want 1", countJoinAdaptiveDecisionJSONLLines(contents))
	}

	// The append reached disk before Close reported failure. A retry must
	// refresh the repository view and recognize the record as an exact retry.
	repository.appendJournalBytes = nil
	if err := repository.Append(record); err != nil {
		t.Fatalf("retry after close failure: %v", err)
	}
	contents, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if countJoinAdaptiveDecisionJSONLLines(contents) != 1 {
		t.Fatalf("retry duplicated the committed record: line count=%d", countJoinAdaptiveDecisionJSONLLines(contents))
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil || len(history) != 1 || history[0] != record {
		t.Fatalf("history after close retry=%+v, err=%v", history, err)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendBatchShortWriteRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch-short-write.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	baseline := makeAppendCloneFixture(t, "batch-short-write", 1)[0]
	if err := repository.Append(baseline); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Return a positive short count without an accompanying error. The append
	// helper must convert it to io.ErrShortWrite and roll back the whole batch.
	repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, payload []byte) (os.FileInfo, error) {
		fault := &joinAdaptiveDecisionAppendFaultFile{joinAdaptiveDecisionAppendFile: file}
		return appendJoinAdaptiveDecisionBytesWithInfo(fault, payload)
	}
	batch := makeAppendCloneFixture(t, "batch-short-write", 3)[1:]
	if err := repository.AppendBatch(batch); err == nil || !strings.Contains(err.Error(), "short write") {
		t.Fatalf("AppendBatch error=%v, want short-write failure", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("short-write rollback changed journal bytes: got %d bytes, want %d", len(after), len(before))
	}
	history, err := repository.Snapshot(baseline.WorkloadID)
	if err != nil || len(history) != 1 || history[0] != baseline {
		t.Fatalf("history after short-write rollback=%+v, err=%v", history, err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendBatchCloseFailureRetryDoesNotDuplicate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch-close-failure.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	batch := makeAppendCloneFixture(t, "batch-close-failure", 2)
	injected := fmt.Errorf("injected batch close failure")
	repository.appendJournalBytes = func(file joinAdaptiveDecisionAppendFile, payload []byte) (os.FileInfo, error) {
		fault := &joinAdaptiveDecisionAppendLifecycleFaultFile{
			joinAdaptiveDecisionAppendFile: file,
			closeErr: injected,
		}
		return appendJoinAdaptiveDecisionBytesWithInfo(fault, payload)
	}
	if err := repository.AppendBatch(batch); err == nil || !strings.Contains(err.Error(), injected.Error()) {
		t.Fatalf("AppendBatch error=%v, want injected close failure", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if countJoinAdaptiveDecisionJSONLLines(contents) != len(batch) {
		t.Fatalf("persisted line count=%d, want %d", countJoinAdaptiveDecisionJSONLLines(contents), len(batch))
	}

	// The close error is ambiguous to the caller; an exact batch retry must
	// refresh the durable prefix and recognize every member as already stored.
	repository.appendJournalBytes = nil
	if err := repository.AppendBatch(batch); err != nil {
		t.Fatalf("retry batch after close failure: %v", err)
	}
	contents, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if countJoinAdaptiveDecisionJSONLLines(contents) != len(batch) {
		t.Fatalf("batch retry duplicated records: line count=%d, want %d", countJoinAdaptiveDecisionJSONLLines(contents), len(batch))
	}
	history, err := repository.Snapshot(batch[0].WorkloadID)
	if err != nil || len(history) != len(batch) {
		t.Fatalf("history after batch retry=%+v, err=%v", history, err)
	}
	for i := range batch {
		if history[i] != batch[i] {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], batch[i])
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentExactBatchRetriesAcrossInstances(t *testing.T) {
	requireCrossInstanceWriterGate(t)
	path := filepath.Join(t.TempDir(), "batch-concurrent-exact-retry.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	batch := makeAppendCloneFixture(t, "batch-concurrent-exact-retry", 32)

	start := make(chan struct{})
	results := make(chan error, 2)
	var writers sync.WaitGroup
	writers.Add(2)
	for _, repository := range []*FileJoinAdaptiveDecisionRepository{first, second} {
		go func(repository *FileJoinAdaptiveDecisionRepository) {
			defer writers.Done()
			<-start
			results <- repository.AppendBatch(batch)
		}(repository)
	}
	close(start)
	writers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent exact batch retry failed: %v", err)
		}
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != len(batch) {
		t.Fatalf("journal line count=%d, want exactly %d after concurrent retries", got, len(batch))
	}
	history, err := observer.Snapshot(batch[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(batch) {
		t.Fatalf("observer history length=%d, want %d", len(history), len(batch))
	}
	for i := range batch {
		if history[i] != batch[i] {
			t.Fatalf("observer history[%d] differs from the committed batch", i)
		}
	}

	// Reopen from disk to ensure the result is not merely an in-memory view
	// held by either writer instance.
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenedHistory, err := reopened.Snapshot(batch[0].WorkloadID)
	if err != nil || len(reopenedHistory) != len(batch) {
		t.Fatalf("reopened history length=%d, want %d; err=%v", len(reopenedHistory), len(batch), err)
	}
	for i := range batch {
		if reopenedHistory[i] != batch[i] {
			t.Fatalf("reopened history[%d] differs from expected batch", i)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendWaitsForRecoveryThenUsesRepairedPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-append-serialized.jsonl")
	recoveryRepository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	appendRepository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "recovery-append-serialized", 2)
	if err := recoveryRepository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	partialTail := []byte("{\"interrupted\":")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(partialTail); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	syncEntered := make(chan struct{})
	allowRecoverySync := make(chan struct{})
	recoveryRepository.recoverySyncFile = func(file *os.File) error {
		close(syncEntered)
		<-allowRecoverySync
		return file.Sync()
	}
	recoveryResult := make(chan error, 1)
	go func() {
		repaired, err := recoveryRepository.RecoverInterruptedAppend()
		if err == nil && !repaired {
			err = fmt.Errorf("recovery reported no repair for an unterminated tail")
		}
		recoveryResult <- err
	}()
	<-syncEntered

	appendStarted := make(chan struct{})
	appendResult := make(chan error, 1)
	go func() {
		close(appendStarted)
		appendResult <- appendRepository.Append(records[1])
	}()
	<-appendStarted
	select {
	case err := <-appendResult:
		t.Fatalf("append completed while recovery still held the lifecycle gate: %v", err)
	default:
	}

	close(allowRecoverySync)
	if err := <-recoveryResult; err != nil {
		t.Fatalf("recover interrupted tail: %v", err)
	}
	if err := <-appendResult; err != nil {
		t.Fatalf("append after recovery: %v", err)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(contents, committed) {
		t.Fatal("recovery/append changed the previously committed journal prefix")
	}
	if bytes.Contains(contents, partialTail) {
		t.Fatal("interrupted tail survived recovery")
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != records[0] || history[1] != records[1] {
		t.Fatalf("reopened history=%+v, want the two committed records in order", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRepeatedRecoveryAfterSyncFailureIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-retry-idempotent.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "recovery-retry-idempotent", 1)
	if err := repository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("{\"incomplete\":")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	injected := fmt.Errorf("injected recovery sync failure before retry")
	repository.recoverySyncFile = func(*os.File) error { return injected }
	repaired, err := repository.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, injected) {
		t.Fatalf("first recovery repaired=%v err=%v, want repair and injected sync failure", repaired, err)
	}
	afterFailure, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterFailure, committed) {
		t.Fatal("failed recovery sync did not leave the journal at its committed prefix")
	}

	repository.recoverySyncFile = nil
	repaired, err = repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("retry recovery: %v", err)
	}
	if repaired {
		t.Fatal("retry recovery reported a second repair after the tail was already removed")
	}
	afterRetry, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterRetry, committed) {
		t.Fatal("idempotent recovery retry changed the committed journal bytes")
	}
	history, err := repository.Snapshot(records[0].WorkloadID)
	if err != nil || len(history) != 1 || history[0] != records[0] {
		t.Fatalf("history after recovery retry=%+v err=%v", history, err)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentRecoveryAcrossInstancesIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent-recovery.jsonl")
	first, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "concurrent-recovery", 3)
	for _, record := range records {
		if err := first.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	partialTail := []byte("{\"recovery_interrupted\":")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(partialTail); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	firstSyncEntered := make(chan struct{})
	allowFirstSync := make(chan struct{})
	first.recoverySyncFile = func(file *os.File) error {
		close(firstSyncEntered)
		<-allowFirstSync
		return file.Sync()
	}
	secondGateAttempted := make(chan struct{})
	second.acquireGate = func(directory string) (func() error, error) {
		close(secondGateAttempted)
		return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory)
	}

	firstResult := make(chan struct {
		repaired bool
		err error
	}, 1)
	go func() {
		repaired, err := first.RecoverInterruptedAppend()
		firstResult <- struct {
			repaired bool
			err error
		}{repaired: repaired, err: err}
	}()
	<-firstSyncEntered

	secondResult := make(chan struct {
		repaired bool
		err error
	}, 1)
	go func() {
		repaired, err := second.RecoverInterruptedAppend()
		secondResult <- struct {
			repaired bool
			err error
		}{repaired: repaired, err: err}
	}()
	<-secondGateAttempted
	close(allowFirstSync)

	firstOutcome := <-firstResult
	if firstOutcome.err != nil || !firstOutcome.repaired {
		t.Fatalf("first recovery repaired=%v err=%v, want successful repair", firstOutcome.repaired, firstOutcome.err)
	}
	secondOutcome := <-secondResult
	if secondOutcome.err != nil || secondOutcome.repaired {
		t.Fatalf("second recovery repaired=%v err=%v, want idempotent no-op", secondOutcome.repaired, secondOutcome.err)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(contents, committed) {
		t.Fatal("concurrent recovery changed committed journal bytes")
	}
	if bytes.Contains(contents, partialTail) {
		t.Fatal("concurrent recovery left the interrupted tail in the journal")
	}
	history, err := observer.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("observer history length=%d, want %d", len(history), len(records))
	}
	for i := range records {
		if history[i] != records[i] {
			t.Fatalf("observer history[%d] differs from committed record", i)
		}
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenedHistory, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil || len(reopenedHistory) != len(records) {
		t.Fatalf("reopened history length=%d err=%v", len(reopenedHistory), err)
	}
	for i := range records {
		if reopenedHistory[i] != records[i] {
			t.Fatalf("reopened history[%d] differs from committed record", i)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendRefreshesAfterRecoverySyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-sync-failure-append.jsonl")
	recoveryRepository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	appendRepository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "recovery-sync-failure-append", 2)
	if err := recoveryRepository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	partialTail := []byte("{\"interrupted_after_commit\":")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(partialTail); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	injected := errors.New("injected file sync failure after recovery truncation")
	recoveryRepository.recoverySyncFile = func(*os.File) error { return injected }
	repaired, err := recoveryRepository.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, injected) {
		t.Fatalf("recovery repaired=%v err=%v, want repaired with injected sync error", repaired, err)
	}
	if err := appendRepository.Append(records[1]); err != nil {
		t.Fatalf("append did not refresh the repaired on-disk prefix: %v", err)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(contents, partialTail) {
		t.Fatal("interrupted tail reappeared after append")
	}
	if !bytes.HasPrefix(contents, committed) {
		t.Fatal("append after recovery changed the committed prefix")
	}

	for name, repository := range map[string]*FileJoinAdaptiveDecisionRepository{
		"recovery": recoveryRepository,
		"observer": observer,
		"appender": appendRepository,
	} {
		history, err := repository.Snapshot(records[0].WorkloadID)
		if err != nil {
			t.Fatalf("%s snapshot: %v", name, err)
		}
		if len(history) != 2 || history[0] != records[0] || history[1] != records[1] {
			t.Fatalf("%s snapshot=%+v, want both committed records in order", name, history)
		}
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil || len(history) != 2 || history[0] != records[0] || history[1] != records[1] {
		t.Fatalf("reopened snapshot=%+v err=%v, want both committed records", history, err)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentSnapshotsObserveOrderedPrefixesAcrossWorkloads(t *testing.T) {
	requireCrossInstanceWriterGate(t)
	path := filepath.Join(t.TempDir(), "concurrent-snapshot-workloads.jsonl")
	firstWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	secondWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	const recordsPerWorkload = 24
	firstRecords := makeAppendCloneFixture(t, "snapshot-concurrent-workload-a", recordsPerWorkload)
	secondRecords := makeAppendCloneFixture(t, "snapshot-concurrent-workload-b", recordsPerWorkload)

	start := make(chan struct{})
	writerErrors := make(chan error, 2)
	progress := make(chan struct{}, 2*recordsPerWorkload)
	var writers sync.WaitGroup
	writers.Add(2)
	for _, item := range []struct {
		repository *FileJoinAdaptiveDecisionRepository
		records []JoinAdaptiveDecisionRecord
	}{
		{firstWriter, firstRecords},
		{secondWriter, secondRecords},
	} {
		item := item
		go func() {
			defer writers.Done()
			<-start
			for _, record := range item.records {
				if err := item.repository.Append(record); err != nil {
					writerErrors <- err
					return
				}
				progress <- struct{}{}
			}
			writerErrors <- nil
		}()
	}
	close(start)

	finished := make(chan struct{})
	go func() {
		writers.Wait()
		close(finished)
	}()
	checkPrefix := func(workloadID string, expected []JoinAdaptiveDecisionRecord) {
		t.Helper()
		got, err := observer.Snapshot(workloadID)
		if err != nil {
			t.Fatalf("snapshot workload %q: %v", workloadID, err)
		}
		if len(got) > len(expected) {
			t.Fatalf("snapshot workload %q has %d records, maximum %d", workloadID, len(got), len(expected))
		}
		for i := range got {
			if got[i] != expected[i] {
				t.Fatalf("snapshot workload %q is not an ordered prefix at index %d", workloadID, i)
			}
		}
	}
	for {
		select {
		case <-progress:
			checkPrefix(firstRecords[0].WorkloadID, firstRecords)
			checkPrefix(secondRecords[0].WorkloadID, secondRecords)
		case <-finished:
			goto writersFinished
		}
	}
writersFinished:
	for i := 0; i < 2; i++ {
		if err := <-writerErrors; err != nil {
			t.Fatalf("concurrent writer failed: %v", err)
		}
	}
	checkPrefix(firstRecords[0].WorkloadID, firstRecords)
	checkPrefix(secondRecords[0].WorkloadID, secondRecords)

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := countJoinAdaptiveDecisionJSONLLines(contents), 2*recordsPerWorkload; got != want {
		t.Fatalf("journal line count=%d, want %d", got, want)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range [][]JoinAdaptiveDecisionRecord{firstRecords, secondRecords} {
		got, err := reopened.Snapshot(expected[0].WorkloadID)
		if err != nil || len(got) != len(expected) {
			t.Fatalf("reopened workload %q history length=%d err=%v", expected[0].WorkloadID, len(got), err)
		}
		for i := range expected {
			if got[i] != expected[i] {
				t.Fatalf("reopened workload %q history differs at index %d", expected[0].WorkloadID, i)
			}
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositorySnapshotWaitsForRecoveryAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot-waits-for-recovery.jsonl")
	recoveryRepository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "snapshot-waits-for-recovery", 2)
	if err := recoveryRepository.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	partialTail := []byte("{\"snapshot_interrupted\":")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(partialTail); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	recoverySyncEntered := make(chan struct{})
	allowRecoverySync := make(chan struct{})
	recoveryRepository.recoverySyncFile = func(file *os.File) error {
		close(recoverySyncEntered)
		<-allowRecoverySync
		return file.Sync()
	}
	snapshotGateAttempted := make(chan struct{})
	observer.acquireGate = func(directory string) (func() error, error) {
		close(snapshotGateAttempted)
		return acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(directory)
	}

	recoveryResult := make(chan struct {
		repaired bool
		err error
	}, 1)
	go func() {
		repaired, err := recoveryRepository.RecoverInterruptedAppend()
		recoveryResult <- struct {
			repaired bool
			err error
		}{repaired: repaired, err: err}
	}()
	<-recoverySyncEntered

	snapshotResult := make(chan struct {
		history []JoinAdaptiveDecisionRecord
		err error
	}, 1)
	go func() {
		history, err := observer.Snapshot(records[0].WorkloadID)
		snapshotResult <- struct {
			history []JoinAdaptiveDecisionRecord
			err error
		}{history: history, err: err}
	}()
	<-snapshotGateAttempted
	select {
	case result := <-snapshotResult:
		t.Fatalf("snapshot completed while recovery held the shared gate: history=%+v err=%v", result.history, result.err)
	default:
	}
	close(allowRecoverySync)

	recoveryOutcome := <-recoveryResult
	if recoveryOutcome.err != nil || !recoveryOutcome.repaired {
		t.Fatalf("recovery repaired=%v err=%v, want successful repair", recoveryOutcome.repaired, recoveryOutcome.err)
	}
	snapshotOutcome := <-snapshotResult
	if snapshotOutcome.err != nil {
		t.Fatalf("snapshot after recovery: %v", snapshotOutcome.err)
	}
	if len(snapshotOutcome.history) != 1 || snapshotOutcome.history[0] != records[0] {
		t.Fatalf("snapshot history=%+v, want exactly the committed prefix", snapshotOutcome.history)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(contents, committed) {
		t.Fatal("recovery did not preserve the exact committed journal prefix")
	}
	if bytes.Contains(contents, partialTail) {
		t.Fatal("recovery left the interrupted tail in the journal")
	}
}
