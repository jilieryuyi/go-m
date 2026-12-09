//go:build linux

package runtime

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// openJoinAdaptiveDecisionJournalFile resolves each path component relative to
// an already-open directory descriptor. O_NOFOLLOW on every directory open
// prevents a parent-component symlink from redirecting journal access; the
// final open also preserves the caller's flags while adding descriptor safety.
func openJoinAdaptiveDecisionJournalFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	if path == "" {
		return nil, fmt.Errorf("open Join adaptive decision journal: empty path")
	}
	if len(path) > 1 && strings.HasSuffix(path, "/") {
		return nil, fmt.Errorf("open Join adaptive decision journal: trailing path separator")
	}

	start := "."
	if strings.HasPrefix(path, "/") {
		start = "/"
	}
	dirFD, err := syscall.Open(start, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open Join adaptive decision journal starting directory: %w", err)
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
			return nil, fmt.Errorf("open Join adaptive decision journal parent component %q without following symlinks: %w", component, openErr)
		}
		_ = syscall.Close(dirFD)
		dirFD = nextFD
	}

	finalComponent := filtered[len(filtered)-1]
	fd, err := syscall.Openat(dirFD, finalComponent,
		flag|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, uint32(perm.Perm()))
	closeErr := syscall.Close(dirFD)
	if err != nil {
		return nil, fmt.Errorf("open Join adaptive decision journal final component %q without following symlinks: %w", finalComponent, err)
	}
	if closeErr != nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("close Join adaptive decision journal parent descriptor: %w", closeErr)
	}
	return os.NewFile(uintptr(fd), path), nil
}
