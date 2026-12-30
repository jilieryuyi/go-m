package runtime

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryCompactWithFutureCutoffPreservesLatestCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future-cutoff.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	workloadID := appendDecisionHistoryForCompactionTest(t, repository, "future", now, 3)

	dropped, err := repository.CompactWithPolicy(JoinAdaptiveDecisionCompactionPolicy{KeepAfter: now.Add(24*time.Hour)})
	if err != nil { t.Fatal(err) }
	if dropped != 2 { t.Fatalf("dropped=%d, want 2 while retaining newest checkpoint", dropped) }
	history, err := repository.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 1 || history[0].Sequence != 3 {
		t.Fatalf("future cutoff retained=%+v, want latest sequence 3", history)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	restored := &JoinAdaptiveDecisionJournal{}
	if err := restored.RestoreFromRepository(reopened, workloadID); err != nil { t.Fatal(err) }
	base := outcomeTestReport("base-future", "base-next", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("candidate-future", "candidate-next", []int{2, 0, 1}, []uint64{80, 0})
	next, err := restored.ObserveAndPersist(base, candidate, now.Add(4*time.Minute), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}, reopened)
	if err != nil { t.Fatal(err) }
	if next.Sequence != 4 { t.Fatalf("next sequence=%d, want 4", next.Sequence) }
}

func TestFileJoinAdaptiveDecisionRepositoryConcurrentAppendCompactAndSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	const count = 240
	now := time.Date(2026, 12, 10, 23, 40, 0, 0, time.UTC)
	basePlan := "concurrent-base"
	candidatePlan := "concurrent-candidate"
	baseID, candidateID := "base-initial", "candidate-initial"
	base := outcomeTestReport(basePlan, baseID, []int{0, 1, 2}, []uint64{100, 0})
	firstCandidate := outcomeTestReport(candidatePlan, candidateID, []int{2, 0, 1}, []uint64{80, 0})
	journal := &JoinAdaptiveDecisionJournal{}
	first, err := journal.ObserveAndPersist(base, firstCandidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: count + 1}, repository)
	if err != nil { t.Fatal(err) }
	workloadID := first.WorkloadID

	start := make(chan struct{})
	writerDone := make(chan struct{})
	errs := make(chan error, 3)
	var workers sync.WaitGroup
	workers.Add(3)
	go func() {
		defer workers.Done()
		<-start
		for i := 1; i < count; i++ {
			baseReport := outcomeTestReport(basePlan, fmt.Sprintf("base-%03d", i), []int{0, 1, 2}, []uint64{100, 0})
			candidateReport := outcomeTestReport(candidatePlan, fmt.Sprintf("candidate-%03d", i), []int{2, 0, 1}, []uint64{80, 0})
			if _, err := journal.ObserveAndPersist(baseReport, candidateReport, now.Add(time.Duration(i)*time.Second), JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: count + 1}, repository); err != nil {
				errs <- fmt.Errorf("append %d: %w", i, err)
				break
			}
		}
		close(writerDone)
	}()
	go func() {
		defer workers.Done()
		<-start
		for {
			select {
			case <-writerDone:
				return
			default:
				if _, err := repository.Compact(9); err != nil {
					errs <- fmt.Errorf("compact: %w", err)
					return
				}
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
				if _, err := repository.Snapshot(workloadID); err != nil {
					errs <- fmt.Errorf("snapshot: %w", err)
					return
				}
			}
		}
	}()
	close(start)
	workers.Wait()
	close(errs)
	for err := range errs { t.Error(err) }

	// The compactor is allowed to stop as soon as the writer finishes, so
	// the final append may legitimately occur after its last compaction pass.
	// Apply one quiescent compaction before asserting the hard retention bound.
	if _, err := repository.Compact(9); err != nil {
		t.Fatalf("final compact: %v", err)
	}
	history, err := repository.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) == 0 || len(history) > 9 { t.Fatalf("final retained count=%d, want 1..9", len(history)) }
	if history[len(history)-1].Sequence != count { t.Fatalf("latest sequence=%d, want %d", history[len(history)-1].Sequence, count) }
	for i := 1; i < len(history); i++ {
		if history[i].Sequence != history[i-1].Sequence+1 {
			t.Fatalf("retained history is not a continuous suffix: %+v", history)
		}
	}
}
