//go:build linux

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const joinAdaptiveDecisionCrashRecoverySyncEnvV1 = "GO_M_JOIN_ADAPTIVE_CRASH_RECOVERY_SYNC_V1"

func TestJoinAdaptiveDecisionRepositoryCrashBeforeRecoverySyncHelper(t *testing.T) {
	if os.Getenv(joinAdaptiveDecisionCrashRecoverySyncEnvV1) == "" {
		return
	}
	path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
	if path == "" {
		os.Exit(121)
	}
	repository := &FileJoinAdaptiveDecisionRepository{
		path: path,
		recoverySyncFile: func(*os.File) error {
			// Recovery has already truncated the torn tail at this point.
			// Exit before the recovery path can sync the file or release its gate.
			os.Exit(0)
			return nil
		},
	}
	if _, err := repository.RecoverInterruptedAppend(); err != nil {
		os.Exit(123)
	}
	os.Exit(124)
}

func TestFileJoinAdaptiveDecisionRepositoryRecoveryIsIdempotentAfterProcessExitBeforeSync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-crash-before-sync.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	prefix := append(append([]byte(nil), encoded...), '\n')
	interrupted := append(append([]byte(nil), prefix...), []byte("{\"unfinished\":")...)
	if err := os.WriteFile(path, interrupted, 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryCrashBeforeRecoverySyncHelper$")
	cmd.Env = append(os.Environ(),
		joinAdaptiveDecisionCrashRecoverySyncEnvV1+"=1",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("recovery-crash subprocess failed: %v: %s", err, output)
	}

	afterCrash, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCrash) != string(prefix) {
		t.Fatalf("journal after recovery process exit=%q, want truncated validated prefix %q", afterCrash, prefix)
	}

	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if repaired {
		t.Fatal("second recovery should be a no-op after the first process completed truncation")
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("history after repeated recovery=%+v, want original record", history)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryCompletesValidTailAfterRecoveryProcessDiesBeforeSync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery-crash-after-terminator.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryCrashBeforeRecoverySyncHelper$")
	cmd.Env = append(os.Environ(),
		joinAdaptiveDecisionCrashRecoverySyncEnvV1+"=1",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("recovery-crash subprocess failed: %v: %s", err, output)
	}

	afterCrash, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := append(append([]byte(nil), encoded...), '\n')
	if string(afterCrash) != string(want) {
		t.Fatalf("journal after recovery process exit=%q, want completed valid record %q", afterCrash, want)
	}

	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("retry recovery after process exit: %v", err)
	}
	if repaired {
		t.Fatal("retry should only complete durability barriers, not structurally repair again")
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("history after recovery retry=%+v, want the completed record", history)
	}
}
