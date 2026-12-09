//go:build linux

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	joinAdaptiveDecisionProcessCompactAppendModeEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_COMPACT_APPEND_MODE_V1"
	joinAdaptiveDecisionProcessCompactAppendBatchEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_COMPACT_APPEND_BATCH_V1"
)

func TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper(t *testing.T) {
	mode := os.Getenv(joinAdaptiveDecisionProcessCompactAppendModeEnvV1)
	if mode == "" {
		return
	}
	path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
	if path == "" {
		os.Exit(111)
	}
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		os.Exit(112)
	}
	switch mode {
	case "compact":
		if _, err := repository.Compact(2); err != nil {
			os.Exit(113)
		}
	case "append-batch":
		var records []JoinAdaptiveDecisionRecord
		if err := json.Unmarshal([]byte(os.Getenv(joinAdaptiveDecisionProcessCompactAppendBatchEnvV1)), &records); err != nil {
			os.Exit(114)
		}
		if err := repository.AppendBatch(records); err != nil {
			os.Exit(115)
		}
	default:
		os.Exit(116)
	}
	os.Exit(0)
}

func TestFileJoinAdaptiveDecisionRepositorySerializesIndependentProcessCompactAndAppendBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-compact-append.jsonl")
	records := makeAppendCloneFixture(t, "process-compact-append", 4)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	batch, err := json.Marshal(records[1:])
	if err != nil {
		t.Fatal(err)
	}

	commands := []*exec.Cmd{
		exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$"),
		exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$"),
	}
	commands[0].Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=compact",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	commands[1].Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=append-batch",
		joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(batch),
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	for i, command := range commands {
		if err := command.Start(); err != nil {
			t.Fatalf("start process %d: %v", i, err)
		}
	}
	for i, command := range commands {
		if err := command.Wait(); err != nil {
			t.Fatalf("concurrent process %d failed: %v", i, err)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after process compaction and batch append: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 && len(history) != len(records) {
		t.Fatalf("history length=%d, want either 2 (compaction after append) or %d (append after compaction)", len(history), len(records))
	}
	start := len(records) - len(history)
	for i, record := range history {
		if record != records[start+i] {
			t.Fatalf("history[%d]=%+v, want ordered suffix record %+v", i, record, records[start+i])
		}
	}
}
