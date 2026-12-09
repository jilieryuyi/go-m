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
