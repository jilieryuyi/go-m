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

type walActiveCreationOwnerFileV1 interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
	Stat() (os.FileInfo, error)
}

// persistWALActiveCreationOwnerV1 installs the token sidecar exclusively and
// makes both file contents and the directory entry durable before returning.
// Any failed attempt removes only the inode created by this invocation.
func persistWALActiveCreationOwnerV1(directory, activeFileName, token string) error {
	return persistWALActiveCreationOwnerWithOpsV1(
		directory, activeFileName, token,
		func(path string) (walActiveCreationOwnerFileV1, error) {
			return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		},
		os.Lstat, os.Remove, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
}

func persistWALActiveCreationOwnerWithOpsV1(
	directory, activeFileName, token string,
	openFile func(string) (walActiveCreationOwnerFileV1, error),
	lstatFile func(string) (os.FileInfo, error),
	removeFile func(string) error,
	syncDirectory func(string) error,
) (retErr error) {
	if len(token) != 64 {
		return fmt.Errorf("invalid WAL active creation token length")
	}
	if openFile == nil || lstatFile == nil || removeFile == nil || syncDirectory == nil {
		return fmt.Errorf("WAL active ownership file operations are required")
	}
	path, err := walActiveCreationOwnerPathV1(directory, activeFileName)
	if err != nil { return err }
	file, err := openFile(path)
	if err != nil { return fmt.Errorf("create WAL active ownership sidecar: %w", err) }
	openedInfo, statErr := file.Stat()
	if statErr != nil {
		return errors.Join(fmt.Errorf("identify WAL active ownership sidecar: %w", statErr), file.Close())
	}
	if !openedInfo.Mode().IsRegular() {
		return errors.Join(fmt.Errorf("WAL active ownership sidecar is not a regular file"), file.Close())
	}
	closed, installed := false, false
	defer func() {
		if !closed {
			retErr = errors.Join(retErr, file.Close())
		}
		if installed { return }
		currentInfo, inspectErr := lstatFile(path)
		if errors.Is(inspectErr, os.ErrNotExist) { return }
		if inspectErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("inspect WAL active ownership sidecar during failed-install cleanup: %w", inspectErr))
			return
		}
		if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
			retErr = errors.Join(retErr, fmt.Errorf("WAL active ownership sidecar identity changed; refusing failed-install cleanup"))
			return
		}
		if removeErr := removeFile(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			retErr = errors.Join(retErr, fmt.Errorf("remove incomplete WAL active ownership sidecar: %w", removeErr))
			return
		}
		if syncErr := syncDirectory(directory); syncErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("sync WAL active ownership cleanup: %w", syncErr))
		}
	}()
	currentInfo, err := lstatFile(path)
	if err != nil { return fmt.Errorf("inspect newly created WAL active ownership sidecar: %w", err) }
	if !currentInfo.Mode().IsRegular() || !os.SameFile(openedInfo, currentInfo) {
		return fmt.Errorf("new WAL active ownership sidecar changed identity before write")
	}
	data := []byte(token+"\\n")
	n, writeErr := file.Write(data)
	if writeErr != nil { return fmt.Errorf("write WAL active ownership sidecar: %w", writeErr) }
	if n != len(data) { return fmt.Errorf("write WAL active ownership sidecar: %w", io.ErrShortWrite) }
	if err := file.Sync(); err != nil { return fmt.Errorf("sync WAL active ownership sidecar: %w", err) }
	if err := file.Close(); err != nil {
		closed = true
		return fmt.Errorf("close WAL active ownership sidecar: %w", err)
	}
	closed = true
	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("sync WAL active ownership directory: %w", err)
	}
	installed = true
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
	if string(data) != token+"\n" { return false, fmt.Errorf("WAL active ownership token does not match cleanup tombstone") }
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
