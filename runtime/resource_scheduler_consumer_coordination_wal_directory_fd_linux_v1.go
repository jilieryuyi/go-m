//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"syscall"
	"unsafe"
)

// resourceRecoveryTaskConsumerWALDirectoryHandleV1 pins a directory inode.
// Operations performed with Openat remain anchored to this directory even if
// its pathname is renamed or replaced after the handle is opened.
type resourceRecoveryTaskConsumerWALDirectoryHandleV1 struct {
	file *os.File
	info os.FileInfo
}

func openResourceRecoveryTaskConsumerWALDirectoryHandleV1(path string) (*resourceRecoveryTaskConsumerWALDirectoryHandleV1, error) {
	if path == "" {
		return nil, fmt.Errorf("WAL directory path must not be empty")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open WAL directory without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat pinned WAL directory: %w", err)
	}
	if !info.IsDir() {
		_ = file.Close()
		return nil, fmt.Errorf("WAL directory handle does not reference a directory")
	}
	return &resourceRecoveryTaskConsumerWALDirectoryHandleV1{file: file, info: info}, nil
}

func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) close() error {
	if h == nil || h.file == nil {
		return nil
	}
	return h.file.Close()
}

// openRegularFile opens one basename relative to the pinned directory. It
// rejects traversal, symlinks, non-regular files, and unexpected inode changes.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) openRegularFile(name string, expected os.FileInfo) (*os.File, error) {
	if h == nil || h.file == nil {
		return nil, fmt.Errorf("WAL directory handle is not open")
	}
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return nil, fmt.Errorf("WAL directory entry must be a single basename")
	}
	fd, err := syscall.Openat(int(h.file.Fd()), name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open WAL entry relative to pinned directory: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat WAL entry opened relative to pinned directory: %w", err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("WAL directory entry is not a regular file")
	}
	if expected != nil && !os.SameFile(expected, info) {
		_ = file.Close()
		return nil, fmt.Errorf("WAL directory entry inode changed")
	}
	return file, nil
}


// sync flushes directory metadata through the pinned descriptor rather than
// resolving the directory pathname again.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) sync() error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	return h.file.Sync()
}

 
// removeEmptyDirectory removes an expected empty child directory relative
// to the pinned parent descriptor. The parent lock and private-directory policy
// serialize cooperating WAL mutators; the child is opened without following
// symlinks and its inode is checked before the descriptor-relative removal.
// Non-cooperating processes with the same filesystem privileges remain outside
// the advisory-lock trust boundary.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) removeEmptyDirectory(name string, expected os.FileInfo) error {
	return h.removeEmptyDirectoryWithSync(name, expected, h.sync)
}

// removeEmptyDirectoryWithSync keeps the durability barrier injectable so
// callers can exercise the post-unlink ambiguous-state path deterministically.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) removeEmptyDirectoryWithSync(name string, expected os.FileInfo, syncDirectory func() error) (resultErr error) {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	if !validResourceRecoveryTaskConsumerWALDirectoryBasenameV1(name) || expected == nil || !expected.IsDir() {
		return fmt.Errorf("empty WAL directory removal requires a safe basename and expected directory identity")
	}
	if syncDirectory == nil {
		return fmt.Errorf("empty WAL directory removal requires a parent sync operation")
	}
	if err := h.lockExclusive(); err != nil {
		return err
	}
	defer func() {
		if err := h.unlockExclusive(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("unlock WAL directory after child removal: %w", err))
		}
	}()
	if err := h.validatePrivateDirectory(uint32(os.Geteuid())); err != nil {
		return fmt.Errorf("WAL directory security policy rejected child removal: %w", err)
	}
	fd, err := syscall.Openat(int(h.file.Fd()), name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, syscall.ENOENT) {
		// A previous attempt may have unlinked the child but failed to sync the
		// parent. Treat absence as an idempotent retry and complete that barrier.
		if syncErr := syncDirectory(); syncErr != nil {
			return fmt.Errorf("WAL child directory is already absent but pinned parent sync failed; recovery state is ambiguous: %w", syncErr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("open WAL child directory relative to pinned parent: %w", err)
	}
	child := os.NewFile(uintptr(fd), name)
	defer func() {
		if err := child.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close pinned WAL child directory: %w", err))
		}
	}()
	info, err := child.Stat()
	if err != nil {
		return fmt.Errorf("stat pinned WAL child directory: %w", err)
	}
	if !info.IsDir() || !os.SameFile(expected, info) {
		return fmt.Errorf("WAL child directory identity changed; preserving replacement %q", name)
	}
	entries, err := child.ReadDir(1)
	if err != nil && err != io.EOF {
		return fmt.Errorf("read pinned WAL child directory: %w", err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("WAL child directory %q is not empty", name)
	}
	namePtr, err := syscall.BytePtrFromString(name)
	if err != nil {
		return fmt.Errorf("encode WAL child directory name: %w", err)
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_UNLINKAT, h.file.Fd(), uintptr(unsafe.Pointer(namePtr)), uintptr(0x200), 0, 0, 0)
	goruntime.KeepAlive(namePtr)
	if errno != 0 {
		return fmt.Errorf("remove empty WAL child directory relative to pinned parent: %w", errno)
	}
	// The namespace mutation is not durable until the pinned parent directory
	// has been synchronized. An error is ambiguous: the entry may already be
	// gone, so callers must retry by inspecting the directory rather than
	// attempting an unsafe pathname-based rollback.
	if err := syncDirectory(); err != nil {
		return fmt.Errorf("empty WAL child directory removed but pinned parent sync failed; recovery state is ambiguous: %w", err)
	}
	return nil
}

// exchangeEntries atomically exchanges two directory entries relative to the
// pinned directory. It does not compare inode identities: callers must pin and
// validate both objects before and after the exchange. The operation never
// follows a final-component symlink; it exchanges the directory entries.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) exchangeEntries(first, second string) error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	if !validResourceRecoveryTaskConsumerWALDirectoryBasenameV1(first) ||
		!validResourceRecoveryTaskConsumerWALDirectoryBasenameV1(second) || first == second {
		return fmt.Errorf("WAL directory exchange requires two distinct basenames")
	}
	return resourceRecoveryTaskConsumerWALRenameExchangeAtV1(int(h.file.Fd()), first, second)
}

func validResourceRecoveryTaskConsumerWALDirectoryBasenameV1(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name
}




// validatePrivateDirectory checks the currently pinned directory inode rather
// than its pathname. Group- or world-writable directories are rejected because
// advisory flock cannot constrain writers that do not cooperate.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) validatePrivateDirectory(expectedUID uint32) error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	info, err := h.file.Stat()
	if err != nil {
		return fmt.Errorf("stat pinned WAL directory for ownership validation: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("pinned WAL handle no longer references a directory")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("WAL directory ownership metadata is unavailable")
	}
	if stat.Uid != expectedUID {
		return fmt.Errorf("WAL directory owner mismatch: got uid %d, want %d", stat.Uid, expectedUID)
	}
	if info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("WAL directory is group- or world-writable")
	}
	return nil
}

// lockExclusive acquires the advisory exclusive lock associated with this
// directory's open file description. All cooperating WAL directory mutators
// must use the same lock protocol; this does not constrain non-cooperating
// processes or replace filesystem permissions.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) lockExclusive() error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	if err := syscall.Flock(int(h.file.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("acquire WAL directory recovery lock: %w", err)
	}
	return nil
}

// tryLockExclusive is the non-blocking form, primarily useful for coordination
// checks and deterministic contention tests.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) tryLockExclusive() error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	if err := syscall.Flock(int(h.file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("try acquire WAL directory recovery lock: %w", err)
	}
	return nil
}

func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) unlockExclusive() error {
	if h == nil || h.file == nil {
		return fmt.Errorf("WAL directory handle is not open")
	}
	if err := syscall.Flock(int(h.file.Fd()), syscall.LOCK_UN); err != nil {
		return fmt.Errorf("release WAL directory recovery lock: %w", err)
	}
	return nil
}

// exchangeEntriesVerified keeps both expected inodes open across the atomic
// rename exchange and verifies the postcondition through fresh descriptor-
// relative opens. A failed postcondition is reported without an unsafe
// best-effort rollback: another writer may already have changed either name.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) exchangeEntriesVerified(first, second string, expectedFirst, expectedSecond os.FileInfo) error {
	return h.exchangeEntriesVerifiedWithSync(first, second, expectedFirst, expectedSecond, h.sync)
}

// exchangeEntriesVerifiedWithSync keeps cleanup-error behavior testable while
// retaining the production descriptor sync as the default durability barrier.
func (h *resourceRecoveryTaskConsumerWALDirectoryHandleV1) exchangeEntriesVerifiedWithSync(first, second string, expectedFirst, expectedSecond os.FileInfo, syncDirectory func() error) (resultErr error) {
	if expectedFirst == nil || expectedSecond == nil {
		return fmt.Errorf("verified WAL exchange requires both expected inode identities")
	}
	if syncDirectory == nil {
		return fmt.Errorf("verified WAL exchange requires a directory sync operation")
	}
	if err := h.lockExclusive(); err != nil {
		return err
	}
	defer func() {
		if err := h.unlockExclusive(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("release WAL directory recovery lock after verified exchange: %w", err))
		}
	}()
	if err := h.validatePrivateDirectory(uint32(os.Geteuid())); err != nil {
		return fmt.Errorf("WAL directory security policy rejected exchange: %w", err)
	}
	firstFile, err := h.openRegularFile(first, expectedFirst)
	if err != nil {
		return fmt.Errorf("verify first WAL entry before exchange: %w", err)
	}
	defer func() {
		if err := firstFile.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close first pinned WAL entry after verified exchange: %w", err))
		}
	}()
	secondFile, err := h.openRegularFile(second, expectedSecond)
	if err != nil {
		return fmt.Errorf("verify second WAL entry before exchange: %w", err)
	}
	defer func() {
		if err := secondFile.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close second pinned WAL entry after verified exchange: %w", err))
		}
	}()

	if err := h.exchangeEntries(first, second); err != nil {
		return err
	}
	// Persist the namespace transition before reporting a successful exchange.
	// A sync error is ambiguous: the exchange may already be visible, so do not
	// attempt an automatic reverse exchange.
	if err := syncDirectory(); err != nil {
		return fmt.Errorf("WAL entries exchanged but directory sync failed; recovery state is ambiguous: %w", err)
	}
	// Keep the original descriptors alive until both names have been checked.
	firstAfter, err := h.openRegularFile(first, expectedSecond)
	if err != nil {
		return fmt.Errorf("WAL exchange postcondition failed at %q; manual recovery required: %w", first, err)
	}
	if err := firstAfter.Close(); err != nil {
		return fmt.Errorf("close first postcondition WAL entry after verified exchange: %w", err)
	}
	secondAfter, err := h.openRegularFile(second, expectedFirst)
	if err != nil {
		return fmt.Errorf("WAL exchange postcondition failed at %q; manual recovery required: %w", second, err)
	}
	if err := secondAfter.Close(); err != nil {
		return fmt.Errorf("close second postcondition WAL entry after verified exchange: %w", err)
	}
	return nil
}
