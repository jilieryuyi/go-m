//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInspectWALRecoveryJournalRejectsFingerprintMismatchV1(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "consumer.wal.lock")
	lookupDigest := strings.Repeat("a", 64)
	recordedDigest := strings.Repeat("b", 64)
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, lookupDigest)
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now,
		UpdatedAt: now,
		PreparedAt: now,
		MetadataSHA256: recordedDigest,
		PID: os.Getpid(),
		RecordedStartTicks: 1,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase: "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatalf("write mismatched journal fixture: %v", err)
	}

	_, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(lockPath, lookupDigest)
	if err == nil {
		t.Fatal("inspection accepted journal whose embedded fingerprint differs from lookup key")
	}
	if found {
		t.Fatal("inspection reported mismatched journal as found")
	}
	if !strings.Contains(err.Error(), "fingerprint does not match") {
		t.Fatalf("unexpected inspection error: %v", err)
	}
}

func TestInspectWALRecoveryJournalAcceptsMatchingFingerprintV1(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "consumer.wal.lock")
	digest := strings.Repeat("c", 64)
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, digest)
	now := time.Now().UTC()
	journal := resourceRecoveryTaskConsumerWALLockRecoveryJournalV1{
		Version: resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1,
		OperationID: "fedcba9876543210fedcba9876543210",
		CreatedAt: now,
		UpdatedAt: now,
		PreparedAt: now,
		MetadataSHA256: digest,
		PID: os.Getpid(),
		RecordedStartTicks: 1,
		RecordedBootID: testResourceRecoveryTaskConsumerWALBootIDV1,
		Phase: "prepared",
	}
	if err := writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journalPath, journal); err != nil {
		t.Fatalf("write matching journal fixture: %v", err)
	}
	report, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(lockPath, digest)
	if err != nil { t.Fatalf("inspect matching journal: %v", err) }
	if !found { t.Fatal("matching journal not found") }
	if report.MetadataSHA256 != digest { t.Fatalf("reported fingerprint=%q want %q", report.MetadataSHA256, digest) }
}
