//go:build linux

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	walJournalProcessRoleEnvV1 = "GO_M_WAL_JOURNAL_PROCESS_ROLE_V1"
	walJournalProcessDirEnvV1 = "GO_M_WAL_JOURNAL_PROCESS_DIR_V1"
	walJournalProcessIDEnvV1 = "GO_M_WAL_JOURNAL_PROCESS_ID_V1"
)

func TestWALJournalLifecycleGateSubprocessHelperV1(t *testing.T) {
	role := os.Getenv(walJournalProcessRoleEnvV1)
	if role == "" { return }
	dir := os.Getenv(walJournalProcessDirEnvV1)
	switch role {
	case "holder":
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(filepath.Join(dir, "holder.ready"), []byte("ready"), 0600); err != nil { t.Fatal(err) }
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(dir, "holder.release")); err == nil { break }
			if time.Now().After(deadline) { t.Fatal("timed out waiting for parent release") }
			time.Sleep(5 * time.Millisecond)
		}
		if err := release(); err != nil { t.Fatal(err) }
	case "contender":
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(filepath.Join(dir, "contender.acquired"), []byte("acquired"), 0600); err != nil { t.Fatal(err) }
		if err := release(); err != nil { t.Fatal(err) }
	case "crash-temp-writer":
		file, err := os.CreateTemp(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"*.tmp")
		if err != nil { t.Fatal(err) }
		if err := file.Chmod(0600); err != nil { t.Fatal(err) }
		if _, err := file.Write([]byte("simulated partially published journal")); err != nil { t.Fatal(err) }
		if err := file.Sync(); err != nil { t.Fatal(err) }
		if err := file.Close(); err != nil { t.Fatal(err) }
		if err := os.WriteFile(filepath.Join(dir, "crash-temp.ready"), []byte(filepath.Base(file.Name())), 0600); err != nil { t.Fatal(err) }
		// The parent kills this process after observing the marker. No rename
		// or deferred cleanup runs, matching abrupt process termination.
		select {}
	case "cleanup":
		if err := os.WriteFile(filepath.Join(dir, "cleanup.started"), []byte("started"), 0600); err != nil { t.Fatal(err) }
		release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
		if err != nil { t.Fatal(err) }
		_, cleanupErr := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, time.Now().UTC())
		releaseErr := release()
		if cleanupErr != nil { t.Fatal(cleanupErr) }
		if releaseErr != nil { t.Fatal(releaseErr) }
		if err := os.WriteFile(filepath.Join(dir, "cleanup.completed"), []byte("completed"), 0600); err != nil { t.Fatal(err) }
	case "journal-cleaner":
		for i := 0; i < 20; i++ {
			release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
			if err != nil { t.Fatal(err) }
			_, cleanupErr := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, time.Now().UTC())
			releaseErr := release()
			if cleanupErr != nil { t.Fatal(cleanupErr) }
			if releaseErr != nil { t.Fatal(releaseErr) }
		}
	case "journal-writer":
		id := os.Getenv(walJournalProcessIDEnvV1)
		path := filepath.Join(dir, "shared.journal")
		for i := 0; i < 20; i++ {
			release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
			if err != nil { t.Fatal(err) }
			journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
			if err != nil { _ = release(); t.Fatal(err) }
			if !found { _ = release(); t.Fatal("shared journal disappeared") }
			if journal.OperationID != id { _ = release(); t.Fatalf("operation ID changed: got %q want %q", journal.OperationID, id) }
			journal.UpdatedAt = time.Now().UTC()
			err = writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal)
			releaseErr := release()
			if err != nil { t.Fatal(err) }
			if releaseErr != nil { t.Fatal(releaseErr) }
		}
	default:
		t.Fatalf("unknown helper role %q", role)
	}
	os.Exit(0)
}

func startWALJournalHelperV1(t *testing.T, role, dir, operationID string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALJournalLifecycleGateSubprocessHelperV1$")
	cmd.Env = append(os.Environ(),
		walJournalProcessRoleEnvV1+"="+role,
		walJournalProcessDirEnvV1+"="+dir,
		walJournalProcessIDEnvV1+"="+operationID,
	)
	if err := cmd.Start(); err != nil { t.Fatalf("start %s helper: %v", role, err) }
	return cmd
}

func waitForWALJournalPathV1(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil { return }
		if time.Now().After(deadline) { t.Fatalf("timed out waiting for %s", path) }
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWALWriterLifecycleGateSerializesSeparateProcessesV1(t *testing.T) {
	dir := t.TempDir()
	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)

	contender := startWALJournalHelperV1(t, "contender", dir, "")
	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "contender.acquired")); err == nil {
		t.Fatal("second process acquired lifecycle gate while holder retained it")
	}

	if err := os.WriteFile(filepath.Join(dir, "holder.release"), []byte("release"), 0600); err != nil { t.Fatal(err) }
	if err := holder.Wait(); err != nil { t.Fatalf("holder process: %v", err) }
	waitForWALJournalPathV1(t, filepath.Join(dir, "contender.acquired"), 5*time.Second)
	if err := contender.Wait(); err != nil { t.Fatalf("contender process: %v", err) }
}

func TestWALRecoveryJournalConcurrentProcessUpdatesPreserveOperationIDV1(t *testing.T) {
	dir := t.TempDir()
	id, err := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
	if err != nil { t.Fatal(err) }
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: id,
		MetadataSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID: os.Getpid(),
		RecordedStartTicks: 1,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase: "prepared",
	}
	path := filepath.Join(dir, "shared.journal")
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil { t.Fatal(err) }

	const writers = 8
	commands := make([]*exec.Cmd, 0, writers)
	for i := 0; i < writers; i++ {
		commands = append(commands, startWALJournalHelperV1(t, "journal-writer", dir, id))
	}
	for i, cmd := range commands {
		if err := cmd.Wait(); err != nil { t.Fatalf("writer %d exited with error: %v", i, err) }
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil { t.Fatal(err) }
	if !found { t.Fatal("shared journal missing after concurrent writers") }
	if got.OperationID != id { t.Fatalf("operation ID=%q want %q", got.OperationID, id) }
	if got.Phase != "prepared" { t.Fatalf("phase=%q want prepared", got.Phase) }
	if got.UpdatedAt.Before(got.CreatedAt) { t.Fatalf("updated timestamp regressed: %+v", got) }
	if got.PID != journal.PID || got.RecordedStartTicks != journal.RecordedStartTicks || got.RecordedBootID != journal.RecordedBootID {
		t.Fatalf("journal identity mutated during concurrent writes: %+v", got)
	}
}


func TestWALWriterLifecycleGateReleasesAfterHolderProcessDeathV1(t *testing.T) {
	dir := t.TempDir()
	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)
	contender := startWALJournalHelperV1(t, "contender", dir, "")
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "contender.acquired")); err == nil {
		_ = holder.Process.Kill()
		_ = holder.Wait()
		t.Fatal("contender acquired lifecycle gate before holder process death")
	}
	if err := holder.Process.Kill(); err != nil { t.Fatalf("kill gate holder: %v", err) }
	if err := holder.Wait(); err == nil { t.Fatal("killed holder unexpectedly exited successfully") }
	waitForWALJournalPathV1(t, filepath.Join(dir, "contender.acquired"), 5*time.Second)
	if err := contender.Wait(); err != nil { t.Fatalf("contender after holder death: %v", err) }
}


func TestWALStaleTempCleanupWaitsForActiveLifecycleGateHolderV1(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"blocked-cleanup"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(stale, []byte("partial writer artifact"), 0600); err != nil { t.Fatal(err) }
	old := time.Now().UTC().Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil { t.Fatal(err) }

	holder := startWALJournalHelperV1(t, "holder", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "holder.ready"), 5*time.Second)
	cleaner := startWALJournalHelperV1(t, "cleanup", dir, "")
	waitForWALJournalPathV1(t, filepath.Join(dir, "cleanup.started"), 5*time.Second)

	time.Sleep(150 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "cleanup.completed")); err == nil {
		_ = holder.Process.Kill()
		_ = holder.Wait()
		_ = cleaner.Wait()
		t.Fatal("cleanup completed while another process held the lifecycle gate")
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatalf("stale temp changed before lifecycle gate release: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "holder.release"), []byte("release"), 0600); err != nil { t.Fatal(err) }
	if err := holder.Wait(); err != nil { t.Fatalf("holder process: %v", err) }
	waitForWALJournalPathV1(t, filepath.Join(dir, "cleanup.completed"), 5*time.Second)
	if err := cleaner.Wait(); err != nil { t.Fatalf("cleanup process: %v", err) }
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cleanup did not remove eligible stale temp after gate release: %v", err)
	}
}
