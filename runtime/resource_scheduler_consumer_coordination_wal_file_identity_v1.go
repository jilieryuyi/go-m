package runtime

import (
	"fmt"
	"os"
)

// openVerifiedRegularWALFileV1 rejects symlinks and verifies that the opened
// descriptor still refers to the regular-file inode observed at the path.
// The returned descriptor is owned by the caller and must be closed.
func openVerifiedRegularWALFileV1(path, description string) (*os.File, os.FileInfo, error) {
	return openVerifiedRegularWALFileWithModeV1(path, description, os.O_RDONLY)
}

// openVerifiedRegularWALFileForUpdateV1 behaves like
// openVerifiedRegularWALFileV1 but requests update access, which the platform
// requires before a durability flush of the descriptor can succeed.
func openVerifiedRegularWALFileForUpdateV1(path, description string) (*os.File, os.FileInfo, error) {
	return openVerifiedRegularWALFileWithModeV1(path, description, os.O_RDWR)
}

func openVerifiedRegularWALFileWithModeV1(path, description string, flag int) (*os.File, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("stat %s: %w", description, err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", description)
	}
	file, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", description, err)
	}
	openedInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, fmt.Errorf("stat opened %s: %w", description, err)
	}
	if !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
		_ = file.Close()
		return nil, nil, fmt.Errorf("%s identity changed while opening", description)
	}
	return file, openedInfo, nil
}
