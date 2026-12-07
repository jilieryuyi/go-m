//go:build linux

package runtime

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 = 1

type resourceRecoveryTaskConsumerWALLockRecoveryJournalV1 struct {
	Version int `json:"version"`
	MetadataSHA256 string `json:"metadata_sha256"`
	PID int `json:"pid"`
	RecordedStartTicks uint64 `json:"recorded_start_ticks"`
	RecordedBootID string `json:"recorded_boot_id"`
	Phase string `json:"phase"`
	QuarantineName string `json:"quarantine_name,omitempty"`
}

func validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(digest string) bool {
	if len(digest) != 64 { return false }
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == 32
}

func resourceRecoveryTaskConsumerWALLockRecoveryJournalPathV1(lockPath, digest string) string {
	return lockPath + ".recovery." + digest + ".json"
}

func writeResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path string, journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1) error {
	if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(journal.MetadataSHA256) || journal.PID <= 0 || journal.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(journal.RecordedBootID) {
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
	data, err := json.Marshal(journal)
	if err != nil { return fmt.Errorf("encode WAL recovery journal: %w", err) }
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".wal-recovery-journal-*.tmp")
	if err != nil { return fmt.Errorf("create WAL recovery journal temp file: %w", err) }
	tempPath := temp.Name()
	installed := false
	defer func() { if !installed { _ = os.Remove(tempPath) } }()
	if err := temp.Chmod(0600); err != nil { _ = temp.Close(); return fmt.Errorf("secure WAL recovery journal: %w", err) }
	n, err := temp.Write(data)
	if err != nil { _ = temp.Close(); return fmt.Errorf("write WAL recovery journal: %w", err) }
	if n != len(data) { _ = temp.Close(); return fmt.Errorf("write WAL recovery journal: %w", io.ErrShortWrite) }
	if err := temp.Sync(); err != nil { _ = temp.Close(); return fmt.Errorf("sync WAL recovery journal: %w", err) }
	if err := temp.Close(); err != nil { return fmt.Errorf("close WAL recovery journal: %w", err) }
	if err := os.Rename(tempPath, path); err != nil { return fmt.Errorf("install WAL recovery journal: %w", err) }
	installed = true
	if err := syncResourceRecoveryTaskConsumerWALDirectoryV1(dir); err != nil {
		return fmt.Errorf("WAL recovery journal installed but directory durability is uncertain: %w", err)
	}
	return nil
}

func readResourceRecoveryTaskConsumerWALLockRecoveryJournalV1(path string) (resourceRecoveryTaskConsumerWALLockRecoveryJournalV1, bool, error) {
	var journal resourceRecoveryTaskConsumerWALLockRecoveryJournalV1
	info, err := os.Lstat(path)
	if os.IsNotExist(err) { return journal, false, nil }
	if err != nil { return journal, false, fmt.Errorf("stat WAL recovery journal: %w", err) }
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return journal, false, fmt.Errorf("WAL recovery journal must be a regular 0600 file")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil { return journal, false, fmt.Errorf("open WAL recovery journal without following symlinks: %w", err) }
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	opened, err := file.Stat()
	if err != nil { return journal, false, fmt.Errorf("stat opened WAL recovery journal: %w", err) }
	if !os.SameFile(info, opened) { return journal, false, fmt.Errorf("WAL recovery journal changed while opening") }
	if stat, ok := opened.Sys().(*syscall.Stat_t); !ok || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return journal, false, fmt.Errorf("WAL recovery journal ownership or link count is invalid")
	}
	data, err := io.ReadAll(io.LimitReader(file, 16*1024+1))
	if err != nil { return journal, false, fmt.Errorf("read WAL recovery journal: %w", err) }
	if len(data) > 16*1024 { return journal, false, fmt.Errorf("WAL recovery journal exceeds 16 KiB") }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil { return journal, false, fmt.Errorf("decode WAL recovery journal: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return journal, false, fmt.Errorf("WAL recovery journal contains trailing JSON") }
	if journal.Version != resourceRecoveryTaskConsumerWALLockRecoveryJournalVersionV1 || !validResourceRecoveryTaskConsumerWALLockMetadataDigestV1(journal.MetadataSHA256) || journal.PID <= 0 || journal.RecordedStartTicks == 0 || !validResourceRecoveryTaskConsumerWALBootIDV1(journal.RecordedBootID) {
		return journal, false, fmt.Errorf("WAL recovery journal identity is invalid")
	}
	if journal.QuarantineName != "" && filepath.Base(journal.QuarantineName) != journal.QuarantineName {
		return journal, false, fmt.Errorf("WAL recovery journal quarantine name is invalid")
	}
	switch journal.Phase {
	case "prepared":
	case "quarantined", "original-removed", "complete":
		if journal.QuarantineName == "" { return journal, false, fmt.Errorf("WAL recovery journal quarantine name is required") }
	default:
		return journal, false, fmt.Errorf("WAL recovery journal phase %q is invalid", journal.Phase)
	}
	return journal, true, nil
}
