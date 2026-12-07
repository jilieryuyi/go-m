//go:build linux

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	walJournalCrashStageEnvV1 = "GO_M_WAL_JOURNAL_CRASH_STAGE_V1"
	walJournalCrashPathEnvV1 = "GO_M_WAL_JOURNAL_CRASH_PATH_V1"
	walJournalCrashExitCodeV1 = 76
)

type walJournalCrashFileV1 struct {
	file resourceRecoveryTaskConsumerWALJournalFileV1
	stage string
}

func (f *walJournalCrashFileV1) Name() string { return f.file.Name() }
func (f *walJournalCrashFileV1) Chmod(mode os.FileMode) error {
	err := f.file.Chmod(mode)
	if err == nil { f.crash("chmod") }
	return err
}
func (f *walJournalCrashFileV1) Write(p []byte) (int, error) {
	n, err := f.file.Write(p)
	if err == nil { f.crash("write") }
	return n, err
}
func (f *walJournalCrashFileV1) Sync() error {
	err := f.file.Sync()
	if err == nil { f.crash("filesync") }
	return err
}
func (f *walJournalCrashFileV1) Close() error {
	err := f.file.Close()
	if err == nil { f.crash("close") }
	return err
}
func (f *walJournalCrashFileV1) crash(stage string) {
	if f.stage == stage { os.Exit(walJournalCrashExitCodeV1) }
}

func walJournalCrashOpsV1(stage string) resourceRecoveryTaskConsumerWALJournalWriteOpsV1 {
	ops := defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1()
	ops.CreateTemp = func(dir, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
		file, err := os.CreateTemp(dir, pattern)
		if err != nil { return nil, err }
		if stage == "create" { os.Exit(walJournalCrashExitCodeV1) }
		return &walJournalCrashFileV1{file: file, stage: stage}, nil
	}
	rename := ops.Rename
	ops.Rename = func(oldPath, newPath string) error {
		if err := rename(oldPath, newPath); err != nil { return err }
		if stage == "rename" { os.Exit(walJournalCrashExitCodeV1) }
		return nil
	}
	syncDirectory := ops.SyncDirectory
	ops.SyncDirectory = func(dir string) error {
		if err := syncDirectory(dir); err != nil { return err }
		if stage == "dirsync" { os.Exit(walJournalCrashExitCodeV1) }
		return nil
	}
	return ops
}

// TestWALJournalCrashHelperProcess deliberately exits without deferred cleanup
// after a selected atomic-publication boundary has completed.
func TestWALJournalCrashHelperProcess(t *testing.T) {
	stage := os.Getenv(walJournalCrashStageEnvV1)
	if stage == "" { return }
	path := os.Getenv(walJournalCrashPathEnvV1)
	if path == "" { os.Exit(77) }
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil || !found { os.Exit(78) }
	now := time.Now().UTC()
	journal.Phase = "quarantined"
	journal.QuarantineName = "events.wal.lock.quarantine.crash"
	journal.QuarantinedAt = now
	journal.OriginalRemovedAt = time.Time{}
	journal.CompletedAt = time.Time{}
	journal.UpdatedAt = now
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, walJournalCrashOpsV1(stage)); err != nil {
		os.Exit(79)
	}
	os.Exit(80)
}

func TestWALRecoveryJournalResumesAfterSubprocessCrashAtAtomicPublicationBoundaries(t *testing.T) {
	stages := []string{"create", "chmod", "write", "filesync", "close", "rename", "dirsync"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.wal.lock.recovery.test.json")
			now := time.Now().UTC()
			initial := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
				Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
				OperationID: "0123456789abcdef0123456789abcdef",
				CreatedAt: now, PreparedAt: now, UpdatedAt: now,
				MetadataSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				PID: 4242, RecordedStartTicks: 100,
				RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
				Phase: "prepared",
			}
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, initial); err != nil {
				t.Fatalf("write initial journal: %v", err)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestWALJournalCrashHelperProcess$")
			cmd.Env = append(os.Environ(),
				walJournalCrashStageEnvV1+"="+stage,
				walJournalCrashPathEnvV1+"="+path,
			)
			output, err := cmd.CombinedOutput()
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != walJournalCrashExitCodeV1 {
				t.Fatalf("crash helper err=%v output=%s; want exit %d", err, output, walJournalCrashExitCodeV1)
			}

			visible, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
			if err != nil { t.Fatalf("read journal after crash: %v", err) }
			if !found { t.Fatal("previously published journal disappeared") }
			wantPhase := "prepared"
			if stage == "rename" || stage == "dirsync" { wantPhase = "quarantined" }
			if visible.Phase != wantPhase || visible.OperationID != initial.OperationID {
				t.Fatalf("visible journal after %s crash = phase %q operation %q; want %q operation %q", stage, visible.Phase, visible.OperationID, wantPhase, initial.OperationID)
			}

			// A fresh writer must be able to publish the next state after every
			// crash point. The stable operation ID must survive the retry.
			visible.Phase = "quarantined"
			visible.QuarantineName = "events.wal.lock.quarantine.crash"
			visible.QuarantinedAt = time.Now().UTC()
			visible.UpdatedAt = visible.QuarantinedAt
			if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, visible); err != nil {
				t.Fatalf("retry journal publication after %s crash: %v", stage, err)
			}
			after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
			if err != nil { t.Fatalf("read retried journal: %v", err) }
			if !found || after.Phase != "quarantined" || after.OperationID != initial.OperationID {
				t.Fatalf("retry did not converge: %+v found=%v", after, found)
			}

		})
	}
}



func TestWALRecoveryJournalRetryPreservesOrphanTemporaryEvidenceV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.lock.recovery.test.json")
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now, PreparedAt: now, UpdatedAt: now,
		MetadataSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		PID: 4242, RecordedStartTicks: 100,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase: "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatalf("write initial journal: %v", err)
	}

	// A process killed before Rename can leave a temp file behind. Its name
	// alone is not proof that it belongs to a dead writer, so retry must not
	// remove or rewrite it.
	orphanPath := filepath.Join(dir, ".wal-recovery-journal-orphan.tmp")
	orphanBytes := []byte("partial journal bytes retained for diagnosis")
	if err := os.WriteFile(orphanPath, orphanBytes, 0600); err != nil {
		t.Fatal(err)
	}

	journal.Phase = "quarantined"
	journal.QuarantineName = "events.wal.lock.quarantine.retry"
	journal.QuarantinedAt = time.Now().UTC()
	journal.UpdatedAt = journal.QuarantinedAt
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path, journal); err != nil {
		t.Fatalf("retry journal publication: %v", err)
	}

	got, err := os.ReadFile(orphanPath)
	if err != nil {
		t.Fatalf("orphan temporary evidence was removed: %v", err)
	}
	if string(got) != string(orphanBytes) {
		t.Fatalf("orphan temporary evidence changed: got %q want %q", got, orphanBytes)
	}
	info, err := os.Stat(orphanPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("orphan temporary file permissions changed: %v", info.Mode())
	}
	after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil || !found || after.Phase != "quarantined" || after.OperationID != journal.OperationID {
		t.Fatalf("retry journal invalid: journal=%+v found=%v err=%v", after, found, err)
	}
}
