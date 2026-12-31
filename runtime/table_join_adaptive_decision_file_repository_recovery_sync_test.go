package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryRecoveryReportsMutationOnSyncFailure(t *testing.T) {
	for _, stage := range []string{"file-sync", "directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sync-failure.jsonl")
			encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
			original := append(append([]byte(nil), encoded...), '\n')
			original = append(original, []byte("{\"partial\":")...)
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("injected " + stage + " failure")
			repository := &FileJoinAdaptiveDecisionRepository{
				path: path,
				acquireGate: func(string) (func() error, error) {
					return func() error { return nil }, nil
				},
			}
			if stage == "file-sync" {
				repository.recoverySyncFile = func(*os.File) error { return failure }
			} else {
				repository.recoverySyncDir = func(string) error { return failure }
			}
			repaired, err := repository.RecoverInterruptedAppend()
			if !errors.Is(err, failure) {
				t.Fatalf("recovery error=%v, want %v", err, failure)
			}
			if !repaired {
				t.Fatal("recovery mutated journal but reported repaired=false")
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != string(append(append([]byte(nil), encoded...), '\n')) {
				t.Fatalf("journal after %s failure=%q, want validated prefix", stage, got)
			}
		})
	}
}


func TestFileJoinAdaptiveDecisionRepositoryRetriesFileSyncForTerminatedJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "terminated-sync-retry.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	committed := append(append([]byte(nil), encoded...), '\n')
	if err := os.WriteFile(path, committed, 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("injected already-terminated file sync failure")
	repository := &FileJoinAdaptiveDecisionRepository{
		path: path,
		acquireGate: func(string) (func() error, error) {
			return func() error { return nil }, nil
		},
		recoverySyncFile: func(*os.File) error { return failure },
	}
	repaired, err := repository.RecoverInterruptedAppend()
	if repaired || !errors.Is(err, failure) {
		t.Fatalf("first recovery=(%v, %v), want repaired=false and sync failure", repaired, err)
	}

	fileSyncCalls := 0
	repository.recoverySyncFile = func(file *os.File) error {
		fileSyncCalls++
		return file.Sync()
	}
	repaired, err = repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatalf("retry recovery: %v", err)
	}
	if repaired {
		t.Fatal("retry recovery reported a structural repair")
	}
	if fileSyncCalls != 1 {
		t.Fatalf("retry file sync calls=%d, want 1", fileSyncCalls)
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("history after sync retry=%+v, want committed record", history)
	}
}


func TestFileJoinAdaptiveDecisionRepositoryRetriesSyncAfterTerminatingCompleteTail(t *testing.T) {
	for _, failedStage := range []string{"file-sync", "directory-sync"} {
		t.Run(failedStage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "complete-tail-sync-retry.jsonl")
			encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
			if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("injected " + failedStage + " failure")
			fileSyncCalls, dirSyncCalls := 0, 0
			repository := &FileJoinAdaptiveDecisionRepository{
				path: path,
				acquireGate: func(string) (func() error, error) {
					return func() error { return nil }, nil
				},
				recoverySyncFile: func(file *os.File) error {
					fileSyncCalls++
					if failedStage == "file-sync" && fileSyncCalls == 1 {
						return failure
					}
					return file.Sync()
				},
				recoverySyncDir: func(string) error {
					dirSyncCalls++
					if failedStage == "directory-sync" && dirSyncCalls == 1 {
						return failure
					}
					return nil
				},
			}

			repaired, err := repository.RecoverInterruptedAppend()
			if !repaired || !errors.Is(err, failure) {
				t.Fatalf("first recovery=(%v, %v), want repaired=true and injected failure", repaired, err)
			}
			terminated, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want := append(append([]byte(nil), encoded...), '\n')
			if string(terminated) != string(want) {
				t.Fatalf("journal after first recovery=%q, want completed record %q", terminated, want)
			}

			repaired, err = repository.RecoverInterruptedAppend()
			if err != nil {
				t.Fatalf("retry recovery: %v", err)
			}
			if repaired {
				t.Fatal("retry recovery reported a second structural repair")
			}
			// A failing file Sync aborts before the directory barrier, so the
			// file-sync stage reaches the retry with only one directory Sync.
			wantFileSyncCalls, wantDirSyncCalls := 2, 2
			if failedStage == "file-sync" {
				wantDirSyncCalls = 1
			}
			if fileSyncCalls != wantFileSyncCalls || dirSyncCalls != wantDirSyncCalls {
				t.Fatalf("sync calls after retry: file=%d dir=%d, want file=%d dir=%d", fileSyncCalls, dirSyncCalls, wantFileSyncCalls, wantDirSyncCalls)
			}
			history, err := repository.Snapshot(record.WorkloadID)
			if err != nil {
				t.Fatal(err)
			}
			if len(history) != 1 || history[0] != record {
				t.Fatalf("history after retry=%+v, want the completed record", history)
			}
		})
	}
}
