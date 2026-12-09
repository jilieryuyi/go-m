//go:build linux

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenJoinAdaptiveDecisionJournalFileRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.jsonl")
	path := filepath.Join(dir, "journal.jsonl")
	if err := os.WriteFile(target, []byte("untouched\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	file, err := openJoinAdaptiveDecisionJournalFile(path, os.O_RDWR, 0600)
	if file != nil {
		_ = file.Close()
		t.Fatal("opened journal symlink")
	}
	if !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("open error=%v, want ELOOP", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "untouched\n" {
		t.Fatalf("symlink target changed: %q", got)
	}
}

func TestOpenJoinAdaptiveDecisionJournalFileCreatesExclusiveCloexec(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	file, err := openJoinAdaptiveDecisionJournalFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("created journal mode=%v, want regular file", info.Mode())
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("created journal permissions=%#o, want 0600", got)
	}

	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, file.Fd(), uintptr(syscall.F_GETFD), 0)
	if errno != 0 {
		t.Fatalf("fcntl(F_GETFD): %v", errno)
	}
	if flags&syscall.FD_CLOEXEC == 0 {
		t.Fatal("journal descriptor is missing FD_CLOEXEC")
	}

	if second, err := openJoinAdaptiveDecisionJournalFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600); err == nil {
		_ = second.Close()
		t.Fatal("exclusive create unexpectedly reopened an existing journal")
	} else if !errors.Is(err, syscall.EEXIST) {
		t.Fatalf("exclusive create error=%v, want EEXIST", err)
	}
}

func TestOpenJoinAdaptiveDecisionJournalFileDoesNotBlockOnFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.fifo")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}

	file, err := openJoinAdaptiveDecisionJournalFile(path, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("opening FIFO should be non-blocking so it can be rejected by file-type validation: %v", err)
	}
	defer file.Close()

	if _, err := verifyJoinAdaptiveDecisionJournalFile(path, file); err == nil {
		t.Fatal("expected FIFO journal path to be rejected as non-regular")
	}
}

func TestOpenJoinAdaptiveDecisionJournalFileRejectsParentSymlink(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.Mkdir(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(realDir, "journal.jsonl")
	if err := os.WriteFile(target, []byte("untouched\n"), 0600); err != nil {
		t.Fatal(err)
	}
	parentLink := filepath.Join(root, "linked")
	if err := os.Symlink(realDir, parentLink); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	file, err := openJoinAdaptiveDecisionJournalFile(filepath.Join(parentLink, "journal.jsonl"), os.O_RDONLY, 0)
	if file != nil {
		_ = file.Close()
		t.Fatal("opened journal through symlinked parent directory")
	}
	if !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("open error=%v, want ELOOP", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "untouched\n" {
		t.Fatalf("parent-symlink target changed: %q", got)
	}
}

func TestOpenJoinAdaptiveDecisionJournalFileAllowsNestedRealDirectories(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "one", "two")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "journal.jsonl")
	file, err := openJoinAdaptiveDecisionJournalFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatalf("open nested regular path: %v", err)
	}
	defer file.Close()
	if _, err := verifyJoinAdaptiveDecisionJournalFile(path, file); err != nil {
		t.Fatalf("verify nested regular path: %v", err)
	}
}

func TestOpenJoinAdaptiveDecisionJournalFileAtPinsRenamedParent(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	originalPath := filepath.Join(parent, "journal.jsonl")
	if err := os.WriteFile(originalPath, []byte("original journal\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	attackerDir := filepath.Join(root, "attacker")
	if err := os.Mkdir(attackerDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attackerDir, "journal.jsonl"), []byte("redirected journal\\n"), 0600); err != nil {
		t.Fatal(err)
	}

	parentFD, finalComponent, err := openJoinAdaptiveDecisionJournalParent(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(parentFD)

	movedParent := filepath.Join(root, "moved-parent")
	if err := os.Rename(parent, movedParent); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(attackerDir, parent); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	file, err := openJoinAdaptiveDecisionJournalFileAt(parentFD, finalComponent, os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open through pinned parent descriptor: %v", err)
	}
	defer file.Close()
	got, err := os.ReadFile(file.Name())
	if err == nil {
		t.Fatal("os.ReadFile(file.Name()) unexpectedly used the descriptor")
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	content := make([]byte, len("original journal\\n"))
	if _, err := file.Read(content); err != nil {
		t.Fatal(err)
	}
	if string(content) != "original journal\\n" {
		t.Fatalf("opened content = %q, want original journal", content)
	}
}
