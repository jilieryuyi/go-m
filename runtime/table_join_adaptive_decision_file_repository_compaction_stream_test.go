package runtime

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceJoinAdaptiveDecisionFileWriterFailurePreservesOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "decisions.jsonl")
	original := []byte("committed-journal\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected streaming encoder failure")
	replaced, err := replaceJoinAdaptiveDecisionFileWithWriter(path, func(writer io.Writer) error {
		if _, writeErr := writer.Write([]byte("partial-replacement")); writeErr != nil {
			return writeErr
		}
		return injected
	}, joinAdaptiveDecisionCompactionHooks{})
	if !errors.Is(err, injected) {
		t.Fatalf("replacement error=%v, want injected writer error", err)
	}
	if replaced {
		t.Fatal("streaming writer failure reported a replacement")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("original journal changed: %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "decisions.jsonl" {
		t.Fatalf("temporary replacement leaked: %+v", entries)
	}
}
