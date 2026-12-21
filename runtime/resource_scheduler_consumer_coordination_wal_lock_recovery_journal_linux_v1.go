//go:build linux

package runtime

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 = 2
const resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 = 1

type resourceRecoveryTaskConsumerWALLockRecoveryJournalV1 struct {
	OperationID         string    `json:"operation_id"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
	PreparedAt          time.Time `json:"prepared_at"`
	QuarantinedAt       time.Time `json:"quarantined_at,omitempty"`
	OriginalRemovedAt   time.Time `json:"original_removed_at,omitempty"`
	CompletedAt         time.Time `json:"completed_at,omitempty"`
	TimestampsEstimated bool      `json:"timestamps_estimated,omitempty"`
	Version             int       `json:"version"`
	MetadataSHA256      string    `json:"metadata_sha256"`
	PID                 int       `json:"pid"`
	RecordedStartTicks  uint64    `json:"recorded_start_ticks"`
	RecordedBootID      string    `json:"recorded_boot_id"`
	Phase               string    `json:"phase"`
	QuarantineName      string    `json:"quarantine_name,omitempty"`
}

func newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate WAL recovery operation ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(id string) bool {
	if len(id) != 32 {
		return false
	}
	raw, err := hex.DecodeString(id)
	return err == nil && len(raw) == 16
}

func validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == 32
}

func resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, digest string) string {
	return lockPath + ".recovery." + digest + ".json"
}

func migrateResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) (resourceRecoveryTaskConsumerWALLockRecoveryJournalV1, error) {
	if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 {
		return journal, nil
	}
	id, err := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
	if err != nil {
		return journal, err
	}
	now := time.Now().UTC()
	journal.Version = resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1
	journal.OperationID = id
	journal.CreatedAt = now
	journal.PreparedAt = now
	journal.UpdatedAt = now
	journal.TimestampsEstimated = true
	switch journal.Phase {
	case "prepared":
	case "quarantined":
		journal.QuarantinedAt = now
	case "original-removed":
		journal.QuarantinedAt = now
		journal.OriginalRemovedAt = now
	case "complete":
		journal.QuarantinedAt = now
		journal.OriginalRemovedAt = now
		journal.CompletedAt = now
	default:
		return journal, fmt.Errorf("cannot migrate unknown legacy WAL recovery phase %q", journal.Phase)
	}
	return journal, nil
}

type resourceRecoveryTaskConsumerWALJournalFileV1 interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type resourceRecoveryTaskConsumerWALJournalWriteOpsV1 struct {
	CreateTemp    func(string, string) (resourceRecoveryTaskConsumerWALJournalFileV1, error)
	Rename        func(string, string) error
	Remove        func(string) error
	SyncDirectory func(string) error
}

func defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1() resourceRecoveryTaskConsumerWALJournalWriteOpsV1 {
	return resourceRecoveryTaskConsumerWALJournalWriteOpsV1{
		CreateTemp: func(dir, pattern string) (resourceRecoveryTaskConsumerWALJournalFileV1, error) {
			return os.CreateTemp(dir, pattern)
		},
		Rename:        os.Rename,
		Remove:        os.Remove,
		SyncDirectory: syncResourceRecoveryTaskConsumerWALDirectoryV1,
	}
}

func writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path string, journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) error {
	return writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(path, journal, defaultResourceRecoveryTaskConsumerWALJournalWriteOpsV1())
}

// writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1 isolates
// the atomic publication boundary so crash and I/O failures can be tested
// without changing the production filesystem implementation.
func writeResourceRecoveryTaskConsumerWALLockRecoveryJournalWithOpsV1(
	path string,
	journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1,
	ops resourceRecoveryTaskConsumerWALJournalWriteOpsV1,
) (retErr error) {
	if ops.CreateTemp == nil || ops.Rename == nil || ops.Remove == nil || ops.SyncDirectory == nil {
		return fmt.Errorf("WAL recovery journal write operations are incomplete")
	}
	if path == "" {
		return fmt.Errorf("WAL recovery journal path must not be empty")
	}
	// Pin the parent directory before reading or publishing the journal. All
	// subsequent path operations are rooted at this descriptor, so replacing
	// the directory pathname cannot redirect temp creation, rename, cleanup,
	// or directory fsync into a different directory.
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	openFlags := syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW
	var dirInfo os.FileInfo
	var err error
	if strings.HasPrefix(dir, "/proc/self/fd/") {
		// Internal recovery callers may already have pinned the parent
		// directory. Follow only the exact numeric proc-fd reference; the
		// resulting descriptor is immediately fstat-validated below.
		fdText := strings.TrimPrefix(dir, "/proc/self/fd/")
		fdNumber, parseErr := strconv.Atoi(fdText)
		if parseErr != nil || fdNumber < 0 || filepath.Clean(dir) != dir {
			return fmt.Errorf("invalid pinned WAL recovery journal directory reference")
		}
		dirInfo, err = os.Stat(dir)
		if err != nil {
			return fmt.Errorf("stat pinned WAL recovery journal directory: %w", err)
		}
		openFlags &^= syscall.O_NOFOLLOW
	} else {
		dirInfo, err = os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("stat WAL recovery journal directory: %w", err)
		}
		if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("WAL recovery journal parent is not a real directory")
		}
	}
	dirFD, err := syscall.Open(dir, openFlags, 0)
	if err != nil {
		return fmt.Errorf("open pinned WAL recovery journal directory: %w", err)
	}
	dirFile := os.NewFile(uintptr(dirFD), dir)
	defer dirFile.Close()
	pinnedInfo, err := dirFile.Stat()
	if err != nil {
		return fmt.Errorf("stat pinned WAL recovery journal directory: %w", err)
	}
	if !os.SameFile(dirInfo, pinnedInfo) {
		return fmt.Errorf("WAL recovery journal directory changed while pinning")
	}
	pinnedDir := filepath.Join("/proc/self/fd", fmt.Sprint(dirFD))
	path = filepath.Join(pinnedDir, base)
	// A phase update is often made on the caller's in-memory journal value.
	// The first write may have filled phase timestamps only in its local copy,
	// so inherit already-persisted immutable timestamps before validating the
	// next phase. Otherwise a later write invents a different timestamp and
	// either rejects a valid transition or rewrites the phase history.
	previous, previousFound, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path)
	if err != nil {
		return fmt.Errorf("validate existing WAL recovery journal before update: %w", err)
	}
	if previousFound && previous.Version == resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 &&
		journal.Version == previous.Version && journal.OperationID == previous.OperationID &&
		journal.MetadataSHA256 == previous.MetadataSHA256 && journal.PID == previous.PID &&
		journal.RecordedStartTicks == previous.RecordedStartTicks && journal.RecordedBootID == previous.RecordedBootID &&
		journal.CreatedAt.Equal(previous.CreatedAt) && journal.PreparedAt.Equal(previous.PreparedAt) &&
		journal.TimestampsEstimated == previous.TimestampsEstimated {
		if journal.QuarantinedAt.IsZero() {
			journal.QuarantinedAt = previous.QuarantinedAt
		}
		if journal.OriginalRemovedAt.IsZero() {
			journal.OriginalRemovedAt = previous.OriginalRemovedAt
		}
		if journal.CompletedAt.IsZero() {
			journal.CompletedAt = previous.CompletedAt
		}
	}

	now := time.Now().UTC()
	if journal.OperationID == "" {
		id, err := newResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1()
		if err != nil {
			return err
		}
		journal.OperationID = id
	}
	if journal.CreatedAt.IsZero() {
		journal.CreatedAt = now
	}
	if journal.PreparedAt.IsZero() {
		journal.PreparedAt = journal.CreatedAt
	}
	if journal.UpdatedAt.IsZero() || now.After(journal.UpdatedAt) {
		journal.UpdatedAt = now
	}
	phaseRank := resourceRecoveryTaskConsumerWALLockRecoveryJournalPhaseRankV1(journal.Phase)
	// Stamp only the phase being published. Earlier phase timestamps are
	// evidence that those transitions were durably recorded; synthesizing them
	// while jumping directly to a later phase would create a false recovery
	// history. Existing timestamps are inherited from the prior journal above.
	if journal.Phase == "quarantined" && journal.QuarantinedAt.IsZero() {
		journal.QuarantinedAt = now
	}
	if journal.Phase == "original-removed" && journal.OriginalRemovedAt.IsZero() {
		journal.OriginalRemovedAt = now
	}
	if journal.Phase == "complete" && journal.CompletedAt.IsZero() {
		journal.CompletedAt = now
	}
	if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || !validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(journal.OperationID) || journal.CreatedAt.IsZero() || journal.PreparedAt.IsZero() || journal.UpdatedAt.Before(journal.CreatedAt) || !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(journal.MetadataSHA256) || journal.PID <= 0 || journal.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(journal.RecordedBootID) {
		return fmt.Errorf("invalid WAL lock recovery journal identity")
	}
	switch journal.Phase {
	case "prepared", "quarantined", "original-removed", "complete":
	default:
		return fmt.Errorf("invalid WAL lock recovery journal phase %q", journal.Phase)
	}
	if journal.Phase != "prepared" && journal.QuarantineName == "" {
		return fmt.Errorf("WAL recovery journal phase %q requires a quarantine name", journal.Phase)
	}
	if journal.QuarantineName != "" && filepath.Base(journal.QuarantineName) != journal.QuarantineName {
		return fmt.Errorf("WAL recovery journal quarantine name must be a basename")
	}
	switch journal.Phase {
	case "prepared":
		if !journal.QuarantinedAt.IsZero() || !journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return fmt.Errorf("prepared WAL recovery journal contains later phase timestamps")
		}
	case "quarantined":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || !journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return fmt.Errorf("quarantined WAL recovery journal timestamps are inconsistent")
		}
	case "original-removed":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return fmt.Errorf("original-removed WAL recovery journal timestamps are inconsistent")
		}
	case "complete":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || journal.OriginalRemovedAt.IsZero() || journal.CompletedAt.IsZero() {
			return fmt.Errorf("completed WAL recovery journal timestamps are incomplete")
		}
	}
	if journal.PreparedAt.Before(journal.CreatedAt) || journal.UpdatedAt.Before(journal.PreparedAt) ||
		(!journal.QuarantinedAt.IsZero() && journal.QuarantinedAt.Before(journal.PreparedAt)) ||
		(!journal.OriginalRemovedAt.IsZero() && journal.OriginalRemovedAt.Before(journal.QuarantinedAt)) ||
		(!journal.CompletedAt.IsZero() && journal.CompletedAt.Before(journal.OriginalRemovedAt)) ||
		journal.UpdatedAt.Before(journal.QuarantinedAt) ||
		journal.UpdatedAt.Before(journal.OriginalRemovedAt) ||
		journal.UpdatedAt.Before(journal.CompletedAt) {
		return fmt.Errorf("WAL recovery journal phase timestamps are out of order")
	}
	if previousFound {
		if previous.MetadataSHA256 != journal.MetadataSHA256 || previous.PID != journal.PID ||
			previous.RecordedStartTicks != journal.RecordedStartTicks || previous.RecordedBootID != journal.RecordedBootID {
			return fmt.Errorf("WAL recovery journal identity cannot change during an operation")
		}
		if previous.Version == resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 {
			if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 ||
				previous.OperationID != journal.OperationID ||
				!previous.CreatedAt.Equal(journal.CreatedAt) ||
				!previous.PreparedAt.Equal(journal.PreparedAt) ||
				previous.TimestampsEstimated != journal.TimestampsEstimated {
				return fmt.Errorf("WAL recovery journal version 2 identity and creation timestamps are immutable")
			}
			if journal.UpdatedAt.Before(previous.UpdatedAt) {
				return fmt.Errorf("WAL recovery journal updated_at cannot move backwards")
			}
			if !previous.QuarantinedAt.IsZero() && !previous.QuarantinedAt.Equal(journal.QuarantinedAt) {
				return fmt.Errorf("WAL recovery journal quarantined_at is immutable once recorded")
			}
			if !previous.OriginalRemovedAt.IsZero() && !previous.OriginalRemovedAt.Equal(journal.OriginalRemovedAt) {
				return fmt.Errorf("WAL recovery journal original_removed_at is immutable once recorded")
			}
			if !previous.CompletedAt.IsZero() && !previous.CompletedAt.Equal(journal.CompletedAt) {
				return fmt.Errorf("WAL recovery journal completed_at is immutable once recorded")
			}
		} else if previous.Version == resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 {
			if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 {
				return fmt.Errorf("legacy WAL recovery journal must be upgraded before it can be rewritten")
			}
		}
		if previous.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 &&
			previous.OperationID != journal.OperationID {
			return fmt.Errorf("WAL recovery journal operation ID cannot change")
		}
		if resourceRecoveryTaskConsumerWALLockRecoveryJournalPhaseRankV1(journal.Phase) <
			resourceRecoveryTaskConsumerWALLockRecoveryJournalPhaseRankV1(previous.Phase) {
			return fmt.Errorf("WAL recovery journal phase cannot move backwards from %q to %q", previous.Phase, journal.Phase)
		}
		if previous.QuarantineName != "" && previous.QuarantineName != journal.QuarantineName {
			if previous.Phase != "quarantined" || journal.Phase != "quarantined" ||
				!resourceRecoveryTaskConsumerWALJournalAllowsQuarantineRebuildV1(
					pinnedDir, base, previous.QuarantineName, journal.QuarantineName, journal.MetadataSHA256,
				) {
				return fmt.Errorf("WAL recovery journal quarantine name cannot change once recorded")
			}
		}
	}
	data, err := json.Marshal(journal)
	if err != nil {
		return fmt.Errorf("encode WAL recovery journal: %w", err)
	}
	temp, err := ops.CreateTemp(pinnedDir, ".wal-recovery-journal-*.tmp")
	if err != nil {
		return fmt.Errorf("create WAL recovery journal temp file: %w", err)
	}
	tempPath := temp.Name()
	installed := false
	closed := false
	defer func() {
		if !closed {
			if err := temp.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close unpublished WAL recovery journal temp file: %w", err))
			}
		}
		if !installed {
			if err := ops.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf("remove unpublished WAL recovery journal temp file: %w", err))
			}
		}
	}()
	if err := temp.Chmod(0600); err != nil {
		return fmt.Errorf("secure WAL recovery journal: %w", err)
	}
	n, err := temp.Write(data)
	if err != nil {
		return fmt.Errorf("write WAL recovery journal: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("write WAL recovery journal: %w", io.ErrShortWrite)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("sync WAL recovery journal: %w", err)
	}
	if err := temp.Close(); err != nil {
		closed = true
		return fmt.Errorf("close WAL recovery journal: %w", err)
	}
	closed = true
	if err := ops.Rename(tempPath, path); err != nil {
		return fmt.Errorf("install WAL recovery journal: %w", err)
	}
	installed = true
	if err := ops.SyncDirectory(pinnedDir); err != nil {
		return fmt.Errorf("WAL recovery journal installed but directory durability is uncertain: %w", err)
	}
	return nil
}

 // resourceRecoveryTaskConsumerWALJournalAllowsQuarantineRebuildV1 permits the
 // one safe exception to the immutable quarantine name: a journal says the
 // quarantine phase was reached, its recorded hard link is now absent, and a
 // replacement hard link has been recreated from the still-present original
 // lock inode with the exact recorded metadata digest.
 func resourceRecoveryTaskConsumerWALJournalAllowsQuarantineRebuildV1(
  directory, journalBase, previousName, nextName, digest string,
 ) bool {
  if previousName == "" || nextName == "" || previousName == nextName ||
   !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(digest) {
   return false
  }
  suffix := ".recovery." + digest + ".json"
  if !strings.HasSuffix(journalBase, suffix) {
   return false
  }
  lockName := strings.TrimSuffix(journalBase, suffix)
  if lockName == "" || filepath.Base(lockName) != lockName {
   return false
  }
  previousPath := filepath.Join(directory, previousName)
  if _, err := os.Lstat(previousPath); !errors.Is(err, os.ErrNotExist) {
   return false
  }
  originalPath := filepath.Join(directory, lockName)
  nextPath := filepath.Join(directory, nextName)
  originalInfo, err := os.Lstat(originalPath)
  if err != nil || !originalInfo.Mode().IsRegular() || originalInfo.Mode().Perm() != 0600 {
   return false
  }
  fd, err := syscall.Open(nextPath, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
  if err != nil {
   return false
  }
  file := os.NewFile(uintptr(fd), nextPath)
  defer file.Close()
  nextInfo, err := file.Stat()
  if err != nil || !nextInfo.Mode().IsRegular() || nextInfo.Mode().Perm() != 0600 ||
   !os.SameFile(originalInfo, nextInfo) {
   return false
  }
  stat, ok := nextInfo.Sys().(*syscall.Stat_t)
  if !ok || stat.Nlink != 2 || stat.Uid != uint32(os.Geteuid()) {
   return false
  }
  raw, err := io.ReadAll(io.LimitReader(file, 4097))
  if err != nil || len(raw) > 4096 || resourceRecoveryTaskConsumerWALLockMetadataDigestV1(raw) != digest {
   return false
  }
  currentOriginal, err := os.Lstat(originalPath)
  if err != nil || !os.SameFile(originalInfo, currentOriginal) {
   return false
  }
  currentNext, err := os.Lstat(nextPath)
  return err == nil && os.SameFile(nextInfo, currentNext)
 }

func readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path string) (resourceRecoveryTaskConsumerWALLockRecoveryJournalV1, bool, error) {
	var journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return journal, false, nil
	}
	if err != nil {
		return journal, false, fmt.Errorf("stat WAL recovery journal: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return journal, false, fmt.Errorf("WAL recovery journal must be a regular 0600 file")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return journal, false, fmt.Errorf("open WAL recovery journal without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return journal, false, fmt.Errorf("stat opened WAL recovery journal: %w", err)
	}
	if !os.SameFile(info, opened) {
		return journal, false, fmt.Errorf("WAL recovery journal changed while opening")
	}
	if stat, ok := opened.Sys().(*syscall.Stat_t); !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return journal, false, fmt.Errorf("WAL recovery journal ownership or link count is invalid")
	}
	data, err := io.ReadAll(io.LimitReader(file, 16*1024+1))
	if err != nil {
		return journal, false, fmt.Errorf("read WAL recovery journal: %w", err)
	}
	if len(data) > 16*1024 {
		return journal, false, fmt.Errorf("WAL recovery journal exceeds 16 KiB")
	}
	if err := rejectDuplicateWALRecoveryJournalJSONKeysV1(data); err != nil {
		return journal, false, fmt.Errorf("validate WAL recovery journal JSON keys: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return journal, false, fmt.Errorf("decode WAL recovery journal: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return journal, false, fmt.Errorf("WAL recovery journal contains trailing JSON")
	}
	if !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(journal.MetadataSHA256) || journal.PID <= 0 || journal.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(journal.RecordedBootID) {
		return journal, false, fmt.Errorf("WAL recovery journal identity is invalid")
	}
	if journal.Version == resourceRecoveryTaskConsumerWALLockRecoveryJournalLegacyVersionV1 {
		if journal.OperationID != "" || !journal.CreatedAt.IsZero() || !journal.UpdatedAt.IsZero() || !journal.PreparedAt.IsZero() ||
			!journal.QuarantinedAt.IsZero() || !journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() || journal.TimestampsEstimated {
			return journal, false, fmt.Errorf("legacy WAL recovery journal contains partial version 2 fields")
		}
		switch journal.Phase {
		case "prepared":
		case "quarantined", "original-removed", "complete":
			if journal.QuarantineName == "" || filepath.Base(journal.QuarantineName) != journal.QuarantineName {
				return journal, false, fmt.Errorf("legacy WAL recovery journal quarantine name is invalid")
			}
		default:
			return journal, false, fmt.Errorf("legacy WAL recovery journal phase %q is invalid", journal.Phase)
		}
		return journal, true, nil
	}
	if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || !validResourceRecoveryTaskConsumerWALLockRecoveryOperationIDV1(journal.OperationID) || journal.CreatedAt.IsZero() || journal.PreparedAt.IsZero() || journal.UpdatedAt.Before(journal.CreatedAt) {
		return journal, false, fmt.Errorf("WAL recovery journal identity is invalid")
	}
	if journal.QuarantineName != "" && filepath.Base(journal.QuarantineName) != journal.QuarantineName {
		return journal, false, fmt.Errorf("WAL recovery journal quarantine name is invalid")
	}
	switch journal.Phase {
	case "prepared":
		if !journal.QuarantinedAt.IsZero() || !journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return journal, false, fmt.Errorf("prepared WAL recovery journal contains later phase timestamps")
		}
	case "quarantined":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || !journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return journal, false, fmt.Errorf("quarantined WAL recovery journal timestamps are inconsistent")
		}
	case "original-removed":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || journal.OriginalRemovedAt.IsZero() || !journal.CompletedAt.IsZero() {
			return journal, false, fmt.Errorf("original-removed WAL recovery journal timestamps are inconsistent")
		}
	case "complete":
		if journal.QuarantineName == "" || journal.QuarantinedAt.IsZero() || journal.OriginalRemovedAt.IsZero() || journal.CompletedAt.IsZero() {
			return journal, false, fmt.Errorf("completed WAL recovery journal timestamps are incomplete")
		}
	default:
		return journal, false, fmt.Errorf("WAL recovery journal phase %q is invalid", journal.Phase)
	}
	if journal.PreparedAt.Before(journal.CreatedAt) || journal.UpdatedAt.Before(journal.PreparedAt) ||
		(!journal.QuarantinedAt.IsZero() && journal.QuarantinedAt.Before(journal.PreparedAt)) ||
		(!journal.OriginalRemovedAt.IsZero() && journal.OriginalRemovedAt.Before(journal.QuarantinedAt)) ||
		(!journal.CompletedAt.IsZero() && journal.CompletedAt.Before(journal.OriginalRemovedAt)) ||
		journal.UpdatedAt.Before(journal.QuarantinedAt) ||
		journal.UpdatedAt.Before(journal.OriginalRemovedAt) ||
		journal.UpdatedAt.Before(journal.CompletedAt) {
		return journal, false, fmt.Errorf("WAL recovery journal phase timestamps are out of order")
	}
	return journal, true, nil
}

// ResourceRecoveryTaskConsumerWALLockRecoveryJournalReportV1 is a read-only
// view of the durable recovery journal associated with one lock fingerprint.
type ResourceRecoveryTaskConsumerWALLockRecoveryJournalReportV1 struct {
	OperationID         string
	MetadataSHA256      string
	PID                 int
	RecordedStartTicks  uint64
	RecordedBootID      string
	Phase               string
	QuarantineName      string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	PreparedAt          time.Time
	QuarantinedAt       time.Time
	OriginalRemovedAt   time.Time
	CompletedAt         time.Time
	TimestampsEstimated bool
}

// InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1 reads the
// journal for a previously inspected lock fingerprint without modifying it.
func InspectFileResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(lockPath, metadataSHA256 string) (ResourceRecoveryTaskConsumerWALLockRecoveryJournalReportV1, bool, error) {
	var report ResourceRecoveryTaskConsumerWALLockRecoveryJournalReportV1
	if lockPath == "" {
		return report, false, fmt.Errorf("WAL lock path must not be empty")
	}
	if !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(metadataSHA256) {
		return report, false, fmt.Errorf("invalid WAL lock metadata SHA-256 fingerprint")
	}
	absolute, err := filepath.Abs(lockPath)
	if err != nil {
		return report, false, fmt.Errorf("resolve WAL lock path: %w", err)
	}
	journal, found, err := readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(absolute, metadataSHA256))
	if err != nil || !found {
		return report, found, err
	}
	if journal.MetadataSHA256 != metadataSHA256 {
		return report, false, fmt.Errorf("WAL recovery journal metadata fingerprint does not match its lookup key")
	}
	report = ResourceRecoveryTaskConsumerWALLockRecoveryJournalReportV1{
		OperationID:         journal.OperationID,
		MetadataSHA256:      journal.MetadataSHA256,
		PID:                 journal.PID,
		RecordedStartTicks:  journal.RecordedStartTicks,
		RecordedBootID:      journal.RecordedBootID,
		Phase:               journal.Phase,
		QuarantineName:      journal.QuarantineName,
		CreatedAt:           journal.CreatedAt,
		UpdatedAt:           journal.UpdatedAt,
		PreparedAt:          journal.PreparedAt,
		QuarantinedAt:       journal.QuarantinedAt,
		OriginalRemovedAt:   journal.OriginalRemovedAt,
		CompletedAt:         journal.CompletedAt,
		TimestampsEstimated: journal.TimestampsEstimated,
	}
	return report, true, nil
}

func resourceRecoveryTaskConsumerWALLockRecoveryJournalPhaseRankV1(phase string) int {
	switch phase {
	case "prepared":
		return 1
	case "quarantined":
		return 2
	case "original-removed":
		return 3
	case "complete":
		return 4
	default:
		return 0
	}
}
