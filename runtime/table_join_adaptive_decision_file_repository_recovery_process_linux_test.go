//go:build linux

package runtime

import (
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
