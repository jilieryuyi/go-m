//go:build linux

package runtime

import (
	"fmt"
	"os"
	"syscall"
)

// openJoinAdaptiveDecisionJournalFile prevents a final-component symlink from
// being followed by the kernel. Lstat/descriptor identity checks remain in
// place to detect replacement of the path after this open.
func openJoinAdaptiveDecisionJournalFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	fd, err := syscall.Open(path, flag|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, uint32(perm.Perm()))
	if err != nil {
		return nil, fmt.Errorf("open Join adaptive decision journal without following symlinks: %w", err)
	}
	return os.NewFile(uintptr(fd), path), nil
}
