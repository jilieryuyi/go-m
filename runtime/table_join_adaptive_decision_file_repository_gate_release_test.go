package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryPropagatesGateReleaseErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gate-release.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	releaseFailure := errors.New("injected lifecycle gate release failure")
	releaseCalls := 0
	repository.acquireGate = func(string) (func() error, error) {
		return func() error {
			releaseCalls++
			return releaseFailure
		}, nil
	}

	now := time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2}
	var workloadID string
	for i := 1; i <= 2; i++ {
		base := outcomeTestReport("base", "base-"+string(rune('0'+i)), []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("candidate", "candidate-"+string(rune('0'+i)), []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.Observe(base, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil {
			t.Fatal(err)
		}
		if workloadID == "" {
			workloadID, err = joinExecutionWorkloadFingerprint(base)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := repository.Append(record); !errors.Is(err, releaseFailure) {
			t.Fatalf("Append error = %v, want lifecycle release failure", err)
		}
	}

	history, snapshotErr := repository.Snapshot(workloadID)
	if !errors.Is(snapshotErr, releaseFailure) {
		t.Fatalf("Snapshot error = %v, want lifecycle release failure", snapshotErr)
	}
	if len(history) != 2 {
		t.Fatalf("Snapshot returned %d records with release error, want 2", len(history))
	}

	dropped, compactErr := repository.Compact(1)
	if !errors.Is(compactErr, releaseFailure) {
		t.Fatalf("Compact error = %v, want lifecycle release failure", compactErr)
	}
	if dropped != 1 {
		t.Fatalf("Compact dropped %d records, want 1", dropped)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got == "" {
		t.Fatal("successful append/compaction mutations disappeared after release errors")
	}
	if releaseCalls != 5 {
		t.Fatalf("gate release called %d times, want 5", releaseCalls)
	}
}
