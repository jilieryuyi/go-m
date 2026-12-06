package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// ResourceRecoveryTaskConsumerWALReconciliationReportV1 is a read-only
// inventory. The reconciler deliberately does not remove lock files or adopt
// orphan segments: filesystem presence alone cannot prove that a lock owner is
// dead or that an orphan belongs to the committed WAL history.
type ResourceRecoveryTaskConsumerWALReconciliationReportV1 struct {
	Manifest ResourceRecoveryTaskConsumerWALManifestV1
	VerifiedSealedSegmentIDs []string
	OrphanWALFiles []string
	LockArtifacts []string
	ActiveFilePresent bool
	ActiveFileValid bool
	Issues []string
}

// InspectFileResourceRecoveryTaskConsumerWALV1 compares the committed
// manifest with the files currently present on disk without mutating either.
// It is safe to run during incident diagnosis; callers should still quiesce
// writers for a point-in-time consistent report.
func InspectFileResourceRecoveryTaskConsumerWALV1(
	ctx context.Context,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	directory string,
) (report ResourceRecoveryTaskConsumerWALReconciliationReportV1, retErr error) {
	if ctx == nil { return report, fmt.Errorf("nil WAL reconciliation context") }
	if err := ctx.Err(); err != nil { return report, err }
	if store == nil { return report, fmt.Errorf("nil WAL manifest store") }
	if directory == "" { return report, fmt.Errorf("empty WAL reconciliation directory") }
	absolute, err := filepath.Abs(directory)
	if err != nil { return report, fmt.Errorf("resolve WAL reconciliation directory: %w", err) }
	if filepath.Clean(absolute) != filepath.Clean(filepath.Dir(store.path)) {
		return report, fmt.Errorf("WAL reconciliation directory must match manifest directory")
	}

	// Hold one lease across manifest loading, directory enumeration and all file reads.
	lease, err := AcquireFileResourceRecoveryTaskConsumerWALReaderLeaseV1(absolute)
	if err != nil { return report, fmt.Errorf("acquire WAL reconciliation reader lease: %w", err) }
	defer func() {
		if releaseErr := lease.Release(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL reconciliation reader lease: %w", releaseErr))
		}
	}()
	manifest, err := store.Load(ctx)
	if err != nil { return report, fmt.Errorf("load WAL manifest for reconciliation: %w", err) }
	report.Manifest = manifest
	entries, err := os.ReadDir(absolute)
	if err != nil { return report, fmt.Errorf("read WAL reconciliation directory: %w", err) }
	present := make(map[string]os.DirEntry, len(entries))
	for _, entry := range entries { present[entry.Name()] = entry }

	for _, name := range []string{".wal-rotation.lock", filepath.Base(store.path)+".lock"} {
		if _, ok := present[name]; ok { report.LockArtifacts = append(report.LockArtifacts, name) }
	}
	if manifest.ActiveFileName != "" {
		if _, ok := present[manifest.ActiveFileName+".lock"]; ok {
			report.LockArtifacts = append(report.LockArtifacts, manifest.ActiveFileName+".lock")
		}
	}
	for _, segment := range manifest.Segments {
		if err := ctx.Err(); err != nil { return report, err }
		if _, ok := present[segment.FileName]; !ok {
			report.Issues = append(report.Issues, fmt.Sprintf("sealed segment %q is missing file %q", segment.ID, segment.FileName))
			continue
		}
		if err := VerifyResourceRecoveryTaskConsumerWALSegmentV1(absolute, segment); err != nil {
			report.Issues = append(report.Issues, fmt.Sprintf("sealed segment %q failed verification: %v", segment.ID, err))
			continue
		}
		report.VerifiedSealedSegmentIDs = append(report.VerifiedSealedSegmentIDs, segment.ID)
	}
	if manifest.ActiveSegmentID != "" {
		entry, ok := present[manifest.ActiveFileName]
		if !ok {
			report.Issues = append(report.Issues, fmt.Sprintf("active segment %q is missing file %q", manifest.ActiveSegmentID, manifest.ActiveFileName))
		} else {
			report.ActiveFilePresent = true
			if entry.Type().IsRegular() {
				data, readErr := os.ReadFile(filepath.Join(absolute, manifest.ActiveFileName))
				if readErr == nil {
					frames, consumed, decodeErr := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
					if decodeErr == nil && consumed == len(data) {
						if len(frames) == 0 {
							report.ActiveFileValid = true
						} else if frames[0].Sequence == manifest.ActiveFirstSequence && frames[len(frames)-1].Sequence < ^uint64(0) {
							report.ActiveFileValid = true
						} else {
							report.Issues = append(report.Issues, "active WAL frame sequence range does not match manifest or is exhausted")
						}
					} else if decodeErr != nil {
						report.Issues = append(report.Issues, fmt.Sprintf("active WAL frame stream is invalid: %v", decodeErr))
					} else {
						report.Issues = append(report.Issues, "active WAL file contains an incomplete trailing frame")
					}
				} else {
					report.Issues = append(report.Issues, fmt.Sprintf("read active WAL file: %v", readErr))
				}
			} else {
				report.Issues = append(report.Issues, "active WAL path is not a regular file")
			}
		}
	}
	known := make(map[string]struct{}, len(manifest.Segments)+1)
	for _, segment := range manifest.Segments { known[segment.FileName] = struct{}{} }
	if manifest.ActiveFileName != "" { known[manifest.ActiveFileName] = struct{}{} }
	for _, entry := range entries {
		if entry.IsDir() { continue }
		name := entry.Name()
		if filepath.Ext(name) != ".wal" { continue }
		if _, ok := known[name]; !ok { report.OrphanWALFiles = append(report.OrphanWALFiles, name) }
	}
	sort.Strings(report.VerifiedSealedSegmentIDs)
	sort.Strings(report.OrphanWALFiles)
	sort.Strings(report.LockArtifacts)
	sort.Strings(report.Issues)
	return report, nil
}
