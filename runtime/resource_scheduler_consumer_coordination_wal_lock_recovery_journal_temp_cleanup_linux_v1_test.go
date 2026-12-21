//go:build linux

package runtime

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestCleanupStaleWALJournalTempsV1SkipsUnixSocketCandidates(t *testing.T) {
	dir := t.TempDir()
	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()

	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	socketPath := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"socket"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"stale"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil {
		t.Fatalf("cleanup must skip a socket candidate: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d want=1", removed)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale regular temp remains: %v", err)
	}
	if info, err := os.Lstat(socketPath); err != nil {
		t.Fatalf("socket candidate was removed: %v", err)
	} else if info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket candidate changed type: %v", info.Mode())
	}
}

func TestCleanupStaleWALJournalTempsV1SkipsFIFOAndNonPrivateCandidates(t *testing.T) {
	dir := t.TempDir()
	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil { t.Fatal(err) }
	defer func() { if err := release(); err != nil { t.Error(err) } }()
	now := time.Now().UTC()
	old := now.Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)

	fifo := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"fifo"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := syscall.Mkfifo(fifo, 0600); err != nil { t.Fatal(err) }
	if err := os.Chtimes(fifo, old, old); err != nil { t.Fatal(err) }

	directory := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"directory"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.Mkdir(directory, 0700); err != nil { t.Fatal(err) }
	if err := os.Chtimes(directory, old, old); err != nil { t.Fatal(err) }

	wrongMode := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"wrong-mode"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(wrongMode, []byte("preserve"), 0644); err != nil { t.Fatal(err) }
	if err := os.Chtimes(wrongMode, old, old); err != nil { t.Fatal(err) }

	removed, err := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, now)
	if err != nil { t.Fatal(err) }
	if removed != 0 { t.Fatalf("removed=%d want=0", removed) }
	for _, path := range []string{fifo, directory, wrongMode} {
		if _, err := os.Lstat(path); err != nil { t.Errorf("candidate %q was removed: %v", path, err) }
	}
}
