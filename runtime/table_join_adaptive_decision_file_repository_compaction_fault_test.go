package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceJoinAdaptiveDecisionFilePreRenameFailuresPreserveOriginal(t *testing.T) {
	for _, stage := range []string{"temp-sync", "rename"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "decisions.jsonl")
			original := []byte("old-journal\n")
			if err := os.WriteFile(path, original, 0600); err != nil { t.Fatal(err) }
			hooks := joinAdaptiveDecisionCompactionHooks{}
			failure := errors.New("injected " + stage + " failure")
			if stage == "temp-sync" { hooks.beforeTempSync = func() error { return failure } }
			if stage == "rename" { hooks.beforeRename = func() error { return failure } }
			replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), hooks)
			if err == nil { t.Fatal("expected injected failure") }
			if replaced { t.Fatal("reported replacement before rename") }
			got, readErr := os.ReadFile(path)
			if readErr != nil { t.Fatal(readErr) }
			if string(got) != string(original) { t.Fatalf("original journal changed: %q", got) }
			entries, readErr := os.ReadDir(dir)
			if readErr != nil { t.Fatal(readErr) }
			if len(entries) != 1 || entries[0].Name() != "decisions.jsonl" {
				t.Fatalf("temporary file leaked after failure: %+v", entries)
			}
		})
	}
}

func TestReplaceJoinAdaptiveDecisionFilePostRenameFailureReportsReplacement(t *testing.T) {
	for _, stage := range []string{"after-rename", "directory-sync"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "decisions.jsonl")
			if err := os.WriteFile(path, []byte("old-journal\n"), 0600); err != nil { t.Fatal(err) }
			failure := errors.New("injected " + stage + " failure")
			hooks := joinAdaptiveDecisionCompactionHooks{}
			if stage == "after-rename" { hooks.afterRename = func() error { return failure } }
			if stage == "directory-sync" { hooks.beforeDirectorySync = func() error { return failure } }
			replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), hooks)
			if err == nil { t.Fatal("expected injected post-rename failure") }
			if !replaced { t.Fatal("replacement state was not reported") }
			got, readErr := os.ReadFile(path)
			if readErr != nil { t.Fatal(readErr) }
			if string(got) != "new-journal\n" { t.Fatalf("visible journal=%q, want replacement", got) }
		})
	}
}

func TestReplaceJoinAdaptiveDecisionFileSuccessfulReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "decisions.jsonl")
	if err := os.WriteFile(path, []byte("old-journal\n"), 0600); err != nil { t.Fatal(err) }
	replaced, err := replaceJoinAdaptiveDecisionFile(path, []byte("new-journal\n"), joinAdaptiveDecisionCompactionHooks{})
	if err != nil { t.Fatal(err) }
	if !replaced { t.Fatal("successful rename did not report replacement") }
	got, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(got) != "new-journal\n" { t.Fatalf("journal=%q", got) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("permissions=%o, want 0600", info.Mode().Perm()) }
}
