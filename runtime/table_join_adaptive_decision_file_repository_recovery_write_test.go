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
