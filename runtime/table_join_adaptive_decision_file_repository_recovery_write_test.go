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
			encoded, record := makeJoinAdaptiveDecisionJournalLine(t)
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
			_ = record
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
	if !errors.Is(err, os.ErrInvalid) && err == nil {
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
