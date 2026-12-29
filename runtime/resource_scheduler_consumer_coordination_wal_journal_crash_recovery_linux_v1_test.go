//go:build linux

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWALJournalTempFromAbruptlyKilledWriterIsCleanedAfterGracePeriodV1(t *testing.T) {
	dir := t.TempDir()
	writer := startWALJournalHelperV1(t, "crash-temp-writer", dir, "")
	marker := filepath.Join(dir, "crash-temp.ready")
	waitForWALJournalPathV1(t, marker, 5*time.Second)

	rawName, err := os.ReadFile(marker)
	if err != nil { _ = writer.Process.Kill(); _ = writer.Wait(); t.Fatal(err) }
	tempPath := filepath.Join(dir, string(rawName))
	info, err := os.Lstat(tempPath)
	if err != nil { _ = writer.Process.Kill(); _ = writer.Wait(); t.Fatalf("crashed writer temp missing: %v", err) }
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		_ = writer.Process.Kill()
		_ = writer.Wait()
		t.Fatalf("crashed temp has unexpected mode/type: %v", info.Mode())
	}

	if err := writer.Process.Kill(); err != nil { t.Fatalf("kill temp writer: %v", err) }
	if err := writer.Wait(); err == nil { t.Fatal("abruptly killed temp writer exited successfully") }

	// Cleanup intentionally observes only temps older than the safety grace
	// period. Age the orphan explicitly so the test is deterministic.
	old := time.Now().UTC().Add(-resourceRecoveryTaskConsumerWALJournalTempMinAgeV1 - time.Minute)
	if err := os.Chtimes(tempPath, old, old); err != nil { t.Fatal(err) }

	release, err := acquireResourceRecoveryTaskConsumerWALWriterLifecycleGateV1(dir)
	if err != nil { t.Fatal(err) }
	removed, cleanupErr := cleanupStaleResourceRecoveryTaskConsumerWALJournalTempsV1(dir, time.Now().UTC())
	releaseErr := release()
	if cleanupErr != nil { t.Fatal(cleanupErr) }
	if releaseErr != nil { t.Fatal(releaseErr) }
	if removed != 1 { t.Fatalf("removed=%d want=1", removed) }
	if _, err := os.Lstat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan temp remains after stale cleanup: %v", err)
	}
}
