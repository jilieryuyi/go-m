package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	walRotationCleanupRecordVersionV1 = 1
	maxWALRotationCleanupRecordBytesV1 = 1 << 20
)

type ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 string

const (
	ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 = "prepared"
	ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 = "sidecar_removed"
)

// ResourceRecoveryTaskConsumerWALRotationCleanupV1 is a durable tombstone
// authorizing retirement of exactly one rotation ownership sidecar. It is
// separate from the rotation intent because cleanup must remain restartable
// after the committed intent itself has been retired.
type ResourceRecoveryTaskConsumerWALRotationCleanupV1 struct {
	Version int `json:"version"`
	RotationID string `json:"rotation_id"`
	Phase ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1 `json:"phase"`
	TargetGeneration uint64 `json:"target_generation"`
	ActiveFileName string `json:"active_file_name"`
	ActiveCreationToken string `json:"active_creation_token"`
	TargetManifestHash [32]byte `json:"target_manifest_hash"`
}

var ErrResourceRecoveryTaskConsumerWALRotationCleanupDurabilityUncertainV1 = errors.New("WAL rotation cleanup record durability is uncertain")

func ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(record ResourceRecoveryTaskConsumerWALRotationCleanupV1) error {
	if record.Version != walRotationCleanupRecordVersionV1 { return fmt.Errorf("unsupported WAL rotation cleanup record version %d", record.Version) }
	if record.RotationID == "" || strings.ContainsAny(record.RotationID, "/\\\\") || record.RotationID == "." || record.RotationID == ".." { return fmt.Errorf("invalid WAL rotation cleanup rotation ID") }
	if record.TargetGeneration == 0 { return fmt.Errorf("WAL rotation cleanup target generation must be nonzero") }
	if record.ActiveFileName == "" || filepath.Base(record.ActiveFileName) != record.ActiveFileName || strings.ContainsAny(record.ActiveFileName, "/\\\\") || record.ActiveFileName == "." || record.ActiveFileName == ".." { return fmt.Errorf("invalid WAL rotation cleanup active filename") }
	if len(record.ActiveCreationToken) != 64 { return fmt.Errorf("invalid WAL rotation cleanup ownership token length") }
	for _, c := range record.ActiveCreationToken { if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') { return fmt.Errorf("invalid WAL rotation cleanup ownership token") } }
	if record.TargetManifestHash == ([32]byte{}) { return fmt.Errorf("WAL rotation cleanup requires a target manifest digest") }
	switch record.Phase {
	case ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1, ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1:
	default: return fmt.Errorf("invalid WAL rotation cleanup phase %q", record.Phase)
	}
	return nil
}

func walRotationCleanupRecordPathV1(directory string) string {
	return filepath.Join(directory, ".wal-rotation.cleanup.json")
}

// LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1 loads the
// restart-recovery tombstone for ownership-sidecar cleanup.
func LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx context.Context, directory string) (ResourceRecoveryTaskConsumerWALRotationCleanupV1, error) {
	var zero ResourceRecoveryTaskConsumerWALRotationCleanupV1
	if ctx == nil { return zero, fmt.Errorf("nil WAL rotation cleanup context") }
	if err := ctx.Err(); err != nil { return zero, err }
	if directory == "" { return zero, fmt.Errorf("empty WAL rotation cleanup directory") }
	file, _, err := openVerifiedRegularWALFileV1(walRotationCleanupRecordPathV1(directory), "WAL rotation cleanup record")
	if err != nil { return zero, err }
	data, readErr := io.ReadAll(io.LimitReader(file, maxWALRotationCleanupRecordBytesV1+1))
	closeErr := file.Close()
	if readErr != nil { return zero, fmt.Errorf("read WAL rotation cleanup record: %w", readErr) }
	if closeErr != nil { return zero, fmt.Errorf("close WAL rotation cleanup record: %w", closeErr) }
	if len(data) > maxWALRotationCleanupRecordBytesV1 { return zero, fmt.Errorf("WAL rotation cleanup record exceeds size limit") }
	if err := rejectDuplicateWALManifestJSONKeysV1(data); err != nil { return zero, fmt.Errorf("validate WAL rotation cleanup JSON keys: %w", err) }
	var record ResourceRecoveryTaskConsumerWALRotationCleanupV1
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil { return zero, fmt.Errorf("decode WAL rotation cleanup record: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return zero, fmt.Errorf("WAL rotation cleanup record contains trailing JSON data") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(record); err != nil { return zero, fmt.Errorf("validate WAL rotation cleanup record: %w", err) }
	return record, nil
}

// SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1 durably creates or
// advances one cleanup tombstone. Its identity cannot change after creation.
func SaveFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx context.Context, directory string, next ResourceRecoveryTaskConsumerWALRotationCleanupV1) (retErr error) {
	if ctx == nil { return fmt.Errorf("nil WAL rotation cleanup context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" { return fmt.Errorf("empty WAL rotation cleanup directory") }
	if err := ValidateResourceRecoveryTaskConsumerWALRotationCleanupV1(next); err != nil { return err }
	current, err := LoadFileResourceRecoveryTaskConsumerWALRotationCleanupV1(ctx, directory)
	if err == nil {
		if current.RotationID != next.RotationID || current.TargetGeneration != next.TargetGeneration ||
			current.ActiveFileName != next.ActiveFileName || current.ActiveCreationToken != next.ActiveCreationToken ||
			current.TargetManifestHash != next.TargetManifestHash {
			return fmt.Errorf("WAL rotation cleanup identity is immutable")
		}
		rank := func(p ResourceRecoveryTaskConsumerWALRotationCleanupPhaseV1) int {
			if p == ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 { return 1 }
			if p == ResourceRecoveryTaskConsumerWALRotationCleanupSidecarRemovedV1 { return 2 }
			return 0
		}
		if rank(next.Phase) < rank(current.Phase) || rank(next.Phase) > rank(current.Phase)+1 {
			return fmt.Errorf("WAL rotation cleanup phase cannot regress or skip")
		}
	} else if !os.IsNotExist(err) { return err
	} else if next.Phase != ResourceRecoveryTaskConsumerWALRotationCleanupPreparedV1 {
		return fmt.Errorf("initial WAL rotation cleanup phase must be Prepared")
	}
	if err := ctx.Err(); err != nil { return err }
	data, err := json.Marshal(next)
	if err != nil { return fmt.Errorf("encode WAL rotation cleanup record: %w", err) }
	if err := os.MkdirAll(directory, 0700); err != nil { return fmt.Errorf("create WAL rotation cleanup directory: %w", err) }
	temp, err := os.CreateTemp(directory, ".wal-rotation.cleanup-*.tmp")
	if err != nil { return fmt.Errorf("create WAL rotation cleanup temp file: %w", err) }
	tempPath := temp.Name()
	renamed := false
	defer func() { if !renamed { if cleanupErr := os.Remove(tempPath); cleanupErr != nil { retErr = errors.Join(retErr, fmt.Errorf("remove WAL rotation cleanup temp file: %w", cleanupErr)) } } }()
	if err := temp.Chmod(0600); err != nil { _ = temp.Close(); return fmt.Errorf("secure WAL rotation cleanup record: %w", err) }
	n, writeErr := temp.Write(data)
	if writeErr != nil { _ = temp.Close(); return fmt.Errorf("write WAL rotation cleanup record: %w", writeErr) }
	if n != len(data) { _ = temp.Close(); return fmt.Errorf("write WAL rotation cleanup record: %w", io.ErrShortWrite) }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return fmt.Errorf("sync WAL rotation cleanup record: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL rotation cleanup record: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := os.Rename(tempPath, walRotationCleanupRecordPathV1(directory)); err != nil { return fmt.Errorf("publish WAL rotation cleanup record: %w", err) }
	renamed = true
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(directory); err != nil {
		return fmt.Errorf("%w: sync WAL rotation cleanup directory: %w", ErrResourceRecoveryTaskConsumerWALRotationCleanupDurabilityUncertainV1, err)
	}
	return nil
}
