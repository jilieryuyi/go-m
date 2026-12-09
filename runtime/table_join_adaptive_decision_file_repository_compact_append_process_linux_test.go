//go:build linux

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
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
	if mode == "recover" {
		repository := &FileJoinAdaptiveDecisionRepository{path: path}
		if _, err := repository.RecoverInterruptedAppend(); err != nil {
			os.Exit(117)
		}
		os.Exit(0)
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


func TestFileJoinAdaptiveDecisionRepositorySerializesIndependentProcessBatchWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-batch-writers.jsonl")
	records := makeAppendCloneFixture(t, "process-batch-writers", 8)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	earlierBatch, err := json.Marshal(records[1:4])
	if err != nil {
		t.Fatal(err)
	}
	laterBatch, err := json.Marshal(records[4:])
	if err != nil {
		t.Fatal(err)
	}
	startProcess := func(batch []byte) *exec.Cmd {
		command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
		command.Env = append(os.Environ(),
			joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=append-batch",
			joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(batch),
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		return command
	}
	earlier := startProcess(earlierBatch)
	later := startProcess(laterBatch)
	if err := earlier.Start(); err != nil {
		t.Fatalf("start earlier batch process: %v", err)
	}
	if err := later.Start(); err != nil {
		_ = earlier.Wait()
		t.Fatalf("start later batch process: %v", err)
	}
	earlierErr := earlier.Wait()
	laterErr := later.Wait()
	if earlierErr != nil {
		t.Fatalf("earlier sequence batch process failed: %v", earlierErr)
	}
	if laterErr != nil {
		// If the later batch acquired the lifecycle gate first, validation
		// correctly rejects its sequence gap. Retry only after its predecessor
		// is confirmed durable.
		retry, err := NewFileJoinAdaptiveDecisionRepository(path)
		if err != nil {
			t.Fatalf("open repository before later-batch retry: %v", err)
		}
		if err := retry.AppendBatch(records[4:]); err != nil {
			t.Fatalf("retry later batch after predecessor commit: %v", err)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after concurrent process batches: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != len(records) {
		t.Fatalf("journal has %d JSONL records, want %d", got, len(records))
	}
}


func TestFileJoinAdaptiveDecisionRepositorySerializesIndependentProcessRecoveryAndAppendBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-recovery-append.jsonl")
	records := makeAppendCloneFixture(t, "process-recovery-append", 3)
	first, err := json.Marshal(records[0])
	if err != nil {
		t.Fatal(err)
	}
	prefix := append(first, '\n')
	interrupted := append(append([]byte(nil), prefix...), []byte("{\"interrupted\":")...)
	if err := os.WriteFile(path, interrupted, 0600); err != nil {
		t.Fatal(err)
	}
	batch, err := json.Marshal(records[1:])
	if err != nil {
		t.Fatal(err)
	}
	startProcess := func(mode string, payload []byte) *exec.Cmd {
		command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
		command.Env = append(os.Environ(),
			joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"="+mode,
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		if payload != nil {
			command.Env = append(command.Env, joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(payload))
		}
		return command
	}
	recovery := startProcess("recover", nil)
	appender := startProcess("append-batch", batch)
	if err := recovery.Start(); err != nil {
		t.Fatalf("start recovery process: %v", err)
	}
	if err := appender.Start(); err != nil {
		_ = recovery.Wait()
		t.Fatalf("start append process: %v", err)
	}
	recoveryErr := recovery.Wait()
	appendErr := appender.Wait()
	if recoveryErr != nil {
		t.Fatalf("recovery process failed: %v", recoveryErr)
	}
	if appendErr != nil {
		exitErr, ok := appendErr.(*exec.ExitError)
		if !ok || (exitErr.ExitCode() != 112 && exitErr.ExitCode() != 115) {
			t.Fatalf("append process failed unexpectedly: %v", appendErr)
		}
		// The appender may acquire the gate before recovery and correctly
		// reject the unterminated tail. Retry after recovery has committed.
		retry := startProcess("append-batch", batch)
		output, err := retry.CombinedOutput()
		if err != nil {
			t.Fatalf("append retry after recovery failed: %v; output=%s", err, output)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after process recovery and append: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != len(records) {
		t.Fatalf("journal has %d JSONL records, want %d", got, len(records))
	}
}


func TestFileJoinAdaptiveDecisionRepositoryAppendBatchRecoversAfterGateHolderProcessDeath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-gate-crash.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "process-gate-crash", 4)

	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)

	// The helper owns the persistent lifecycle-gate inode and is blocked while
	// holding flock. Killing it bypasses its release closure and all defers.
	if err := holder.Process.Kill(); err != nil {
		t.Fatalf("kill lifecycle gate holder: %v", err)
	}
	if err := holder.Wait(); err == nil {
		t.Fatal("killed lifecycle gate holder unexpectedly exited successfully")
	}

	if err := repository.AppendBatch(records); err != nil {
		t.Fatalf("append batch after gate holder death: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after append following gate holder death: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryStaleBatchAppendAfterGateHolderProcessDeath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-gate-crash-stale.jsonl")
	observer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	records := makeAppendCloneFixture(t, "process-gate-crash-stale", 5)

	// Commit the first record after the observer has opened the repository.
	// The observer must refresh its journal view before validating the batch.
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Append(records[0]); err != nil {
		t.Fatal(err)
	}

	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)
	if err := holder.Process.Kill(); err != nil {
		t.Fatalf("kill lifecycle gate holder: %v", err)
	}
	if err := holder.Wait(); err == nil {
		t.Fatal("killed lifecycle gate holder unexpectedly exited successfully")
	}

	if err := observer.AppendBatch(records[1:]); err != nil {
		t.Fatalf("stale observer append batch after gate holder death: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after stale batch append: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != len(records) {
		t.Fatalf("journal has %d JSONL records, want %d", got, len(records))
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentStaleBatchesAfterGateHolderProcessDeath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-gate-crash-concurrent-stale.jsonl")
	records := makeAppendCloneFixture(t, "process-gate-crash-concurrent-stale", 5)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}

	// Both writers retain snapshots from before either batch is committed.
	earlier, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	later, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)
	if err := holder.Process.Kill(); err != nil {
		t.Fatalf("kill lifecycle gate holder: %v", err)
	}
	if err := holder.Wait(); err == nil {
		t.Fatal("killed lifecycle gate holder unexpectedly exited successfully")
	}

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		errs[0] = earlier.AppendBatch(records[1:3])
	}()
	go func() {
		defer wg.Done()
		<-start
		errs[1] = later.AppendBatch(records[3:])
	}()
	close(start)
	wg.Wait()

	// If the later batch wins the gate, sequence validation must reject its
	// gap. Retry in sequence order after both racing attempts have completed.
	if errs[0] != nil {
		if err := earlier.AppendBatch(records[1:3]); err != nil {
			t.Fatalf("earlier batch failed initially (%v) and on retry: %v", errs[0], err)
		}
	}
	if errs[1] != nil {
		if err := later.AppendBatch(records[3:]); err != nil {
			t.Fatalf("later batch failed initially (%v) and on retry: %v", errs[1], err)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after concurrent stale batches: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != len(records) {
		t.Fatalf("journal has %d JSONL records, want %d", got, len(records))
	}
}
