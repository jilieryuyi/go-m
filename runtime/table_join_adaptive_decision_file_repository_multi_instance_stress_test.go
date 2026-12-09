package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryMultiInstanceMultiWorkloadMaintenanceStress(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("cross-instance writer lifecycle gate is guaranteed on Linux")
	}

	const (
		workloadCount = 3
		recordsPerWorkload = 48
		batchSize = 4
		retainedLimit = 9
	)
	path := filepath.Join(t.TempDir(), "multi-instance-multi-workload-stress.jsonl")
	repositories := make([]*FileJoinAdaptiveDecisionRepository, 5)
	for i := range repositories {
		repository, err := NewFileJoinAdaptiveDecisionRepository(path)
		if err != nil {
			t.Fatalf("open repository instance %d: %v", i, err)
		}
		repositories[i] = repository
	}

	workloads := make([][]JoinAdaptiveDecisionRecord, workloadCount)
	for i := range workloads {
		workloads[i] = makeAppendCloneFixture(t, fmt.Sprintf("stress-workload-%d", i), recordsPerWorkload)
	}

	start := make(chan struct{})
	stopObserver := make(chan struct{})
	errs := make(chan error, workloadCount+3)
	var workers sync.WaitGroup

	// Each workload has one ordered producer, while each producer uses a
	// distinct repository instance. This keeps sequence generation valid and
	// still forces all instances to contend on the shared file lifecycle gate.
	for wi := range workloads {
		wi := wi
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			records := workloads[wi]
			for offset := 0; offset < len(records); offset += batchSize {
				end := offset + batchSize
				if end > len(records) {
					end = len(records)
				}
				if err := repositories[wi].AppendBatch(records[offset:end]); err != nil {
					errs <- fmt.Errorf("workload %d append batch [%d:%d]: %w", wi, offset, end, err)
					return
				}
			}
		}()
	}

	// A fourth instance repeatedly compacts and recovers while the producers
	// are appending. Every maintenance operation must observe a valid journal
	// state regardless of which writer acquired the lifecycle gate first.
	workers.Add(1)
	go func() {
		defer workers.Done()
		<-start
		for i := 0; i < 96; i++ {
			if i%3 == 0 {
				if _, err := repositories[3].Compact(retainedLimit); err != nil {
					errs <- fmt.Errorf("maintenance compact iteration %d: %w", i, err)
					return
				}
				continue
			}
			repaired, err := repositories[3].RecoverInterruptedAppend()
			if err != nil {
				errs <- fmt.Errorf("maintenance recover iteration %d: %w", i, err)
				return
			}
			if repaired {
				errs <- fmt.Errorf("maintenance recovery iteration %d unexpectedly repaired a clean journal", i)
				return
			}
		}
	}()

	// The fifth instance continuously refreshes snapshots during writes and
	// replacement-file compactions. Snapshot is read-only but must never
	// expose malformed or internally inconsistent histories.
	workers.Add(1)
	go func() {
		defer workers.Done()
		<-start
		for i := 0; i < 240; i++ {
			for wi := range workloads {
				if _, err := repositories[4].Snapshot(workloads[wi][0].WorkloadID); err != nil {
					errs <- fmt.Errorf("observer snapshot iteration %d workload %d: %w", i, wi, err)
					return
				}
			}
		}
		close(stopObserver)
	}()

	close(start)
	workers.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	select {
	case <-stopObserver:
	default:
		t.Fatal("observer did not complete its snapshot campaign")
	}

	// Apply one final bounded compaction after all writers have stopped, then
	// verify exact retained suffixes through both the live and a fresh instance.
	for wi := range workloads {
		if _, err := repositories[3].Compact(retainedLimit); err != nil {
			t.Fatalf("final compact workload set: %v", err)
		}
		break
	}
	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen stressed journal: %v", err)
	}
	for wi, records := range workloads {
		want := records[len(records)-retainedLimit:]
		got, err := reopened.Snapshot(records[0].WorkloadID)
		if err != nil {
			t.Fatalf("reopened snapshot workload %d: %v", wi, err)
		}
		if len(got) != len(want) {
			t.Fatalf("workload %d retained %d records, want %d", wi, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("workload %d retained[%d]=%+v, want %+v", wi, i, got[i], want[i])
			}
		}
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := countJoinAdaptiveDecisionJSONLLines(contents), workloadCount*retainedLimit; got != want {
		t.Fatalf("stressed journal contains %d JSONL rows, want %d", got, want)
	}
}
