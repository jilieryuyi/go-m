//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// removeWALRetentionQuarantineDirectoryAtV1 retires the expected empty child
// relative to an opened parent directory. The parent descriptor remains pinned
// through unlinkat and the injected durability barrier.
func removeWALRetentionQuarantineDirectoryAtV1(path string, expected os.FileInfo, syncDirectory func(string) error) (retErr error) {
	if syncDirectory == nil {
		return fmt.Errorf("WAL quarantine directory sync operation is required")
	}
	if expected == nil || !expected.IsDir() {
		return fmt.Errorf("expected WAL quarantine directory identity is required")
	}
	parent := filepath.Dir(path)
	name := filepath.Base(path)
	handle, err := openResourceRecoveryTaskConsumerWALDirectoryHandleV1(parent)
	if err != nil {
		return fmt.Errorf("open pinned WAL quarantine parent: %w", err)
	}
	defer func() {
		if closeErr := handle.close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close pinned WAL quarantine parent: %w", closeErr))
		}
	}()
	return handle.removeEmptyDirectoryWithSync(name, expected, func() error {
		// Keep the existing injected path-based durability seam, then always
		// sync the pinned descriptor. The latter is authoritative if the parent
		// pathname was replaced after the descriptor was opened.
		if err := syncDirectory(parent); err != nil {
			return err
		}
		return handle.sync()
	})
}
