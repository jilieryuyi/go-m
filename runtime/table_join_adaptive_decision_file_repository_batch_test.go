package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
		"batch-workload-a": 3,
		"batch-workload-b": 2,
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
		"batch-workload-a": 3,
		"batch-workload-b": 2,
	} {
		history, err := reopened.Snapshot(workloadID)
		if err != nil || len(history) != want {
			t.Fatalf("reopened workload %q history length=%d, want %d; err=%v", workloadID, len(history), want, err)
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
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
	if _, err := os.Stat(path); !os.IsNotExist(err) {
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
