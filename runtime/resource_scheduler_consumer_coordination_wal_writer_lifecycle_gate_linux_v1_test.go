//go:build linux

package runtime

import (
	"os"
	"os/exec"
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

func TestWALWriterLifecycleGateV1ChildHoldsUntilKilled(t *testing.T) {
	if os.Getenv("GO_WAL_GATE_CHILD") == "1" {
		dir := os.Getenv("GO_WAL_GATE_DIR")
		ready := os.Getenv("GO_WAL_GATE_READY")
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil { t.Fatalf("child acquire gate: %v", err) }
		if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil { t.Fatalf("child ready marker: %v", err) }
		for { _ = release; time.Sleep(time.Hour) }
	}

	dir := t.TempDir()
	ready := filepath.Join(dir, "child.ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALWriterLifecycleGateV1ChildHoldsUntilKilled$")
	cmd.Env = append(os.Environ(), "GO_WAL_GATE_CHILD=1", "GO_WAL_GATE_DIR="+dir, "GO_WAL_GATE_READY="+ready)
	if err := cmd.Start(); err != nil { t.Fatal(err) }
	defer func() { if cmd.Process != nil { _ = cmd.Process.Kill(); _ = cmd.Wait() } }()
	deadline := time.Now().Add(5*time.Second)
	for {
		if _, err := os.Stat(ready); err == nil { break }
		if time.Now().After(deadline) { t.Fatal("child did not acquire lifecycle gate") }
		time.Sleep(10*time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil { t.Fatal(err) }
	if err := cmd.Wait(); err == nil { t.Fatal("expected child to be killed") }
	cmd.Process = nil

	acquired := make(chan error, 1)
	go func() {
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err == nil { err = release() }
		acquired <- err
	}()
	select {
	case err := <-acquired:
		if err != nil { t.Fatalf("acquire gate after child death: %v", err) }
	case <-time.After(2*time.Second):
		t.Fatal("kernel did not release lifecycle gate after child death")
	}
}

func TestWALWriterLifecycleGateV1RejectsWritableDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(dir, 0770); err != nil { t.Fatal(err) }
	if err := os.Chmod(dir, 0770); err != nil { t.Fatal(err) }
	if _, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir); err == nil {
		t.Fatal("group-writable WAL directory was accepted")
	}
}

func TestWALWriterLifecycleGateV1RejectsHardLinkedGate(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("preserve"), 0600); err != nil { t.Fatal(err) }
	gate := filepath.Join(dir, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)
	if err := os.Link(target, gate); err != nil { t.Skipf("hard links unavailable: %v", err) }
	if _, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir); err == nil {
		t.Fatal("hard-linked lifecycle gate was accepted")
	}
	data, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if string(data) != "preserve" { t.Fatalf("hard-link target was modified: %q", data) }
}


func TestWALWriterLifecycleGateV1RejectsDirectoryReplacementDuringAcquire(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	moved := filepath.Join(root, "wal-original")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }

	_, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateWithHookV1(dir, func() error {
		if err := os.Rename(dir, moved); err != nil { return err }
		return os.Mkdir(dir, 0700)
	})
	if err == nil {
		t.Fatal("directory replacement between validation and gate open was accepted")
	}
	if _, err := os.Lstat(filepath.Join(moved, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)); !os.IsNotExist(err) {
		t.Fatalf("gate was unexpectedly created in the originally validated directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)); err != nil {
		t.Fatalf("replacement directory gate should be left untouched after rejection: %v", err)
	}
}
