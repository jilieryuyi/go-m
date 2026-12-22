//go:build linux

package runtime

import (
	"fmt"
	"os"
	"path/filepath"
)

// removeWALRetentionQuarantineDirectoryAtV1 retires the expected empty child
// relative to an opened parent directory. The parent descriptor remains pinned
// through unlinkat and the injected durability barrier.
func removeWALRetentionQuarantineDirectoryAtV1(path string, expected os.FileInfo, syncDirectory func(string) error) error {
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
	defer handle.close()
	return handle.removeEmptyDirectoryWithSync(name, expected, func() error {
		return syncDirectory(parent)
	})
}
