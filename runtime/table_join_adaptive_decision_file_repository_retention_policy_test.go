package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func appendDecisionHistoryForCompactionTest(t *testing.T, repository *FileJoinAdaptiveDecisionRepository, prefix string, now time.Time, count int) string {
	t.Helper()
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	var workloadID string
	for i := 0; i < count; i++ {
		base := outcomeTestReport("base-"+prefix, fmtDecisionID("base-"+prefix, i), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("candidate-"+prefix, fmtDecisionID("candidate-"+prefix, i), []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.ObserveAndPersist(base, candidate, now.Add(time.Duration(i)*time.Minute), policy, repository)
		if err != nil {
			t.Fatalf("append decision %d: %v", i, err)
		}
		workloadID = record.WorkloadID
	}
	return workloadID
}

func TestFileJoinAdaptiveDecisionRepositoryCompactWithPolicyUsesInclusiveTimeBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "time-retention.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, repository, "time", now, 5)

	dropped, err := repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{KeepAfter: now.Add(3*time.Minute)})
	if err != nil { t.Fatal(err) }
	if dropped != 3 { t.Fatalf("dropped=%d, want 3", dropped) }
	history, err := repository.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 2 || history[0].Sequence != 4 || history[1].Sequence != 5 {
		t.Fatalf("retained history=%+v, want inclusive time suffix [4,5]", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryCompactWithPolicyCombinesAgeAndCapacity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "combined-retention.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 10, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, repository, "combined", now, 6)

	dropped, err := repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{
		KeepAfter: now.Add(2*time.Minute),
		MaxRecordsPerWorkload: 2,
	})
	if err != nil { t.Fatal(err) }
	if dropped != 4 { t.Fatalf("dropped=%d, want 4", dropped) }
	history, err := repository.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 2 || history[0].Sequence != 5 || history[1].Sequence != 6 {
		t.Fatalf("retained history=%+v, want combined bounded suffix [5,6]", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryCompactWithPolicyRejectsUnboundedPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid-retention.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 20, 0, 0, time.UTC)
	appendDecisionHistoryForCompactionTest(t, repository, "invalid", now, 2)
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }

	_, err = repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{})
	if err == nil { t.Fatal("expected unbounded retention policy to fail") }
	_, err = repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{KeepAfter: now, MaxRecordsPerWorkload: -1})
	if err == nil { t.Fatal("expected negative record limit to fail") }

	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(before) { t.Fatal("invalid policy mutated journal bytes") }
}
