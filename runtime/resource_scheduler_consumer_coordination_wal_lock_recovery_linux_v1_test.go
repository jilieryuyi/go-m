//go:build linux

package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const testResourceRecoveryTaskConsumerWALBootIDV1 = "01234567-89ab-cdef-0123-456789abcdef"

func writeTestResourceRecoveryTaskConsumerWALLockV1(t *testing.T, path string, pid int, ticks uint64) []byte {
	t.Helper()
	raw := []byte("pid=" + strconv.Itoa(pid) + "\nprocess_start_ticks=" + strconv.FormatUint(ticks, 10) + "\nprocess_boot_id=" + testResourceRecoveryTaskConsumerWALBootIDV1 + "\n")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRecoverWALLockV1RequiresExplicitConfirmation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverFileResourceRecoveryTaskConsumerWALLockV1(path, report, false); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockRecoveryConfirmationRequiredV1) {
		t.Fatalf("confirmation error=%v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock was changed without confirmation: %v", err)
	}
}

func TestRecoverWALLockV1QuarantinesProvenExitedOwner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	raw := writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Fatal(err)
	}
	if quarantine == "" {
		t.Fatal("missing quarantine path")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock still exists: %v", err)
	}
	got, err := os.ReadFile(quarantine)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(raw) {
		t.Fatalf("quarantine metadata changed: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)); err != nil {
		t.Fatalf("persistent lifecycle gate missing: %v", err)
	}
	nextWriter, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(path)
	if err != nil {
		t.Fatalf("new writer could not acquire recovered lock path: %v", err)
	}
	if err := nextWriter.release(); err != nil {
		t.Fatalf("release new writer lock: %v", err)
	}
}

func TestRecoverWALLockV1RejectsLiveAndUnknownOwners(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reader resourceRecoveryTaskConsumerWALProcessIdentityReaderV1
	}{
		{name: "live", reader: func(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
			return resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: pid, StartTicks: 100, BootID: testResourceRecoveryTaskConsumerWALBootIDV1, State: 'S'}, nil
		}},
		{name: "unknown", reader: func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
			return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, os.ErrPermission
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.wal.lock")
			writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, tc.reader)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, tc.reader); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockRecoveryNotStaleV1) {
				t.Fatalf("recovery error=%v", err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("lock changed for %s owner: %v", tc.name, err)
			}
		})
	}
}

func TestRecoverWALLockV1RejectsChangedMetadataAndHardLinks(t *testing.T) {
	t.Run("changed metadata", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "events.wal.lock")
		writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
		reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
			return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
		}
		report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
		if err != nil {
			t.Fatal(err)
		}
		writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4243, 101)
		if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader); err == nil {
			t.Fatal("changed lock metadata was accepted")
		}
	})
	t.Run("hard link", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "events.wal.lock")
		writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
		alias := filepath.Join(dir, "alias")
		if err := os.Link(path, alias); err != nil {
			t.Skipf("hard links unavailable: %v", err)
		}
		reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
			return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
		}
		report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader); err == nil {
			t.Fatal("hard-linked lock was accepted")
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("original lock missing: %v", err)
		}
		if _, err := os.Stat(alias); err != nil {
			t.Fatalf("alias missing: %v", err)
		}
	})
}

func TestRecoverWALLockV1PreservesBothNamesWhenQuarantineSyncFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("injected directory sync failure")
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(path, report, reader, func(string) error { return syncErr })
	if !errors.Is(err, syncErr) {
		t.Fatalf("recovery error=%v", err)
	}
	if quarantine == "" {
		t.Fatal("quarantine evidence path was not returned")
	}
	originalInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("original lock not retained: %v", err)
	}
	quarantineInfo, err := os.Lstat(quarantine)
	if err != nil {
		t.Fatalf("quarantine link missing: %v", err)
	}
	if !os.SameFile(originalInfo, quarantineInfo) {
		t.Fatal("original and quarantine names do not reference same inode")
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	journal, found, journalErr := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if journalErr != nil {
		t.Fatal(journalErr)
	}
	if !found || journal.Phase != "quarantined" {
		t.Fatalf("journal after first sync failure: %+v found=%v", journal, found)
	}
}

func TestRecoverWALLockV1ReportsFinalDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("injected final directory sync failure")
	calls := 0
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(path, report, reader, func(string) error {
		calls++
		if calls == 2 {
			return syncErr
		}
		return nil
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("recovery error=%v", err)
	}
	if calls != 2 {
		t.Fatalf("directory sync calls=%d want=2", calls)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock remains after removal: %v", err)
	}
	if _, err := os.Stat(quarantine); err != nil {
		t.Fatalf("quarantine evidence missing: %v", err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	journal, found, journalErr := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if journalErr != nil {
		t.Fatal(journalErr)
	}
	if !found || journal.Phase != "original-removed" {
		t.Fatalf("journal after final sync failure: %+v found=%v", journal, found)
	}
}

func TestRecoverWALLockV1QuarantinesPIDReuseAndBootMismatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		identity resourceRecoveryTaskConsumerWALProcessIdentityV1
		want     ResourceRecoveryTaskConsumerWALLockOwnerStateV1
	}{
		{name: "pid reused", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 4242, StartTicks: 200, BootID: testResourceRecoveryTaskConsumerWALBootIDV1, State: 'S'}, want: ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1},
		{name: "boot mismatch", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 4242, StartTicks: 100, BootID: "fedcba98-7654-3210-fedc-ba9876543210", State: 'S'}, want: ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.wal.lock")
			writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
			reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) { return tc.identity, nil }
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
			if err != nil {
				t.Fatal(err)
			}
			if report.State != tc.want {
				t.Fatalf("state=%q want=%q", report.State, tc.want)
			}
			quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(quarantine); err != nil {
				t.Fatalf("quarantine missing: %v", err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("original lock remains: %v", err)
			}
		})
	}
}

func TestRecoverWALLockV1WaitsForWriterLifecycleGate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
		result <- err
	}()
	select {
	case err := <-result:
		_ = release()
		t.Fatalf("recovery entered while writer lifecycle gate was held: %v", err)
	case <-time.After(75 * time.Millisecond):
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("recovery after gate release: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("recovery did not proceed after lifecycle gate release")
	}
}

func TestRecoverWALLockV1ResumesAfterFirstDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("crash-window sync failure")
	first, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(path, report, reader, func(string) error { return syncErr })
	if !errors.Is(err, syncErr) {
		t.Fatalf("first recovery error=%v", err)
	}
	if first == "" {
		t.Fatal("first recovery did not return quarantine path")
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	before, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || before.Phase != "quarantined" || !validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(before.OperationID) {
		t.Fatalf("invalid pre-retry journal: %+v found=%v", before, found)
	}
	retried, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Fatalf("retry after quarantine creation: %v", err)
	}
	if retried != first {
		t.Fatalf("retry quarantine=%q first=%q", retried, first)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock remains after retry: %v", err)
	}
	if _, err := os.Stat(retried); err != nil {
		t.Fatalf("quarantine evidence missing after retry: %v", err)
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || after.Phase != "complete" || after.OperationID != before.OperationID {
		t.Fatalf("operation identity changed across retry: before=%+v after=%+v", before, after)
	}
	if after.CreatedAt.IsZero() || after.PreparedAt.IsZero() || after.QuarantinedAt.IsZero() || after.OriginalRemovedAt.IsZero() || after.CompletedAt.IsZero() || after.UpdatedAt.Before(after.CompletedAt) {
		t.Fatalf("incomplete phase timestamps: %+v", after)
	}
}

func TestRecoverWALLockV1ResumesAfterFinalDirectorySyncFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("final sync failure")
	calls := 0
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(path, report, reader, func(string) error {
		calls++
		if calls == 2 {
			return syncErr
		}
		return nil
	})
	if !errors.Is(err, syncErr) {
		t.Fatalf("first recovery error=%v", err)
	}
	retried, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Fatalf("retry after original unlink: %v", err)
	}
	if retried != quarantine {
		t.Fatalf("retry quarantine=%q original=%q", retried, quarantine)
	}
}

func TestWALRecoveryJournalPhaseUpdatesInheritPersistedTimestampsV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	now := time.Now().UTC().Truncate(time.Microsecond)
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID:        "0123456789abcdef0123456789abcdef",
		CreatedAt:          now,
		UpdatedAt:          now,
		PreparedAt:         now,
		MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}

	journal.Phase = "quarantined"
	journal.QuarantineName = "events.wal.lock.quarantine.0123456789abcdef0123456789abcdef"
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatalf("write quarantined phase from unchanged caller value: %v", err)
	}
	quarantined, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil || !found {
		t.Fatalf("read quarantined phase: found=%v err=%v", found, err)
	}
	if quarantined.QuarantinedAt.IsZero() {
		t.Fatal("quarantined_at was not persisted")
	}

	journal.Phase = "original-removed"
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatalf("write original-removed phase without copying persisted timestamp into caller: %v", err)
	}
	removed, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil || !found {
		t.Fatalf("read original-removed phase: found=%v err=%v", found, err)
	}
	if !removed.QuarantinedAt.Equal(quarantined.QuarantinedAt) || removed.OriginalRemovedAt.IsZero() {
		t.Fatalf("phase timestamps after removal = quarantined:%s removed:%s", removed.QuarantinedAt, removed.OriginalRemovedAt)
	}

	journal.Phase = "complete"
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatalf("write complete phase without copying persisted timestamps into caller: %v", err)
	}
	complete, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil || !found {
		t.Fatalf("read complete phase: found=%v err=%v", found, err)
	}
	if !complete.QuarantinedAt.Equal(removed.QuarantinedAt) ||
		!complete.OriginalRemovedAt.Equal(removed.OriginalRemovedAt) ||
		complete.CompletedAt.IsZero() {
		t.Fatalf("phase timestamps after completion changed: quarantined=%s original_removed=%s completed=%s",
			complete.QuarantinedAt, complete.OriginalRemovedAt, complete.CompletedAt)
	}
}

func TestRecoverWALLockV1WritesDurablePhaseJournal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("recovery journal not found")
	}
	if journal.Phase != "complete" {
		t.Fatalf("journal phase=%q want complete", journal.Phase)
	}
	if journal.QuarantineName != filepath.Base(quarantine) {
		t.Fatalf("journal quarantine=%q want %q", journal.QuarantineName, filepath.Base(quarantine))
	}
	if journal.MetadataSHA256 != report.MetadataSHA256 || journal.PID != report.PID || journal.RecordedStartTicks != report.RecordedStartTicks || journal.RecordedBootID != report.RecordedBootID {
		t.Fatal("journal identity differs from inspected lock identity")
	}
}

func TestWALRecoveryJournalRejectsSymlinkAndMalformedContent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("not a journal"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "journal-link")
	if err := os.Symlink(target, link); err == nil {
		if _, _, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(link); err == nil {
			t.Fatal("symlink journal was accepted")
		}
	}
	bad := filepath.Join(dir, "bad-journal")
	if err := os.WriteFile(bad, []byte("{\"version\":1,\"unexpected\":true}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(bad); err == nil {
		t.Fatal("journal with unknown fields was accepted")
	}
	unsafe := filepath.Join(dir, "unsafe-prepared-journal")
	payload := `{"version":1,"metadata_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","pid":4242,"recorded_start_ticks":100,"recorded_boot_id":"01234567-89ab-cdef-0123-456789abcdef","phase":"prepared","quarantine_name":"../outside"}`
	if err := os.WriteFile(unsafe, []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(unsafe); err == nil {
		t.Fatal("prepared journal with path traversal name was accepted")
	}
}

func TestWALRecoveryJournalPreparedPhaseAllowsNoQuarantine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		t.Fatal(err)
	}
	if !found || got.Phase != "prepared" || got.QuarantineName != "" {
		t.Fatalf("unexpected prepared journal: %+v found=%v", got, found)
	}
}

func TestWALRecoveryJournalRejectsMalformedDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		MetadataSHA256:     "../../outside",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
		t.Fatal("malformed digest was accepted")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal created for invalid digest: %v", err)
	}
}

func TestWALRecoveryRejectsMultipleQuarantineAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	first := path + ".quarantine.first"
	second := path + ".quarantine.second"
	if err := os.Link(path, first); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, second); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := findResourceRecoveryTaskConsumerWALLockQuarantineLinkV1(path, info, 3); err == nil {
		t.Fatal("multiple quarantine aliases were accepted")
	}
}

func TestRecoverWALLockV1RebuildsMissingQuarantineAfterUncertainJournalSync(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		MetadataSHA256:     report.MetadataSHA256,
		PID:                report.PID,
		RecordedStartTicks: report.RecordedStartTicks,
		RecordedBootID:     report.RecordedBootID,
		Phase:              "quarantined",
		QuarantineName:     filepath.Base(path) + ".quarantine.lost",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatal(err)
	}
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(quarantine) == journal.QuarantineName {
		t.Fatal("recovery reused missing quarantine name")
	}
	got, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || got.Phase != "complete" || got.QuarantineName != filepath.Base(quarantine) {
		t.Fatalf("journal not reconciled: %+v found=%v", got, found)
	}
}

func TestInspectWALRecoveryJournalV1ReturnsReadOnlyAuditReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err != nil {
		t.Fatal(err)
	}
	report, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, owner.MetadataSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("journal query returned not found")
	}
	if report.OperationID == "" || report.Phase != "complete" || report.QuarantineName == "" || report.PID != owner.PID || report.MetadataSHA256 != owner.MetadataSHA256 {
		t.Fatalf("unexpected audit report: %+v", report)
	}
	if report.CreatedAt.IsZero() || report.PreparedAt.IsZero() || report.QuarantinedAt.IsZero() || report.OriginalRemovedAt.IsZero() || report.CompletedAt.IsZero() {
		t.Fatalf("audit report is missing phase timestamps: %+v", report)
	}
	missing, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	if found || missing.OperationID != "" {
		t.Fatalf("unexpected missing journal result: %+v found=%v", missing, found)
	}
	if _, _, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, "../../bad"); err == nil {
		t.Fatal("invalid fingerprint was accepted")
	}
}

func TestWALRecoveryJournalRejectsIncompleteCompletedPhase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid-complete-journal")
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "complete",
		QuarantineName:     "events.wal.lock.quarantine.test",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
		t.Fatal("completed journal without prior phase timestamps was persisted")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid completed journal exists: %v", err)
	}
}

func TestRecoverWALLockV1MigratesLegacyJournalWithoutLosingRecoveryState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	legacy := `{"version":1,"metadata_sha256":"` + owner.MetadataSHA256 + `","pid":4242,"recorded_start_ticks":100,"recorded_boot_id":"` + testResourceRecoveryTaskConsumerWALBootIDV1 + `","phase":"prepared"}`
	if err := os.WriteFile(journalPath, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	before, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, owner.MetadataSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if !found || before.OperationID != "" || !before.CreatedAt.IsZero() {
		t.Fatalf("legacy query should not mutate or invent audit fields: %+v", before)
	}
	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err != nil {
		t.Fatal(err)
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || after.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || after.OperationID == "" || !after.TimestampsEstimated || after.Phase != "complete" {
		t.Fatalf("legacy journal was not migrated and completed: %+v found=%v", after, found)
	}
	if after.MetadataSHA256 != owner.MetadataSHA256 || after.PID != owner.PID || after.RecordedStartTicks != owner.RecordedStartTicks || after.RecordedBootID != owner.RecordedBootID {
		t.Fatalf("legacy identity changed during migration: %+v", after)
	}
}

// TestMigrateWALRecoveryJournalV1PreservesEveryLegacyPhase verifies that
// migration assigns estimates only to phases already reached. Version 1 did
// not persist timestamps, so all estimates share one migration instant.
func TestMigrateWALRecoveryJournalV1PreservesEveryLegacyPhase(t *testing.T) {
	for _, tc := range []struct {
		phase           string
		wantQuarantined bool
		wantRemoved     bool
		wantCompleted   bool
	}{
		{phase: "prepared"},
		{phase: "quarantined", wantQuarantined: true},
		{phase: "original-removed", wantQuarantined: true, wantRemoved: true},
		{phase: "complete", wantQuarantined: true, wantRemoved: true, wantCompleted: true},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			legacy := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
				Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1,
				MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				PID:                4242,
				RecordedStartTicks: 100,
				RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
				Phase:              tc.phase,
			}
			if tc.phase != "prepared" {
				legacy.QuarantineName = "events.wal.lock.quarantine.legacy"
			}
			got, err := migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(legacy)
			if err != nil {
				t.Fatal(err)
			}
			if got.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 ||
				!validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(got.OperationID) ||
				!got.TimestampsEstimated {
				t.Fatalf("migration metadata is incomplete: %+v", got)
			}
			if got.CreatedAt.IsZero() || got.PreparedAt.IsZero() || got.UpdatedAt.IsZero() ||
				got.CreatedAt != got.PreparedAt || got.PreparedAt != got.UpdatedAt {
				t.Fatalf("migration instant is not consistently recorded: %+v", got)
			}
			if got.QuarantinedAt.IsZero() != !tc.wantQuarantined ||
				got.OriginalRemovedAt.IsZero() != !tc.wantRemoved ||
				got.CompletedAt.IsZero() != !tc.wantCompleted {
				t.Fatalf("estimated timestamps do not match legacy phase %q: %+v", tc.phase, got)
			}
			if got.MetadataSHA256 != legacy.MetadataSHA256 || got.PID != legacy.PID ||
				got.RecordedStartTicks != legacy.RecordedStartTicks ||
				got.RecordedBootID != legacy.RecordedBootID ||
				got.Phase != legacy.Phase || got.QuarantineName != legacy.QuarantineName {
				t.Fatalf("migration changed legacy recovery identity/state: before=%+v after=%+v", legacy, got)
			}
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(filepath.Join(t.TempDir(), "journal.json"), got); err != nil {
				t.Fatalf("migrated phase is not persistable: %v", err)
			}
		})
	}
}

func TestMigrateWALRecoveryJournalV1RejectsUnknownPhase(t *testing.T) {
	legacy := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1,
		MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "unknown",
	}
	if _, err := migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(legacy); err == nil {
		t.Fatal("unknown legacy phase was migrated")
	}
}

type failingWALRecoveryJournalFileV1 struct {
	resourceRecoveryTaskConsumerWALJournalFileV1
	failAt string
}

func (f failingWALRecoveryJournalFileV1) Chmod(mode os.FileMode) error {
	if f.failAt == "chmod" {
		return errors.New("injected chmod failure")
	}
	return f.resourceRecoveryTaskConsumerWALJournalFileV1.Chmod(mode)
}
func (f failingWALRecoveryJournalFileV1) Write(data []byte) (int, error) {
	if f.failAt == "write" {
		return 0, errors.New("injected write failure")
	}
	if f.failAt == "short-write" {
		return len(data) - 1, nil
	}
	return f.resourceRecoveryTaskConsumerWALJournalFileV1.Write(data)
}
func (f failingWALRecoveryJournalFileV1) Sync() error {
	if f.failAt == "file-sync" {
		return errors.New("injected file sync failure")
	}
	return f.resourceRecoveryTaskConsumerWALJournalFileV1.Sync()
}
func (f failingWALRecoveryJournalFileV1) Close() error {
	if f.failAt == "close" {
		_ = f.resourceRecoveryTaskConsumerWALJournalFileV1.Close()
		return errors.New("injected close failure")
	}
	return f.resourceRecoveryTaskConsumerWALJournalFileV1.Close()
}

func validPreparedWALRecoveryJournalFixtureV1() resourceRecoveryTaskConsumerWALLockRecoveryJournalV1 {
	now := time.Now().UTC()
	return resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now,
		MetadataSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "prepared",
	}
}

func TestWALRecoveryJournalAtomicWriteFailuresPreserveOldRecordV1(t *testing.T) {
	for _, failAt := range []string{"create", "chmod", "write", "short-write", "file-sync", "close", "rename"} {
		t.Run(failAt, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "journal.json")
			previous := validPreparedWALRecoveryJournalFixtureV1()
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, previous); err != nil {
				t.Fatal(err)
			}
			old, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			next := previous
			next.Phase = "quarantined"
			next.QuarantineName = "events.wal.lock.quarantine.test"
			next.QuarantinedAt = time.Now().UTC()
			next.UpdatedAt = next.QuarantinedAt
			ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
			ops.CreateTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
				if failAt == "create" {
					return nil, errors.New("injected create failure")
				}
				f, err := os.CreateTemp(dir, pattern)
				if err != nil {
					return nil, err
				}
				return failingWALRecoveryJournalFileV1{resourceRecoveryTaskConsumerWALJournalFileV1: f, failAt: failAt}, nil
			}
			if failAt == "rename" {
				ops.Rename = func(string, string) error {
					return errors.New("injected rename failure")
				}
			}
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, next, ops); err == nil {
				t.Fatal("injected failure was not returned")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(old) {
				t.Fatalf("old journal changed before rename: %q", got)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "journal.json" {
				t.Fatalf("temporary journal was not cleaned up: %+v", entries)
			}
		})
	}
}

func TestWALRecoveryJournalDirectorySyncFailureLeavesNewRecordVisibleV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.json")
	previous := validPreparedWALRecoveryJournalFixtureV1()
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, previous); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next := previous
	next.Phase = "quarantined"
	next.QuarantineName = "events.wal.lock.quarantine.test"
	next.QuarantinedAt = time.Now().UTC()
	next.UpdatedAt = next.QuarantinedAt
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	syncErr := errors.New("injected directory sync failure")
	ops.SyncDirectory = func(string) error { return syncErr }
	err = writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, next, ops)
	if !errors.Is(err, syncErr) {
		t.Fatalf("directory sync error=%v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) == string(old) {
		t.Fatal("renamed journal was not visible after directory sync failure")
	}
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		t.Fatal(err)
	}
	if !found || journal.Phase != "prepared" || journal.OperationID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("visible replacement is not a valid new journal: %+v found=%v", journal, found)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "journal.json" {
		t.Fatalf("post-rename failure left temporary artifacts: %+v", entries)
	}
}

func TestRecoverWALLockV1ResumesVisibleV2AfterMigrationDirectorySyncUncertainty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	legacy := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1,
		MetadataSHA256:     owner.MetadataSHA256,
		PID:                owner.PID,
		RecordedStartTicks: owner.RecordedStartTicks,
		RecordedBootID:     owner.RecordedBootID,
		Phase:              "prepared",
	}
	legacyBytes, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journalPath, legacyBytes, 0600); err != nil {
		t.Fatal(err)
	}
	migrated, err := migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(legacy)
	if err != nil {
		t.Fatal(err)
	}
	syncErr := errors.New("migration directory sync uncertain")
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	ops.SyncDirectory = func(string) error { return syncErr }
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(journalPath, migrated, ops); !errors.Is(err, syncErr) {
		t.Fatalf("migration write error=%v", err)
	}
	visible, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || visible.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || visible.Phase != "prepared" {
		t.Fatalf("expected visible V2 prepared journal after uncertain sync: %+v found=%v", visible, found)
	}
	operationID := visible.OperationID
	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err != nil {
		t.Fatalf("restart did not resume visible V2 journal: %v", err)
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || after.Phase != "complete" || after.OperationID != operationID {
		t.Fatalf("restart lost operation identity or failed to complete: before=%+v after=%+v found=%v", visible, after, found)
	}
	if !after.TimestampsEstimated {
		t.Fatalf("restart lost the migration timestamp provenance: %+v", after)
	}
}

func TestWALRecoveryJournalMigrationPreRenameFailurePreservesLegacyAndCanRetryV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.json")
	legacy := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:            resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1,
		MetadataSHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID:                4242,
		RecordedStartTicks: 100,
		RecordedBootID:     testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:              "prepared",
	}
	legacyBytes, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, legacyBytes, 0600); err != nil {
		t.Fatal(err)
	}

	migrated, err := migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(legacy)
	if err != nil {
		t.Fatal(err)
	}
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	renameErr := errors.New("injected pre-publication rename failure")
	ops.Rename = func(string, string) error { return renameErr }
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, migrated, ops); !errors.Is(err, renameErr) {
		t.Fatalf("expected injected rename failure, got %v", err)
	}

	afterFailure, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		t.Fatal(err)
	}
	if !found || afterFailure.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 ||
		afterFailure.Phase != legacy.Phase || afterFailure.MetadataSHA256 != legacy.MetadataSHA256 {
		t.Fatalf("pre-rename failure did not preserve readable V1 journal: %+v found=%v", afterFailure, found)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "journal.json" {
		t.Fatalf("failed migration left temporary files: %+v", entries)
	}

	// A fresh process may create a new migration ID because no V2 record was
	// published. The invariant is that only one ID becomes durable.
	retried, err := migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(afterFailure)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, retried); err != nil {
		t.Fatalf("retry migration failed: %v", err)
	}
	published, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		t.Fatal(err)
	}
	if !found || published.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 ||
		published.OperationID != retried.OperationID || published.Phase != "prepared" || !published.TimestampsEstimated {
		t.Fatalf("retry did not publish exactly one valid V2 migration: %+v found=%v", published, found)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "journal.json" {
		t.Fatalf("successful retry left temporary files: %+v", entries)
	}
}

func TestRecoverWALLockV1ConcurrentCallsAreSerializedAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 8
	start := make(chan struct{})
	type result struct {
		path string
		err  error
	}
	results := make(chan result, workers)
	var ready sync.WaitGroup
	ready.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			ready.Done()
			<-start
			quarantine, recoverErr := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader)
			results <- result{path: quarantine, err: recoverErr}
		}()
	}
	ready.Wait()
	close(start)

	var canonical string
	for i := 0; i < workers; i++ {
		got := <-results
		if got.err != nil {
			t.Errorf("concurrent recovery failed: %v", got.err)
			continue
		}
		if got.path == "" {
			t.Error("successful recovery returned an empty quarantine path")
			continue
		}
		if canonical == "" {
			canonical = got.path
		} else if got.path != canonical {
			t.Errorf("concurrent recovery produced multiple quarantine paths: %q and %q", canonical, got.path)
		}
	}
	if canonical == "" {
		t.Fatal("no recovery invocation completed successfully")
	}

	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || journal.Phase != "complete" || journal.QuarantineName != filepath.Base(canonical) {
		t.Fatalf("concurrent recovery did not converge on one completed journal: %+v found=%v", journal, found)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original WAL lock still exists after recovery: err=%v", err)
	}
	info, err := os.Lstat(canonical)
	if err != nil {
		t.Fatalf("canonical quarantine evidence is missing: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("quarantine evidence has unsafe file mode: %v", info.Mode())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	quarantineCount := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), filepath.Base(path)+".quarantine.") {
			quarantineCount++
		}
	}
	if quarantineCount != 1 {
		t.Fatalf("expected exactly one quarantine link after concurrent recovery, got %d (%+v)", quarantineCount, entries)
	}
}

func TestRecoverWALLockV1RejectsRecordedQuarantineNameOccupiedByOtherInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	raw := writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	occupiedName := filepath.Base(path) + ".quarantine.reserved"
	occupiedPath := filepath.Join(dir, occupiedName)
	occupiedBytes := []byte("not the WAL lock inode")
	if err := os.WriteFile(occupiedPath, occupiedBytes, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now, QuarantinedAt: now,
		MetadataSHA256: owner.MetadataSHA256, PID: owner.PID,
		RecordedStartTicks: owner.RecordedStartTicks, RecordedBootID: owner.RecordedBootID,
		Phase: "quarantined", QuarantineName: occupiedName,
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatal(err)
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err == nil {
		t.Fatal("recovery accepted a recorded quarantine name occupied by another inode")
	}
	gotLock, err := os.ReadFile(path)
	if err != nil || string(gotLock) != string(raw) {
		t.Fatalf("original lock changed: err=%v bytes=%q", err, gotLock)
	}
	gotOccupied, err := os.ReadFile(occupiedPath)
	if err != nil || string(gotOccupied) != string(occupiedBytes) {
		t.Fatalf("unrelated occupant changed: err=%v bytes=%q", err, gotOccupied)
	}
}

func TestRecoverWALLockV1RejectsMultipleQuarantineLinksToPinnedInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	first := path + ".quarantine.one"
	second := path + ".quarantine.two"
	if err := os.Link(path, first); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, second); err != nil {
		t.Fatal(err)
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err == nil {
		t.Fatal("recovery accepted multiple quarantine links to one inode")
	}
	for _, name := range []string{path, first, second} {
		if _, err := os.Lstat(name); err != nil {
			t.Errorf("recovery unexpectedly removed evidence %q: %v", name, err)
		}
	}
}

func TestRecoverWALLockV1DoesNotCompleteWhenQuarantineEvidenceIsMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	quarantineName := filepath.Base(path) + ".quarantine.missing"
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now, QuarantinedAt: now,
		MetadataSHA256: owner.MetadataSHA256, PID: owner.PID,
		RecordedStartTicks: owner.RecordedStartTicks, RecordedBootID: owner.RecordedBootID,
		Phase: "quarantined", QuarantineName: quarantineName,
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err == nil {
		t.Fatal("recovery completed despite missing quarantine evidence")
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || after.Phase != "quarantined" || after.OperationID != journal.OperationID {
		t.Fatalf("missing evidence incorrectly advanced journal: %+v found=%v", after, found)
	}
}

func TestRecoverWALLockV1RejectsOriginalLockReappearingAfterCompleteJournal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	raw := writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	quarantineName := filepath.Base(path) + ".quarantine.completed"
	quarantinePath := filepath.Join(dir, quarantineName)
	if err := os.Link(path, quarantinePath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now,
		QuarantinedAt: now, OriginalRemovedAt: now, CompletedAt: now,
		MetadataSHA256: owner.MetadataSHA256, PID: owner.PID,
		RecordedStartTicks: owner.RecordedStartTicks, RecordedBootID: owner.RecordedBootID,
		Phase: "complete", QuarantineName: quarantineName,
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatal(err)
	}
	// Simulate an unexpected external recreation of the original pathname.
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, owner, reader); err == nil {
		t.Fatal("recovery accepted an original lock reappearing after complete")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("reappeared original lock was modified: err=%v", err)
	}
	if _, err := os.Lstat(quarantinePath); err != nil {
		t.Fatalf("quarantine evidence was modified or removed: %v", err)
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if !found || after.Phase != "complete" || after.OperationID != journal.OperationID {
		t.Fatalf("complete journal changed after inconsistent reappearance: %+v found=%v", after, found)
	}
}

func TestWALRecoveryJournalRejectsPhaseRegressionV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock.recovery.json")
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: strings.Repeat("a", 32),
		CreatedAt:   now, UpdatedAt: now, PreparedAt: now,
		MetadataSHA256: strings.Repeat("b", 64),
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}

	journal.Phase = "quarantined"
	journal.QuarantineName = "lock.quarantine." + strings.Repeat("c", 32)
	journal.QuarantinedAt = now.Add(time.Second)
	journal.UpdatedAt = now.Add(2 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}

	journal.Phase = "prepared"
	journal.QuarantineName = ""
	journal.QuarantinedAt = time.Time{}
	journal.UpdatedAt = now.Add(3 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
		t.Fatal("accepted recovery journal phase regression")
	}
}

func TestWALRecoveryJournalRejectsIdentityAndQuarantineMutationV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock.recovery.json")
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: strings.Repeat("d", 32),
		CreatedAt:   now, UpdatedAt: now, PreparedAt: now,
		MetadataSHA256: strings.Repeat("e", 64),
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}

	changed := journal
	changed.OperationID = strings.Repeat("f", 32)
	changed.UpdatedAt = now.Add(time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, changed); err == nil {
		t.Fatal("accepted recovery operation ID mutation")
	}

	changed = journal
	changed.Phase = "quarantined"
	changed.QuarantineName = "lock.quarantine." + strings.Repeat("1", 32)
	changed.QuarantinedAt = now.Add(time.Second)
	changed.UpdatedAt = now.Add(2 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, changed); err != nil {
		t.Fatal(err)
	}

	changed.QuarantineName = "lock.quarantine." + strings.Repeat("2", 32)
	changed.QuarantinedAt = now.Add(3 * time.Second)
	changed.UpdatedAt = now.Add(4 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, changed); err == nil {
		t.Fatal("accepted quarantine evidence name mutation")
	}
}

func TestWALRecoveryJournalRejectsUpdatedAtRegressionV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock.recovery.json")
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: strings.Repeat("9", 32),
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now.Add(time.Hour),
		MetadataSHA256: strings.Repeat("8", 64),
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}
	journal.UpdatedAt = now.Add(30 * time.Minute)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
		t.Fatal("accepted updated_at regression")
	}
}

func TestWALRecoveryJournalRejectsRecordedPhaseTimestampMutationV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock.recovery.json")
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: strings.Repeat("7", 32),
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now,
		MetadataSHA256: strings.Repeat("6", 64),
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}
	journal.Phase = "quarantined"
	journal.QuarantineName = "lock.quarantine." + strings.Repeat("5", 32)
	journal.QuarantinedAt = now.Add(time.Second)
	journal.UpdatedAt = now.Add(2 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatal(err)
	}
	journal.QuarantinedAt = now.Add(3 * time.Second)
	journal.UpdatedAt = now.Add(4 * time.Second)
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
		t.Fatal("accepted mutation of a previously recorded phase timestamp")
	}
}

func TestWALRecoveryJournalRejectsUpdatedAtBeforeRecordedPhaseV1(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name            string
		phase           string
		quarantined     time.Time
		originalRemoved time.Time
	}{
		{name: "quarantined", phase: "quarantined", quarantined: now.Add(2 * time.Hour)},
		{name: "original-removed", phase: "original-removed", quarantined: now.Add(time.Hour), originalRemoved: now.Add(2 * time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
				Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
				OperationID: strings.Repeat("a", 32),
				CreatedAt:   now, PreparedAt: now, UpdatedAt: now.Add(time.Hour),
				MetadataSHA256: strings.Repeat("b", 64),
				PID:            4242, RecordedStartTicks: 100,
				RecordedBootID:    testResourceRecoveryTaskConsumerWALBootIDV1,
				Phase:             tc.phase,
				QuarantineName:    "events.wal.lock.quarantine." + strings.Repeat("c", 32),
				QuarantinedAt:     tc.quarantined,
				OriginalRemovedAt: tc.originalRemoved,
			}
			path := filepath.Join(t.TempDir(), "lock.recovery.json")
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err == nil {
				t.Fatal("writer accepted updated_at before a recorded phase timestamp")
			}
		})
	}
}

func TestReadWALRecoveryJournalRejectsUpdatedAtBeforeRecordedPhaseV1(t *testing.T) {
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version:     resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: strings.Repeat("d", 32),
		CreatedAt:   now, PreparedAt: now, UpdatedAt: now.Add(time.Hour),
		MetadataSHA256: strings.Repeat("e", 64),
		PID:            4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase:          "quarantined",
		QuarantineName: "events.wal.lock.quarantine." + strings.Repeat("f", 32),
		QuarantinedAt:  now.Add(2 * time.Hour),
	}
	data, err := json.Marshal(journal)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "lock.recovery.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path); err == nil || found {
		t.Fatalf("reader accepted updated_at before recorded phase timestamp: found=%v err=%v", found, err)
	}
}

func TestRecoverWALLockV1AbortsBeforeJournalMutationWhenTempCleanupSyncFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	raw := writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}

	tempPath := filepath.Join(dir, resourceRecoveryTaskConsumerWALJournalTempPrefixV1+"stale"+resourceRecoveryTaskConsumerWALJournalTempSuffixV1)
	if err := os.WriteFile(tempPath, []byte("stale partial journal"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(tempPath, old, old); err != nil {
		t.Fatal(err)
	}

	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
	syncFailure := errors.New("injected cleanup directory sync failure")
	_, err = recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(
		path,
		owner,
		reader,
		func(string) error { return nil },
		resourceRecoveryTaskConsumerWALRecoveryHooksV1{
			SyncPinnedDirectory: func(*os.File) error { return syncFailure },
		},
	)
	if !errors.Is(err, syncFailure) {
		t.Fatalf("recovery error=%v; want injected cleanup sync failure", err)
	}

	got, readErr := os.ReadFile(path)
	if readErr != nil || string(got) != string(raw) {
		t.Fatalf("original lock changed before cleanup durability was established: readErr=%v", readErr)
	}
	if _, statErr := os.Lstat(journalPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("recovery journal was published despite cleanup sync failure: %v", statErr)
	}
}

func TestRecoverWALLockV1KeepsDestructiveOperationsInPinnedDirectoryAfterReplacementV1(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "wal")
	moved := filepath.Join(root, "wal-original")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	replaced := false
	syncPinned := func(p string) error {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		return errors.Join(f.Sync(), f.Close())
	}
	hooks := resourceRecoveryTaskConsumerWALRecoveryHooksV1{
		AfterQuarantineLink: func(string) error {
			if replaced {
				return nil
			}
			if err := os.Rename(directory, moved); err != nil {
				return err
			}
			if err := os.Mkdir(directory, 0700); err != nil {
				return err
			}
			replaced = true
			return nil
		},
	}
	_, err = recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, report, reader, syncPinned, hooks)
	if err == nil || !strings.Contains(err.Error(), "directory pathname changed during transaction") {
		t.Fatalf("recovery error=%v, want pinned-directory replacement report", err)
	}
	if _, err := os.Lstat(filepath.Join(moved, filepath.Base(path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock should be removed from pinned directory: %v", err)
	}
	entries, err := os.ReadDir(moved)
	if err != nil {
		t.Fatal(err)
	}
	var quarantineName string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), filepath.Base(path)+".quarantine.") {
			quarantineName = entry.Name()
		}
	}
	if quarantineName == "" {
		t.Fatal("quarantine evidence missing from pinned original directory")
	}
	if _, err := os.Stat(filepath.Join(directory, quarantineName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement directory unexpectedly received quarantine evidence: %v", err)
	}
	journalPath := filepath.Join(moved, filepath.Base(resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)))
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil || !found {
		t.Fatalf("read journal in pinned original directory: found=%v err=%v", found, err)
	}
	if journal.Phase != "complete" {
		t.Fatalf("journal phase=%q want complete", journal.Phase)
	}
}

func TestRecoverWALLockV1CleansTempsThroughSamePinnedDirectoryV1(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "wal")
	moved := filepath.Join(root, "wal-original")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	tempName := resourceRecoveryTaskConsumerWALJournalTempPrefixV1 + "stale" + resourceRecoveryTaskConsumerWALJournalTempSuffixV1
	tempPath := filepath.Join(directory, tempName)
	if err := os.WriteFile(tempPath, []byte("stale-original"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(tempPath, old, old); err != nil {
		t.Fatal(err)
	}

	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		t.Fatal(err)
	}
	replaced := false
	hooks := resourceRecoveryTaskConsumerWALRecoveryHooksV1{
		AfterDirectoryPin: func() error {
			if err := os.Rename(directory, moved); err != nil {
				return err
			}
			if err := os.Mkdir(directory, 0700); err != nil {
				return err
			}
			if _, err := os.Lstat(filepath.Join(moved, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)); err != nil {
				return err
			}
			if _, err := os.Lstat(filepath.Join(directory, resourceRecoveryTaskConsumerWALWriterLifecycleGateNameV1)); !errors.Is(err, os.ErrNotExist) {
				return errors.New("replacement directory unexpectedly contains lifecycle gate")
			}
			if err := os.WriteFile(filepath.Join(directory, tempName), []byte("replacement-must-survive"), 0600); err != nil {
				return err
			}
			replaced = true
			return nil
		},
	}
	_, err = recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, report, reader, syncResourceRecoveryTaskConsumerWALDirectoryV1, hooks)
	if !replaced {
		t.Fatal("directory replacement hook did not run")
	}
	if err == nil || !strings.Contains(err.Error(), "directory pathname changed during transaction") {
		t.Fatalf("recovery error=%v, want final pathname replacement report", err)
	}
	if _, err := os.Lstat(filepath.Join(moved, tempName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale temp in pinned original directory should be removed: %v", err)
	}
	replacementTemp := filepath.Join(directory, tempName)
	contents, err := os.ReadFile(replacementTemp)
	if err != nil {
		t.Fatalf("replacement temp must remain untouched: %v", err)
	}
	if string(contents) != "replacement-must-survive" {
		t.Fatalf("replacement temp contents=%q", contents)
	}
	if _, err := os.Lstat(filepath.Join(moved, filepath.Base(path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original lock should be removed from pinned directory: %v", err)
	}
	entries, err := os.ReadDir(moved)
	if err != nil {
		t.Fatal(err)
	}
	foundQuarantine, foundJournal := false, false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), filepath.Base(path)+".quarantine.") {
			foundQuarantine = true
		}
		if strings.HasPrefix(entry.Name(), filepath.Base(path)+".recovery.") && strings.HasSuffix(entry.Name(), ".json") {
			foundJournal = true
		}
	}
	if !foundQuarantine || !foundJournal {
		t.Fatalf("pinned directory recovery evidence incomplete: quarantine=%v journal=%v", foundQuarantine, foundJournal)
	}
}
