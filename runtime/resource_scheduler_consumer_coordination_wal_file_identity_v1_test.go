package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenVerifiedRegularWALFileV1ReturnsVerifiedDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "active.wal")
	if err := os.WriteFile(path, []byte("wal"), 0600); err != nil {
		t.Fatal(err)
	}
	file, info, err := openVerifiedRegularWALFileV1(path, "test WAL")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
		t.Fatal("helper returned a descriptor that does not match the verified regular file")
	}
}

func TestOpenVerifiedRegularWALFileV1RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.wal")
	link := filepath.Join(dir, "active.wal")
	if err := os.WriteFile(target, []byte("wal"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	file, _, err := openVerifiedRegularWALFileV1(link, "test WAL")
	if err == nil {
		if file != nil {
			_ = file.Close()
		}
		t.Fatal("helper accepted a symlink as a regular WAL file")
	}
}
