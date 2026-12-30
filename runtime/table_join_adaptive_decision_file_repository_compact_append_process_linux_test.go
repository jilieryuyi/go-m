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
	case "compact-crash-after-rename":
		ready := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1")
		repository.compactionHooks.afterRename = func() error {
			if ready == "" || os.WriteFile(ready, []byte("renamed"), 0600) != nil {
				os.Exit(132)
			}
			// Hold the lifecycle gate after atomic rename but before the
			// directory Sync. The parent kills this process to model a crash.
			select {}
		}
		if _, err := repository.Compact(2); err != nil {
			os.Exit(133)
		}
	case "append-batch":
		var records []JoinAdaptiveDecisionRecord
		if err := json.Unmarshal([]byte(os.Getenv(joinAdaptiveDecisionProcessCompactAppendBatchEnvV1)), &records); err != nil {
			os.Exit(114)
		}
		if err := repository.AppendBatch(records); err != nil {
			os.Exit(115)
		}
	case "partial-append":
		var records []JoinAdaptiveDecisionRecord
		if err := json.Unmarshal([]byte(os.Getenv(joinAdaptiveDecisionProcessCompactAppendBatchEnvV1)), &records); err != nil || len(records) != 1 {
			os.Exit(118)
		}
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(filepath.Dir(path))
		if err != nil {
			os.Exit(119)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			_ = release()
			os.Exit(120)
		}
		encoded, err := json.Marshal(records[0])
		if err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(121)
		}
		// Persist an intentionally incomplete record while holding the same
		// lifecycle gate used by production appenders, then remain alive so
		// the parent can terminate this process without running cleanup.
		partial := encoded[:len(encoded)/2]
		if _, err := file.Write(partial); err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(122)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(123)
		}
		ready := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1")
		if ready == "" || os.WriteFile(ready, []byte("ready"), 0600) != nil {
			_ = file.Close()
			_ = release()
			os.Exit(124)
		}
		select {}
	case "durable-before-publish":
		var records []JoinAdaptiveDecisionRecord
		if err := json.Unmarshal([]byte(os.Getenv(joinAdaptiveDecisionProcessCompactAppendBatchEnvV1)), &records); err != nil || len(records) != 1 {
			os.Exit(125)
		}
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(filepath.Dir(path))
		if err != nil {
			os.Exit(126)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			_ = release()
			os.Exit(127)
		}
		encoded, err := json.Marshal(records[0])
		if err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(128)
		}
		encoded = append(encoded, '\n')
		if _, err := file.Write(encoded); err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(129)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			_ = release()
			os.Exit(130)
		}
		ready := os.Getenv("GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1")
		if ready == "" || os.WriteFile(ready, []byte("ready"), 0600) != nil {
			_ = file.Close()
			_ = release()
			os.Exit(131)
		}
		select {}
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

	// The earlier batch has no sequence gap and must always commit. If the
	// later batch wins the gate, it must be rejected for the missing prefix;
	// retry it only after the earlier batch is confirmed durable.
	if errs[0] != nil {
		t.Fatalf("earlier contiguous batch unexpectedly failed: %v", errs[0])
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


func TestFileJoinAdaptiveDecisionRepositoryRecoversAfterProcessDiesMidAppend(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-mid-append.jsonl")
	records := makeAppendCloneFixture(t, "process-mid-append", 3)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal([]JoinAdaptiveDecisionRecord{records[1]})
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "partial-append.ready")
	command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
	command.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=partial-append",
		joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(payload),
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		"GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1="+ready,
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start partial append process: %v", err)
	}
	waitForWALJournalPathV1(t, ready, 5*time.Second)
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("kill process during partial append: %v", err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("partially appending process unexpectedly exited successfully")
	}

	recovery := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := recovery.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("recover interrupted process append: %v", err)
	}
	if !repaired {
		t.Fatal("recovery reported no repair for unterminated partial record")
	}
	if err := recovery.AppendBatch(records[1:]); err != nil {
		t.Fatalf("append expected records after recovery: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after process-death recovery: %v", err)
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


func TestFileJoinAdaptiveDecisionRepositoryKeepsSyncedRecordAfterWriterDiesBeforePublish(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-durable-before-publish.jsonl")
	records := makeAppendCloneFixture(t, "process-durable-before-publish", 3)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal([]JoinAdaptiveDecisionRecord{records[1]})
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "durable-before-publish.ready")
	command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
	command.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=durable-before-publish",
		joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(payload),
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		"GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1="+ready,
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start durable append process: %v", err)
	}
	waitForWALJournalPathV1(t, ready, 5*time.Second)
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("kill process after journal sync: %v", err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("killed durable append process unexpectedly exited successfully")
	}

	recovery := &FileJoinAdaptiveDecisionRepository{path: path}
	for attempt := 1; attempt <= 2; attempt++ {
		repaired, err := recovery.RecoverInterruptedAppend()
		if err != nil {
			t.Fatalf("recovery attempt %d: %v", attempt, err)
		}
		if repaired {
			t.Fatalf("recovery attempt %d unexpectedly modified a newline-terminated journal", attempt)
		}
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after durable append process death: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != records[0] || history[1] != records[1] {
		t.Fatalf("durable prefix after recovery=%+v, want first two records %+v", history, records[:2])
	}
	if err := reopened.Append(records[2]); err != nil {
		t.Fatalf("append after durable-before-publish recovery: %v", err)
	}
	final, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("final reopen: %v", err)
	}
	history, err = final.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(records) {
		t.Fatalf("final history length=%d, want %d", len(history), len(records))
	}
	for i, record := range records {
		if history[i] != record {
			t.Fatalf("final history[%d]=%+v, want %+v", i, history[i], record)
		}
	}
}


func TestFileJoinAdaptiveDecisionRepositoryCrossProcessRecoveryAppendCompactLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "process-recovery-append-compact.jsonl")
	records := makeAppendCloneFixture(t, "process-recovery-append-compact", 5)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[0]); err != nil {
		t.Fatal(err)
	}
	if err := seed.Append(records[1]); err != nil {
		t.Fatal(err)
	}
	prefix := append(append(append([]byte(nil), mustMarshalJoinAdaptiveDecisionRecord(t, records[0])...), '\n'), mustMarshalJoinAdaptiveDecisionRecord(t, records[1])...)
	prefix = append(prefix, '\n')
	interrupted := append(append([]byte(nil), prefix...), []byte("{\"interrupted\":")...)
	if err := os.WriteFile(path, interrupted, 0600); err != nil {
		t.Fatal(err)
	}

	run := func(mode string, payload []byte) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
		cmd.Env = append(os.Environ(),
			joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"="+mode,
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		if payload != nil {
			cmd.Env = append(cmd.Env, joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(payload))
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("process mode %q failed: %v; output=%s", mode, err, output)
		}
	}

	// Recovery, append, and compaction each run in a separate process. The
	// only state transferred between them is the on-disk JSONL journal.
	run("recover", nil)
	batch, err := json.Marshal(records[2:])
	if err != nil {
		t.Fatal(err)
	}
	run("append-batch", batch)
	run("compact", nil)

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after cross-process lifecycle: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != records[3] || history[1] != records[4] {
		t.Fatalf("cross-process compacted history=%+v, want final sequence suffix [%d,%d]", history, records[3].Sequence, records[4].Sequence)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 2 {
		t.Fatalf("compacted journal has %d lines, want 2", got)
	}
}

func mustMarshalJoinAdaptiveDecisionRecord(t *testing.T, record JoinAdaptiveDecisionRecord) []byte {
	t.Helper()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}


func TestFileJoinAdaptiveDecisionRepositoryRecoversAfterProcessDeathImmediatelyAfterCompactRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "process-compact-rename-crash.jsonl")
	records := makeAppendCloneFixture(t, "process-compact-rename-crash", 5)
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records[:4] {
		if err := seed.Append(record); err != nil {
			t.Fatal(err)
		}
	}

	ready := filepath.Join(dir, "compact-renamed.ready")
	command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
	command.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=compact-crash-after-rename",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		"GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1="+ready,
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start compaction process: %v", err)
	}
	waitForWALJournalPathV1(t, ready, 5*time.Second)
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("kill process after atomic rename: %v", err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("killed post-rename compaction process unexpectedly exited successfully")
	}

	// A fresh process-equivalent repository must load the atomically replaced
	// journal even though the prior process never reached directory Sync.
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after post-rename process death: %v", err)
	}
	history, err := reopened.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != records[2] || history[1] != records[3] {
		t.Fatalf("history after post-rename process death=%+v, want retained suffix [%d,%d]", history, records[2].Sequence, records[3].Sequence)
	}
	// Continue mutating after restart, compact a second time, then reopen once
	// more to verify that the retained sequence boundary remains appendable.
	if err := reopened.Append(records[4]); err != nil {
		t.Fatalf("append after post-rename restart: %v", err)
	}
	if dropped, err := reopened.Compact(2); err != nil || dropped != 1 {
		t.Fatalf("second compact dropped=%d err=%v, want one dropped record", dropped, err)
	}
	final, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("final reopen after second compact: %v", err)
	}
	history, err = final.Snapshot(records[0].WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0] != records[3] || history[1] != records[4] {
		t.Fatalf("final history=%+v, want suffix [%d,%d]", history, records[3].Sequence, records[4].Sequence)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 2 {
		t.Fatalf("journal after post-rename process death has %d lines, want 2", got)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryCompactsMultipleWorkloadsIndependentlyAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-workload-compaction.jsonl")
	alpha := makeAppendCloneFixture(t, "alpha-multi-workload", 4)
	beta := makeAppendCloneFixture(t, "beta-multi-workload", 4)
	if alpha[0].WorkloadID == beta[0].WorkloadID {
		t.Fatal("fixture workloads must have distinct workload IDs")
	}
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	// Interleave writes so the journal's physical order differs from the
	// per-workload order used by the compaction policy.
	for i := range alpha {
		if err := repository.Append(alpha[i]); err != nil {
			t.Fatalf("append alpha[%d]: %v", i, err)
		}
		if err := repository.Append(beta[i]); err != nil {
			t.Fatalf("append beta[%d]: %v", i, err)
		}
	}

	dropped, err := repository.Compact(2)
	if err != nil {
		t.Fatalf("compact interleaved workloads: %v", err)
	}
	if dropped != 4 {
		t.Fatalf("dropped=%d, want 4 (two old records per workload)", dropped)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen compacted multi-workload journal: %v", err)
	}
	for _, tc := range []struct {
		name string
		all  []JoinAdaptiveDecisionRecord
	}{
		{name: "alpha", all: alpha},
		{name: "beta", all: beta},
	} {
		history, err := reopened.Snapshot(tc.all[0].WorkloadID)
		if err != nil {
			t.Fatalf("snapshot %s: %v", tc.name, err)
		}
		if len(history) != 2 || history[0] != tc.all[2] || history[1] != tc.all[3] {
			t.Fatalf("%s history=%+v, want its own suffix [%d,%d]", tc.name, history, tc.all[2].Sequence, tc.all[3].Sequence)
		}
	}

	// Each workload must continue from its own retained sequence checkpoint.
	alphaNext := alpha[3]
	alphaNext.Sequence++
	alphaNext.ObservedAt = alphaNext.ObservedAt.Add(time.Minute)
	alphaNext.CandidateExecutionID += "-after-restart"
	alphaNext.Comparison.CandidateExecutionID = alphaNext.CandidateExecutionID
	alphaNext.Comparison.BaselineExecutionID = alphaNext.IncumbentExecutionID
	betaNext := beta[3]
	betaNext.Sequence++
	betaNext.ObservedAt = betaNext.ObservedAt.Add(time.Minute)
	betaNext.CandidateExecutionID += "-after-restart"
	betaNext.Comparison.CandidateExecutionID = betaNext.CandidateExecutionID
	betaNext.Comparison.BaselineExecutionID = betaNext.IncumbentExecutionID
	if err := reopened.AppendBatch([]JoinAdaptiveDecisionRecord{alphaNext, betaNext}); err != nil {
		t.Fatalf("append next checkpoint for both workloads: %v", err)
	}
	if dropped, err := reopened.Compact(1); err != nil || dropped != 2 {
		t.Fatalf("second compact dropped=%d err=%v, want one old record per workload", dropped, err)
	}

	final, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("final reopen: %v", err)
	}
	for _, tc := range []struct {
		name string
		last JoinAdaptiveDecisionRecord
	}{
		{name: "alpha", last: alphaNext},
		{name: "beta", last: betaNext},
	} {
		history, err := final.Snapshot(tc.last.WorkloadID)
		if err != nil {
			t.Fatalf("final snapshot %s: %v", tc.name, err)
		}
		if len(history) != 1 || history[0] != tc.last {
			t.Fatalf("final %s history=%+v, want only sequence %d", tc.name, history, tc.last.Sequence)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 2 {
		t.Fatalf("final journal lines=%d, want 2 (one checkpoint per workload)", got)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryCrossProcessMultiWorkloadAppendCompactRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cross-process-multi-workload.jsonl")
	alpha := makeAppendCloneFixture(t, "alpha-process-workload", 3)
	beta := makeAppendCloneFixture(t, "beta-process-workload", 3)
	if alpha[0].WorkloadID == beta[0].WorkloadID {
		t.Fatal("process fixtures must have distinct workload IDs")
	}
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []JoinAdaptiveDecisionRecord{alpha[0], beta[0]} {
		if err := seed.Append(record); err != nil {
			t.Fatalf("seed workload checkpoint: %v", err)
		}
	}

	runProcess := func(mode string, payload []JoinAdaptiveDecisionRecord) {
		t.Helper()
		command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
		env := append(os.Environ(),
			joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"="+mode,
			"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		)
		if payload != nil {
			encoded, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("marshal %s payload: %v", mode, err)
			}
			env = append(env, joinAdaptiveDecisionProcessCompactAppendBatchEnvV1+"="+string(encoded))
		}
		command.Env = env
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%s child process failed: %v; output=%s", mode, err, output)
		}
	}

	// Append the remaining records in one child process, deliberately
	// interleaving two independent workload sequence streams.
	runProcess("append-batch", []JoinAdaptiveDecisionRecord{
		alpha[1], beta[1], alpha[2], beta[2],
	})
	runProcess("compact", nil)
	runProcess("recover", nil)

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after child append/compact/recovery: %v", err)
	}
	for _, tc := range []struct {
		name    string
		records []JoinAdaptiveDecisionRecord
	}{
		{name: "alpha", records: alpha},
		{name: "beta", records: beta},
	} {
		history, err := reopened.Snapshot(tc.records[0].WorkloadID)
		if err != nil {
			t.Fatalf("snapshot %s: %v", tc.name, err)
		}
		if len(history) != 2 || history[0] != tc.records[1] || history[1] != tc.records[2] {
			t.Fatalf("%s history after cross-process lifecycle=%+v, want own suffix [%d,%d]",
				tc.name, history, tc.records[1].Sequence, tc.records[2].Sequence)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 4 {
		t.Fatalf("cross-process compacted journal lines=%d, want 4 (two records per workload)", got)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryMultiWorkloadRecoversAndContinuesAfterProcessDeathPostRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "multi-workload-post-rename-crash.jsonl")
	alpha := makeAppendCloneFixture(t, "alpha-post-rename-crash", 4)
	beta := makeAppendCloneFixture(t, "beta-post-rename-crash", 4)
	if alpha[0].WorkloadID == beta[0].WorkloadID {
		t.Fatal("crash fixtures must have distinct workload IDs")
	}

	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		for _, record := range []JoinAdaptiveDecisionRecord{alpha[i], beta[i]} {
			if err := seed.Append(record); err != nil {
				t.Fatalf("seed interleaved workload record: %v", err)
			}
		}
	}

	ready := filepath.Join(dir, "multi-workload-compact-renamed.ready")
	command := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
	command.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=compact-crash-after-rename",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
		"GO_M_JOIN_ADAPTIVE_PROCESS_READY_V1="+ready,
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start multi-workload compaction process: %v", err)
	}
	waitForWALJournalPathV1(t, ready, 5*time.Second)
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("kill compaction process after rename: %v", err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("post-rename compaction process unexpectedly exited successfully")
	}

	recovered, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen multi-workload journal after process death: %v", err)
	}
	for _, tc := range []struct {
		name string
		all  []JoinAdaptiveDecisionRecord
	}{
		{name: "alpha", all: alpha},
		{name: "beta", all: beta},
	} {
		history, err := recovered.Snapshot(tc.all[0].WorkloadID)
		if err != nil {
			t.Fatalf("recovered snapshot %s: %v", tc.name, err)
		}
		if len(history) != 2 || history[0] != tc.all[1] || history[1] != tc.all[2] {
			t.Fatalf("recovered %s history=%+v, want own suffix [%d,%d]",
				tc.name, history, tc.all[1].Sequence, tc.all[2].Sequence)
		}
	}

	alphaNext := alpha[3]
	alphaNext.ObservedAt = alphaNext.ObservedAt.Add(time.Minute)
	alphaNext.CandidateExecutionID += "-resumed"
	alphaNext.Comparison.CandidateExecutionID = alphaNext.CandidateExecutionID
	alphaNext.Comparison.BaselineExecutionID = alphaNext.IncumbentExecutionID
	betaNext := beta[3]
	betaNext.ObservedAt = betaNext.ObservedAt.Add(time.Minute)
	betaNext.CandidateExecutionID += "-resumed"
	betaNext.Comparison.CandidateExecutionID = betaNext.CandidateExecutionID
	betaNext.Comparison.BaselineExecutionID = betaNext.IncumbentExecutionID
	if err := recovered.AppendBatch([]JoinAdaptiveDecisionRecord{alphaNext, betaNext}); err != nil {
		t.Fatalf("append both workload continuations after recovery: %v", err)
	}
	if dropped, err := recovered.Compact(1); err != nil || dropped != 2 {
		t.Fatalf("post-recovery compact dropped=%d err=%v, want 2", dropped, err)
	}

	final, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("final reopen after resumed multi-workload compaction: %v", err)
	}
	for _, tc := range []struct {
		name string
		last JoinAdaptiveDecisionRecord
	}{
		{name: "alpha", last: alphaNext},
		{name: "beta", last: betaNext},
	} {
		history, err := final.Snapshot(tc.last.WorkloadID)
		if err != nil {
			t.Fatalf("final snapshot %s: %v", tc.name, err)
		}
		if len(history) != 1 || history[0] != tc.last {
			t.Fatalf("final %s history=%+v, want resumed checkpoint sequence %d",
				tc.name, history, tc.last.Sequence)
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 2 {
		t.Fatalf("final multi-workload journal lines=%d, want 2", got)
	}
}
