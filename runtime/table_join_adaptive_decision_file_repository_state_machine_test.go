package runtime

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryDeterministicRandomizedStateMachine(t *testing.T) {
	const (
		seed = int64(0x5eed1818)
		workloadCount = 3
		recordsPerWorkload = 32
		steps = 420
	)
	type workloadModel struct {
		name string
		records []JoinAdaptiveDecisionRecord
		next int
		retained []JoinAdaptiveDecisionRecord
	}
	workloads := make([]workloadModel, workloadCount)
	for i := range workloads {
		name := fmt.Sprintf("state-machine-%d", i)
		workloads[i] = workloadModel{
			name: name,
			records: makeAppendCloneFixture(t, name, recordsPerWorkload),
		}
	}

	path := filepath.Join(t.TempDir(), "randomized-state-machine.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewSource(seed))
	checkpoint := func(step int, operation string) {
		t.Helper()
		for _, workload := range workloads {
			got, snapshotErr := repository.Snapshot(workload.records[0].WorkloadID)
			if snapshotErr != nil {
				t.Fatalf("seed=%d step=%d operation=%s snapshot %s: %v", seed, step, operation, workload.name, snapshotErr)
			}
			if len(got) != len(workload.retained) {
				t.Fatalf("seed=%d step=%d operation=%s workload=%s history length=%d want=%d got=%+v want=%+v",
					seed, step, operation, workload.name, len(got), len(workload.retained), got, workload.retained)
			}
			for i := range got {
				if got[i] != workload.retained[i] {
					t.Fatalf("seed=%d step=%d operation=%s workload=%s history[%d]=%+v want=%+v",
						seed, step, operation, workload.name, i, got[i], workload.retained[i])
				}
			}
		}
	}

	for step := 0; step < steps; step++ {
		workloadIndex := random.Intn(len(workloads))
		workload := &workloads[workloadIndex]
		operation := random.Intn(7)
		switch operation {
		case 0, 1:
			if workload.next >= len(workload.records) {
				continue
			}
			record := workload.records[workload.next]
			if err := repository.Append(record); err != nil {
				t.Fatalf("seed=%d step=%d append %s sequence=%d: %v", seed, step, workload.name, record.Sequence, err)
			}
			workload.retained = append(workload.retained, record)
			workload.next++
			checkpoint(step, "append")
		case 2:
			if len(workload.retained) == 0 {
				continue
			}
			// Exact retries are idempotent and must not grow the model history.
			record := workload.retained[len(workload.retained)-1]
			if err := repository.Append(record); err != nil {
				t.Fatalf("seed=%d step=%d retry %s sequence=%d: %v", seed, step, workload.name, record.Sequence, err)
			}
			checkpoint(step, "exact-retry")
		case 3:
			limit := 1 + random.Intn(4)
			if _, err := repository.Compact(limit); err != nil {
				t.Fatalf("seed=%d step=%d compact limit=%d: %v", seed, step, limit, err)
			}
			for i := range workloads {
				history := workloads[i].retained
				if len(history) > limit {
					workloads[i].retained = append([]JoinAdaptiveDecisionRecord(nil), history[len(history)-limit:]...)
				}
			}
			checkpoint(step, fmt.Sprintf("compact-%d", limit))
		case 4:
			repaired, recoverErr := repository.RecoverInterruptedAppend()
			if recoverErr != nil {
				t.Fatalf("seed=%d step=%d recover: %v", seed, step, recoverErr)
			}
			if repaired {
				t.Fatalf("seed=%d step=%d clean journal unexpectedly reported repair", seed, step)
			}
			checkpoint(step, "recover")
		case 5:
			// Inject a torn final JSONL fragment, then require recovery to
			// restore the exact committed prefix without changing model state.
			contents, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("seed=%d step=%d read before torn-tail injection: %v", seed, step, readErr)
			}
			file, openErr := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
			if openErr != nil {
				t.Fatalf("seed=%d step=%d open for torn-tail injection: %v", seed, step, openErr)
			}
			if _, writeErr := file.Write([]byte("{\"randomized_torn_tail\":")); writeErr != nil {
				_ = file.Close()
				t.Fatalf("seed=%d step=%d inject torn tail: %v", seed, step, writeErr)
			}
			if closeErr := file.Close(); closeErr != nil {
				t.Fatalf("seed=%d step=%d close injected torn tail: %v", seed, step, closeErr)
			}
			repaired, recoverErr := repository.RecoverInterruptedAppend()
			if recoverErr != nil || !repaired {
				t.Fatalf("seed=%d step=%d torn-tail recovery=(%v,%v), want true,nil; prefix bytes=%d",
					seed, step, repaired, recoverErr, len(contents))
			}
			checkpoint(step, "torn-tail-recovery")
		case 6:
			// Batch the next record from every workload that still has source
			// data. The model advances only after the all-or-nothing append.
			batch := make([]JoinAdaptiveDecisionRecord, 0, len(workloads))
			batchIndexes := make([]int, 0, len(workloads))
			for i := range workloads {
				if workloads[i].next < len(workloads[i].records) {
					batch = append(batch, workloads[i].records[workloads[i].next])
					batchIndexes = append(batchIndexes, i)
				}
			}
			if len(batch) == 0 {
				continue
			}
			if err := repository.AppendBatch(batch); err != nil {
				t.Fatalf("seed=%d step=%d append cross-workload batch: %v", seed, step, err)
			}
			for _, i := range batchIndexes {
				workloads[i].retained = append(workloads[i].retained, workloads[i].records[workloads[i].next])
				workloads[i].next++
			}
			checkpoint(step, "multi-workload-append-batch")
		}
	}

	// Exhaust every remaining source record after the randomized phase. This
	// guarantees that every workload exercises multiple post-compaction appends.
	for wi := range workloads {
		workload := &workloads[wi]
		for workload.next < len(workload.records) {
			record := workload.records[workload.next]
			if err := repository.Append(record); err != nil {
				t.Fatalf("finalize workload %s sequence=%d: %v", workload.name, record.Sequence, err)
			}
			workload.retained = append(workload.retained, record)
			workload.next++
		}
	}
	checkpoint(steps, "finalize")

	reopened, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatalf("reopen state-machine journal: %v", err)
	}
	for _, workload := range workloads {
		got, snapshotErr := reopened.Snapshot(workload.records[0].WorkloadID)
		if snapshotErr != nil {
			t.Fatalf("reopened snapshot %s: %v", workload.name, snapshotErr)
		}
		if len(got) != len(workload.retained) {
			t.Fatalf("reopened %s history length=%d want=%d", workload.name, len(got), len(workload.retained))
		}
		for i := range got {
			if got[i] != workload.retained[i] {
				t.Fatalf("reopened %s history[%d]=%+v want=%+v", workload.name, i, got[i], workload.retained[i])
			}
		}
	}
}
