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
		// Keep the existing injected path-based durability seam, but do not let
		// its failure suppress the authoritative pinned-descriptor sync. The
		// parent pathname may have been replaced, or the path-based barrier may
		// fail independently while the original directory remains syncable.
		pathSyncErr := syncDirectory(parent)
		pinnedSyncErr := handle.sync()
		if pathSyncErr != nil {
			pathSyncErr = fmt.Errorf("sync WAL quarantine parent path: %w", pathSyncErr)
		}
		if pinnedSyncErr != nil {
			pinnedSyncErr = fmt.Errorf("sync pinned WAL quarantine parent: %w", pinnedSyncErr)
		}
		return errors.Join(pathSyncErr, pinnedSyncErr)
	})
}
