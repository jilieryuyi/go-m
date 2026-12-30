package runtime

import (
	"path/filepath"
	"testing"
	"time"
)

func TestTaskOperationRunFileBarrierCoordinatesIndependentStoreInstances(t *testing.T) {
	directory := t.TempDir()
	resultsA, err := NewFileTableIncrementalTaskResultStore(filepath.Join(directory, "shared"))
	if err != nil { t.Fatal(err) }
	manifestsA, err := NewFileTableIncrementalTaskCompletionManifestStore(filepath.Join(directory, "shared"))
	if err != nil { t.Fatal(err) }
	resultsB, err := NewFileTableIncrementalTaskResultStore(filepath.Join(directory, "shared"))
	if err != nil { t.Fatal(err) }
	manifestsB, err := NewFileTableIncrementalTaskCompletionManifestStore(filepath.Join(directory, "shared"))
	if err != nil { t.Fatal(err) }

	releaseA, err := acquireTaskOperationRunFileBarrier(resultsA, manifestsA, "shared-run")
	if err != nil { t.Fatal(err) }
	done := make(chan error, 1)
	go func() {
		releaseB, err := acquireTaskOperationRunFileBarrier(resultsB, manifestsB, "shared-run")
		if err == nil { releaseB() }
		done <- err
	}()
	select {
	case err := <-done:
		releaseA()
		t.Fatalf("second store instance bypassed run barrier: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	releaseA()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("second store instance failed after release: %v", err) }
	case <-time.After(2 * time.Second):
		t.Fatal("second store instance did not acquire released run barrier")
	}
}

func TestTaskOperationRunFileBarrierRejectsDifferentDirectories(t *testing.T) {
	results, err := NewFileTableIncrementalTaskResultStore(filepath.Join(t.TempDir(), "results"))
	if err != nil { t.Fatal(err) }
	manifests, err := NewFileTableIncrementalTaskCompletionManifestStore(filepath.Join(t.TempDir(), "manifests"))
	if err != nil { t.Fatal(err) }
	if _, err := acquireTaskOperationRunFileBarrier(results, manifests, "run"); err == nil {
		t.Fatal("expected different durable store roots to be rejected")
	}
}
