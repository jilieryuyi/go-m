package runtime

import (
	"os"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileJoinAdaptiveDecisionRepositoryPersistsAndRestores(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"adaptive-decisions.jsonl")
	repository,err:=NewFileJoinAdaptiveDecisionRepository(path)
	if err!=nil { t.Fatal(err) }
	now:=time.Date(2026,12,10,20,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	policy:=JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2}
	base:=outcomeTestReport("base","base-1",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-1",[]int{2,0,1},[]uint64{80,0})
	first,err:=journal.ObserveAndPersist(base,candidate,now,policy,repository)
	if err!=nil { t.Fatal(err) }
	if err:=repository.Append(first);err!=nil { t.Fatalf("idempotent file append: %v",err) }
	contents,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	if strings.Count(string(contents),"\n")!=1 { t.Fatalf("duplicate append produced multiple records: %q",contents) }

	reopened,err:=NewFileJoinAdaptiveDecisionRepository(path)
	if err!=nil { t.Fatal(err) }
	workloadID,err:=joinExecutionWorkloadFingerprint(base)
	if err!=nil { t.Fatal(err) }
	restored:=&JoinAdaptiveDecisionJournal{}
	if err:=restored.RestoreFromRepository(reopened,workloadID);err!=nil { t.Fatal(err) }
	nextBase:=outcomeTestReport("base","base-2",[]int{0,1,2},[]uint64{100,0})
	nextCandidate:=outcomeTestReport("candidate","candidate-2",[]int{2,0,1},[]uint64{80,0})
	second,err:=restored.ObserveAndPersist(nextBase,nextCandidate,now.Add(time.Minute),policy,reopened)
	if err!=nil { t.Fatal(err) }
	if second.Sequence!=2 || !second.Switched { t.Fatalf("reopened file journal did not continue: %+v",second) }

	finalRepository,err:=NewFileJoinAdaptiveDecisionRepository(path)
	if err!=nil { t.Fatal(err) }
	history,err:=finalRepository.Snapshot(workloadID)
	if err!=nil || len(history)!=2 || !history[1].Switched {
		t.Fatalf("reopened persisted history = %+v, err=%v",history,err)
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsCorruptHistory(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"corrupt.jsonl")
	if err:=os.WriteFile(path,[]byte("{\"incomplete\":"),0600);err!=nil { t.Fatal(err) }
	if _,err:=NewFileJoinAdaptiveDecisionRepository(path);err==nil {
		t.Fatal("expected corrupt decision history to fail closed")
	}
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsConflictingSequenceWithoutAppending(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"conflict.jsonl")
	repository,err:=NewFileJoinAdaptiveDecisionRepository(path)
	if err!=nil { t.Fatal(err) }
	now:=time.Date(2026,12,10,21,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","base-exec",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-exec",[]int{2,0,1},[]uint64{80,0})
	record,err:=journal.Observe(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2})
	if err!=nil { t.Fatal(err) }
	if err:=repository.Append(record);err!=nil { t.Fatal(err) }
	before,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	conflict:=record
	conflict.Reason="conflicting retry"
	if err:=repository.Append(conflict);err==nil { t.Fatal("expected conflicting sequence to fail") }
	after,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	if string(after)!=string(before) { t.Fatal("conflicting record changed the decision file") }
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsNilAndEmptyInputs(t *testing.T) {
	if _,err:=NewFileJoinAdaptiveDecisionRepository("");err==nil { t.Fatal("expected empty path error") }
	var repository *FileJoinAdaptiveDecisionRepository
	if err:=repository.Append(JoinAdaptiveDecisionRecord{});err==nil { t.Fatal("expected nil repository append error") }
	if _,err:=repository.Snapshot("workload");err==nil { t.Fatal("expected nil repository snapshot error") }
}

func TestFileJoinAdaptiveDecisionRepositoryRejectsCorruptionBetweenValidRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt-middle.jsonl")
	now := time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	base := outcomeTestReport("valid-before-corruption", "before-exec", []int{0, 1, 2}, []uint64{100, 0})
	candidate := outcomeTestReport("valid-candidate", "candidate-exec", []int{2, 0, 1}, []uint64{80, 0})
	record, err := journal.Observe(base, candidate, now, JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins: 2})
	if err != nil { t.Fatal(err) }
	encoded, err := json.Marshal(record)
	if err != nil { t.Fatal(err) }
	raw := append(append(append([]byte(nil), encoded...), '\\n'), []byte("{invalid-middle-record}\n")...)
	raw = append(raw, encoded...)
	raw = append(raw, '\\n')
	if err := os.WriteFile(path, raw, 0600); err != nil { t.Fatal(err) }
	if _, err := NewFileJoinAdaptiveDecisionRepository(path); err == nil {
		t.Fatal("expected middle-record corruption to fail closed")
	}
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(after) != string(raw) {
		t.Fatal("opening a corrupt journal unexpectedly modified its contents")
	}
}
