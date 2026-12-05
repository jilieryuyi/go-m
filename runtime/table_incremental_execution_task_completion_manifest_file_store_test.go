package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestFileTaskCompletionManifestStoreRoundTripAndImmutability(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileTableIncrementalTaskCompletionManifestStore(dir)
	if err != nil { t.Fatal(err) }
	manifest := TableIncrementalTaskCompletionManifest{
		RunID: "run-1", PlanNodeID: "task-1",
		OperationKeys: []string{"op-c", "op-a", "op-b"},
	}
	if err := store.PutTaskCompletionManifest(manifest); err != nil { t.Fatal(err) }
	loaded, err := store.LoadTaskCompletionManifest("run-1", "task-1")
	if err != nil { t.Fatal(err) }
	if want := []string{"op-a", "op-b", "op-c"}; !reflect.DeepEqual(loaded.OperationKeys, want) {
		t.Fatalf("keys = %v, want %v", loaded.OperationKeys, want)
	}
	loaded.OperationKeys[0] = "mutated"
	again, err := store.LoadTaskCompletionManifest("run-1", "task-1")
	if err != nil { t.Fatal(err) }
	if again.OperationKeys[0] != "op-a" { t.Fatal("load returned aliased manifest storage") }
	if err := store.PutTaskCompletionManifest(manifest); err != nil { t.Fatalf("identical publication: %v", err) }
	conflict := manifest
	conflict.OperationKeys = []string{"op-a", "op-b", "op-d"}
	if err := store.PutTaskCompletionManifest(conflict); err == nil {
		t.Fatal("conflicting immutable manifest was accepted")
	}
}

func TestFileTaskCompletionManifestStoreSerializesInstances(t *testing.T) {
	dir := t.TempDir()
	stores := make([]*FileTableIncrementalTaskCompletionManifestStore, 2)
	for i := range stores {
		var err error
		stores[i], err = NewFileTableIncrementalTaskCompletionManifestStore(dir)
		if err != nil { t.Fatal(err) }
	}
	manifest := TableIncrementalTaskCompletionManifest{RunID:"run", PlanNodeID:"task", OperationKeys:[]string{"a","b"}}
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i:=0;i<32;i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs <- stores[i%len(stores)].PutTaskCompletionManifest(manifest) }(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs { if err != nil { t.Fatal(err) } }
	loaded, err := stores[1].LoadTaskCompletionManifest("run","task")
	if err != nil { t.Fatal(err) }
	if len(loaded.OperationKeys)!=2 { t.Fatalf("loaded keys = %v", loaded.OperationKeys) }
}

func TestFileTaskCompletionManifestStoreRejectsCorruption(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileTableIncrementalTaskCompletionManifestStore(dir)
	if err != nil { t.Fatal(err) }
	manifest := TableIncrementalTaskCompletionManifest{RunID:"run", PlanNodeID:"task", OperationKeys:[]string{"op"}}
	if err := store.PutTaskCompletionManifest(manifest); err != nil { t.Fatal(err) }
	path := store.manifestPath("run","task")
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	data[len(data)-2] ^= 1
	if err := os.WriteFile(path, data, 0o600); err != nil { t.Fatal(err) }
	if _, err := store.LoadTaskCompletionManifest("run","task"); err == nil {
		t.Fatal("corrupt manifest was accepted")
	}
}

func TestFileTaskCompletionManifestStoreValidatesIdentityAndKeys(t *testing.T) {
	if _, err := NewFileTableIncrementalTaskCompletionManifestStore(""); err == nil { t.Fatal("empty directory accepted") }
	store, err := NewFileTableIncrementalTaskCompletionManifestStore(filepath.Join(t.TempDir(),"store"))
	if err != nil { t.Fatal(err) }
	cases := []TableIncrementalTaskCompletionManifest{
		{RunID:"run", PlanNodeID:"task"},
		{RunID:"run", PlanNodeID:"task", OperationKeys:[]string{"x","x"}},
		{RunID:"run", PlanNodeID:"task", OperationKeys:[]string{"x",""}},
		{RunID:"", PlanNodeID:"task", OperationKeys:[]string{"x"}},
	}
	for _, manifest := range cases {
		if err := store.PutTaskCompletionManifest(manifest); err == nil { t.Fatalf("invalid manifest accepted: %#v", manifest) }
	}
	if _, err := store.LoadTaskCompletionManifest("","task"); err == nil { t.Fatal("empty lookup identity accepted") }
}
