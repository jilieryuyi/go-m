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
