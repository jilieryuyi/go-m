package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func makeJoinAdaptiveDecisionSymlink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
}

func TestNewFileJoinAdaptiveDecisionRepositoryRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.jsonl")
	link := filepath.Join(dir, "journal.jsonl")
	encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(target, append(append([]byte(nil), encoded...), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	makeJoinAdaptiveDecisionSymlink(t, link, target)

	if _, err := NewFileJoinAdaptiveDecisionRepository(link); err == nil {
		t.Fatal("expected repository open to reject symlinked journal")
	}
}

func TestFileJoinAdaptiveDecisionRepositoryAppendRejectsJournalReplacedBySymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	target := filepath.Join(dir, "target.jsonl")
	repository, err := NewFileJoinAdaptiveDecisionRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(target, append(append([]byte(nil), encoded...), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	if err := repository.Append(record); err == nil {
		t.Fatal("expected append to reject journal path replaced by symlink")
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(append(append([]byte(nil), encoded...), '\n')) {
		t.Fatal("append through replaced symlink modified target journal")
	}
}
