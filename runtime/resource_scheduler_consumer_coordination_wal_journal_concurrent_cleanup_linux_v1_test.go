//go:build linux

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWALJournalConcurrentWritersAndCleanupPreservePublishedJournalV1(t *testing.T) {
	dir := t.TempDir()
	id, err := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
	if err != nil { t.Fatal(err) }
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: id,
		MetadataSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		PID: os.Getpid(),
		RecordedStartTicks: 1,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase: "prepared",
	}
	path := filepath.Join(dir, "shared.journal")
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil { t.Fatal(err) }

	// Seed one eligible orphan. The cleaner may remove this file, but must
	// never mistake the live writer's newly-created temp for an old orphan.
	orphan := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"old-orphan"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(orphan, []byte("orphan"), 0600); err != nil { t.Fatal(err) }
	old := time.Now().UTC().Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(orphan, old, old); err != nil { t.Fatal(err) }

	const writers = 6
	commands := make([]*os.Process, 0, writers+2)
	for i := 0; i < writers; i++ {
		cmd := startWALJournalHelperV1(t, "journal-writer", dir, id)
		commands = append(commands, cmd.Process)
	}
	for i := 0; i < 2; i++ {
		cmd := startWALJournalHelperV1(t, "journal-cleaner", dir, "")
		commands = append(commands, cmd.Process)
	}
	for i, process := range commands {
		if _, err := process.Wait(); err != nil { t.Fatalf("worker %d wait failed: %v", i, err) }
	}

	if _, err := os.Lstat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("eligible orphan survived concurrent cleanup: %v", err)
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil { t.Fatal(err) }
	if !found { t.Fatal("published journal disappeared during concurrent cleanup") }
	if got.OperationID != id { t.Fatalf("operation ID=%q want %q", got.OperationID, id) }
	if got.Phase != "prepared" { t.Fatalf("phase=%q want prepared", got.Phase) }
	if got.UpdatedAt.Before(got.CreatedAt) { t.Fatalf("journal timestamp regressed: %+v", got) }
}
