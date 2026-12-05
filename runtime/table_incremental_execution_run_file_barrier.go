package runtime

import (
	"fmt"
	"path/filepath"
)

type TableIncrementalTaskCompletionManifestReadWriter interface {
	TableIncrementalTaskCompletionManifestStore
	TableIncrementalTaskCompletionManifestPublisher
}

// acquireTaskOperationRunFileBarrier coordinates producer batches and audits
// across processes when both durable stores share one directory. It deliberately
// reuses the execution file store's O_EXCL lock protocol and stale-lock policy.
func acquireTaskOperationRunFileBarrier(results TableIncrementalTaskResultStore, manifests TableIncrementalTaskCompletionManifestReadWriter, runID string) (func(), error) {
	resultStore, resultsAreFile := results.(*FileTableIncrementalTaskResultStore)
	manifestStore, manifestsAreFile := manifests.(*FileTableIncrementalTaskCompletionManifestStore)
	if !resultsAreFile || !manifestsAreFile {
		return func() {}, nil
	}
	if resultStore == nil || manifestStore == nil {
		return nil, fmt.Errorf("file-backed task result and manifest stores must not be nil")
	}
	if filepath.Clean(resultStore.directory) != filepath.Clean(manifestStore.directory) {
		return nil, fmt.Errorf("file-backed task result and completion manifest stores must share one directory for run-level coordination")
	}
	base := &TableIncrementalExecutionFileStore{directory: resultStore.directory}
	return base.acquireRunLock("task-operation-run-barrier:" + runID)
}
