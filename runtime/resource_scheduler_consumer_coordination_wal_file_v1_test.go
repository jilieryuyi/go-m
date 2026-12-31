package runtime

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileResourceRecoveryTaskConsumerWALV1AppendAndRecoverTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	for i, payload := range [][]byte{[]byte("first"), []byte("second")} {
		seq, err := wal.Append(payload)
		if err != nil { t.Fatal(err) }
		if seq != uint64(i+1) { t.Fatalf("sequence=%d want %d", seq, i+1) }
	}
	if got := wal.LastSequence(); got != 2 { t.Fatalf("last sequence=%d", got) }
	if err := wal.Close(); err != nil { t.Fatal(err) }

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil { t.Fatal(err) }
	if _, err := file.Write([]byte{0x47, 0x4d, 0x57}); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	if got := reopened.LastSequence(); got != 2 { t.Fatalf("recovered sequence=%d", got) }
	if _, err := reopened.Append([]byte("third")); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { t.Fatal(err) }
	if len(frames) != 3 || consumed != len(data) || !bytes.Equal(frames[2].Payload, []byte("third")) {
		t.Fatalf("unexpected recovered log: frames=%d consumed=%d size=%d", len(frames), consumed, len(data))
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1RecoversPartialPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	frame, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 7, Payload: []byte("payload that is deliberately incomplete")})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, frame[:len(frame)-3], 0600); err != nil { t.Fatal(err) }
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	defer wal.Close()
	if got := wal.LastSequence(); got != 0 { t.Fatalf("sequence after discarding incomplete first frame=%d", got) }
	if seq, err := wal.Append([]byte("replacement")); err != nil || seq != 1 {
		t.Fatalf("append after tail recovery sequence=%d err=%v", seq, err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1RejectsCorruption(t *testing.T) {
	for _, name := range []string{"checksum", "middle"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.wal")
			var data []byte
			for i := uint64(1); i <= 2; i++ {
				frame, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(ResourceRecoveryTaskConsumerWALFrameV1{Sequence:i, Payload:[]byte("record")})
				if err != nil { t.Fatal(err) }
				data = append(data, frame...)
			}
			if name == "checksum" {
				data[resourceRecoveryTaskConsumerWALHeaderSizeV1] ^= 1
			} else {
				data[0] ^= 1
			}
			if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
			wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
			if wal != nil { _ = wal.Close() }
			if err == nil { t.Fatal("expected corrupt WAL to be rejected") }
			if errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
				t.Fatalf("corruption must not be treated as a torn tail: %v", err)
			}
		})
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1CloseAndPathValidation(t *testing.T) {
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(""); err == nil { t.Fatal("expected empty path error") }
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(t.TempDir(), "events.wal"))
	if err != nil { t.Fatal(err) }
	if err := wal.Close(); err != nil { t.Fatal(err) }
	if _, err := wal.Append([]byte("late")); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALClosed) {
		t.Fatalf("append after close error=%v", err)
	}
	if err := wal.Close(); err != nil { t.Fatalf("second close: %v", err) }
}

func TestFileResourceRecoveryTaskConsumerWALV1CreatesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	if err := wal.Close(); err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if got := info.Mode().Perm(); hostEnforcesPosixFileModes() && got != 0600 {
		t.Fatalf("WAL file permissions=%#o want 0600", got)
	}
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(filepath.Dir(path)); err != nil {
		t.Fatalf("sync WAL parent directory: %v", err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1RetriesDirectorySyncAfterFailedOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	firstFailure := errors.New("injected directory sync failure")
	wal := &FileResourceRecoveryTaskConsumerWALV1{
		path: path,
		syncDirectory: func(string) error { return firstFailure },
	}
	if err := wal.openAndRecoverLocked(); !errors.Is(err, firstFailure) {
		t.Fatalf("first open error=%v want injected sync failure", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected created WAL file to remain for retry: %v", err)
	}

	var syncCalls int
	wal.syncDirectory = func(dir string) error {
		syncCalls++
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(dir)
	}
	if err := wal.openAndRecoverLocked(); err != nil {
		t.Fatalf("retry open did not re-establish directory durability: %v", err)
	}
	if syncCalls != 1 {
		t.Fatalf("directory sync calls=%d want 1", syncCalls)
	}
	if err := wal.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1EnforcesSingleWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	first, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLocked) {
		t.Fatalf("second writer error=%v want ErrResourceRecoveryTaskConsumerWALLocked", err)
	}
	if _, err := first.Append([]byte("first")); err != nil { t.Fatal(err) }
	if err := first.Close(); err != nil { t.Fatal(err) }

	second, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatalf("open after lock release: %v", err) }
	defer second.Close()
	if got := second.LastSequence(); got != 1 {
		t.Fatalf("sequence after reacquire=%d want 1", got)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1LeavesCrashLockFailClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	lockPath := path + ".lock"
	if err := os.WriteFile(lockPath, []byte("pid=999999\n"), 0600); err != nil { t.Fatal(err) }
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLocked) {
		t.Fatalf("open with pre-existing lock error=%v want ErrResourceRecoveryTaskConsumerWALLocked", err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("open must not remove an unowned lock: %v", err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1WriterLockSyncFailureCleansUp(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "events.wal.lock")
	injected := errors.New("injected lock directory sync failure")
	syncCalls := 0
	wal := &FileResourceRecoveryTaskConsumerWALV1{
		lockPath: lockPath,
		syncDirectory: func(string) error {
			syncCalls++
			return injected
		},
	}
	if err := wal.acquireWriterLock(); !errors.Is(err, injected) {
		t.Fatalf("acquire error=%v want injected failure", err)
	}
	if wal.writerLock != nil { t.Fatal("lock handle must be nil after failed acquisition") }
	if syncCalls != 2 { t.Fatalf("directory sync calls=%d want initial sync plus cleanup sync (2)", syncCalls) }
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed acquisition left lock file: stat error=%v", err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1CloseReleasesLockWithoutOpenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	if err := wal.file.Close(); err != nil { t.Fatal(err) }
	wal.file = nil // model an append failure that already closed the WAL descriptor
	if err := wal.Close(); err != nil { t.Fatal(err) }
	if wal.writerLock != nil { t.Fatal("writer lock handle was not cleared") }
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Close left writer lock behind: stat error=%v", err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1SymlinkedParentSharesWriterLock(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	aliasDir := filepath.Join(root, "alias")
	if err := os.Mkdir(realDir, 0700); err != nil { t.Fatal(err) }
	if err := os.Symlink(realDir, aliasDir); err != nil {
		t.Skipf("symlink unavailable on this platform: %v", err)
	}
	first, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(realDir, "events.wal"))
	if err != nil { t.Fatal(err) }
	defer first.Close()
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(filepath.Join(aliasDir, "events.wal")); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLocked) {
		t.Fatalf("symlink alias opener error=%v want ErrResourceRecoveryTaskConsumerWALLocked", err)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1RejectsReplacedWriterLock(t *testing.T) {
	requireUnlinkWithOpenHandle(t)
	path := filepath.Join(t.TempDir(), "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	lockPath := path + ".lock"
	if err := os.Remove(lockPath); err != nil { t.Fatal(err) }
	if err := os.WriteFile(lockPath, []byte("replacement-owner"), 0600); err != nil { t.Fatal(err) }

	if _, err := wal.Append([]byte("must-not-append")); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("append with replaced lock error=%v want ErrResourceRecoveryTaskConsumerWALLockLost", err)
	}
	if err := wal.Close(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("close with replaced lock error=%v want ErrResourceRecoveryTaskConsumerWALLockLost", err)
	}
	data, err := os.ReadFile(lockPath)
	if err != nil { t.Fatalf("replacement lock was removed: %v", err) }
	if string(data) != "replacement-owner" { t.Fatalf("replacement lock content=%q", data) }
	frames, _, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(mustReadWALForTest(t, path))
	if err != nil { t.Fatal(err) }
	if len(frames) != 0 { t.Fatalf("old writer appended %d frames after losing lock", len(frames)) }
}

func mustReadWALForTest(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	return data
}

func TestFileResourceRecoveryTaskConsumerWALV1CrossProcessWriterLock(t *testing.T) {
	const helperEnv = "GO_M_WAL_LOCK_HELPER"
	if os.Getenv(helperEnv) == "1" {
		path := os.Getenv("GO_M_WAL_LOCK_PATH")
		ready := os.Getenv("GO_M_WAL_LOCK_READY")
		release := os.Getenv("GO_M_WAL_LOCK_RELEASE")
		wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
		if err != nil { t.Fatalf("child open WAL: %v", err) }
		if err := os.WriteFile(ready, []byte("ready"), 0600); err != nil { t.Fatalf("child signal ready: %v", err) }
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat(release); err == nil { break }
			if time.Now().After(deadline) { t.Fatal("child timed out waiting for release signal") }
			time.Sleep(10 * time.Millisecond)
		}
		if err := wal.Close(); err != nil { t.Fatalf("child close WAL: %v", err) }
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal")
	ready := filepath.Join(dir, "child.ready")
	release := filepath.Join(dir, "child.release")
	cmd := exec.Command(os.Args[0], "-test.run=^TestFileResourceRecoveryTaskConsumerWALV1CrossProcessWriterLock$")
	cmd.Env = append(os.Environ(),
		helperEnv+"=1",
		"GO_M_WAL_LOCK_PATH="+path,
		"GO_M_WAL_LOCK_READY="+ready,
		"GO_M_WAL_LOCK_RELEASE="+release,
	)
	if err := cmd.Start(); err != nil { t.Fatalf("start child process: %v", err) }
	defer func() {
		_ = os.WriteFile(release, []byte("release"), 0600)
		if cmd.Process != nil { _ = cmd.Process.Kill() }
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil { break }
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("child process did not acquire WAL lock in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLocked) {
		_ = os.WriteFile(release, []byte("release"), 0600)
		t.Fatalf("parent open while child holds lock error=%v want ErrResourceRecoveryTaskConsumerWALLocked", err)
	}
	if err := os.WriteFile(release, []byte("release"), 0600); err != nil { t.Fatal(err) }
	if err := cmd.Wait(); err != nil { t.Fatalf("child process failed: %v", err) }

	reopened, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatalf("parent could not acquire lock after child exit: %v", err) }
	if err := reopened.Close(); err != nil { t.Fatal(err) }
}

func TestFileResourceRecoveryTaskConsumerWALV1CloseReportsMissingWriterLock(t *testing.T) {
	requireUnlinkWithOpenHandle(t)
	path := filepath.Join(t.TempDir(), "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(path + ".lock"); err != nil { t.Fatal(err) }
	if err := wal.Close(); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALLockLost) {
		t.Fatalf("Close after external lock removal error=%v want ErrResourceRecoveryTaskConsumerWALLockLost", err)
	}
}


func TestFileWALAtSequenceV1RejectsFramesBeforeSegmentBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "active.wal")
	data := encodeWALRecoveryFramesForTest(t,
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 4, Payload: []byte("four")},
		ResourceRecoveryTaskConsumerWALFrameV1{Sequence: 5, Payload: []byte("five")},
	)
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if _, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(path, 4); !errors.Is(err, ErrResourceRecoveryTaskConsumerWALNonMonotonicSequence) {
		t.Fatalf("opened active segment with frame at/before previous boundary: %v", err)
	}
	writer, err := OpenFileResourceRecoveryTaskConsumerWALAtSequenceV1(path, 3)
	if err != nil { t.Fatalf("open with preceding boundary 3: %v", err) }
	defer writer.Close()
	if got := writer.LastSequence(); got != 5 { t.Fatalf("recovered last sequence=%d, want 5", got) }
	if got, err := writer.Append([]byte("six")); err != nil || got != 6 {
		t.Fatalf("append after boundary recovery sequence=%d err=%v, want 6", got, err)
	}
}


func TestWALIdentityRetriesDirectorySyncAfterFailedCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	injected := errors.New("injected identity directory sync failure")
	var syncCalls int
	wal := &FileResourceRecoveryTaskConsumerWALV1{
		path: path,
		syncDirectory: func(string) error {
			syncCalls++
			return injected
		},
	}
	if err := wal.loadOrCreateIdentityLocked(); !errors.Is(err, injected) {
		t.Fatalf("initial identity creation error=%v, want injected directory sync failure", err)
	}
	identityPath := path + ".identity"
	if _, err := os.Stat(identityPath); err != nil {
		t.Fatalf("identity sidecar should remain after directory sync failure: %v", err)
	}
	if wal.instanceID != "" {
		t.Fatalf("identity was published before directory durability: %q", wal.instanceID)
	}

	wal.syncDirectory = func(dir string) error {
		syncCalls++
		return syncResourceRecoveryTaskConsumerWALDirectoryV1(dir)
	}
	if err := wal.loadOrCreateIdentityLocked(); err != nil {
		t.Fatalf("retry did not re-establish identity directory durability: %v", err)
	}
	if syncCalls != 2 {
		t.Fatalf("identity directory sync calls=%d, want 2", syncCalls)
	}
	if wal.instanceID == "" {
		t.Fatal("successful retry did not publish the persisted identity")
	}
	data, err := os.ReadFile(identityPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSuffix(string(data), "\n"); got != wal.instanceID {
		t.Fatalf("persisted identity=%q, published identity=%q", got, wal.instanceID)
	}
}

func TestFileResourceRecoveryTaskConsumerWALV1RejectsOversizedIdentitySidecar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
	if err != nil { t.Fatal(err) }
	if err := wal.Close(); err != nil { t.Fatal(err) }

	identityPath := path + ".identity"
	if err := os.WriteFile(identityPath, []byte(strings.Repeat("a", 1<<20)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Fatalf("open with oversized identity sidecar error=%v, want bounded-size rejection", err)
	}
	if info, err := os.Stat(identityPath); err != nil || info.Size() != 1<<20 {
		t.Fatalf("oversized identity sidecar was modified: info=%v err=%v", info, err)
	}
}


func TestWALIdentityFailedCreatePreservesPartialSidecar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	identityPath := path + ".identity"
	file, err := os.OpenFile(identityPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { t.Fatal(err) }
	partial := []byte("partial identity")
	if _, err := file.Write(partial); err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("open with partial identity error=%v, want fail-closed malformed rejection", err)
	}
	got, err := os.ReadFile(identityPath)
	if err != nil { t.Fatalf("partial sidecar was unexpectedly removed: %v", err) }
	if !bytes.Equal(got, partial) { t.Fatalf("partial sidecar changed: %q", got) }
	if _, err := os.Lstat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("writer lock remained after failed open: err=%v", err)
	}
	if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("retry with partial identity error=%v, want fail-closed malformed rejection", err)
	}
	got, err = os.ReadFile(identityPath)
	if err != nil || !bytes.Equal(got, partial) {
		t.Fatalf("retry modified partial identity: data=%q err=%v", got, err)
	}
}
func TestFileResourceRecoveryTaskConsumerWALV1RejectsNonCanonicalIdentitySidecars(t *testing.T) {
	for _, tc := range []struct { name string; value string }{
		{name: "missing newline", value: strings.Repeat("a", 64)},
		{name: "carriage return line ending", value: strings.Repeat("a", 64) + "\r\n"},
		{name: "trailing whitespace", value: strings.Repeat("a", 64) + " \n"},
		{name: "leading whitespace", value: " " + strings.Repeat("a", 64) + "\n"},
		{name: "uppercase hexadecimal", value: strings.Repeat("A", 64) + "\n"},
		{name: "non-hexadecimal character", value: strings.Repeat("a", 63) + "z\n"},
		{name: "truncated identity", value: strings.Repeat("a", 63) + "\n"},
		{name: "extra identity byte", value: strings.Repeat("a", 65) + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.wal")
			wal, err := OpenFileResourceRecoveryTaskConsumerWALV1(path)
			if err != nil { t.Fatal(err) }
			if err := wal.Close(); err != nil { t.Fatal(err) }
			identityPath := path + ".identity"
			original := []byte(tc.value)
			if err := os.WriteFile(identityPath, original, 0600); err != nil { t.Fatal(err) }
			if _, err := OpenFileResourceRecoveryTaskConsumerWALV1(path); err == nil || !strings.Contains(err.Error(), "malformed") {
				t.Fatalf("open with non-canonical identity error=%v, want malformed rejection", err)
			}
			got, err := os.ReadFile(identityPath)
			if err != nil || !bytes.Equal(got, original) {
				t.Fatalf("rejected identity sidecar was modified: data=%q err=%v", got, err)
			}
			if _, err := os.Lstat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("writer lock remained after identity rejection: err=%v", err)
			}
		})
	}
}


// A replacement installed while the sidecar descriptor is being read must
// not cause the opener to adopt the detached inode's identity.
func TestWALIdentitySidecarRejectsPathReplacementAfterRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.wal.identity")
	replacement := filepath.Join(dir, "replacement.identity")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 64)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacementIdentityPath := filepath.Join(dir, "replacement-identity-reference")
	if err := os.WriteFile(replacementIdentityPath, []byte(strings.Repeat("c", 64)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	replacementInfo, err := os.Stat(replacementIdentityPath)
	if err != nil {
		t.Fatal(err)
	}
	replacementData := []byte(strings.Repeat("b", 64) + "\n")
	if err := os.WriteFile(replacement, replacementData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if err := validateResourceRecoveryTaskConsumerWALIdentityPathWithLstatV1(path, expected, func(string) (os.FileInfo, error) {
		return replacementInfo, nil
	}); err == nil || !strings.Contains(err.Error(), "changed while reading") {
		t.Fatalf("replacement validation error=%v, want path identity rejection", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, replacementData) {
		t.Fatalf("replacement sidecar was modified: data=%q err=%v", got, err)
	}
}
