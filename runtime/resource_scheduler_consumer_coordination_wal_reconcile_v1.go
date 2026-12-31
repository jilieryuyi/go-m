package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ResourceRecoveryTaskConsumerWALReconciliationReportV1 is a read-only
// inventory. The reconciler deliberately does not remove lock files or adopt
// orphan segments: filesystem presence alone cannot prove that a lock owner is
// dead or that an orphan belongs to the committed WAL history.
type ResourceRecoveryTaskConsumerWALOrphanInspectionV1 struct {
	Name string
	RegularFile bool
	Decodable bool
	Complete bool
	Contiguous bool
	FirstSequence uint64
	LastSequence uint64
	FrameCount uint64
	Issue string
}

type ResourceRecoveryTaskConsumerWALReconciliationReportV1 struct {
	Manifest ResourceRecoveryTaskConsumerWALManifestV1
	VerifiedSealedSegmentIDs []string
	OrphanWALFiles []string
	OrphanDetails []ResourceRecoveryTaskConsumerWALOrphanInspectionV1
	TemporaryArtifacts []string
	LockArtifacts []string
	RotationIntentPresent bool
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
	if _, ok := present[".wal-rotation.intent.json"]; ok { report.RotationIntentPresent = true }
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
		if err := VerifyResourceRecoveryTaskConsumerWALSegmentWhileFencedV1(absolute, segment); err != nil {
			report.Issues = append(report.Issues, fmt.Sprintf("sealed segment %q failed verification: %v", segment.ID, err))
			continue
		}
		report.VerifiedSealedSegmentIDs = append(report.VerifiedSealedSegmentIDs, segment.ID)
	}
	if manifest.ActiveSegmentID != "" {
		_, ok := present[manifest.ActiveFileName]
		if !ok {
			report.Issues = append(report.Issues, fmt.Sprintf("active segment %q is missing file %q", manifest.ActiveSegmentID, manifest.ActiveFileName))
		} else {
			report.ActiveFilePresent = true
			activeFile, _, openErr := openVerifiedRegularWALFileV1(filepath.Join(absolute, manifest.ActiveFileName), "active WAL during reconciliation")
			if openErr == nil {
				data, readErr := io.ReadAll(activeFile)
				closeErr := activeFile.Close()
				if readErr == nil && closeErr == nil {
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
				} else if readErr != nil {
					report.Issues = append(report.Issues, fmt.Sprintf("read active WAL file: %v", readErr))
				} else {
					report.Issues = append(report.Issues, fmt.Sprintf("close active WAL file: %v", closeErr))
				}
			} else {
				report.Issues = append(report.Issues, fmt.Sprintf("open active WAL file safely: %v", openErr))
			}
		}
	}
	known := make(map[string]struct{}, len(manifest.Segments)+1)
	for _, segment := range manifest.Segments { known[segment.FileName] = struct{}{} }
	if manifest.ActiveFileName != "" { known[manifest.ActiveFileName] = struct{}{} }
	for _, entry := range entries {
		if entry.IsDir() { continue }
		name := entry.Name()
		if strings.Contains(name, ".tmp-") || strings.HasSuffix(name, ".tmp") ||
			strings.HasPrefix(name, ".wal-rotation.intent.json.") {
			report.TemporaryArtifacts = append(report.TemporaryArtifacts, name)
		}
		if filepath.Ext(name) != ".wal" { continue }
		if _, ok := known[name]; ok { continue }
		report.OrphanWALFiles = append(report.OrphanWALFiles, name)
		inspection := ResourceRecoveryTaskConsumerWALOrphanInspectionV1{Name:name}
		file, info, openErr := openVerifiedRegularWALFileV1(filepath.Join(absolute, name), "orphan WAL candidate")
		if openErr != nil {
			inspection.Issue = openErr.Error()
			report.OrphanDetails = append(report.OrphanDetails, inspection)
			continue
		}
		inspection.RegularFile = info.Mode().IsRegular()
		data, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil {
			inspection.Issue = fmt.Sprintf("read orphan WAL: %v", readErr)
		} else if closeErr != nil {
			inspection.Issue = fmt.Sprintf("close orphan WAL: %v", closeErr)
		} else {
			frames, consumed, decodeErr := DecodeResourceRecoveryTaskConsumerWALFramesV1(data)
			if decodeErr != nil {
				inspection.Issue = fmt.Sprintf("decode orphan WAL: %v", decodeErr)
			} else {
				inspection.Decodable = true
				inspection.Complete = consumed == len(data)
				inspection.FrameCount = uint64(len(frames))
				if len(frames) > 0 {
					inspection.FirstSequence = frames[0].Sequence
					inspection.LastSequence = frames[len(frames)-1].Sequence
					inspection.Contiguous = true
					for i := 1; i < len(frames); i++ {
						if frames[i-1].Sequence == ^uint64(0) || frames[i].Sequence != frames[i-1].Sequence+1 {
							inspection.Contiguous = false
							break
						}
					}
				} else {
					inspection.Contiguous = false
				}
				if !inspection.Complete { inspection.Issue = "orphan WAL has an incomplete trailing frame" } else if !inspection.Contiguous {
					inspection.Issue = "orphan WAL sequence range is empty or non-contiguous"
				}
			}
		}
		report.OrphanDetails = append(report.OrphanDetails, inspection)
	}
	sort.Strings(report.VerifiedSealedSegmentIDs)
	sort.Strings(report.OrphanWALFiles)
	sort.Slice(report.OrphanDetails, func(i, j int) bool { return report.OrphanDetails[i].Name < report.OrphanDetails[j].Name })
	sort.Strings(report.TemporaryArtifacts)
	sort.Strings(report.LockArtifacts)
	sort.Strings(report.Issues)
	return report, nil
}
