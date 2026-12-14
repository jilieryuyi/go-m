package runtime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryRecoveryPreservesSemanticTailCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "semantic-tail.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	// A sequence discontinuity is only detectable relative to a retained
	// prefix, so the valid record must be committed ahead of the corruption.
	record.Sequence += 7
	invalidComplete, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	contents := append(append([]byte(nil), encoded...), '\n')
	contents = append(contents, invalidComplete...)
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err == nil {
		t.Fatal("expected semantically invalid complete record to fail recovery")
	}
	if repaired {
		t.Fatal("semantic corruption must not be reported as repaired")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, contents) {
		t.Fatal("recovery discarded a syntactically valid but semantically invalid record")
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRecoveryIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idempotent-recovery.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	original := append(append([]byte(nil), encoded...), '\n')
	original = append(original, []byte("{\"unfinished\":")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if !repaired {
		t.Fatal("first recovery should repair incomplete tail")
	}
	repaired, err = repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if repaired {
		t.Fatal("second recovery should be a no-op")
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("idempotent recovery history=%+v, want original record", history)
	}
}
