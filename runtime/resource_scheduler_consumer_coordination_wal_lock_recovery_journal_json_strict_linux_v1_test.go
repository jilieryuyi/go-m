//go:build linux

package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectWALRecoveryJournalRejectsDuplicateIdentityKeyV1(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "consumer.wal.lock")
	digest := strings.Repeat("d", 64)
	journalPath := resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, digest)
	payload := fmt.Sprintf("{\"version\":2,\"operation_id\":\"0123456789abcdef0123456789abcdef\",\"created_at\":\"2026-12-07T00:00:00Z\",\"updated_at\":\"2026-12-07T00:00:00Z\",\"prepared_at\":\"2026-12-07T00:00:00Z\",\"metadata_sha256\":%q,\"metadata_sha256\":%q,\"pid\":%d,\"recorded_start_ticks\":1,\"recorded_boot_id\":%q,\"phase\":\"prepared\"}", digest, digest, os.Getpid(), testResourceRecoveryTaskConsumerWALBootIDV1)
	if err := os.WriteFile(journalPath, []byte(payload), 0600); err != nil {
		t.Fatalf("write duplicate-key journal: %v", err)
	}
	_, found, err := InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(lockPath, digest)
	if err == nil || found {
		t.Fatalf("inspection accepted duplicate identity key: found=%v err=%v", found, err)
	}
	if !strings.Contains(err.Error(), "duplicate object key") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRejectDuplicateWALRecoveryJournalJSONKeysV1(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr bool
	}{
		{name: "unique nested keys", data: "{\"identity\":{\"digest\":\"abc\"},\"items\":[{\"phase\":\"prepared\"}]}"},
		{name: "top-level duplicate", data: "{\"phase\":\"prepared\",\"phase\":\"complete\"}", wantErr: true},
		{name: "nested duplicate", data: "{\"identity\":{\"digest\":\"a\",\"digest\":\"b\"}}", wantErr: true},
		{name: "duplicate inside array object", data: "{\"items\":[{\"phase\":\"prepared\",\"phase\":\"complete\"}]}", wantErr: true},
		{name: "escaped equivalent key", data: "{\"a\":1,\"\\u0061\":2}", wantErr: true},
		{name: "case-insensitive field alias", data: "{\"version\":1,\"Version\":2}", wantErr: true},
		{name: "unicode simple-fold field alias", data: "{\"K\":1,\"\\u212A\":2}", wantErr: true},
		{name: "trailing JSON value", data: "{\"phase\":\"prepared\"} {\"phase\":\"complete\"}", wantErr: true},
		{name: "truncated object", data: "{\"identity\":{\"digest\":\"abc\"}", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := rejectDuplicateWALRecoveryJournalJSONKeysV1([]byte(tt.data))
			if (err != nil) != tt.wantErr {
				t.Fatalf("rejectDuplicateWALRecoveryJournalJSONKeysV1() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
