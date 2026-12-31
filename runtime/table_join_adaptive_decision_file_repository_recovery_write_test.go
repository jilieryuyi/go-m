package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRecoveryRollsBackFailedTerminatorWrite(t *testing.T) {
	for _, rollbackFails := range []bool{false, true} {
		name := "rollback-succeeds"
		if rollbackFails {
			name = "rollback-fails"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "terminator-write-failure.jsonl")
			encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
			if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			writeFailure := errors.New("injected terminator write failure")
			rollbackFailure := errors.New("injected terminator rollback failure")
			repository := &FileJoinAdaptiveDecisionRepository{
				path: path,
				acquireGate: func(string) (func() error, error) {
					return func() error { return nil }, nil
				},
				recoveryWrite: func(file *os.File, data []byte) (int, error) {
					if len(data) != 1 || data[0] != '\n' {
						t.Fatalf("unexpected recovery write payload %q", data)
					}
					if _, err := file.Seek(0, 2); err != nil {
						t.Fatal(err)
					}
					if _, err := file.Write([]byte{'\n'}); err != nil {
						t.Fatal(err)
					}
					return 1, writeFailure
				},
			}
			if rollbackFails {
				repository.recoveryTruncate = func(*os.File, int64) error {
					return rollbackFailure
				}
			}

			repaired, err := repository.RecoverInterruptedAppend()
			if !errors.Is(err, writeFailure) {
				t.Fatalf("recovery error=%v, want terminator write failure", err)
			}
			if rollbackFails {
				if !errors.Is(err, rollbackFailure) {
					t.Fatalf("recovery error=%v, want rollback failure", err)
				}
				if !repaired {
					t.Fatal("failed rollback must report that journal may remain mutated")
				}
				got, readErr := os.ReadFile(path)
				if readErr != nil {
					t.Fatal(readErr)
				}
				want := append(append([]byte(nil), encoded...), '\n')
				if string(got) != string(want) {
					t.Fatalf("journal after failed rollback=%q, want visible partial mutation %q", got, want)
				}
				return
			}

			if repaired {
				t.Fatal("successful rollback must report no remaining structural repair")
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != string(encoded) {
				t.Fatalf("journal after successful rollback=%q, want original unterminated bytes", got)
			}
			if _, err := NewFileJoinAdaptiveDecisionRepository(path); err == nil {
				t.Fatal("normal open must continue rejecting the unterminated record after rollback")
			}
		})
	}
}

func TestFileJoinAdaptiveDecisionRecoveryRollsBackZeroByteShortWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminator-zero-short-write.jsonl")
	encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	repository := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(string) (func() error, error) {
			return func() error { return nil }, nil
		},
		recoveryWrite: func(*os.File, []byte) (int, error) {
			return 0, nil
		},
	}
	repaired, err := repository.RecoverInterruptedAppend()
	if err == nil {
		t.Fatal("expected zero-byte short write to fail")
	}
	if repaired {
		t.Fatal("zero-byte write followed by successful rollback must not report a remaining mutation")
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != string(encoded) {
		t.Fatalf("journal after zero-byte short write=%q, want original bytes", got)
	}
}


func TestFileJoinAdaptiveDecisionRecoveryReportsDiscardTailTruncateFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "discard-tail-truncate-failure.jsonl")
	encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
	original := append(append([]byte(nil), encoded...), '\n')
	original = append(original, []byte("{\"unfinished\":")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("injected recovery truncate failure")
	repository := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(string) (func() error, error) {
			return func() error { return nil }, nil
		},
		recoveryTruncate: func(*os.File, int64) error { return failure },
	}
	repaired, err := repository.RecoverInterruptedAppend()
	if repaired || !errors.Is(err, failure) {
		t.Fatalf("recovery=(%v, %v), want no mutation and truncate failure", repaired, err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != string(original) {
		t.Fatalf("journal after failed truncate=%q, want unchanged original %q", got, original)
	}
}


func TestFileJoinAdaptiveDecisionRecoveryRetriesDurabilityBarriersIdempotently(t *testing.T) {
	for _, failStage := range []string{"file-sync", "directory-sync"} {
		t.Run(failStage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recovery-durability-retry.jsonl")
			encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
			committed := append(append([]byte(nil), encoded...), '\n')
			if err := os.WriteFile(path, committed, 0600); err != nil {
				t.Fatal(err)
			}

			fileSyncCalls := 0
			dirSyncCalls := 0
			repository := &FileJoinAdaptiveDecisionRepository{
				path: path,
				acquireGate: func(string) (func() error, error) {
					return func() error { return nil }, nil
				},
				recoverySyncFile: func(*os.File) error {
					fileSyncCalls++
					if failStage == "file-sync" && fileSyncCalls == 1 {
						return errors.New("injected first file sync failure")
					}
					return nil
				},
				recoverySyncDir: func(string) error {
					dirSyncCalls++
					if failStage == "directory-sync" && dirSyncCalls == 1 {
						return errors.New("injected first directory sync failure")
					}
					return nil
				},
			}

			repaired, err := repository.RecoverInterruptedAppend()
			if repaired {
				t.Fatal("already-terminated journal must not be structurally repaired")
			}
			if err == nil {
				t.Fatal("first durability barrier attempt must fail")
			}
			if fileSyncCalls != 1 {
				t.Fatalf("first attempt file sync calls=%d, want 1", fileSyncCalls)
			}
			if failStage == "file-sync" && dirSyncCalls != 0 {
				t.Fatalf("directory sync called after file sync failure: %d", dirSyncCalls)
			}
			if failStage == "directory-sync" && dirSyncCalls != 1 {
				t.Fatalf("first attempt directory sync calls=%d, want 1", dirSyncCalls)
			}

			repaired, err = repository.RecoverInterruptedAppend()
			if repaired || err != nil {
				t.Fatalf("retry recovery=(%v, %v), want idempotent success", repaired, err)
			}
			if fileSyncCalls != 2 {
				t.Fatalf("file sync calls after retry=%d, want 2", fileSyncCalls)
			}
			wantDirSyncCalls := 1
			if failStage == "directory-sync" {
				wantDirSyncCalls = 2
			}
			if dirSyncCalls != wantDirSyncCalls {
				t.Fatalf("directory sync calls after retry=%d, want %d", dirSyncCalls, wantDirSyncCalls)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(committed) {
				t.Fatalf("journal after retry=%q, want exact committed bytes %q", got, committed)
			}
			history, err := repository.Snapshot(record.WorkloadID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history) != 1 || history[0] != record {
				t.Fatalf("history after retry=%+v, want exactly one original record", history)
			}
		})
	}
}
