package runtime

import (
	"errors"
	"os"
	"runtime"
)

// errDirectorySyncUnsupported reports that the host platform cannot flush
// directory handles. Windows rejects flushing directory handles, so the crash
// durability of a directory entry is not observable there.
var errDirectorySyncUnsupported = errors.New("directory sync is not supported on this platform")

// directorySyncError normalizes a directory flush error. Platforms that reject
// flushing directory handles report errDirectorySyncUnsupported so callers can
// treat the flush as best-effort; every other failure is returned unchanged.
func directorySyncError(err error) error {
	if err == nil {
		return nil
	}
	if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
		return errDirectorySyncUnsupported
	}
	return err
}

// isDirectorySyncUnsupported reports whether err only signals that the host
// cannot flush directory handles. Such an error is not a durability failure:
// callers flush the file payload before renaming it into place, so the payload
// is on disk and only the directory entry flush is unavailable.
func isDirectorySyncUnsupported(err error) bool {
	return err != nil && errors.Is(err, errDirectorySyncUnsupported)
}

// syncDirectoryHandle flushes the metadata of the directory referenced by
// handle so that a completed rename inside it survives a crash. Platforms that
// reject directory flushes report errDirectorySyncUnsupported.
func syncDirectoryHandle(directory *os.File) error {
	if directory == nil {
		return nil
	}
	return directorySyncError(directory.Sync())
}

// syncOpenedDirectory syncs directory and closes it, tolerating platforms that
// cannot flush directory handles.
func syncOpenedDirectory(directory *os.File) error {
	syncErr := syncDirectoryHandle(directory)
	closeErr := directory.Close()
	if isDirectorySyncUnsupported(syncErr) {
		syncErr = nil
	}
	return errors.Join(syncErr, closeErr)
}

// syncDirectoryPath opens dir and syncs it, tolerating platforms that cannot
// flush directory handles. A failure to open dir is always reported.
func syncDirectoryPath(dir string) error {
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	return syncOpenedDirectory(directory)
}
