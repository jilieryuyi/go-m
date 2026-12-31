package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/hex"
	"strings"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1 = 1
	resourceRecoveryTaskConsumerWALRetentionAnchorMaxBytesV1 int64 = 16 << 20
)

// ResourceRecoveryTaskConsumerWALRetentionAnchorV1 is the durable trust
// boundary left behind when a verified WAL prefix is physically removed.
// It preserves the checkpoint's original full-prefix digest and links each
// subsequent retention epoch to the previous anchor.
type ResourceRecoveryTaskConsumerWALRetentionAnchorV1 struct {
	Version int `json:"version"`
	StreamID string `json:"stream_id"`
	WALInstanceID string `json:"wal_instance_id,omitempty"`
	WALPath string `json:"wal_path,omitempty"`
	ThroughSequence uint64 `json:"through_sequence"`
	WALPrefixHash [32]byte `json:"wal_prefix_hash"`
	CheckpointRevision uint64 `json:"checkpoint_revision"`
	SnapshotRevision uint64 `json:"snapshot_revision"`
	ManifestGeneration uint64 `json:"manifest_generation"`
	PreviousAnchorHash [32]byte `json:"previous_anchor_hash"`
	AnchorHash [32]byte `json:"anchor_hash"`
	CreatedAt time.Time `json:"created_at"`
}

func canonicalWALRetentionAnchorHashV1(anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1) [32]byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint64(len(anchor.StreamID)))
	b.WriteString(anchor.StreamID)
	if anchor.WALInstanceID != "" || anchor.WALPath != "" {
		_ = binary.Write(&b, binary.BigEndian, uint64(len(anchor.WALInstanceID)))
		b.WriteString(anchor.WALInstanceID)
		_ = binary.Write(&b, binary.BigEndian, uint64(len(anchor.WALPath)))
		b.WriteString(anchor.WALPath)
	}
	_ = binary.Write(&b, binary.BigEndian, anchor.ThroughSequence)
	b.Write(anchor.WALPrefixHash[:])
	_ = binary.Write(&b, binary.BigEndian, anchor.CheckpointRevision)
	_ = binary.Write(&b, binary.BigEndian, anchor.SnapshotRevision)
	_ = binary.Write(&b, binary.BigEndian, anchor.ManifestGeneration)
	b.Write(anchor.PreviousAnchorHash[:])
	_ = binary.Write(&b, binary.BigEndian, anchor.CreatedAt.UTC().UnixNano())
	return sha256.Sum256(b.Bytes())
}

// New...Anchor creates an immutable anchor from an already verified proof.
// It does not independently verify the proof; callers must do so under the
// retention fence before publishing the anchor.
func NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(
	proof ResourceRecoveryTaskConsumerWALRetentionProofV1,
	manifestGeneration uint64,
	previous *ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	now time.Time,
) (ResourceRecoveryTaskConsumerWALRetentionAnchorV1, error) {
	var anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1
	if proof.StreamID == "" || proof.ThroughSequence == 0 || proof.WALPrefixHash == ([32]byte{}) ||
		proof.CheckpointRevision == 0 || proof.SnapshotRevision < proof.CheckpointRevision ||
		proof.ProofHash == ([32]byte{}) || manifestGeneration == 0 || now.IsZero() {
		return anchor, fmt.Errorf("incomplete checkpoint proof for WAL retention anchor")
	}
	anchor = ResourceRecoveryTaskConsumerWALRetentionAnchorV1{
		Version: resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1,
		StreamID: proof.StreamID, WALInstanceID: proof.WALInstanceID, WALPath: proof.WALPath,
		ThroughSequence: proof.ThroughSequence,
		WALPrefixHash: proof.WALPrefixHash, CheckpointRevision: proof.CheckpointRevision,
		SnapshotRevision: proof.SnapshotRevision, ManifestGeneration: manifestGeneration,
		CreatedAt: now.UTC(),
	}
	if previous != nil {
		if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(*previous); err != nil {
			return ResourceRecoveryTaskConsumerWALRetentionAnchorV1{}, fmt.Errorf("invalid previous WAL retention anchor: %w", err)
		}
		if previous.StreamID != proof.StreamID ||
			previous.WALInstanceID != proof.WALInstanceID || previous.WALPath != proof.WALPath ||
			proof.ThroughSequence <= previous.ThroughSequence ||
			proof.CheckpointRevision < previous.CheckpointRevision ||
			proof.SnapshotRevision < previous.SnapshotRevision ||
			!now.UTC().After(previous.CreatedAt.UTC()) ||
			manifestGeneration <= previous.ManifestGeneration {
			return ResourceRecoveryTaskConsumerWALRetentionAnchorV1{}, fmt.Errorf("new WAL retention anchor does not advance its predecessor")
		}
		anchor.PreviousAnchorHash = previous.AnchorHash
	}
	anchor.AnchorHash = canonicalWALRetentionAnchorHashV1(anchor)
	return anchor, ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor)
}

func ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1) error {
	if anchor.Version != resourceRecoveryTaskConsumerWALRetentionAnchorVersionV1 { return fmt.Errorf("unsupported WAL retention anchor version %d", anchor.Version) }
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(anchor.StreamID, false); err != nil { return err }
	if (anchor.WALInstanceID == "") != (anchor.WALPath == "") {
		return fmt.Errorf("WAL retention Anchor has incomplete file identity binding")
	}
	if anchor.WALInstanceID != "" {
		decoded, err := hex.DecodeString(anchor.WALInstanceID)
		if err != nil || len(decoded) != 32 || anchor.WALInstanceID != strings.ToLower(anchor.WALInstanceID) {
			return fmt.Errorf("WAL retention Anchor has malformed file instance identity")
		}
		if !filepath.IsAbs(anchor.WALPath) || filepath.Clean(anchor.WALPath) != anchor.WALPath {
			return fmt.Errorf("WAL retention Anchor has non-canonical WAL path")
		}
	}
	if anchor.ThroughSequence == 0 || anchor.WALPrefixHash == ([32]byte{}) ||
		anchor.CheckpointRevision == 0 || anchor.SnapshotRevision < anchor.CheckpointRevision ||
		anchor.ManifestGeneration == 0 || anchor.CreatedAt.IsZero() {
		return fmt.Errorf("incomplete WAL retention anchor")
	}
	if anchor.AnchorHash == ([32]byte{}) || anchor.AnchorHash != canonicalWALRetentionAnchorHashV1(anchor) {
		return fmt.Errorf("WAL retention anchor digest mismatch")
	}
	return nil
}

// readWALRetentionAnchorBytesV1 bounds both the declared file size and the
// bytes actually consumed. The extra byte detects growth after Stat.
func readWALRetentionAnchorBytesV1(reader io.Reader, declaredSize int64) ([]byte, error) {
	return readWALRetentionAnchorBytesWithLimitV1(reader, declaredSize, resourceRecoveryTaskConsumerWALRetentionAnchorMaxBytesV1)
}

func readWALRetentionAnchorBytesWithLimitV1(reader io.Reader, declaredSize, maxBytes int64) ([]byte, error) {
	if reader == nil {
		return nil, fmt.Errorf("WAL retention anchor reader is nil")
	}
	if maxBytes < 0 {
		return nil, fmt.Errorf("WAL retention anchor size limit is negative")
	}
	if declaredSize > maxBytes {
		return nil, fmt.Errorf("WAL retention anchor exceeds %d-byte limit", maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("WAL retention anchor exceeds %d-byte limit while reading", maxBytes)
	}
	return data, nil
}

func validateWALRetentionAnchorEncodedSizeV1(data []byte) error {
	return validateWALRetentionAnchorEncodedSizeWithLimitV1(data, resourceRecoveryTaskConsumerWALRetentionAnchorMaxBytesV1)
}

// The limit-parameterized helper keeps boundary tests small while exercising
// the exact same encoded-length check used by persistence.
func validateWALRetentionAnchorEncodedSizeWithLimitV1(data []byte, maxBytes int64) error {
	if maxBytes < 0 {
		return fmt.Errorf("WAL retention anchor size limit is negative")
	}
	if int64(len(data)) > maxBytes {
		return fmt.Errorf("WAL retention anchor exceeds maximum size")
	}
	return nil
}

func LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx context.Context, directory string) (ResourceRecoveryTaskConsumerWALRetentionAnchorV1, error) {
	var zero ResourceRecoveryTaskConsumerWALRetentionAnchorV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL retention anchor context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if directory == "" { return zero, fmt.Errorf("empty WAL retention anchor directory") }
	path := filepath.Join(directory, ".wal-retention.anchor.json")
	file, err := os.Open(path)
	if err != nil { return zero, err }
	opened, statErr := file.Stat()
	if statErr != nil {
		return zero, errors.Join(fmt.Errorf("stat WAL retention anchor: %w", statErr), file.Close())
	}
	if !opened.Mode().IsRegular() {
		return zero, errors.Join(fmt.Errorf("WAL retention anchor is not a regular file"), file.Close())
	}
	before, statErr := os.Lstat(path)
	if statErr != nil {
		return zero, errors.Join(fmt.Errorf("inspect WAL retention anchor path: %w", statErr), file.Close())
	}
	if !before.Mode().IsRegular() || !os.SameFile(opened, before) {
		return zero, errors.Join(fmt.Errorf("WAL retention anchor path identity changed before read"), file.Close())
	}
	data, readErr := readWALRetentionAnchorBytesV1(file, opened.Size())
	closeErr := file.Close()
	if readErr != nil {
		return zero, errors.Join(fmt.Errorf("read WAL retention anchor: %w", readErr), closeErr)
	}
	if closeErr != nil {
		return zero, fmt.Errorf("close WAL retention anchor: %w", closeErr)
	}
	after, statErr := os.Lstat(path)
	if statErr != nil {
		return zero, fmt.Errorf("revalidate WAL retention anchor path after read: %w", statErr)
	}
	if !after.Mode().IsRegular() || !os.SameFile(opened, after) {
		return zero, fmt.Errorf("WAL retention anchor path identity changed during read")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1
	if err := decoder.Decode(&anchor); err != nil { return zero, fmt.Errorf("decode WAL retention anchor: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return zero, fmt.Errorf("WAL retention anchor contains trailing JSON data") }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(anchor); err != nil { return zero, err }
	return anchor, nil
}

// SaveFile...Anchor atomically advances the anchor chain. The caller must hold
// the retention fence across proof verification, Manifest publication, anchor
// publication, and segment deletion.
type walRetentionAnchorTempFileV1 interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

func SaveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
) error {
	return saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOpsV1(
		ctx, directory, next, func(dir, pattern string) (walRetentionAnchorTempFileV1, error) { return os.CreateTemp(dir, pattern) }, os.Rename, syncResourceRecoveryTaskConsumerWALDirectoryV1,
	)
}

func saveFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	syncDirectory func(string) error,
) error {
	return saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOpsV1(
		ctx, directory, next, func(dir, pattern string) (walRetentionAnchorTempFileV1, error) { return os.CreateTemp(dir, pattern) }, os.Rename, syncDirectory,
	)
}

func saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOpsV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	createTemp func(string, string) (walRetentionAnchorTempFileV1, error),
	renameFile func(string, string) error,
	syncDirectory func(string) error,
) error {
	return saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOwnershipOpsV1(
		ctx, directory, next, createTemp, renameFile, syncDirectory, os.Lstat,
	)
}

// The Lstat seam makes temporary-path replacement deterministic in tests. The
// file identity is captured before writing and rechecked before publication and
// cleanup, so a path replacement is never renamed or unlinked by this owner.
func saveFileResourceRecoveryTaskConsumerWALRetentionAnchorWithOwnershipOpsV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionAnchorV1,
	createTemp func(string, string) (walRetentionAnchorTempFileV1, error),
	renameFile func(string, string) error,
	syncDirectory func(string) error,
	lstatFile func(string) (os.FileInfo, error),
) (retErr error) {
	if createTemp == nil || renameFile == nil || syncDirectory == nil || lstatFile == nil { return fmt.Errorf("WAL retention anchor file operations are required") }
	if ctx == nil { return fmt.Errorf("nil WAL retention anchor context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" { return fmt.Errorf("empty WAL retention anchor directory") }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(next); err != nil { return err }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL retention anchor directory: %w", err) }
	current, err := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, directory)
	if err == nil {
		if current == next {
			if err := syncDirectory(directory); err != nil {
				return fmt.Errorf("sync WAL retention anchor directory on idempotent retry: %w", err)
			}
			return nil
		}
		if next.StreamID != current.StreamID ||
			next.WALInstanceID != current.WALInstanceID || next.WALPath != current.WALPath ||
			next.PreviousAnchorHash != current.AnchorHash ||
			next.ThroughSequence <= current.ThroughSequence ||
			next.CheckpointRevision < current.CheckpointRevision ||
			next.SnapshotRevision < current.SnapshotRevision ||
			!next.CreatedAt.UTC().After(current.CreatedAt.UTC()) ||
			next.ManifestGeneration <= current.ManifestGeneration {
			return fmt.Errorf("WAL retention anchor chain does not advance current anchor")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if next.PreviousAnchorHash != ([32]byte{}) {
		return fmt.Errorf("initial WAL retention anchor must not reference a missing predecessor")
	}
	if err := ctx.Err(); err != nil { return err }
	data, err := json.Marshal(next)
	if err != nil { return fmt.Errorf("encode WAL retention anchor: %w", err) }
	if err := validateWALRetentionAnchorEncodedSizeV1(data); err != nil { return err }
	temp, err := createTemp(directory, ".wal-retention.anchor-*.tmp")
	if err != nil { return fmt.Errorf("create WAL retention anchor temp file: %w", err) }
	tempPath := temp.Name()
	tempInfo, err := lstatFile(tempPath)
	if err != nil {
		closeErr := temp.Close()
		return errors.Join(fmt.Errorf("inspect WAL retention anchor temp file: %w", err), closeErr)
	}
	if !tempInfo.Mode().IsRegular() {
		closeErr := temp.Close()
		return errors.Join(fmt.Errorf("WAL retention anchor temp path is not a regular file"), closeErr)
	}
	renamed := false
	defer func() {
		if !renamed {
			currentInfo, statErr := lstatFile(tempPath)
			if errors.Is(statErr, os.ErrNotExist) { return }
			if statErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("inspect WAL retention anchor temp file during cleanup: %w", statErr))
				return
			}
			if !os.SameFile(tempInfo, currentInfo) {
				retErr = errors.Join(retErr, fmt.Errorf("WAL retention anchor temp file ownership changed before cleanup"))
				return
			}
			if cleanupErr := removeWALRetentionAnchorTempIfOwnedWithOpsV1(tempPath, tempInfo, renameFile, lstatFile); cleanupErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("remove WAL retention anchor temp file: %w", cleanupErr))
			}
		}
	}()
	if err := temp.Chmod(0600); err != nil { _ = temp.Close(); return fmt.Errorf("secure WAL retention anchor: %w", err) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { _ = temp.Close(); return fmt.Errorf("write WAL retention anchor: %w", writeErr) }
	if n != len(data) { _ = temp.Close(); return fmt.Errorf("write WAL retention anchor: %w", io.ErrShortWrite) }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return fmt.Errorf("sync WAL retention anchor: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL retention anchor: %w", err) }
	currentInfo, err := lstatFile(tempPath)
	if err != nil {
		return fmt.Errorf("verify WAL retention anchor temp ownership before publication: %w", err)
	}
	if !os.SameFile(tempInfo, currentInfo) {
		return fmt.Errorf("WAL retention anchor temp file ownership changed before publication")
	}
	if err := renameFile(tempPath, filepath.Join(directory, ".wal-retention.anchor.json")); err != nil { return fmt.Errorf("publish WAL retention anchor: %w", err) }
	renamed = true
	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("WAL retention anchor installed but directory durability is uncertain: %w", err)
	}
	return nil
}


// Cleanup moves a candidate into a private quarantine before unlinking it.
// This closes the Lstat-to-Remove replacement window: the moved inode is
// checked again, and an unexpected replacement is retained for recovery.
func removeWALRetentionAnchorTempIfOwnedWithOpsV1(
 path string, expected os.FileInfo,
 renameFile func(string, string) error,
 lstatFile func(string) (os.FileInfo, error),
) error {
 if expected == nil || renameFile == nil || lstatFile == nil {
  return fmt.Errorf("WAL retention anchor cleanup operations and identity are required")
 }
 current, err := lstatFile(path)
 if errors.Is(err, os.ErrNotExist) { return nil }
 if err != nil { return err }
 if !os.SameFile(expected, current) {
  return fmt.Errorf("WAL retention anchor temp file ownership changed before cleanup")
 }
 quarantineDir, err := os.MkdirTemp(filepath.Dir(path), ".wal-retention-anchor-quarantine-")
 if err != nil { return fmt.Errorf("create WAL retention anchor cleanup quarantine: %w", err) }
 quarantinedPath := filepath.Join(quarantineDir, filepath.Base(path))
 if err := renameFile(path, quarantinedPath); err != nil {
  // Keep the private quarantine directory rather than unlinking its
  // pathname: that pathname could have been substituted after creation.
  // Empty quarantine directories are harmless recovery artifacts.
  if errors.Is(err, os.ErrNotExist) { return nil }
  return fmt.Errorf("quarantine WAL retention anchor temp file: %w", err)
 }
 moved, err := lstatFile(quarantinedPath)
 if err != nil { return fmt.Errorf("inspect quarantined WAL retention anchor temp file: %w", err) }
 if !os.SameFile(expected, moved) {
  return fmt.Errorf("WAL retention anchor temp path was replaced; unexpected file preserved at %s", quarantinedPath)
 }
 if err := os.Remove(quarantinedPath); err != nil {
  return fmt.Errorf("remove quarantined WAL retention anchor temp file: %w", err)
 }
 // Intentionally retain the now-empty private quarantine directory.
 // Removing it by pathname would reintroduce a directory replacement race;
 // a future directory-handle-relative reaper can reclaim these safely.
 return nil
}
