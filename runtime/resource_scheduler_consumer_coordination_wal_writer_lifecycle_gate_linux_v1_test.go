//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWALWriterLifecycleGateV1SerializesCooperatingActors(t *testing.T) {
	dir := t.TempDir()
	releaseFirst, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(dir, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	info, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }
	if !info.Mode().IsRegular() { t.Fatalf("gate is not regular: %v", info.Mode()) }
	if info.Mode().Perm() != 0600 { t.Fatalf("gate permissions=%o want=600", info.Mode().Perm()) }

	acquired := make(chan func() error, 1)
	failed := make(chan error, 1)
	go func() {
		releaseSecond, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil { failed <- err; return }
		acquired <- releaseSecond
	}()
	select {
	case release := <-acquired:
		_ = release()
		t.Fatal("second actor entered while first actor held lifecycle gate")
	case err := <-failed:
		t.Fatalf("second actor failed instead of waiting: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := releaseFirst(); err != nil { t.Fatal(err) }
	select {
	case release := <-acquired:
		if err := release(); err != nil { t.Fatal(err) }
	case err := <-failed:
		t.Fatal(err)
	case <-time.After(2 * time.Second):
		t.Fatal("second actor did not enter after gate release")
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("persistent gate inode was unexpectedly removed: %v", err)
	}
}

func TestWALWriterLifecycleGateV1RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("not a gate"), 0600); err != nil { t.Fatal(err) }
	gate := filepath.Join(dir, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	if err := os.Symlink(target, gate); err != nil { t.Fatal(err) }
	if _, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir); err == nil {
		t.Fatal("symlink lifecycle gate was accepted")
	}
	data, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if string(data) != "not a gate" { t.Fatalf("symlink target was modified: %q", data) }
}
