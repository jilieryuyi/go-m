package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectWALLockOwnerV1ClassifiesProcessIdentityWithoutMutation(t *testing.T) {
	const boot = "01234567-89ab-cdef-0123-456789abcdef"
	tests := []struct {
		name        string
		metadata    string
		identity    resourceRecoveryTaskConsumerWALProcessIdentityV1
		identityErr error
		want        ResourceRecoveryTaskConsumerWALLockOwnerStateV1
	}{
		{name: "live", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 42, StartTicks: 100, BootID: boot, State: 'S'}, want: ResourceRecoveryTaskConsumerWALLockOwnerLiveV1},
		{name: "pid reused", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 42, StartTicks: 101, BootID: boot, State: 'S'}, want: ResourceRecoveryTaskConsumerWALLockOwnerPIDReusedV1},
		{name: "boot mismatch", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 42, StartTicks: 100, BootID: "11234567-89ab-cdef-0123-456789abcdef", State: 'S'}, want: ResourceRecoveryTaskConsumerWALLockOwnerBootMismatchV1},
		{name: "exited", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identityErr: errResourceRecoveryTaskConsumerWALProcessNotFoundV1, want: ResourceRecoveryTaskConsumerWALLockOwnerExitedV1},
		{name: "zombie", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identity: resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 42, StartTicks: 100, BootID: boot, State: 'Z'}, want: ResourceRecoveryTaskConsumerWALLockOwnerExitedV1},
		{name: "procfs metadata missing", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identityErr: os.ErrNotExist, want: ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1},
		{name: "identity unavailable", metadata: "pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n", identityErr: errors.New("procfs unavailable"), want: ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1},
		{name: "pid only", metadata: "pid=42\n", want: ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1},
		{name: "duplicate key", metadata: "pid=42\npid=43\n", want: ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1},
		{name: "trailing whitespace", metadata: "pid=42\n \t", want: ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1},
		{name: "extra trailing newline", metadata: "pid=42\n\n", want: ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1},
		{name: "invalid pid", metadata: "pid=0\n", want: ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.wal.lock")
			if err := os.WriteFile(path, []byte(tt.metadata), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, func(pid int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
				if pid != 42 {
					t.Fatalf("reader PID=%d want 42", pid)
				}
				return tt.identity, tt.identityErr
			})
			if err != nil {
				t.Fatal(err)
			}
			if report.State != tt.want {
				t.Fatalf("state=%q want %q; report=%+v", report.State, tt.want, report)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatal("diagnostic mutated lock metadata")
			}
		})
	}
}

func TestInspectWALLockOwnerV1RejectsNonRegularPath(t *testing.T) {
	dir := t.TempDir()
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(dir, func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		t.Fatal("identity reader called for directory")
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.State != ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1 {
		t.Fatalf("state=%q want malformed", report.State)
	}
}

func TestInspectWALLockOwnerV1MissingPathReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.lock")
	_, err := InspectResourceRecoveryTaskConsumerWALLockOwnerV1(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing lock error=%v", err)
	}
}

func TestInspectWALLockOwnerV1RejectsUnknownKeysAndOversizedMetadata(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "unknown key", data: []byte("pid=42\nowner=operator\n")},
		{name: "oversized", data: append([]byte("pid=42\n"), make([]byte, 4097)...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.wal.lock")
			if err := os.WriteFile(path, tt.data, 0600); err != nil {
				t.Fatal(err)
			}
			report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
				t.Fatal("reader called for malformed metadata")
				return resourceRecoveryTaskConsumerWALProcessIdentityV1{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if report.State != ResourceRecoveryTaskConsumerWALLockOwnerMalformedV1 {
				t.Fatalf("state=%q want malformed", report.State)
			}
		})
	}
}

func TestInspectWALLockOwnerV1RejectsInconsistentObservedIdentity(t *testing.T) {
	const boot = "01234567-89ab-cdef-0123-456789abcdef"
	path := filepath.Join(t.TempDir(), "events.wal.lock")
	data := []byte("pid=42\nprocess_start_ticks=100\nprocess_boot_id=" + boot + "\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	report, err := inspectResourceRecoveryTaskConsumerWALLockOwnerWithReaderV1(path, func(int) (resourceRecoveryTaskConsumerWALProcessIdentityV1, error) {
		return resourceRecoveryTaskConsumerWALProcessIdentityV1{PID: 43, StartTicks: 100, BootID: boot, State: 'S'}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.State != ResourceRecoveryTaskConsumerWALLockOwnerUnknownV1 {
		t.Fatalf("state=%q want unknown", report.State)
	}
}
