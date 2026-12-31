package runtime

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

func TestCommitTaskExecutionOperationsFileStoresSurviveReopen(t *testing.T) {
	now := time.Now().UTC()
	dir := t.TempDir()
	run, err := NewTableIncrementalExecutionRun("durable-producer-run", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	lease, ok, err := run.ClaimReadyTaskWithLease("worker", time.Hour)
	if err != nil || !ok { t.Fatalf("claim lease: ok=%v err=%v", ok, err) }
	results, err := NewFileTableIncrementalTaskResultStore(dir)
	if err != nil { t.Fatal(err) }
	manifests, err := NewFileTableIncrementalTaskCompletionManifestStore(dir)
	if err != nil { t.Fatal(err) }
	committed, err := run.CommitTaskExecutionOperations(results, manifests, lease, []TableIncrementalTaskOperationInput{
		{Identity:"extract", Result:[]byte("rows")},
		{Identity:"metadata", Result:[]byte("schema")},
	}, now)
	if err != nil { t.Fatal(err) }
	// Reopen both adapters to prove that recovery does not depend on producer
	// process memory or the original store instances.
	reopenedResults, err := NewFileTableIncrementalTaskResultStore(dir)
	if err != nil { t.Fatal(err) }
	reopenedManifests, err := NewFileTableIncrementalTaskCompletionManifestStore(dir)
	if err != nil { t.Fatal(err) }
	manifest, err := reopenedManifests.LoadTaskCompletionManifest(lease.RunID, lease.PlanNodeID)
	if err != nil { t.Fatal(err) }
	keys := []string{committed[0].IdempotencyKey, committed[1].IdempotencyKey}
	sort.Strings(keys)
	if !reflect.DeepEqual(manifest.OperationKeys, keys) { t.Fatalf("manifest keys=%v want=%v", manifest.OperationKeys, keys) }
	for _, key := range keys {
		record, err := reopenedResults.Load(key)
		if err != nil { t.Fatal(err) }
		if record.State != TableIncrementalTaskResultCommitted { t.Fatalf("record %q state=%q", key, record.State) }
	}
}
