package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// walActiveCreationOwnerPathV1 stores rotation ownership separately from the
// WAL stream. Its name is derived only from a validated basename.
func walActiveCreationOwnerPathV1(directory, activeFileName string) (string, error) {
	if directory == "" || activeFileName == "" || filepath.Base(activeFileName) != activeFileName ||
		strings.ContainsAny(activeFileName, "/\\\\") || activeFileName == "." || activeFileName == ".." {
		return "", fmt.Errorf("invalid WAL active ownership path")
	}
	return filepath.Join(directory, activeFileName+".rotation-owner"), nil
}

// persistWALActiveCreationOwnerV1 installs the token sidecar exclusively and
// makes both file contents and the directory entry durable before returning.
func persistWALActiveCreationOwnerV1(directory, activeFileName, token string) error {
	if len(token) != 64 {
		return fmt.Errorf("invalid WAL active creation token length")
	}
	path, err := walActiveCreationOwnerPathV1(directory, activeFileName)
	if err != nil { return err }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { return fmt.Errorf("create WAL active ownership sidecar: %w", err) }
	data := []byte(token+"\n")
	n, writeErr := file.Write(data)
	if writeErr == nil && n != len(data) { writeErr = io.ErrShortWrite }
	if writeErr != nil {
		_ = file.Close()
		return fmt.Errorf("write WAL active ownership sidecar: %w", writeErr)
	}
	if err := file.Sync(); err != nil { _ = file.Close(); return fmt.Errorf("sync WAL active ownership sidecar: %w", err) }
	if err := file.Close(); err != nil { return fmt.Errorf("close WAL active ownership sidecar: %w", err) }
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(directory); err != nil {
		return fmt.Errorf("sync WAL active ownership directory: %w", err)
	}
	return nil
}

// verifyWALActiveCreationOwnerV1 proves that the ownership sidecar contains
// exactly the token durably recorded in the matching rotation intent.
func verifyWALActiveCreationOwnerV1(directory, activeFileName, token string) error {
	if len(token) != 64 { return fmt.Errorf("rotation intent has no usable active creation token") }
	path, err := walActiveCreationOwnerPathV1(directory, activeFileName)
	if err != nil { return err }
	file, _, err := openVerifiedRegularWALFileV1(path, "WAL active ownership sidecar")
	if err != nil { return err }
	data, readErr := io.ReadAll(io.LimitReader(file, 66))
	closeErr := file.Close()
	if readErr != nil { return fmt.Errorf("read WAL active ownership sidecar: %w", readErr) }
	if closeErr != nil { return fmt.Errorf("close WAL active ownership sidecar: %w", closeErr) }
	if string(data) != token+"\n" { return fmt.Errorf("WAL active ownership token does not match rotation intent") }
	return nil
}


// removeVerifiedWALActiveCreationOwnerV1 removes only the regular-file inode
// whose contents match the durable creation token. The caller must hold the
// WAL lifecycle locks so cooperating processes cannot replace the sidecar
// between verification and unlink.
func removeVerifiedWALActiveCreationOwnerV1(directory, activeFileName, token string) (bool, error) {
	if len(token) != 64 { return false, fmt.Errorf("rotation cleanup has no usable active creation token") }
	path, err := walActiveCreationOwnerPathV1(directory, activeFileName)
	if err != nil { return false, err }
	file, openedInfo, err := openVerifiedRegularWALFileV1(path, "WAL active ownership sidecar")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return false, nil }
		return false, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, 66))
	closeErr := file.Close()
	if readErr != nil { return false, fmt.Errorf("read WAL active ownership sidecar before unlink: %w", readErr) }
	if closeErr != nil { return false, fmt.Errorf("close WAL active ownership sidecar before unlink: %w", closeErr) }
	if string(data) != token+"\\n" { return false, fmt.Errorf("WAL active ownership token does not match cleanup tombstone") }
	currentInfo, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { return false, nil }
		return false, fmt.Errorf("re-stat WAL active ownership sidecar before unlink: %w", err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
		return false, fmt.Errorf("WAL active ownership sidecar identity changed before unlink")
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) { return false, nil }
		return false, fmt.Errorf("unlink verified WAL active ownership sidecar: %w", err)
	}
	return true, nil
}
