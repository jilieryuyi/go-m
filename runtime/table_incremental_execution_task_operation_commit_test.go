package runtime

import (
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"
)

type failingTaskCompletionManifestPublisher struct {
	err error
}
func (p failingTaskCompletionManifestPublisher) PutTaskCompletionManifest(TableIncrementalTaskCompletionManifest) error {
	return p.err
}

func TestCommitTaskExecutionOperationsPublishesOnlyAfterAllCommits(t *testing.T) {
	now := time.Unix(1500, 0).UTC()
	run, err := NewTableIncrementalExecutionRun("producer-run", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", time.Hour)
	if err != nil || !ok { t.Fatalf("claim lease: ok=%v err=%v", ok, err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	operations := []TableIncrementalTaskOperationInput{
		{Identity:"first", Result:[]byte("one")},
		{Identity:"second", Result:[]byte("two")},
	}
	failure := errors.New("manifest disk unavailable")
	if _, err := run.CommitTaskExecutionOperations(results, failingTaskCompletionManifestPublisher{err:failure}, lease, operations, now); !errors.Is(err, failure) {
		t.Fatalf("expected manifest publication failure, got %v", err)
	}
	if _, err := manifests.LoadTaskCompletionManifest(lease.RunID, lease.PlanNodeID); err == nil {
		t.Fatal("manifest was published despite failed publisher")
	}
	// A retry under the same lease sees the first operation as committed and
	// continues without replacing its durable result.
	retry := []TableIncrementalTaskOperationInput{
		{Identity:"first", Result:[]byte("changed-on-retry")},
		{Identity:"second", Result:[]byte("two")},
	}
	committed, err := run.CommitTaskExecutionOperations(results, manifests, lease, retry, now.Add(time.Second))
	if err != nil { t.Fatal(err) }
	if len(committed) != 2 { t.Fatalf("committed count=%d", len(committed)) }
	if string(committed[0].Result) != "one" { t.Fatalf("replay overwrote committed result: %q", committed[0].Result) }
	manifest, err := manifests.LoadTaskCompletionManifest(lease.RunID, lease.PlanNodeID)
	if err != nil { t.Fatal(err) }
	want := []string{committed[0].IdempotencyKey, committed[1].IdempotencyKey}
	sort.Strings(want)
	if !reflect.DeepEqual(manifest.OperationKeys, want) { t.Fatalf("manifest keys=%v want=%v", manifest.OperationKeys, want) }
}

func TestCommitTaskExecutionOperationsRejectsInvalidAndDuplicateInputs(t *testing.T) {
	now := time.Unix(1600, 0).UTC()
	run, err := NewTableIncrementalExecutionRun("producer-invalid", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", time.Hour)
	if err != nil || !ok { t.Fatalf("claim lease: ok=%v err=%v", ok, err) }
	results := NewMemoryTableIncrementalTaskResultStore()
	manifests := NewMemoryTableIncrementalTaskCompletionManifestStore()
	cases := [][]TableIncrementalTaskOperationInput{
		nil,
		{{Identity:""}},
		{{Identity:"same"},{Identity:"same"}},
	}
	for _, operations := range cases {
		if _, err := run.CommitTaskExecutionOperations(results, manifests, lease, operations, now); err == nil {
			t.Fatalf("invalid operations accepted: %#v", operations)
		}
	}
	if _, err := run.CommitTaskExecutionOperations(results, manifests, lease, []TableIncrementalTaskOperationInput{{Identity:"valid",Result:[]byte("x")}}, now); err != nil {
		t.Fatalf("valid single operation rejected: %v", err)
	}
}
