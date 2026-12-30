//go:build !linux

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The portable fallback preserves identity checks and the caller's injected
// remove/sync semantics. It cannot provide Linux descriptor-relative unlinkat
// guarantees, so callers must treat it as a conservative path-based fallback.
func removeWALRetentionQuarantineDirectoryAtV1(path string, expected os.FileInfo, syncDirectory func(string) error) error {
	if syncDirectory == nil {
		return fmt.Errorf("WAL quarantine directory sync operation is required")
	}
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		// Complete the parent-directory durability barrier on retries after an
		// earlier unlink succeeded but its sync failed.
		if syncErr := syncDirectory(filepath.Dir(path)); syncErr != nil {
			return fmt.Errorf("WAL quarantine directory is already absent but parent sync failed; recovery state is ambiguous: %w", syncErr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect WAL quarantine directory before portable retirement: %w", err)
	}
	if expected == nil || !current.IsDir() || !os.SameFile(expected, current) {
		return fmt.Errorf("WAL quarantine directory changed identity; preserving replacement at %q", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("WAL quarantine directory removed but parent sync failed; recovery state is ambiguous: %w", err)
	}
	return nil
}
