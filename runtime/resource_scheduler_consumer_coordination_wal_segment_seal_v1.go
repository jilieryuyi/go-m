package runtime

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CreateActiveResourceRecoveryTaskConsumerWALSegmentV1 creates an empty
// append target with exclusive creation and durable file/directory barriers.
// The manifest must be updated before a writer starts appending to this file.
func CreateActiveResourceRecoveryTaskConsumerWALSegmentV1(directory, id, fileName string) error {
	if directory == "" || id == "" || fileName == "" { return fmt.Errorf("active WAL segment directory, ID and filename must not be empty") }
	if filepath.Base(fileName) != fileName || strings.ContainsAny(fileName, "/\\\\") || fileName == "." || fileName == ".." {
		return fmt.Errorf("invalid active WAL segment filename %q", fileName)
	}
	if strings.ContainsAny(id, "/\\\\") || id == "." || id == ".." { return fmt.Errorf("invalid active WAL segment ID %q", id) }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create active WAL segment directory: %w", err) }
	path := filepath.Join(directory, fileName)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { return fmt.Errorf("create active WAL segment: %w", err) }
	if err := file.Chmod(0600); err != nil { _ = file.Close(); return fmt.Errorf("secure active WAL segment: %w", err) }
	if err := file.Sync(); err != nil { _ = file.Close(); return fmt.Errorf("sync active WAL segment: %w", err) }
	if err := file.Close(); err != nil { return fmt.Errorf("close active WAL segment: %w", err) }
	dir, err := os.Open(directory)
	if err != nil { return fmt.Errorf("open active WAL segment directory: %w", err) }
	if err := syncOpenedDirectory(dir); err != nil { return fmt.Errorf("sync active WAL segment directory: %w", err) }
	return nil
}

// preserveFailedWALSegmentPathV1 deliberately avoids pathname-based unlinking:
// after O_EXCL creation another actor could replace the entry, and Remove(path)
// would then delete data that this writer does not own.
func preserveFailedWALSegmentPathV1(path string, cause error) (ResourceRecoveryTaskConsumerWALSegmentV1, error) {
	preserveErr := fmt.Errorf("preserving sealed WAL segment residue at %q; automatic path cleanup is intentionally disabled", path)
	return ResourceRecoveryTaskConsumerWALSegmentV1{}, errors.Join(cause, preserveErr)
}

// WriteSealedResourceRecoveryTaskConsumerWALSegmentV1 installs an immutable
// segment file with O_EXCL, validates the complete frame stream, syncs the file
// and directory, and returns metadata suitable for a later manifest CAS.
// A crash after file installation but before manifest CAS can leave an orphan;
// such a file is intentionally not considered part of the WAL history.
func WriteSealedResourceRecoveryTaskConsumerWALSegmentV1(
	directory string, id string, fileName string, data []byte,
) (ResourceRecoveryTaskConsumerWALSegmentV1, error) {
	var segment ResourceRecoveryTaskConsumerWALSegmentV1
	if directory == "" || id == "" || fileName == "" {
		return segment, fmt.Errorf("WAL segment directory, ID and filename must not be empty")
	}
	if filepath.Base(fileName) != fileName || strings.ContainsAny(fileName, "/\\\\") || fileName == "." || fileName == ".." {
		return segment, fmt.Errorf("invalid WAL segment filename %q", fileName)
	}
	if strings.ContainsAny(id, "/\\\\") || id == "." || id == ".." {
		return segment, fmt.Errorf("invalid WAL segment ID %q", id)
	}
	frames, consumed, err := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
	if err != nil { return segment, fmt.Errorf("validate WAL segment frames: %w", err) }
	if consumed != len(data) || len(frames) == 0 {
		return segment, fmt.Errorf("WAL segment must contain a complete non-empty frame stream")
	}
	if err := os.MkdirAll(directory, 0700); err != nil { return segment, fmt.Errorf("create WAL segment directory: %w", err) }
	path := filepath.Join(directory, fileName)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { return segment, fmt.Errorf("create sealed WAL segment: %w", err) }
	cleanup := func(cause error) (ResourceRecoveryTaskConsumerWALSegmentV1, error) {
		return preserveFailedWALSegmentPathV1(path, cause)
	}
	if err := file.Chmod(0600); err != nil {
		closeErr := file.Close()
		return cleanup(errors.Join(fmt.Errorf("secure sealed WAL segment: %w", err), closeErr))
	}
	if _, err := bytes.NewReader(data).WriteTo(file); err != nil {
		closeErr := file.Close()
		return cleanup(errors.Join(fmt.Errorf("write sealed WAL segment: %w", err), closeErr))
	}
	if err := file.Sync(); err != nil {
		closeErr := file.Close()
		return cleanup(errors.Join(fmt.Errorf("sync sealed WAL segment: %w", err), closeErr))
	}
	if err := file.Close(); err != nil { return cleanup(fmt.Errorf("close sealed WAL segment: %w", err)) }
	dir, err := os.Open(directory)
	if err != nil { return cleanup(fmt.Errorf("open sealed WAL segment directory: %w", err)) }
	if err := syncOpenedDirectory(dir); err != nil { return cleanup(fmt.Errorf("sync sealed WAL segment directory: %w", err)) }

	segment = ResourceRecoveryTaskConsumerWALSegmentV1{
		ID:id, FileName:fileName, FirstSequence:frames[0].Sequence,
		LastSequence:frames[len(frames)-1].Sequence, FrameCount:uint64(len(frames)),
		ByteSize:uint64(len(data)), SHA256:sha256.Sum256(data), SealedAt:time.Now().UTC(),
	}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(ResourceRecoveryTaskConsumerWALManifestV1{
		Version:resourceRecoveryTaskConsumerWALManifestVersionV1,
		Segments:[]ResourceRecoveryTaskConsumerWALSegmentV1{segment},
	}); err != nil { return cleanup(fmt.Errorf("validate sealed WAL segment metadata: %w", err)) }
	return segment, nil
}
