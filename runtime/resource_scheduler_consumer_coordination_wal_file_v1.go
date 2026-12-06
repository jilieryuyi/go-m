package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrResourceRecoveryTaskConsumerWALClosed = errors.New("WAL file is closed")
	ErrResourceRecoveryTaskConsumerWALNeedsRecovery = errors.New("WAL file requires reopen and recovery after write failure")
	ErrResourceRecoveryTaskConsumerWALNonMonotonicSequence = errors.New("WAL frame sequence is not strictly increasing")
)

// FileResourceRecoveryTaskConsumerWALV1 is a single-writer append-only WAL.
// Callers must ensure that no other WAL instance or process writes the same path.
type FileResourceRecoveryTaskConsumerWALV1 struct {
	mu sync.Mutex
	path string
	file *os.File
	lastSequence uint64
	closed bool
	syncDirectory func(string) error
}

func OpenFileResourceRecoveryTaskConsumerWALV1(path string) (*FileResourceRecoveryTaskConsumerWALV1, error) {
	if path == "" { return nil, fmt.Errorf("WAL path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve WAL path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, fmt.Errorf("create WAL directory: %w", err)
	}
	w := &FileResourceRecoveryTaskConsumerWALV1{path: absolute, syncDirectory: syncResourceRecoveryTaskConsumerWALDirectoryV1}
	if err := w.openAndRecoverLocked(); err != nil { return nil, err }
	return w, nil
}

func (w *FileResourceRecoveryTaskConsumerWALV1) openAndRecoverLocked() error {
	file, err := os.OpenFile(w.path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil { return fmt.Errorf("open WAL file: %w", err) }
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return fmt.Errorf("secure WAL file: %w", err) }
	// Sync on every open, not only when O_EXCL reports creation. If a previous
	// open created the file but its directory sync failed, the next open must
	// retry the durability barrier instead of treating the file as established.
	syncDirectory := w.syncDirectory
	if syncDirectory == nil { syncDirectory = syncResourceRecoveryTaskConsumerWALDirectoryV1 }
	if err := syncDirectory(filepath.Dir(w.path)); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync WAL directory before recovery: %w", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil { _ = file.Close(); return fmt.Errorf("seek WAL file: %w", err) }
	var offset int64
	var last uint64
	for {
		frame, err := ReadResourceRecoveryTaskConsumerWALFrameV1(file)
		if errors.Is(err, io.EOF) { break }
		if errors.Is(err, ErrResourceRecoveryTaskConsumerWALTruncatedFrame) {
			if truncateErr := file.Truncate(offset); truncateErr != nil {
				_ = file.Close()
				return fmt.Errorf("truncate incomplete WAL tail: %w", truncateErr)
			}
			if _, seekErr := file.Seek(offset, io.SeekStart); seekErr != nil {
				_ = file.Close()
				return fmt.Errorf("seek recovered WAL tail: %w", seekErr)
			}
			if syncErr := file.Sync(); syncErr != nil { _ = file.Close(); return fmt.Errorf("sync recovered WAL tail: %w", syncErr) }
			break
		}
		if err != nil { _ = file.Close(); return fmt.Errorf("recover WAL at offset %d: %w", offset, err) }
		if frame.Sequence <= last {
			_ = file.Close()
			return fmt.Errorf("%w: got %d after %d", ErrResourceRecoveryTaskConsumerWALNonMonotonicSequence, frame.Sequence, last)
		}
		encoded, err := MarshalResourceRecoveryTaskConsumerWALFrameV1(frame)
		if err != nil { _ = file.Close(); return fmt.Errorf("re-encode recovered WAL frame: %w", err) }
		offset += int64(len(encoded))
		last = frame.Sequence
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil { _ = file.Close(); return fmt.Errorf("seek WAL append position: %w", err) }
	w.file = file
	w.lastSequence = last
	return nil
}

// Append writes one frame and syncs it before publishing the sequence in memory.
func (w *FileResourceRecoveryTaskConsumerWALV1) Append(payload []byte) (uint64, error) {
	if w == nil { return 0, ErrResourceRecoveryTaskConsumerWALClosed }
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed { return 0, ErrResourceRecoveryTaskConsumerWALClosed }
	if w.file == nil { return 0, ErrResourceRecoveryTaskConsumerWALNeedsRecovery }
	if w.lastSequence == ^uint64(0) { return 0, fmt.Errorf("WAL sequence exhausted") }
	sequence := w.lastSequence + 1
	if err := WriteResourceRecoveryTaskConsumerWALFrameV1(w.file, ResourceRecoveryTaskConsumerWALFrameV1{Sequence: sequence, Payload: payload}); err != nil {
		_ = w.file.Close()
		w.file = nil
		return 0, fmt.Errorf("append WAL frame: %w", err)
	}
	if err := w.file.Sync(); err != nil {
		_ = w.file.Close()
		w.file = nil
		return 0, fmt.Errorf("sync WAL frame: %w", err)
	}
	w.lastSequence = sequence
	return sequence, nil
}

func (w *FileResourceRecoveryTaskConsumerWALV1) LastSequence() uint64 {
	if w == nil { return 0 }
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lastSequence
}

func (w *FileResourceRecoveryTaskConsumerWALV1) Close() error {
	if w == nil { return nil }
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed { return nil }
	w.closed = true
	if w.file == nil { return nil }
	err := w.file.Close()
	w.file = nil
	if err != nil { return fmt.Errorf("close WAL file: %w", err) }
	return nil
}

// syncResourceRecoveryTaskConsumerWALDirectoryV1 persists a newly created WAL
// directory entry. File.Sync alone does not guarantee that the name survives
// a crash before the containing directory is synchronized.
func syncResourceRecoveryTaskConsumerWALDirectoryV1(path string) error {
	dir, err := os.Open(path)
	if err != nil { return err }
	if err := dir.Sync(); err != nil { _ = dir.Close(); return err }
	if err := dir.Close(); err != nil { return err }
	return nil
}
