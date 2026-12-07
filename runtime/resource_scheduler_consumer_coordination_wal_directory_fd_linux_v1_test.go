//go:build linux

package runtime

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWALDirectoryHandleOpensEntryRelativeToPinnedDirectoryV1(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	path := filepath.Join(dir, "evidence")
	if err := os.WriteFile(path, []byte("evidence"), 0600); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	pinned, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }

	// Rename and replace the directory pathname. The open directory descriptor
	// must continue to address the original directory inode.
	moved := filepath.Join(root, "wal-moved")
	if err := os.Rename(dir, moved); err != nil { t.Fatal(err) }
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "evidence"), []byte("replacement"), 0600); err != nil { t.Fatal(err) }

	file, err := handle.openRegularFile("evidence", pinned)
	if err != nil { t.Fatal(err) }
	defer file.Close()
	got, err := os.ReadFile(filepath.Join(moved, "evidence"))
	if err != nil { t.Fatal(err) }
	if string(got) != "evidence" { t.Fatalf("pinned directory resolved replacement: %q", got) }
}

func TestWALDirectoryHandleRejectsSymlinkAndTraversalV1(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("target"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	for _, name := range []string{"link", "../target", ".", ""} {
		if file, err := handle.openRegularFile(name, nil); err == nil {
			_ = file.Close()
			t.Errorf("accepted unsafe directory entry %q", name)
		}
	}
}

func TestWALDirectoryHandleRejectsUnexpectedInodeV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "evidence")
	if err := os.WriteFile(path, []byte("first"), 0600); err != nil { t.Fatal(err) }
	expected, err := os.Lstat(path)
	if err != nil { t.Fatal(err) }
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	if err := os.WriteFile(path, []byte("second"), 0600); err != nil { t.Fatal(err) }

	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if file, err := handle.openRegularFile("evidence", expected); err == nil {
		_ = file.Close()
		t.Fatal("accepted a replacement inode")
	}
}

func TestWALDirectoryHandleRejectsFIFOWithoutBlockingV1(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0600); err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	if file, err := handle.openRegularFile("pipe", nil); err == nil {
		_ = file.Close()
		t.Fatal("accepted a FIFO as regular WAL evidence")
	}
}

func TestWALDirectoryHandleSyncUsesPinnedDescriptorV1(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "wal")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(dir)
	if err != nil { t.Fatal(err) }
	defer handle.close()
	moved := filepath.Join(root, "wal-moved")
	if err := os.Rename(dir, moved); err != nil { t.Fatal(err) }
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	if err := handle.sync(); err != nil { t.Fatalf("sync pinned directory: %v", err) }
}
