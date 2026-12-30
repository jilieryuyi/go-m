//go:build !linux

package runtime

import "os"

// Non-Linux platforms use the standard library open operation. The repository
// still validates the opened descriptor against Lstat; equivalent atomic
// no-follow semantics are platform-specific and are not claimed here.
func openJoinAdaptiveDecisionJournalFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(path, flag, perm)
}
