//go:build linux

package runtime

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// openJoinAdaptiveDecisionJournalParent pins the directory containing path by
// walking each component from an already-open starting directory. It rejects
// symlinks in every parent component and returns the final basename separately.
func openJoinAdaptiveDecisionJournalParent(path string) (int, string, error) {
	if path == "" {
		return -1, "", fmt.Errorf("open Join adaptive decision journal: empty path")
	}
	if len(path) > 1 && strings.HasSuffix(path, "/") {
		return -1, "", fmt.Errorf("open Join adaptive decision journal: trailing path separator")
	}

	start := "."
	if strings.HasPrefix(path, "/") {
		start = "/"
	}
	dirFD, err := syscall.Open(start, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1, "", fmt.Errorf("open Join adaptive decision journal starting directory: %w", err)
	}

	components := strings.Split(path, "/")
	filtered := make([]string, 0, len(components))
	for _, component := range components {
		if component != "" {
			filtered = append(filtered, component)
		}
	}
	if len(filtered) == 0 {
		filtered = append(filtered, ".")
	}

	for _, component := range filtered[:len(filtered)-1] {
		if component == "." {
			continue
		}
		nextFD, openErr := syscall.Openat(dirFD, component,
			syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if openErr != nil {
			_ = syscall.Close(dirFD)
			return -1, "", fmt.Errorf("open Join adaptive decision journal parent component %q without following symlinks: %w", component, openErr)
		}
		_ = syscall.Close(dirFD)
		dirFD = nextFD
	}
	return dirFD, filtered[len(filtered)-1], nil
}

// openJoinAdaptiveDecisionJournalFileAt opens the final component relative to
// a pinned parent directory descriptor, preserving the caller's flags while
// adding no-follow, close-on-exec, and non-blocking safeguards.
func openJoinAdaptiveDecisionJournalFileAt(dirFD int, finalComponent string, flag int, perm os.FileMode) (*os.File, error) {
	fd, err := syscall.Openat(dirFD, finalComponent,
		flag|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, uint32(perm.Perm()))
	if err != nil {
		return nil, fmt.Errorf("open Join adaptive decision journal final component %q without following symlinks: %w", finalComponent, err)
	}
	return os.NewFile(uintptr(fd), finalComponent), nil
}

// openJoinAdaptiveDecisionJournalFile resolves every path component without
// following symlinks, then opens the final component relative to the pinned
// parent descriptor.
func openJoinAdaptiveDecisionJournalFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	dirFD, finalComponent, err := openJoinAdaptiveDecisionJournalParent(path)
	if err != nil {
		return nil, err
	}
	file, openErr := openJoinAdaptiveDecisionJournalFileAt(dirFD, finalComponent, flag, perm)
	closeErr := syscall.Close(dirFD)
	if openErr != nil {
		return nil, openErr
	}
	if closeErr != nil {
		_ = file.Close()
		return nil, fmt.Errorf("close Join adaptive decision journal parent descriptor: %w", closeErr)
	}
	return file, nil
}
