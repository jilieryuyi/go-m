package runtime

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

const maxJoinAccuracyLockOwnerBytes = 4096

// readJoinAccuracyLockOwner refuses symlinks and path substitutions. Lock
// ownership is a security boundary: following an owner-file symlink could
// authorize recovery based on data outside the lock directory.
func readJoinAccuracyLockOwner(path string) ([]byte, error) {
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !pathInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("Join accuracy lock owner is not a regular file: %s", pathInfo.Mode())
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat Join accuracy lock owner: %w", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(pathInfo, info) {
		return nil, fmt.Errorf("Join accuracy lock owner path changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxJoinAccuracyLockOwnerBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Join accuracy lock owner: %w", err)
	}
	if len(data) > maxJoinAccuracyLockOwnerBytes {
		return nil, fmt.Errorf("Join accuracy lock owner exceeds %d bytes", maxJoinAccuracyLockOwnerBytes)
	}
	return bytes.Clone(data), nil
}
