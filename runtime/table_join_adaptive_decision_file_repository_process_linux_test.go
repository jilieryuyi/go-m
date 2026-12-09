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

const joinAdaptiveDecisionProcessAppendEnvV1 = "GO_M_JOIN_ADAPTIVE_PROCESS_APPEND_V1"

func TestJoinAdaptiveDecisionRepositoryProcessAppendHelper(t *testing.T) {
	raw := os.Getenv(joinAdaptiveDecisionProcessAppendEnvV1)
	if raw == "" { return }
	path := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1")
	if path == "" { os.Exit(91) }
	var record JoinAdaptiveDecisionRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil { os.Exit(92) }
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { os.Exit(93) }
	if err := repository.Append(record); err != nil { os.Exit(94) }
	os.Exit(0)
}

func TestFileJoinAdaptiveDecisionRepositorySerializesIndependentProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-shared.jsonl")
	now := time.Date(2026, 12, 10, 23, 58, 0, 0, time.UTC)
	makeRecord := func(baseID, candidateID string) JoinAdaptiveDecisionRecord {
		journal := &JoinAdaptiveDecisionJournal{}
		base := outcomeTestReport(baseID, baseID+"-exec", []int{0, 1, 2}, []uint64{100, 0})
		candidate := outcomeTestReport(candidateID, candidateID+"-exec", []int{2, 0, 1}, []uint64{80, 0})
		record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
		if err != nil { t.Fatal(err) }
		return record
	}
	records := []JoinAdaptiveDecisionRecord{
		makeRecord("process-workload-a", "process-candidate-a"),
		makeRecord("process-workload-b", "process-candidate-b"),
	}
	commands := make([]*exec.Cmd, 0, len(records))
	for _, record := range records {
		raw, err := json.Marshal(record)
		if err != nil { t.Fatal(err) }
		cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessAppendHelper$")
		cmd.Env = append(os.Environ(),
			joinAdaptiveDecisionProcessAppendEnvV1+"="+string(raw),
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		if err := cmd.Start(); err != nil { t.Fatal(err) }
		commands = append(commands, cmd)
	}
	for i, cmd := range commands {
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("writer process %d failed: %v; output=%s", i, err, output)
		}
	}

	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	for _, record := range records {
		history, err := repository.Snapshot(record.WorkloadID)
		if err != nil { t.Fatal(err) }
		if len(history) != 1 || history[0] != record {
			t.Fatalf("process append lost or changed workload %q: %+v", record.WorkloadID, history)
		}
	}
}
