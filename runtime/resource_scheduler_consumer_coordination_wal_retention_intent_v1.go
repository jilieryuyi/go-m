package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	resourceRecoveryTaskConsumerWALRetentionIntentVersionV1 = 1
	maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1 = 16 << 20
)

type ResourceRecoveryTaskConsumerWALRetentionPhaseV1 string

const (
	ResourceRecoveryTaskConsumerWALRetentionPreparedV1 ResourceRecoveryTaskConsumerWALRetentionPhaseV1 = "prepared"
	ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1 ResourceRecoveryTaskConsumerWALRetentionPhaseV1 = "manifest_published"
	ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1 ResourceRecoveryTaskConsumerWALRetentionPhaseV1 = "files_removed"
	ResourceRecoveryTaskConsumerWALRetentionCommittedV1 ResourceRecoveryTaskConsumerWALRetentionPhaseV1 = "committed"
)

// ResourceRecoveryTaskConsumerWALRetentionIntentV1 is durable provenance for
// one authorized prefix-retention attempt. It is not, by itself, permission to
// unlink files: callers must hold the retention fence and revalidate the proof.
type ResourceRecoveryTaskConsumerWALRetentionIntentV1 struct {
	Version int `json:"version"`
	RetentionID string `json:"retention_id"`
	Phase ResourceRecoveryTaskConsumerWALRetentionPhaseV1 `json:"phase"`
	StreamID string `json:"stream_id"`
	SourceManifestGeneration uint64 `json:"source_manifest_generation"`
	TargetManifestGeneration uint64 `json:"target_manifest_generation"`
	SourceManifestHash [32]byte `json:"source_manifest_hash,omitempty"`
	TargetManifestHash [32]byte `json:"target_manifest_hash,omitempty"`
	CheckpointThroughSequence uint64 `json:"checkpoint_through_sequence"`
	CheckpointRevision uint64 `json:"checkpoint_revision"`
	SnapshotRevision uint64 `json:"snapshot_revision"`
	ProofHash [32]byte `json:"proof_hash"`
	WALPrefixHash [32]byte `json:"wal_prefix_hash,omitempty"`
	// Anchor is the exact trust-boundary record to publish before unlinking.
	// It is embedded in the immutable intent so recovery can recreate it.
	Anchor ResourceRecoveryTaskConsumerWALRetentionAnchorV1 `json:"anchor,omitempty"`
	Segments []ResourceRecoveryTaskConsumerWALSegmentV1 `json:"segments"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent ResourceRecoveryTaskConsumerWALRetentionIntentV1) error {
	if intent.Version != resourceRecoveryTaskConsumerWALRetentionIntentVersionV1 { return fmt.Errorf("unsupported WAL retention intent version %d", intent.Version) }
	if intent.RetentionID == "" || strings.ContainsAny(intent.RetentionID, "/\\\\") || intent.RetentionID == "." || intent.RetentionID == ".." { return fmt.Errorf("invalid WAL retention ID") }
	if intent.StreamID == "" { return fmt.Errorf("empty WAL retention stream ID") }
	if intent.SourceManifestGeneration == ^uint64(0) || intent.TargetManifestGeneration != intent.SourceManifestGeneration+1 { return fmt.Errorf("WAL retention manifest generations must be consecutive") }
	if intent.CheckpointThroughSequence == 0 || intent.CheckpointRevision == 0 || intent.SnapshotRevision < intent.CheckpointRevision { return fmt.Errorf("invalid WAL retention checkpoint evidence") }
	if intent.ProofHash == ([32]byte{}) { return fmt.Errorf("empty WAL retention proof hash") }
	if intent.Anchor.Version == 0 && intent.Anchor != (ResourceRecoveryTaskConsumerWALRetentionAnchorV1{}) {
		return fmt.Errorf("partial WAL retention intent anchor")
	}
	if intent.Anchor.Version == 0 && intent.WALPrefixHash != ([32]byte{}) {
		return fmt.Errorf("WAL retention intent has a prefix digest without an Anchor")
	}
	if intent.Anchor.Version != 0 {
		if err := ValidateResourceRecoveryTaskConsumerWALRetentionAnchorV1(intent.Anchor); err != nil { return fmt.Errorf("invalid WAL retention intent anchor: %w", err) }
		// A zero field is accepted only for V1 intents written before the
		// explicit prefix-digest binding was added. New intents always persist it.
		if intent.WALPrefixHash != ([32]byte{}) && intent.Anchor.WALPrefixHash != intent.WALPrefixHash {
			return fmt.Errorf("WAL retention intent prefix digest does not match its Anchor")
		}
		if intent.Anchor.StreamID != intent.StreamID || intent.Anchor.ThroughSequence != intent.CheckpointThroughSequence ||
			intent.Anchor.CheckpointRevision != intent.CheckpointRevision || intent.Anchor.SnapshotRevision != intent.SnapshotRevision ||
			intent.Anchor.ManifestGeneration != intent.TargetManifestGeneration ||
			!intent.Anchor.CreatedAt.Equal(intent.CreatedAt) {
			return fmt.Errorf("WAL retention intent anchor does not match checkpoint, transaction time, and target Manifest identity")
		}
	}
	if (intent.SourceManifestHash == ([32]byte{})) != (intent.TargetManifestHash == ([32]byte{})) { return fmt.Errorf("WAL retention source and target manifest hashes must be supplied together") }
	if intent.SourceManifestHash != ([32]byte{}) && intent.SourceManifestHash == intent.TargetManifestHash {
		return fmt.Errorf("WAL retention source and target manifest hashes must differ")
	}
	if len(intent.Segments) == 0 { return fmt.Errorf("WAL retention intent must select at least one prefix segment") }
	manifest := ResourceRecoveryTaskConsumerWALManifestV1{Version:resourceRecoveryTaskConsumerWALManifestVersionV1, Segments:intent.Segments}
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err != nil { return fmt.Errorf("invalid WAL retention segment prefix: %w", err) }
	if intent.Segments[len(intent.Segments)-1].LastSequence > intent.CheckpointThroughSequence { return fmt.Errorf("checkpoint does not cover the entire WAL retention prefix") }
	if intent.CreatedAt.IsZero() || intent.UpdatedAt.IsZero() || intent.UpdatedAt.Before(intent.CreatedAt) { return fmt.Errorf("invalid WAL retention intent timestamps") }
	switch intent.Phase {
	case ResourceRecoveryTaskConsumerWALRetentionPreparedV1,
		ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
		ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1,
		ResourceRecoveryTaskConsumerWALRetentionCommittedV1:
	default: return fmt.Errorf("invalid WAL retention intent phase %q", intent.Phase)
	}
	return nil
}

func walRetentionPhaseRankV1(phase ResourceRecoveryTaskConsumerWALRetentionPhaseV1) int {
	switch phase {
	case ResourceRecoveryTaskConsumerWALRetentionPreparedV1: return 1
	case ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1: return 2
	case ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1: return 3
	case ResourceRecoveryTaskConsumerWALRetentionCommittedV1: return 4
	default: return 0
	}
}

func equalWALRetentionIntentIdentityV1(a, b ResourceRecoveryTaskConsumerWALRetentionIntentV1) bool {
	if a.RetentionID != b.RetentionID || a.StreamID != b.StreamID ||
		a.SourceManifestGeneration != b.SourceManifestGeneration || a.TargetManifestGeneration != b.TargetManifestGeneration ||
		a.SourceManifestHash != b.SourceManifestHash || a.TargetManifestHash != b.TargetManifestHash ||
		a.CheckpointThroughSequence != b.CheckpointThroughSequence || a.WALPrefixHash != b.WALPrefixHash || a.CheckpointRevision != b.CheckpointRevision ||
		a.SnapshotRevision != b.SnapshotRevision || a.ProofHash != b.ProofHash ||
		a.Anchor != b.Anchor || !a.CreatedAt.Equal(b.CreatedAt) || len(a.Segments) != len(b.Segments) { return false }
	for i := range a.Segments {
		if !equalResourceRecoveryTaskConsumerWALSegmentV1(a.Segments[i], b.Segments[i]) { return false }
	}
	return true
}

func validateWALRetentionIntentEncodedSizeV1(data []byte) error {
	if int64(len(data)) > maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1 {
		return fmt.Errorf("WAL retention intent exceeds maximum size")
	}
	return nil
}

func LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx context.Context, directory string) (ResourceRecoveryTaskConsumerWALRetentionIntentV1, error) {
	var zero ResourceRecoveryTaskConsumerWALRetentionIntentV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL retention intent context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if directory == "" { return zero, fmt.Errorf("empty WAL retention intent directory") }
	if err := validateResourceRecoveryTaskConsumerWALRetentionDirectoryV1(directory); err != nil {
		return zero, fmt.Errorf("validate WAL retention intent directory: %w", err)
	}
	path := filepath.Join(directory, ".wal-retention.intent.json")
	info, err := os.Lstat(path)
	if err != nil { return zero, err }
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return zero, fmt.Errorf("WAL retention intent path is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil { return zero, err }
	openedInfo, err := file.Stat()
	if err != nil {
		return zero, errors.Join(fmt.Errorf("stat opened WAL retention intent: %w", err), file.Close())
	}
	if !os.SameFile(info, openedInfo) {
		return zero, errors.Join(fmt.Errorf("WAL retention intent changed while opening"), file.Close())
	}
	if info.Size() > maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1 {
		return zero, errors.Join(fmt.Errorf("WAL retention intent exceeds maximum size"), file.Close())
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1+1))
	closeErr := file.Close()
	if readErr != nil {
		return zero, errors.Join(fmt.Errorf("read WAL retention intent: %w", readErr), closeErr)
	}
	if closeErr != nil {
		return zero, fmt.Errorf("close WAL retention intent: %w", closeErr)
	}
	if len(data) > maxResourceRecoveryTaskConsumerWALRetentionIntentBytesV1 {
		return zero, fmt.Errorf("WAL retention intent exceeds maximum size")
	}
	afterInfo, err := os.Lstat(path)
	if err != nil {
		return zero, fmt.Errorf("revalidate WAL retention intent path after read: %w", err)
	}
	if afterInfo.Mode()&os.ModeSymlink != 0 || !afterInfo.Mode().IsRegular() || !os.SameFile(openedInfo, afterInfo) {
		return zero, fmt.Errorf("WAL retention intent path identity changed during read")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var intent ResourceRecoveryTaskConsumerWALRetentionIntentV1
	if err := decoder.Decode(&intent); err != nil { return zero, fmt.Errorf("decode WAL retention intent: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return zero, fmt.Errorf("WAL retention intent contains trailing JSON data") }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil { return zero, fmt.Errorf("validate WAL retention intent: %w", err) }
	return intent, nil
}

// SaveFile... advances one durable intent. The caller MUST hold the
// .wal-retention.lock fence across load, proof revalidation, and this update.
func SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionIntentV1) error {
	return saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, directory, next, syncResourceRecoveryTaskConsumerWALDirectoryV1)
}

func saveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(
	ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRetentionIntentV1,
	syncDirectory func(string) error,
) (retErr error) {
	if syncDirectory == nil { return fmt.Errorf("nil WAL retention intent directory sync operation") }
	if ctx == nil { return fmt.Errorf("nil WAL retention intent context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" { return fmt.Errorf("empty WAL retention intent directory") }
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(next); err != nil { return err }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL retention intent directory: %w", err) }
	if err := validateResourceRecoveryTaskConsumerWALRetentionDirectoryV1(directory); err != nil {
		return fmt.Errorf("validate WAL retention intent directory: %w", err)
	}
	path := filepath.Join(directory, ".wal-retention.intent.json")
	current, err := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, directory)
	if err == nil {
		if !equalWALRetentionIntentIdentityV1(current, next) { return fmt.Errorf("WAL retention intent identity is immutable") }
		if next.UpdatedAt.Before(current.UpdatedAt) { return fmt.Errorf("WAL retention intent update timestamp cannot move backwards") }
		if current.Phase == next.Phase && current.UpdatedAt.Equal(next.UpdatedAt) {
			if err := syncDirectory(directory); err != nil {
				return fmt.Errorf("sync WAL retention intent directory on idempotent retry: %w", err)
			}
			return nil
		}
		if walRetentionPhaseRankV1(next.Phase) < walRetentionPhaseRankV1(current.Phase) { return fmt.Errorf("WAL retention intent phase cannot move backwards") }
		if walRetentionPhaseRankV1(next.Phase) > walRetentionPhaseRankV1(current.Phase)+1 { return fmt.Errorf("WAL retention intent phase cannot skip a durable stage") }
	} else if !errors.Is(err, os.ErrNotExist) { return err
	} else if next.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		return fmt.Errorf("initial WAL retention intent phase must be prepared, got %q", next.Phase)
	}
	if err := ctx.Err(); err != nil { return err }
	data, err := json.Marshal(next)
	if err != nil { return fmt.Errorf("encode WAL retention intent: %w", err) }
	if err := validateWALRetentionIntentEncodedSizeV1(data); err != nil { return err }
	temp, err := os.CreateTemp(directory, ".wal-retention.intent-*.tmp")
	if err != nil { return fmt.Errorf("create WAL retention intent temp file: %w", err) }
	tempPath := temp.Name()
	tempInfo, err := temp.Stat()
	if err != nil {
		_ = temp.Close()
		return fmt.Errorf("stat WAL retention intent temp file: %w", err)
	}
	renamed := false
	defer func() {
		if !renamed {
			if cleanupErr := removeWALRetentionIntentTempIfOwnedV1(tempPath, tempInfo); cleanupErr != nil {
				retErr = errors.Join(retErr, fmt.Errorf("remove WAL retention intent temp file: %w", cleanupErr))
			}
		}
	}()
	if err := temp.Chmod(0600); err != nil { _ = temp.Close(); return fmt.Errorf("secure WAL retention intent: %w", err) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { _ = temp.Close(); return fmt.Errorf("write WAL retention intent: %w", writeErr) }
	if n != len(data) { _ = temp.Close(); return fmt.Errorf("write WAL retention intent: %w", io.ErrShortWrite) }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return fmt.Errorf("sync WAL retention intent: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL retention intent: %w", err) }
	publishedInfo, err := os.Lstat(tempPath)
	if err != nil { return fmt.Errorf("verify WAL retention intent temp path: %w", err) }
	if !os.SameFile(tempInfo, publishedInfo) {
		return fmt.Errorf("WAL retention intent temp path ownership was lost")
	}
	if err := os.Rename(tempPath, path); err != nil { return fmt.Errorf("publish WAL retention intent: %w", err) }
	renamed = true
	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("WAL retention intent installed but directory durability is uncertain: %w", err)
	}
	return nil
}

func removeWALRetentionIntentTempIfOwnedV1(path string, expected os.FileInfo) error {
	return removeWALRetentionIntentTempIfOwnedWithRenameV1(path, expected, os.Rename)
}

func removeWALRetentionIntentTempIfOwnedWithRenameV1(path string, expected os.FileInfo, renameFile func(string, string) error) error {
	if renameFile == nil {
		return fmt.Errorf("nil WAL retention intent quarantine rename operation")
	}
	if expected == nil {
		return fmt.Errorf("missing WAL retention temp file identity")
	}
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(expected, current) {
		return fmt.Errorf("WAL retention intent temp path ownership was lost")
	}
	quarantineDir, err := os.MkdirTemp(filepath.Dir(path), ".wal-retention-intent-quarantine-")
	if err != nil {
		return fmt.Errorf("create WAL retention intent cleanup quarantine: %w", err)
	}
	quarantinedPath := filepath.Join(quarantineDir, filepath.Base(path))
	if err := renameFile(path, quarantinedPath); err != nil {
		// Preserve the private parent: its pathname may have been substituted
		// after creation, so removing it here would delete an unverified entry.
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("quarantine WAL retention intent temp file: %w", err)
	}
	moved, err := os.Lstat(quarantinedPath)
	if err != nil {
		return fmt.Errorf("inspect quarantined WAL retention intent temp file: %w", err)
	}
	if !os.SameFile(expected, moved) {
		return fmt.Errorf("WAL retention intent temp path was replaced; unexpected file preserved at %s", quarantinedPath)
	}
	if err := os.Remove(quarantinedPath); err != nil {
		return fmt.Errorf("remove quarantined WAL retention intent temp file: %w", err)
	}
	// Keep the empty private quarantine directory. Path-based removal here
	// would reopen the directory substitution race; safe reclamation requires
	// a directory-handle-relative cleanup primitive.
	return nil
}

func validateResourceRecoveryTaskConsumerWALRetentionDirectoryV1(directory string) error {
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("WAL retention fence path is not a real directory: %s", directory)
	}
	return nil
}

// AcquireFile...RetentionFence serializes retention with other retention
// attempts. Rotation/recovery/readers must also honor this fence before they
// can safely coexist with a future authorized GC executor.
func AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(directory string) (*fileResourceRecoveryTaskConsumerWALLockV1, error) {
	if directory == "" { return nil, fmt.Errorf("empty WAL retention fence directory") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return nil, fmt.Errorf("resolve WAL retention fence directory: %w", err) }
	if err := os.MkdirAll(absolute, 0700); err != nil { return nil, fmt.Errorf("create WAL retention fence directory: %w", err) }
	if err := validateResourceRecoveryTaskConsumerWALRetentionFenceDirectoryV1(absolute); err != nil {
		return nil, fmt.Errorf("validate WAL retention fence directory: %w", err)
	}
	return acquireFileResourceRecoveryTaskConsumerWALLockV1(filepath.Join(absolute, ".wal-retention.lock"))
}

// WALRetentionIntentProofDigestV1 returns a deterministic digest of the
// immutable proof identity, suitable for audit logs and recovery comparison.
func WALRetentionIntentProofDigestV1(intent ResourceRecoveryTaskConsumerWALRetentionIntentV1) [32]byte {
	data, _ := json.Marshal(struct {
		StreamID string
		SourceGeneration uint64
		TargetGeneration uint64
		SourceManifestHash [32]byte
		TargetManifestHash [32]byte
		CheckpointThroughSequence uint64
		CheckpointRevision uint64
		SnapshotRevision uint64
		ProofHash [32]byte
		WALPrefixHash [32]byte
		Segments []ResourceRecoveryTaskConsumerWALSegmentV1
	}{intent.StreamID, intent.SourceManifestGeneration, intent.TargetManifestGeneration,
		intent.SourceManifestHash, intent.TargetManifestHash, intent.CheckpointThroughSequence, intent.CheckpointRevision, intent.SnapshotRevision, intent.ProofHash, intent.WALPrefixHash, intent.Segments})
	return sha256.Sum256(data)
}
