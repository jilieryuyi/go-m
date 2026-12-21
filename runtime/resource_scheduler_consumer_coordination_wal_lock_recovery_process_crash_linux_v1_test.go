//go:build linux

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
	"path/filepath"
	"testing"
)

const (
	walRecoveryCrashStageEnvV1 = "GO_M_WAL_RECOVERY_CRASH_STAGE_V1"
	walRecoveryCrashPathEnvV1 = "GO_M_WAL_RECOVERY_CRASH_PATH_V1"
	walRecoveryCrashPreparedExitV1 = 91
	walRecoveryCrashQuarantinedExitV1 = 92
	walRecoveryCrashOriginalRemovedExitV1 = 93
	walRecoveryCrashCompleteExitV1 = 94
	walRecoveryCrashAfterLinkExitV1 = 95
	walRecoveryCrashAfterUnlinkExitV1 = 96
)

func TestWALRecoveryCrashBoundaryHelperV1(t *testing.T) {
	stage := os.Getenv(walRecoveryCrashStageEnvV1)
	if stage == "" { return }
	path := os.Getenv(walRecoveryCrashPathEnvV1)
	if path == "" { os.Exit(89) }

	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil { os.Exit(88) }

	if stage == "prepared" {
		now := time.Now().UTC()
		journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
			Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
			OperationID: "abcdef0123456789abcdef0123456789",
			CreatedAt: now, PreparedAt: now, UpdatedAt: now,
			MetadataSHA256: report.MetadataSHA256, PID: report.PID,
			RecordedStartTicks: report.RecordedStartTicks, RecordedBootID: report.RecordedBootID,
			Phase: "prepared",
		}
		journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
		if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil { os.Exit(87) }
		os.Exit(walRecoveryCrashPreparedExitV1)
	}

	syncCalls := 0
	syncDirectory := func(string) error {
		syncCalls++
		switch stage {
		case "quarantined":
			if syncCalls == 1 { os.Exit(walRecoveryCrashQuarantinedExitV1) }
		case "original-removed":
			if syncCalls == 2 { os.Exit(walRecoveryCrashOriginalRemovedExitV1) }
		}
		return nil
	}
	hooks := resourceRecoveryTaskConsumerWALRecoveryHooksV1{}
	if stage == "after-link" { hooks.AfterQuarantineLink = func(string) error { os.Exit(walRecoveryCrashAfterLinkExitV1); return nil } }
	if stage == "after-unlink" { hooks.AfterOriginalUnlink = func(string) error { os.Exit(walRecoveryCrashAfterUnlinkExitV1); return nil } }
	_, err = recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, report, reader, syncDirectory, hooks)
	if err != nil { os.Exit(86) }
	if stage == "complete" { os.Exit(walRecoveryCrashCompleteExitV1) }
	os.Exit(85)
}

func TestWALRecoveryRestartsAfterSubprocessCrashAtDurablePhasesV1(t *testing.T) {
	cases := []struct {
		stage string
		exitCode int
		phase string
	}{
		{stage:"prepared", exitCode:walRecoveryCrashPreparedExitV1, phase:"prepared"},
		{stage:"quarantined", exitCode:walRecoveryCrashQuarantinedExitV1, phase:"quarantined"},
		{stage:"original-removed", exitCode:walRecoveryCrashOriginalRemovedExitV1, phase:"original-removed"},
		{stage:"complete", exitCode:walRecoveryCrashCompleteExitV1, phase:"complete"},
		{stage:"after-link", exitCode:walRecoveryCrashAfterLinkExitV1, phase:"prepared"},
		{stage:"after-unlink", exitCode:walRecoveryCrashAfterUnlinkExitV1, phase:"quarantined"},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.wal.lock")
			writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
			reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
				return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
			}
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
			if err != nil { t.Fatal(err) }

			cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryCrashBoundaryHelperV1$")
			cmd.Env = append(os.Environ(),
				walRecoveryCrashStageEnvV1+"="+tc.stage,
				walRecoveryCrashPathEnvV1+"="+path,
			)
			output, runErr := cmd.CombinedOutput()
			exitErr, ok := runErr.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != tc.exitCode {
				t.Fatalf("crash helper error=%v output=%s; want exit %d", runErr, output, tc.exitCode)
			}

			journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
			before, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil { t.Fatalf("read journal after %s crash: %v", tc.stage, err) }
			if !found || before.Phase != tc.phase {
				t.Fatalf("journal after %s crash = phase %q found=%v; want %q", tc.stage, before.Phase, found, tc.phase)
			}
			operationID := before.OperationID
			if !validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(operationID) {
				t.Fatalf("invalid operation ID after crash: %q", operationID)
			}

			quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader)
			if err != nil { t.Fatalf("restart recovery after %s crash: %v", tc.stage, err) }
			if quarantine == "" { t.Fatal("restart returned empty quarantine path") }
			after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil { t.Fatalf("read journal after restart: %v", err) }
			if !found || after.Phase != "complete" || after.OperationID != operationID {
				t.Fatalf("restart did not preserve operation identity and complete: before=%+v after=%+v found=%v", before, after, found)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("original lock remains after restart: %v", err)
			}
			info, err := os.Lstat(quarantine)
			if err != nil { t.Fatalf("quarantine missing after restart: %v", err) }
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				t.Fatalf("quarantine has unsafe type or mode: %v", info.Mode())
			}
			entries, err := os.ReadDir(dir)
			if err != nil { t.Fatal(err) }
			count := 0
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), filepath.Base(path)+".quarantine.") { count++ }
			}
			if count != 1 { t.Fatalf("quarantine link count after restart=%d want=1", count) }
		})
	}
}

func TestWALRecoveryRejectsMultipleIndependentQuarantineEvidenceV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil { t.Fatal(err) }

	cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryCrashBoundaryHelperV1$")
	cmd.Env = append(os.Environ(),
		walRecoveryCrashStageEnvV1+"=after-unlink",
		walRecoveryCrashPathEnvV1+"="+path,
	)
	output, runErr := cmd.CombinedOutput()
	exitErr, ok := runErr.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != walRecoveryCrashAfterUnlinkExitV1 {
		t.Fatalf("crash helper error=%v output=%s", runErr, output)
	}

	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil { t.Fatal(err) }
	if !found || journal.Phase != "quarantined" || journal.QuarantineName == "" {
		t.Fatalf("unexpected journal after injected crash: %+v found=%v", journal, found)
	}
	canonical := filepath.Join(dir, journal.QuarantineName)
	raw, err := os.ReadFile(canonical)
	if err != nil { t.Fatal(err) }
	duplicate := path + ".quarantine.0123456789abcdef0123456789abcdef"
	if duplicate == canonical { t.Fatal("test duplicate unexpectedly equals canonical path") }
	if err := os.WriteFile(duplicate, raw, 0600); err != nil { t.Fatal(err) }

	if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader); err == nil {
		t.Fatal("recovery accepted multiple independent quarantine files")
	}
	for _, candidate := range []string{canonical, duplicate} {
		if _, err := os.Lstat(candidate); err != nil {
			t.Fatalf("ambiguous recovery evidence was modified or removed (%s): %v", candidate, err)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected original lock after crash: %v", err)
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil { t.Fatal(err) }
	if !found || after.Phase != "quarantined" || after.OperationID != journal.OperationID {
		t.Fatalf("journal changed despite ambiguous evidence: before=%+v after=%+v found=%v", journal, after, found)
	}
}

func TestWALRecoveryRejectsTamperedQuarantineEvidenceV1(t *testing.T) {
	cases := []struct {
		name string
		mutate func(*testing.T, string, string, resourceRecoveryTaskConsumerWALLockRecoveryJournalV1)
	}{
		{
			name: "symlink-substitution",
			mutate: func(t *testing.T, quarantine, _ string, _ resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) {
				backup := quarantine + ".evidence"
				if err := os.Rename(quarantine, backup); err != nil { t.Fatal(err) }
				if err := os.Symlink(backup, quarantine); err != nil { t.Fatal(err) }
			},
		},
		{
			name: "extra-hard-link",
			mutate: func(t *testing.T, quarantine, _ string, _ resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) {
				if err := os.Link(quarantine, quarantine+".extra"); err != nil { t.Fatal(err) }
			},
		},
		{
			name: "unsafe-mode",
			mutate: func(t *testing.T, quarantine, _ string, _ resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) {
				if err := os.Chmod(quarantine, 0644); err != nil { t.Fatal(err) }
			},
		},
		{
			name: "journal-name-mismatch",
			mutate: func(t *testing.T, _ string, journalPath string, journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) {
				journal.QuarantineName = "events.wal.lock.quarantine.ffffffffffffffffffffffffffffffff"
				if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil { t.Fatal(err) }
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.wal.lock")
			writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
			reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
				return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
			}
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
			if err != nil { t.Fatal(err) }

			cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryCrashBoundaryHelperV1$")
			cmd.Env = append(os.Environ(),
				walRecoveryCrashStageEnvV1+"=after-unlink",
				walRecoveryCrashPathEnvV1+"="+path,
			)
			output, runErr := cmd.CombinedOutput()
			exitErr, ok := runErr.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != walRecoveryCrashAfterUnlinkExitV1 {
				t.Fatalf("crash helper error=%v output=%s", runErr, output)
			}

			journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
			journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil || !found { t.Fatalf("read crash journal: found=%v err=%v", found, err) }
			quarantine := filepath.Join(dir, journal.QuarantineName)
			tc.mutate(t, quarantine, journalPath, journal)

			if _, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, report, reader); err == nil {
				t.Fatal("recovery accepted tampered quarantine evidence")
			}
			after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil || !found { t.Fatalf("read journal after rejected recovery: found=%v err=%v", found, err) }
			if after.OperationID != journal.OperationID || after.Phase != "quarantined" {
				t.Fatalf("journal changed after rejected recovery: before=%+v after=%+v", journal, after)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("original lock unexpectedly reappeared: %v", err)
			}
			switch tc.name {
			case "symlink-substitution":
				info, err := os.Lstat(quarantine)
				if err != nil || info.Mode()&os.ModeSymlink == 0 { t.Fatalf("symlink evidence was not preserved: info=%v err=%v", info, err) }
				if _, err := os.Lstat(quarantine+".evidence"); err != nil { t.Fatalf("original evidence target was removed: %v", err) }
			case "extra-hard-link":
				if _, err := os.Lstat(quarantine); err != nil { t.Fatalf("primary evidence removed: %v", err) }
				if _, err := os.Lstat(quarantine+".extra"); err != nil { t.Fatalf("extra link removed: %v", err) }
			case "unsafe-mode":
				info, err := os.Lstat(quarantine)
				if err != nil || info.Mode().Perm() != 0644 { t.Fatalf("unsafe evidence was modified: info=%v err=%v", info, err) }
			case "journal-name-mismatch":
				if _, err := os.Lstat(quarantine); err != nil { t.Fatalf("quarantine evidence removed: %v", err) }
			}
		})
	}
}

func TestWALRecoveryResumeRejectsQuarantinePathSwapDuringDirectorySyncV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil { t.Fatal(err) }
	cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryCrashBoundaryHelperV1$")
	cmd.Env = append(os.Environ(), walRecoveryCrashStageEnvV1+"=after-unlink", walRecoveryCrashPathEnvV1+"="+path)
	output, runErr := cmd.CombinedOutput()
	exitErr, ok := runErr.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != walRecoveryCrashAfterUnlinkExitV1 {
		t.Fatalf("crash helper error=%v output=%s", runErr, output)
	}
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, report.MetadataSHA256)
	before, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil || !found { t.Fatalf("read journal: found=%v err=%v", found, err) }
	quarantine := filepath.Join(dir, before.QuarantineName)
	backup := quarantine + ".pinned-evidence"
	swapped := false
	_, err = resumeResourceRecoveryTaskConsumerWALLockQuarantineWithHookV1(path, report, reader, func(string) error { return nil },
		func(candidate string) error {
			if candidate != quarantine { t.Fatalf("unexpected candidate %q", candidate) }
			if err := os.Rename(candidate, backup); err != nil { return err }
			if err := os.Symlink(backup, candidate); err != nil { return err }
			swapped = true
			return nil
		})
	if err == nil || !swapped { t.Fatalf("path replacement was not rejected: swapped=%v err=%v", swapped, err) }
	info, err := os.Lstat(quarantine)
	if err != nil || info.Mode()&os.ModeSymlink == 0 { t.Fatalf("replacement symlink not preserved: info=%v err=%v", info, err) }
	if _, err := os.Lstat(backup); err != nil { t.Fatalf("pinned evidence target not preserved: %v", err) }
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
	if err != nil || !found || after.OperationID != before.OperationID || after.Phase != before.Phase {
		t.Fatalf("journal changed after rejected path swap: before=%+v after=%+v found=%v err=%v", before, after, found, err)
	}
}

func TestWALRecoveryRejectsOriginalLockInodeSwapBeforeUnlinkV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock")
	writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil { t.Fatal(err) }
	displaced := path + ".displaced"
	hooks := resourceRecoveryTaskConsumerWALRecoveryHooksV1{
		AfterQuarantineLink: func(string) error {
			if err := os.Rename(path, displaced); err != nil { return err }
			return os.WriteFile(path, []byte("replacement lock must not be removed"), 0600)
		},
	}
	quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderSyncHooksV1(path, report, reader, func(string) error { return nil }, hooks)
	if err == nil { t.Fatal("recovery accepted a replaced original lock inode") }
	if quarantine == "" { t.Fatal("expected quarantine path to remain available") }
	for _, candidate := range []string{path, displaced, quarantine} {
		if _, statErr := os.Lstat(candidate); statErr != nil { t.Fatalf("evidence %q was removed: %v", candidate, statErr) }
	}
	replacement, err := os.ReadFile(path)
	if err != nil || string(replacement) != "replacement lock must not be removed" {
		t.Fatalf("replacement lock was modified: data=%q err=%v", replacement, err)
	}
}
