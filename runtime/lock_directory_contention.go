package runtime

import (
	"errors"
	"os"
)

// isLockDirectoryContention reports whether a failed lock-directory creation
// only means another owner already holds the lock. Creating a directory that
// has been removed but not yet fully released fails with a permission error on
// some platforms instead of os.ErrExist, so treating every non-ErrExist failure
// as fatal aborts a legitimate holder of the lock.
func isLockDirectoryContention(err error) bool {
	return errors.Is(err, os.ErrPermission)
}
