//go:build linux

package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryCompactRetainsEachWorkloadIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-workload.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }

	now := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	workloads := []string{"alpha", "beta"}
	workloadIDs := make(map[string]string, len(workloads))
	for _, workload := range workloads {
		journal := &JoinAdaptiveDecisionJournal{}
		for i := 0; i < 3; i++ {
			base := outcomeTestReport("base-"+workload, fmtDecisionID("base-"+workload, i), []int{0, 1, 2}, []uint64{100, 0})
			candidate := outcomeTestReport("candidate-"+workload, fmtDecisionID("candidate-"+workload, i), []int{2, 0, 1}, []uint64{80, 0})
			record, err := journal.ObserveAndPersist(base, candidate, now.Add(time.Duration(i)*time.Minute), policy, repository)
			if err != nil { t.Fatalf("workload %s append %d: %v", workload, i, err) }
			workloadIDs[workload] = record.WorkloadID
		}
	}

	dropped, err := repository.Compact(1)
	if err != nil { t.Fatal(err) }
	if dropped != 4 { t.Fatalf("dropped=%d, want 4 across two workloads", dropped) }
	for _, workload := range workloads {
		history, err := repository.Snapshot(workloadIDs[workload])
		if err != nil { t.Fatal(err) }
		if len(history) != 1 || history[0].Sequence != 3 {
			t.Fatalf("workload %s retained history = %+v, want only sequence 3", workload, history)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	for _, workload := range workloads {
		journal := &JoinAdaptiveDecisionJournal{}
		if err := journal.RestoreFromRepository(reopened, workloadIDs[workload]); err != nil {
			t.Fatalf("restore workload %s: %v", workload, err)
		}
	}
}

func TestFileJoinAdaptiveDecisionRepositoryCompactNoopPreservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noop.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil { t.Fatal(err) }
	now := time.Date(2026, 12, 10, 23, 45, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("base", "base-noop", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("candidate", "candidate-noop", []int{2, 0, 1}, []uint64{80, 0})
	if _, err := journal.ObserveAndPersist(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2}, repository); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	dropped, err := repository.Compact(10)
	if err != nil { t.Fatal(err) }
	if dropped != 0 { t.Fatalf("no-op compaction dropped %d records", dropped) }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(before) { t.Fatal("no-op compaction rewrote the journal") }
}


func TestFileJoinAdaptiveDecisionRepositoryRecoversMultiWorkloadAfterProcessDiesMidAppend(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "multi-workload-process-mid-append.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 10, 23, 55, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadHistory struct {
		name string
		journal *JoinAdaptiveDecisionJournal
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadHistory{
		{name: "alpha", journal: &JoinAdaptiveDecisionJournal{}},
		{name: "beta", journal: &JoinAdaptiveDecisionJournal{}},
	}
	for wi := range workloads {
		workload := &workloads[wi]
		relationOrder := []int{0, 1, 2}
		if workload.name == "beta" {
			relationOrder = []int{0, 1, 3}
		}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			candidateOrder = []int{3, 0, 1}
		}
		for i := 0; i < 2; i++ {
			base := outcomeTestReport("base-"+workload.name, fmtDecisionID("base-"+workload.name, i), relationOrder, []uint64{100, 0})
			candidate := outcomeTestReport("candidate-"+workload.name, fmtDecisionID("candidate-"+workload.name, i), candidateOrder, []uint64{80, 0})
			observedAt := now.Add(time.Duration(i) * time.Minute)
			var record JoinAdaptiveDecisionRecord
			var err error
			if i == 0 {
				record, err = workload.journal.ObserveAndPersist(base, candidate, observedAt, policy, repository)
			} else {
				// Keep sequence two only in memory so the child process is the
				// first writer to attempt that record on disk.
				record, err = workload.journal.Observe(base, candidate, observedAt, policy)
			}
			if err != nil {
				t.Fatalf("workload %s observation %d: %v", workload.name, i, err)
			}
			workload.records = append(workload.records, record)
		}
	}

	// Simulate a process dying while appending alpha's second record. Beta's
	// committed prefix must remain intact and independently recoverable.
	payload, err := json.Marshal([]JoinAdaptiveDecisionRecord{workloads[0].records[1]})
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "multi-workload-partial-append.ready")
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
		t.Fatalf("kill partial append process: %v", err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("partially appending process unexpectedly exited successfully")
	}

	recovery := exec.Command(os.Args[0], "-test.run=^TestJoinAdaptiveDecisionRepositoryProcessCompactAppendHelper$")
	recovery.Env = append(os.Environ(),
		joinAdaptiveDecisionProcessCompactAppendModeEnvV1+"=recover",
		"GO_M_JOIN_ADAPTIVE_PROCESS_PATH_V1="+path,
	)
	if output, err := recovery.CombinedOutput(); err != nil {
		t.Fatalf("recover multi-workload journal in fresh process: %v; output=%s", err, output)
	}

	batch := []JoinAdaptiveDecisionRecord{workloads[0].records[1], workloads[1].records[1]}
	if err := repository.AppendBatch(batch); err != nil {
		t.Fatalf("append both workload continuations after recovery: %v", err)
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen recovered multi-workload journal: %v", err)
	}
	for _, workload := range workloads {
		history, err := reopened.Snapshot(workload.records[0].WorkloadID)
		if err != nil {
			t.Fatalf("snapshot workload %s: %v", workload.name, err)
		}
		if len(history) != 2 {
			t.Fatalf("workload %s history length=%d, want 2: %+v", workload.name, len(history), history)
		}
		for i := range workload.records {
			if history[i] != workload.records[i] {
				t.Fatalf("workload %s history[%d]=%+v, want %+v", workload.name, i, history[i], workload.records[i])
			}
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 4 {
		t.Fatalf("journal has %d JSONL records, want 4", got)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentStaleBatchesAcrossWorkloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent-multi-workload-batches.jsonl")
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 11, 0, 10, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadBatch struct {
		name string
		workloadID string
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadBatch{
		{name: "alpha"},
		{name: "beta"},
	}
	for wi := range workloads {
		workload := &workloads[wi]
		relations := []int{0, 1, 2}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			relations = []int{0, 1, 3}
			candidateOrder = []int{3, 0, 1}
		}
		journal := &JoinAdaptiveDecisionJournal{}
		for sequence := 0; sequence < 3; sequence++ {
			base := outcomeTestReport("base-"+workload.name, fmtDecisionID("base-"+workload.name, sequence), relations, []uint64{100, 0})
			candidate := outcomeTestReport("candidate-"+workload.name, fmtDecisionID("candidate-"+workload.name, sequence), candidateOrder, []uint64{80, 0})
			observedAt := now.Add(time.Duration(sequence) * time.Minute)
			var record JoinAdaptiveDecisionRecord
			if sequence == 0 {
				record, err = journal.ObserveAndPersist(base, candidate, observedAt, policy, seed)
			} else {
				record, err = journal.Observe(base, candidate, observedAt, policy)
			}
			if err != nil {
				t.Fatalf("workload %s observation %d: %v", workload.name, sequence+1, err)
			}
			workload.records = append(workload.records, record)
			workload.workloadID = record.WorkloadID
		}
	}

	// Both repositories load the same durable prefix before either writer
	// starts. Their batches are independent workload sequence streams.
	earlier, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	later, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		errs[0] = earlier.AppendBatch(workloads[0].records[1:])
	}()
	go func() {
		defer wg.Done()
		<-start
		errs[1] = later.AppendBatch(workloads[1].records[1:])
	}()
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent batch %d failed: %v", i, err)
		}
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after concurrent multi-workload batches: %v", err)
	}
	for _, workload := range workloads {
		history, err := reopened.Snapshot(workload.workloadID)
		if err != nil {
			t.Fatalf("snapshot workload %s: %v", workload.name, err)
		}
		if len(history) != len(workload.records) {
			t.Fatalf("workload %s history length=%d, want %d: %+v", workload.name, len(history), len(workload.records), history)
		}
		for i, want := range workload.records {
			if history[i] != want {
				t.Fatalf("workload %s history[%d]=%+v, want %+v", workload.name, i, history[i], want)
			}
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 6 {
		t.Fatalf("journal has %d JSONL records, want 6", got)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryConcurrentCompactionAndAppendAcrossWorkloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent-compaction-append.jsonl")
	seed, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 0, 20, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadHistory struct {
		name string
		workloadID string
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadHistory{{name: "alpha"}, {name: "beta"}}
	for wi := range workloads {
		workload := &workloads[wi]
		relations := []int{0, 1, 2}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			relations = []int{0, 1, 3}
			candidateOrder = []int{3, 0, 1}
		}
		journal := &JoinAdaptiveDecisionJournal{}
		for sequence := 0; sequence < 3; sequence++ {
			base := outcomeTestReport("base-"+workload.name, fmtDecisionID("base-"+workload.name, sequence), relations, []uint64{100, 0})
			candidate := outcomeTestReport("candidate-"+workload.name, fmtDecisionID("candidate-"+workload.name, sequence), candidateOrder, []uint64{80, 0})
			observedAt := now.Add(time.Duration(sequence) * time.Minute)
			var record JoinAdaptiveDecisionRecord
			if sequence == 0 {
				record, err = journal.ObserveAndPersist(base, candidate, observedAt, policy, seed)
			} else {
				record, err = journal.Observe(base, candidate, observedAt, policy)
			}
			if err != nil {
				t.Fatalf("workload %s observation %d: %v", workload.name, sequence+1, err)
			}
			workload.records = append(workload.records, record)
			workload.workloadID = record.WorkloadID
		}
	}

	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	appender, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var compactErr error
	var appendErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, compactErr = compactor.Compact(1)
	}()
	go func() {
		defer wg.Done()
		<-start
		appendErr = appender.AppendBatch(workloads[0].records[1:])
	}()
	close(start)
	wg.Wait()
	if compactErr != nil {
		t.Fatalf("concurrent compaction failed: %v", compactErr)
	}
	if appendErr != nil {
		t.Fatalf("concurrent append failed: %v", appendErr)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after concurrent compaction and append: %v", err)
	}
	alpha, err := reopened.Snapshot(workloads[0].workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(alpha) == 0 || alpha[len(alpha)-1] != workloads[0].records[2] {
		t.Fatalf("alpha history does not end at appended sequence three: %+v", alpha)
	}
	// Compaction may serialize before or after append. Either outcome is valid:
	// it may retain the old checkpoint plus both new records, or only the
	// newest record. Any retained rows must form the exact suffix.
	if len(alpha) > len(workloads[0].records) {
		t.Fatalf("alpha retained unexpected history length %d", len(alpha))
	}
	offset := len(workloads[0].records) - len(alpha)
	for i, got := range alpha {
		if got != workloads[0].records[offset+i] {
			t.Fatalf("alpha retained history[%d]=%+v, want suffix record %+v", i, got, workloads[0].records[offset+i])
		}
	}
	beta, err := reopened.Snapshot(workloads[1].workloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(beta) != 1 || beta[0] != workloads[1].records[0] {
		t.Fatalf("unmodified beta workload checkpoint=%+v, want its original first record", beta)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryMultiWorkloadRefreshAfterPostRenameCompactError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-workload-post-rename-refresh.jsonl")
	compactor, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	staleWriter, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadHistory struct {
		name string
		workloadID string
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadHistory{{name: "alpha"}, {name: "beta"}}
	for wi := range workloads {
		workload := &workloads[wi]
		relations := []int{0, 1, 2}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			relations = []int{0, 1, 3}
			candidateOrder = []int{3, 0, 1}
		}
		journal := &JoinAdaptiveDecisionJournal{}
		for sequence := 0; sequence < 3; sequence++ {
			base := outcomeTestReport("post-rename-base-"+workload.name, fmtDecisionID("post-rename-base-"+workload.name, sequence), relations, []uint64{100, 0})
			candidate := outcomeTestReport("post-rename-candidate-"+workload.name, fmtDecisionID("post-rename-candidate-"+workload.name, sequence), candidateOrder, []uint64{80, 0})
			record, observeErr := journal.Observe(base, candidate, now.Add(time.Duration(sequence)*time.Minute), policy)
			if observeErr != nil {
				t.Fatalf("workload %s observation %d: %v", workload.name, sequence+1, observeErr)
			}
			workload.records = append(workload.records, record)
			workload.workloadID = record.WorkloadID
			if sequence < 2 {
				if err := compactor.Append(record); err != nil {
					t.Fatalf("append workload %s sequence %d: %v", workload.name, sequence+1, err)
				}
			}
		}
	}

	injected := errors.New("injected multi-workload failure after rename")
	compactor.compactionHooks.afterRename = func() error { return injected }
	dropped, err := compactor.Compact(1)
	if !errors.Is(err, injected) {
		t.Fatalf("compact error=%v, want injected post-rename error", err)
	}
	if dropped != 2 {
		t.Fatalf("compaction dropped %d records, want one old record per workload", dropped)
	}

	// The stale writer still has both pre-compaction histories cached. Its
	// batch append must refresh from the visible replacement before validating
	// the next sequence independently for alpha and beta.
	next := []JoinAdaptiveDecisionRecord{workloads[0].records[2], workloads[1].records[2]}
	if err := staleWriter.AppendBatch(next); err != nil {
		t.Fatalf("append both workload continuations from stale instance: %v", err)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen after multi-workload post-rename failure: %v", err)
	}
	for _, workload := range workloads {
		history, err := reopened.Snapshot(workload.workloadID)
		if err != nil {
			t.Fatalf("snapshot %s: %v", workload.name, err)
		}
		want := []JoinAdaptiveDecisionRecord{workload.records[1], workload.records[2]}
		if len(history) != len(want) {
			t.Fatalf("workload %s history length=%d, want %d: %+v", workload.name, len(history), len(want), history)
		}
		for i := range want {
			if history[i] != want[i] {
				t.Fatalf("workload %s history[%d]=%+v, want %+v", workload.name, i, history[i], want[i])
			}
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(contents); got != 4 {
		t.Fatalf("journal has %d JSONL records, want 4", got)
	}
}


func TestFileJoinAdaptiveDecisionRecoveryDirectorySyncFailureRefreshesMultipleWorkloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi-workload-recovery-dir-sync.jsonl")
	recovery, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC)
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 100}
	type workloadFixture struct {
		name string
		id string
		records []JoinAdaptiveDecisionRecord
	}
	workloads := []workloadFixture{{name: "alpha"}, {name: "beta"}}
	for wi := range workloads {
		workload := &workloads[wi]
		relations := []int{0, 1, 2}
		candidateOrder := []int{2, 0, 1}
		if workload.name == "beta" {
			relations = []int{0, 1, 3}
			candidateOrder = []int{3, 0, 1}
		}
		journal := &JoinAdaptiveDecisionJournal{}
		for sequence := 0; sequence < 2; sequence++ {
			base := outcomeTestReport("recovery-base-"+workload.name, fmtDecisionID("recovery-base-"+workload.name, sequence), relations, []uint64{100, 0})
			candidate := outcomeTestReport("recovery-candidate-"+workload.name, fmtDecisionID("recovery-candidate-"+workload.name, sequence), candidateOrder, []uint64{80, 0})
			record, observeErr := journal.Observe(base, candidate, now.Add(time.Duration(sequence)*time.Minute), policy)
			if observeErr != nil {
				t.Fatalf("observe %s sequence %d: %v", workload.name, sequence+1, observeErr)
			}
			workload.records = append(workload.records, record)
			workload.id = record.WorkloadID
		}
		if history, snapshotErr := recovery.Snapshot(workload.id); snapshotErr != nil || len(history) != 0 {
			t.Fatalf("initial %s recovery snapshot=%+v, err=%v; want empty", workload.name, history, snapshotErr)
		}
		if err := writer.AppendBatch(workload.records); err != nil {
			t.Fatalf("append %s seed batch: %v", workload.name, err)
		}
	}

	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	torn := append(append([]byte(nil), committed...), []byte("{\"unfinished\":")...)
	if err := os.WriteFile(path, torn, 0600); err != nil {
		t.Fatal(err)
	}

	dirSyncFailure := errors.New("injected multi-workload recovery directory sync failure")
	recovery.recoverySyncDir = func(string) error { return dirSyncFailure }
	repaired, err := recovery.RecoverInterruptedAppend()
	if !repaired || !errors.Is(err, dirSyncFailure) {
		t.Fatalf("recovery=(%v, %v), want repaired=true and directory sync failure", repaired, err)
	}

	// Recovery repaired the shared journal but failed its directory durability
	// barrier. Its own cache must nevertheless reflect every workload in the
	// now-visible committed prefix rather than its earlier empty snapshot.
	for _, workload := range workloads {
		history, snapshotErr := recovery.Snapshot(workload.id)
		if snapshotErr != nil {
			t.Fatalf("snapshot %s after recovery failure: %v", workload.name, snapshotErr)
		}
		if len(history) != 2 {
			t.Fatalf("%s history length=%d, want 2: %+v", workload.name, len(history), history)
		}
		for i, want := range workload.records {
			if history[i] != want {
				t.Fatalf("%s history[%d]=%+v, want %+v", workload.name, i, history[i], want)
			}
		}
	}

	// Retry the missing durability barrier on a clean journal. It must not
	// report another repair, and must retain both workload histories.
	retrySyncs := 0
	recovery.recoverySyncDir = func(string) error {
		retrySyncs++
		return nil
	}
	repaired, err = recovery.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("retry recovery directory sync: %v", err)
	}
	if repaired {
		t.Fatal("clean retry unexpectedly reported a second repair")
	}
	if retrySyncs != 1 {
		t.Fatalf("retry directory sync count=%d, want 1", retrySyncs)
	}

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen multi-workload journal after recovery: %v", err)
	}
	for _, workload := range workloads {
		history, snapshotErr := reopened.Snapshot(workload.id)
		if snapshotErr != nil {
			t.Fatalf("reopened snapshot %s: %v", workload.name, snapshotErr)
		}
		if len(history) != 2 {
			t.Fatalf("reopened %s history length=%d, want 2", workload.name, len(history))
		}
		for i, want := range workload.records {
			if history[i] != want {
				t.Fatalf("reopened %s history[%d]=%+v, want %+v", workload.name, i, history[i], want)
			}
		}
	}
	finalBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countJoinAdaptiveDecisionJSONLLines(finalBytes); got != 4 {
		t.Fatalf("recovered journal has %d JSONL records, want 4", got)
	}
}
