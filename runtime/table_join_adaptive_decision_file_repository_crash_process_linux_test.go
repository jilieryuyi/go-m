//go:build linux

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const joinAdaptiveDecisionCrashAppendEnvV1 = "GO_M_JOIN_ADAPTIVE_CRASH_APPEND_V1"

func TestJoinAdaptiveDecisionRepositoryCrashDuringAppendHelper(t *testing.T) {
	raw := os.Getenv(joinAdaptiveDecisionCrashAppendEnvV1)
	if raw == "" {
		return
	}
	path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
	if path == "" {
		os.Exit(111)
	}
	// Match the production writer lifecycle: acquire the shared process gate.
	// os.Exit below intentionally skips release; the kernel must release the
	// process-owned lock when the child terminates.
	if _, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(filepath.Dir(path)); err != nil {
		os.Exit(117)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		os.Exit(112)
	}
	var record JoinAdaptiveDecisionRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		os.Exit(113)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		os.Exit(114)
	}
	// Deliberately persist only a prefix, then terminate without closing the
	// descriptor or running application cleanup to model a process crash.
	partial := encoded[:len(encoded)/2]
	if _, err := file.Write(partial); err != nil {
		os.Exit(115)
	}
	if err := file.Sync(); err != nil {
		os.Exit(116)
	}
	os.Exit(0)
}

func TestFileJoinAdaptiveDecisionRepositoryRecoversAfterProcessCrashDuringAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-crash-append.jsonl")
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	observe := func(baseExec, candidateExec string, at time.Time) JoinAdaptiveDecisionRecord {
		base := outcomeTestReport("crash-base-plan", baseExec, []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport("crash-candidate-plan", candidateExec, []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.Observe(base, candidate, at, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 3})
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	first := observe("crash-base-1", "crash-candidate-1", now)
	second := observe("crash-base-2", "crash-candidate-2", now.Add(time.Minute))
	if first.WorkloadID != second.WorkloadID || second.Sequence != first.Sequence+1 {
		t.Fatalf("fixture records do not form one sequence: first=%+v second=%+v", first, second)
	}

	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Append(first); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryCrashDuringAppendHelper$")
	cmd.Env = append(os.Environ(),
		joinAdaptiveDecisionCrashAppendEnvV1+"="+string(raw),
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("crash-writer subprocess failed: %v: %s", err, output)
	}

	beforeRecovery, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeRecovery) == 0 || beforeRecovery[len(beforeRecovery)-1] == '\n' {
		t.Fatalf("crash fixture did not leave an unterminated tail: %q", beforeRecovery)
	}

	recovery := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := recovery.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if !repaired {
		t.Fatal("expected recovery to discard the torn append")
	}
	history, err := recovery.Snapshot(first.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != first {
		t.Fatalf("history after crash recovery=%+v, want only committed first record", history)
	}

	if err := recovery.Append(second); err != nil {
		t.Fatalf("append valid next sequence after recovery: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after recovery and append: %v", err)
	}
	history, err = reopened.Snapshot(first.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != first || history[1] != second {
		t.Fatalf("final history=%+v, want committed sequence [%d,%d]", history, first.Sequence, second.Sequence)
	}
}
