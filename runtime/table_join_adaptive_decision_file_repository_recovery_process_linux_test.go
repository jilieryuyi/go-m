//go:build linux

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const joinAdaptiveDecisionProcessRecoverEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_RECOVER_V1"

func TestJoinAdaptiveDecisionRepositoryProcessRecoverHelper(t *testing.T) {
	if os.Getenv(joinAdaptiveDecisionProcessRecoverEnvV1) == "" {
		return
	}
	path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
	if path == "" {
		os.Exit(101)
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	if _, err := repository.RecoverInterruptedAppend(); err != nil {
		os.Exit(102)
	}
	os.Exit(0)
}

func TestFileJoinAdaptiveDecisionRepositorySerializesIndependentProcessRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-recovery.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	prefix := append(append([]byte(nil), encoded...), '\n')
	interrupted := append(append([]byte(nil), prefix...), []byte("{\"interrupted\":")...)
	if err := os.WriteFile(path, interrupted, 0600); err != nil {
		t.Fatal(err)
	}

	const processCount = 2
	commands := make([]*exec.Cmd, 0, processCount)
	for i := 0; i < processCount; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessRecoverHelper$")
		cmd.Env = append(os.Environ(),
			joinAdaptiveDecisionProcessRecoverEnvV1+"=1",
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		commands = append(commands, cmd)
	}
	for i, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("recovery process %d failed: %v", i, err)
		}
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(prefix) {
		t.Fatalf("recovered journal=%q, want validated prefix %q", got, prefix)
	}
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("recovered history=%+v, want original record", history)
	}
}



const (
	joinAdaptiveDecisionProcessRecoverFailEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_RECOVER_FAIL_V1"
	joinAdaptiveDecisionProcessAppendFailEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_APPEND_FAIL_V1"
)

func TestJoinAdaptiveDecisionRepositoryProcessFailClosedHelper(t *testing.T) {
	if os.Getenv(joinAdaptiveDecisionProcessRecoverFailEnvV1) != "" {
		path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
		repository := &FileJoinAdaptiveDecisionRepository{
			path: path,
			recoveryTruncate: func(*os.File, int64) error {
				return os.ErrPermission
			},
		}
		if _, err := repository.RecoverInterruptedAppend(); err == nil {
			os.Exit(103)
		}
		os.Exit(0)
	}
	if raw := os.Getenv(joinAdaptiveDecisionProcessAppendFailEnvV1); raw != "" {
		path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
		var record JoinAdaptiveDecisionRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			os.Exit(104)
		}
		repository := &FileJoinAdaptiveDecisionRepository{path: path}
		if err := repository.Append(record); err == nil {
			os.Exit(105)
		}
		os.Exit(0)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryFailsClosedAcrossProcessesAfterRecoveryFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-recovery-fail-closed.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	interrupted := append(append(append([]byte(nil), encoded...), '\n'), []byte("{\"interrupted\":")...)
	if err := os.WriteFile(path, interrupted, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	recovery := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessFailClosedHelper$")
	recovery.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessRecoverFailEnvV1+"=1",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := recovery.CombinedOutput(); err != nil {
		t.Fatalf("recovery process should report the injected rollback failure without crashing: %v; output=%s", err, output)
	}

	next := record
	next.Sequence++
	next.ExecutionID = record.ExecutionID + "-after-recovery-failure"
	raw, err := json.Marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	appender := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessFailClosedHelper$")
	appender.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessAppendFailEnvV1+"="+string(raw),
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := appender.CombinedOutput(); err != nil {
		t.Fatalf("append process should reject the unrepaired journal: %v; output=%s", err, output)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("cross-process fail-closed path modified journal: before=%q after=%q", before, after)
	}
	if _, err := NewFileJoinAdaptiveDecisionRepository(path); err == nil {
		t.Fatal("repository reopened a journal with an unrepaired interrupted tail")
	}
}
