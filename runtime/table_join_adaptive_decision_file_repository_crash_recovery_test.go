package runtime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinAdaptiveDecisionRepositoryRecoversIncompleteTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recover-incomplete.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	original := append(append([]byte(nil), encoded...), '\n')
	original = append(original, []byte("{\"WorkloadID\":")...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileJoinAdaptiveDecisionRepository(path); err == nil {
		t.Fatal("ordinary open must fail closed before explicit recovery")
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if !repaired {
		t.Fatal("expected incomplete tail to be repaired")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, append(append([]byte(nil), encoded...), '\n')) {
		t.Fatalf("recovered bytes=%q, want only original complete record", data)
	}
	history, err := repository.Snapshot(record.WorkloadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0] != record {
		t.Fatalf("recovered history=%+v, want original record", history)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRecoversCompleteRecordMissingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recover-complete-tail.jsonl")
	encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	repaired, err := repository.RecoverInterruptedAppend()
	if err != nil {
		t.Fatal(err)
	}
	if !repaired {
		t.Fatal("expected complete unterminated record to be repaired")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, append(append([]byte(nil), encoded...), '\n')) {
		t.Fatalf("recovered bytes=%q, want complete record plus newline", data)
	}
	var decoded JoinAdaptiveDecisionRecord
	if err := json.Unmarshal(bytes.TrimSpace(data), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != record {
		t.Fatalf("recovered record=%+v, want %+v", decoded, record)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRecoveryDoesNotMutateCorruptPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recover-corrupt-prefix.jsonl")
	encoded, _ := makeJoinAdaptiveDecisionJournalLine(t)
	original := append([]byte("not-json\n"), encoded...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	repository := &FileJoinAdaptiveDecisionRepository{path: path}
	if _, err := repository.RecoverInterruptedAppend(); err == nil {
		t.Fatal("expected corrupt complete prefix to block recovery")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Fatal("recovery mutated journal despite corrupt complete prefix")
	}
}
