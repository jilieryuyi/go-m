//go:build linux

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const walRecoveryCrashHelperEnvV1 = "GO_M_WAL_RECOVERY_CRASH_AT_SYNC_V1"

// TestWALRecoveryCrashHelperProcess exits without running deferred cleanup at a
// selected durable transition. The parent then reopens the same directory and
// verifies that recovery resumes from the persisted journal and inode evidence.
func TestWALRecoveryCrashHelperProcess(t *testing.T) {
	target, err := strconv.Atoi(os.Getenv(walRecoveryCrashHelperEnvV1))
	if err != nil || target == 0 {
		return
	}
	path := os.Getenv("GO_M_WAL_RECOVERY_LOCK_PATH_V1")
	if path == "" {
		os.Exit(78)
	}
	reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
	}
	owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
	if err != nil {
		os.Exit(79)
	}
	calls := 0
	_, _ = recoverFileResourceRecoveryTaskConsumerWALLockWithReaderAndSyncV1(
		path, owner, reader,
		func(string) error {
			calls++
			if calls == target {
				// Deliberately bypass defers to model abrupt process termination.
				os.Exit(77)
			}
			return nil
		},
	)
	os.Exit(80)
}

func TestRecoverWALLockV1ResumesAfterSubprocessCrashAtDurableBoundaries(t *testing.T) {
	for _, targetSync := range []int{1, 2} {
		t.Run("sync-"+strconv.Itoa(targetSync), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.wal.lock")
			writeTestResourceRecoveryTaskConsumerWALLockV1(t, path, 4242, 100)

			cmd := exec.Command(os.Args[0], "-test.run=^TestWALRecoveryCrashHelperProcess$")
			cmd.Env = append(os.Environ(),
				walRecoveryCrashHelperEnvV1+"="+strconv.Itoa(targetSync),
				"GO_M_WAL_RECOVERY_LOCK_PATH_V1="+path,
			)
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 77 {
				t.Fatalf("crash helper exit=%v output=%s; want exit 77", err, output)
			}

			reader := func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
				return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, errResourceRecoveryTaskConsumerWALProcessNotFoundV1
			}
			owner, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, reader)
			if targetSync == 1 && err != nil {
				t.Fatalf("original lock should remain after quarantine boundary: %v", err)
			}
			if targetSync == 2 && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("original lock should be absent after unlink boundary: %v", err)
			}
			// The report was captured before the child was started. Reconstruct it
			// from the durable journal identity when the original path is gone.
			journalPath := ""
			if targetSync == 1 {
				journalPath = resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(path, owner.MetadataSHA256)
			} else {
				entries, readErr := os.ReadDir(dir)
				if readErr != nil { t.Fatal(readErr) }
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), filepath.Base(path)+".recovery.") && strings.HasSuffix(entry.Name(), ".json") {
						journalPath = filepath.Join(dir, entry.Name())
						break
					}
				}
			}
			if journalPath == "" { t.Fatal("recovery journal not found after child crash") }
			journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil { t.Fatal(err) }
			if !found { t.Fatal("recovery journal disappeared after child crash") }
			wantPhase := "quarantined"
			if targetSync == 2 { wantPhase = "original-removed" }
			if journal.Phase != wantPhase {
				t.Fatalf("crash journal phase=%q want=%q", journal.Phase, wantPhase)
			}

			expected := ResourceRecoveryTaskConsumerWALLockOwnerReportV1{
				PID: journal.PID,
				RecordedStartTicks: journal.RecordedStartTicks,
				RecordedBootID: journal.RecordedBootID,
				MetadataSHA256: journal.MetadataSHA256,
				State: ResourceRecoveryTaskConsumerWALLockOwnerExitedV1,
			}
			quarantine, err := recoverFileResourceRecoveryTaskConsumerWALLockWithReaderV1(path, expected, reader)
			if err != nil { t.Fatalf("resume after subprocess crash: %v", err) }
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("original lock remains after resumed recovery: %v", err)
			}
			if _, err := os.Lstat(quarantine); err != nil {
				t.Fatalf("quarantine evidence missing after resumed recovery: %v", err)
			}
			after, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath)
			if err != nil { t.Fatal(err) }
			if !found || after.Phase != "complete" || after.OperationID != journal.OperationID {
				t.Fatalf("recovery did not complete the original operation: %+v found=%v", after, found)
			}
		})
	}
}
