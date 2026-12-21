package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// RunFileResourceRecoveryTaskConsumerWALRetentionV1 executes one complete
// checkpoint-authorized prefix-retention transaction. It serializes against
// rotation, fences the active writer while taking the proof input snapshot,
// persists Prepared before the proof-bound Manifest CAS, records publication,
// and delegates idempotent physical cleanup to the finalizer.
//
// The operation removes only whole sealed segments ending at or before the
// committed checkpoint. It never truncates the active segment.
func RunFileResourceRecoveryTaskConsumerWALRetentionV1(
	ctx context.Context,
	directory, streamID string,
	store *FileResourceRecoveryTaskConsumerWALManifestStoreV1,
	recovery *ResourceRecoveryTaskConsumerWALRecoveryV1,
) (retErr error) {
	if ctx == nil { return fmt.Errorf("nil WAL retention executor context") }
	if err := ctx.Err(); err != nil { return err }
	if directory == "" || streamID == "" || store == nil || recovery == nil {
		return fmt.Errorf("WAL retention directory, stream, Manifest store and recovery verifier are required")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil { return fmt.Errorf("resolve WAL retention directory: %w", err) }
	if filepath.Clean(filepath.Dir(store.path)) != filepath.Clean(absolute) {
		return fmt.Errorf("WAL retention directory must match Manifest directory")
	}

	fence, err := AcquireFileResourceRecoveryTaskConsumerWALRetentionFenceV1(absolute)
	if err != nil { return fmt.Errorf("acquire WAL retention transaction fence: %w", err) }
	readerGate, err := AcquireFileResourceRecoveryTaskConsumerWALReaderGateV1(absolute)
	if err != nil {
		acquireErr := fmt.Errorf("acquire WAL reader gate: %w", err)
		if releaseErr := fence.release(); releaseErr != nil {
			return errors.Join(acquireErr, fmt.Errorf("release WAL retention fence after reader-gate acquisition failure: %w", releaseErr))
		}
		return acquireErr
	}
	readerGateHeld := true
	releaseReaderGate := func() error {
		if !readerGateHeld {
			return nil
		}
		readerGateHeld = false
		return readerGate.Release()
	}
	defer func() {
		if releaseErr := releaseReaderGate(); releaseErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL reader gate: %w", releaseErr))
		}
	}()
	readerCount, err := readerGate.ReaderCount()
	if err != nil {
		resultErr := fmt.Errorf("read WAL reader count: %w", err)
		if releaseErr := releaseReaderGate(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("release WAL reader gate after reader-count failure: %w", releaseErr))
		}
		if releaseErr := fence.release(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("release WAL retention fence after reader-count failure: %w", releaseErr))
		}
		return resultErr
	}
	if readerCount > 0 {
		resultErr := fmt.Errorf("%w: %d", ErrResourceRecoveryTaskConsumerWALActiveReadersV1, readerCount)
		if releaseErr := releaseReaderGate(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("release WAL reader gate after active-reader refusal: %w", releaseErr))
		}
		if releaseErr := fence.release(); releaseErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("release WAL retention fence after active-reader refusal: %w", releaseErr))
		}
		return resultErr
	}
	fenceHeld := true
	releaseFence := func() error {
		if !fenceHeld { return nil }
		fenceHeld = false
		return fence.release()
	}
	defer func() {
		if err := releaseReaderGate(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL reader gate: %w", err))
		}
		if err := releaseFence(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("release WAL retention transaction fence: %w", err))
		}
	}()

	// A prior attempt may have unlinked the committed intent successfully
	// but failed its directory fsync. Synchronize before observing the intent
	// namespace so a retry repairs that uncertain durability boundary before
	// starting or retiring another transaction.
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(absolute); err != nil {
		return fmt.Errorf("sync WAL directory before retention recovery: %w", err)
	}

	// Recover an interrupted transaction before planning another one. A
	// committed intent may be retired only while holding the same fence.
	intent, intentErr := LoadFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute)
	if intentErr == nil {
		switch intent.Phase {
		case ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1,
			ResourceRecoveryTaskConsumerWALRetentionFilesRemovedV1:
			if err := releaseReaderGate(); err != nil { return fmt.Errorf("release WAL reader gate: %w",err) }; if err := releaseFence(); err != nil { return fmt.Errorf("release retention fence before idempotent finalization: %w", err) }
			return FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, absolute, store)
		case ResourceRecoveryTaskConsumerWALRetentionPreparedV1:
			manifest, loadErr := store.Load(ctx)
			if loadErr != nil { return fmt.Errorf("load Manifest while recovering Prepared retention: %w", loadErr) }
			if manifest.Generation == intent.TargetManifestGeneration {
				// A generation match alone is not publication evidence: an
				// unrelated or malformed manifest could also have advanced once.
				// Validate the target's retained-history boundary before promoting
				// the durable intent to ManifestPublished.
				if err := validatePreparedWALRetentionPublicationV1(manifest, intent); err != nil {
					return fmt.Errorf("Prepared retention target is not a valid publication: %w", err)
				}
				intent.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
				intent.UpdatedAt = time.Now().UTC()
				if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute, intent); err != nil {
					return fmt.Errorf("recover published retention intent: %w", err)
				}
				if err := releaseReaderGate(); err != nil { return fmt.Errorf("release WAL reader gate: %w",err) }; if err := releaseFence(); err != nil { return fmt.Errorf("release retention fence before recovered finalization: %w", err) }
				return FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, absolute, store)
			}
			if manifest.Generation != intent.SourceManifestGeneration {
				return fmt.Errorf("Prepared retention intent conflicts with Manifest generation %d", manifest.Generation)
			}
			if intent.SourceManifestHash != ([32]byte{}) {
				sourceHash, hashErr := WALManifestDigestV1(manifest)
				if hashErr != nil { return fmt.Errorf("digest current source Manifest during Prepared recovery: %w", hashErr) }
				if sourceHash != intent.SourceManifestHash {
					return fmt.Errorf("Prepared retention source Manifest digest mismatch; refusing to reuse stale intent")
				}
			}
			// A Prepared intent whose source Manifest is still current did not
			// publish. Do not overwrite immutable evidence; require explicit
			// operator reconciliation rather than silently changing intent.
			return fmt.Errorf("unfinished Prepared retention intent remains at source generation; explicit recovery is required")
		case ResourceRecoveryTaskConsumerWALRetentionCommittedV1:
			if err := retireCommittedWALRetentionIntentV1(absolute, syncResourceRecoveryTaskConsumerWALDirectoryV1); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported WAL retention intent phase %q", intent.Phase)
		}
	} else if !errors.Is(intentErr, os.ErrNotExist) {
		return fmt.Errorf("load existing WAL retention intent: %w", intentErr)
	}

	manifest, err := store.Load(ctx)
	if err != nil { return fmt.Errorf("load WAL Manifest for retention planning: %w", err) }
	if len(manifest.Segments) == 0 {
		return fmt.Errorf("WAL Manifest has no sealed segments eligible for retention")
	}
	if manifest.ActiveSegmentID == "" || manifest.ActiveFileName == "" {
		return fmt.Errorf("WAL Manifest has no active segment; retention proof input cannot be bounded")
	}
	if manifest.Generation == ^uint64(0) { return fmt.Errorf("WAL Manifest generation exhausted") }

	// Acquire the active writer's exact sibling lock before reading the
	// concatenated stream. This prevents a concurrent append from changing
	// the proof input while the checkpoint is being verified.
	activePath := filepath.Join(absolute, manifest.ActiveFileName)
	activeWriterFence, err := acquireFileResourceRecoveryTaskConsumerWALLockV1(activePath + ".lock")
	if err != nil { return fmt.Errorf("fence active WAL writer for retention proof: %w", err) }
	activeFenceHeld := true
	releaseActiveFence := func() error {
		if !activeFenceHeld { return nil }
		activeFenceHeld = false
		return activeWriterFence.release()
	}
	defer func() {
		if err := releaseActiveFence(); err != nil { retErr = errors.Join(retErr, fmt.Errorf("release active WAL proof fence: %w", err)) }
	}()

	var walData []byte
	for _, segment := range manifest.Segments {
		if err := ctx.Err(); err != nil { return err }
		data, err := ReadVerifiedResourceRecoveryTaskConsumerWALSegmentV1(absolute, segment)
		if err != nil { return fmt.Errorf("read sealed segment %q for retention proof: %w", segment.ID, err) }
		walData = append(walData, data...)
	}
	activeInfo, err := os.Lstat(activePath)
	if err != nil { return fmt.Errorf("stat active WAL file for retention proof: %w", err) }
	if !activeInfo.Mode().IsRegular() { return fmt.Errorf("active WAL proof input is not a regular file") }
	activeFile, err := os.Open(activePath)
	if err != nil { return fmt.Errorf("open active WAL proof input: %w", err) }
	openedInfo, err := activeFile.Stat()
	if err != nil { _ = activeFile.Close(); return fmt.Errorf("stat opened active WAL proof input: %w", err) }
	if !openedInfo.Mode().IsRegular() || !os.SameFile(activeInfo, openedInfo) {
		_ = activeFile.Close()
		return fmt.Errorf("active WAL proof input identity changed")
	}
	// Read from the exact descriptor whose inode was checked above. Reopening
	// activePath here would reintroduce a pathname race: a rename or symlink
	// replacement between Stat and ReadFile could make the proof cover a
	// different file from the one whose identity was validated.
	activeBytes, readErr := io.ReadAll(activeFile)
	closeErr := activeFile.Close()
	if readErr != nil { return fmt.Errorf("read active WAL proof input: %w", readErr) }
	if closeErr != nil { return fmt.Errorf("close active WAL proof input: %w", closeErr) }
	walData = append(walData, activeBytes...)

	var previousAnchor *ResourceRecoveryTaskConsumerWALRetentionAnchorV1
	loadedAnchor, anchorErr := LoadFileResourceRecoveryTaskConsumerWALRetentionAnchorV1(ctx, absolute)
	if anchorErr == nil {
		previousAnchor = &loadedAnchor
	} else if !errors.Is(anchorErr, os.ErrNotExist) {
		return fmt.Errorf("load previous WAL retention anchor: %w", anchorErr)
	}
	var proof ResourceRecoveryTaskConsumerWALRetentionProofV1
	if previousAnchor == nil {
		proof, err = recovery.BuildRetentionProof(ctx, streamID, walData)
	} else {
		proof, err = recovery.BuildRetentionProofFromAnchor(ctx, streamID, walData, *previousAnchor)
	}
	if err != nil { return fmt.Errorf("build fresh checkpoint-bound WAL retention proof: %w", err) }
	selected := make([]ResourceRecoveryTaskConsumerWALSegmentV1, 0, len(manifest.Segments))
	var selectedFrames uint64
	for _, segment := range manifest.Segments {
		if segment.LastSequence > proof.ThroughSequence { break }
		if ^uint64(0)-selectedFrames < segment.FrameCount { return fmt.Errorf("selected WAL frame count overflow") }
		selectedFrames += segment.FrameCount
		selected = append(selected, segment)
	}
	if len(selected) == 0 {
		return fmt.Errorf("checkpoint sequence %d does not cover any complete sealed segment", proof.ThroughSequence)
	}
	if proof.VerifiedFrames < selectedFrames {
		return fmt.Errorf("fresh proof verifies %d frames, fewer than selected prefix %d", proof.VerifiedFrames, selectedFrames)
	}
	if err := ctx.Err(); err != nil { return err }

	now := time.Now().UTC()
	retentionID := fmt.Sprintf("retention-%020d-%020d", manifest.Generation, now.UnixNano())
	next := manifest
	next.Generation++
	remaining := manifest.Segments[len(selected):]
	next.Segments = make([]ResourceRecoveryTaskConsumerWALSegmentV1, 0, len(remaining))
	next.Segments = append(next.Segments, remaining...)
	sourceManifestHash, err := WALManifestDigestV1(manifest)
	if err != nil { return fmt.Errorf("digest source WAL Manifest: %w", err) }
	targetManifestHash, err := WALManifestDigestV1(next)
	if err != nil { return fmt.Errorf("digest target WAL Manifest: %w", err) }
	anchor, err := NewResourceRecoveryTaskConsumerWALRetentionAnchorV1(proof, next.Generation, previousAnchor, now)
	if err != nil { return fmt.Errorf("construct next WAL retention anchor: %w", err) }
	intent = ResourceRecoveryTaskConsumerWALRetentionIntentV1{
		Version:resourceRecoveryTaskConsumerWALRetentionIntentVersionV1,
		RetentionID:retentionID, Phase:ResourceRecoveryTaskConsumerWALRetentionPreparedV1,
		StreamID:streamID, SourceManifestGeneration:manifest.Generation,
		TargetManifestGeneration:manifest.Generation+1,
		SourceManifestHash:sourceManifestHash, TargetManifestHash:targetManifestHash,
		CheckpointThroughSequence:proof.ThroughSequence,
		CheckpointRevision:proof.CheckpointRevision, SnapshotRevision:proof.SnapshotRevision,
		ProofHash:proof.ProofHash, Anchor:anchor, Segments:selected, CreatedAt:now, UpdatedAt:now,
	}
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute, intent); err != nil {
		return fmt.Errorf("persist Prepared WAL retention intent: %w", err)
	}
	if err := store.CompareAndSwapRetention(ctx, manifest.Generation, next, intent, proof); err != nil {
		return fmt.Errorf("publish proof-bound WAL retention Manifest: %w", err)
	}
	intent.Phase = ResourceRecoveryTaskConsumerWALRetentionManifestPublishedV1
	intent.UpdatedAt = time.Now().UTC()
	if err := SaveFileResourceRecoveryTaskConsumerWALRetentionIntentV1(ctx, absolute, intent); err != nil {
		return fmt.Errorf("Manifest published but intent phase update failed; retry executor for recovery: %w", err)
	}

	if err := releaseActiveFence(); err != nil { return fmt.Errorf("release active writer proof fence: %w", err) }
	if err := releaseReaderGate(); err != nil { return fmt.Errorf("release WAL reader gate: %w",err) }; if err := releaseFence(); err != nil { return fmt.Errorf("release retention transaction fence: %w", err) }
	return FinalizeFileResourceRecoveryTaskConsumerWALRetentionV1(ctx, absolute, store)
}

 
// retireCommittedWALRetentionIntentV1 removes the completed transaction marker
// and persists that namespace change. It is idempotent so a retry after a
// successful unlink but failed directory sync completes the durability barrier.
func retireCommittedWALRetentionIntentV1(directory string, syncDirectory func(string) error) error {
	if directory == "" { return fmt.Errorf("empty WAL retention directory") }
	if syncDirectory == nil { return fmt.Errorf("nil WAL retention directory sync operation") }
	if err := os.Remove(filepath.Join(directory, ".wal-retention.intent.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("retire committed WAL retention intent: %w", err)
	}
	if err := syncDirectory(directory); err != nil {
		return fmt.Errorf("sync directory after retiring committed retention intent: %w", err)
	}
	return nil
}

 
// validatePreparedWALRetentionPublicationV1 verifies the evidence available
// after a crash between Manifest CAS and the intent phase update. The selected
// prefix must be absent, and no sealed or active history at/before the
// checkpoint may remain in the target. This deliberately rejects ambiguous
// generation advances rather than treating generation alone as proof.
func validatePreparedWALRetentionPublicationV1(
	manifest ResourceRecoveryTaskConsumerWALManifestV1,
	intent ResourceRecoveryTaskConsumerWALRetentionIntentV1,
) error {
	if err := ValidateResourceRecoveryTaskConsumerWALManifestV1(manifest); err != nil {
		return fmt.Errorf("invalid target Manifest: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerWALRetentionIntentV1(intent); err != nil {
		return fmt.Errorf("invalid Prepared intent: %w", err)
	}
	if intent.Phase != ResourceRecoveryTaskConsumerWALRetentionPreparedV1 {
		return fmt.Errorf("publication evidence requires Prepared intent")
	}
	if manifest.Generation != intent.TargetManifestGeneration {
		return fmt.Errorf("target generation %d does not match intent generation %d", manifest.Generation, intent.TargetManifestGeneration)
	}
	if intent.TargetManifestHash != ([32]byte{}) {
		targetHash, err := WALManifestDigestV1(manifest)
		if err != nil { return fmt.Errorf("digest target Manifest for Prepared recovery: %w", err) }
		if targetHash != intent.TargetManifestHash {
			return fmt.Errorf("target Manifest digest does not match Prepared intent publication evidence")
		}
	}
	selectedIDs := make(map[string]struct{}, len(intent.Segments))
	selectedNames := make(map[string]struct{}, len(intent.Segments))
	for _, selected := range intent.Segments {
		selectedIDs[selected.ID] = struct{}{}
		selectedNames[selected.FileName] = struct{}{}
	}
	for _, remaining := range manifest.Segments {
		if _, ok := selectedIDs[remaining.ID]; ok {
			return fmt.Errorf("target still references selected segment ID %q", remaining.ID)
		}
		if _, ok := selectedNames[remaining.FileName]; ok {
			return fmt.Errorf("target still references selected segment file %q", remaining.FileName)
		}
		if remaining.LastSequence <= intent.CheckpointThroughSequence {
			return fmt.Errorf("target retains sealed segment %q wholly covered by checkpoint", remaining.ID)
		}
	}
	if manifest.ActiveSegmentID != "" && manifest.ActiveFirstSequence <= intent.CheckpointThroughSequence {
		return fmt.Errorf("target active segment begins at sequence %d, not beyond checkpoint %d", manifest.ActiveFirstSequence, intent.CheckpointThroughSequence)
	}
	return nil
}
