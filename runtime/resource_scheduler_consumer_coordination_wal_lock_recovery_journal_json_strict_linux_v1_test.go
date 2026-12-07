//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"fmt"
)

func TestInspectWALRecoveryJournalRejectsDuplicateIdentityKeyV1(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "consumer.wal.lock")
	digest := strings.Repeat("d", 64)
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, digest)
	payload := fmt.Sprintf("{\"version\":2,\"operation_id\":\"0123456789abcdef0123456789abcdef\",\"created_at\":\"2026-12-07T00:00:00Z\",\"updated_at\":\"2026-12-07T00:00:00Z\",\"prepared_at\":\"2026-12-07T00:00:00Z\",\"metadata_sha256\":%q,\"metadata_sha256\":%q,\"pid\":%d,\"recorded_start_ticks\":1,\"recorded_boot_id\":%q,\"phase\":\"prepared\"}", digest, digest, os.Getpid(), testResourceRecoveryTaskConsumerWALBootIDV1)
	if err := os.WriteFile(journalPath, []byte(payload), 0600); err != nil { t.Fatalf("write duplicate-key journal: %v", err) }
	_, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(lockPath, digest)
	if err == nil || found { t.Fatalf("inspection accepted duplicate identity key: found=%v err=%v", found, err) }
	if !strings.Contains(err.Error(), "duplicate object key") { t.Fatalf("unexpected error: %v", err) }
}
