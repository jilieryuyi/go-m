package runtime

import (
	"errors"
	"testing"
	"time"
)

type failingJoinAdaptiveDecisionRepository struct { err error }
func (repository failingJoinAdaptiveDecisionRepository) Append(JoinAdaptiveDecisionRecord) error { return repository.err }
func (repository failingJoinAdaptiveDecisionRepository) Snapshot(string) ([]JoinAdaptiveDecisionRecord,error) { return nil,repository.err }

func TestJoinAdaptiveDecisionObserveAndPersistSurvivesJournalRecreation(t *testing.T) {
	now:=time.Date(2026,12,10,13,0,0,0,time.UTC)
	store:=&JoinAdaptiveDecisionStore{}
	policy:=JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2}
	journal:=&JoinAdaptiveDecisionJournal{}
	for i:=0;i<2;i++ {
		base:=outcomeTestReport("base","base-"+string(rune('a'+i)),[]int{0,1,2},[]uint64{100,0})
		candidate:=outcomeTestReport("candidate","candidate-"+string(rune('a'+i)),[]int{2,0,1},[]uint64{80,0})
		record,err:=journal.ObserveAndPersist(base,candidate,now.Add(time.Duration(i)*time.Minute),policy,store)
		if err!=nil { t.Fatal(err) }
		if record.Switched!=(i==1) { t.Fatalf("unexpected switch at observation %d: %+v",i,record) }
	}
	baseForKey:=outcomeTestReport("base","fingerprint",[]int{0,1,2},[]uint64{1,0})
	workloadID,err:=joinExecutionWorkloadFingerprint(baseForKey)
	if err!=nil { t.Fatal(err) }
	persisted,err:=store.Snapshot(workloadID)
	if err!=nil || len(persisted)!=2 { t.Fatalf("persisted history length = %d, err=%v",len(persisted),err) }

	restarted:=&JoinAdaptiveDecisionJournal{}
	if err:=restarted.RestoreFromRepository(store,workloadID);err!=nil { t.Fatal(err) }
	if incumbent,ok,err:=restarted.Incumbent(workloadID);err!=nil || !ok || incumbent!="candidate" {
		t.Fatalf("restored incumbent = %q, %v, %v",incumbent,ok,err)
	}
	base:=outcomeTestReport("candidate","base-after-restart",[]int{0,1,2},[]uint64{80,0})
	next:=outcomeTestReport("candidate-next","candidate-after-restart",[]int{2,0,1},[]uint64{60,0})
	restartPolicy:=policy
	restartPolicy.MinConsecutiveWins=1
	record,err:=restarted.ObserveAndPersist(base,next,now.Add(3*time.Minute),restartPolicy,store)
	if err!=nil { t.Fatal(err) }
	if record.Sequence!=3 || !record.Switched { t.Fatalf("restored journal did not continue sequence: %+v",record) }
}

func TestJoinAdaptiveDecisionStoreAppendIsIdempotentAndRejectsConflicts(t *testing.T) {
	now:=time.Date(2026,12,10,14,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","base-exec",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-exec",[]int{2,0,1},[]uint64{80,0})
	record,err:=journal.Observe(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2})
	if err!=nil { t.Fatal(err) }
	store:=&JoinAdaptiveDecisionStore{}
	if err:=store.Append(record);err!=nil { t.Fatal(err) }
	if err:=store.Append(record);err!=nil { t.Fatalf("identical retry: %v",err) }
	conflict:=record
	conflict.Reason="different record at same sequence"
	if err:=store.Append(conflict);err==nil { t.Fatal("expected conflicting sequence to fail") }
	duplicate:=record
	duplicate.Sequence=2
	duplicate.ObservedAt=now.Add(time.Minute)
	if err:=store.Append(duplicate);err==nil { t.Fatal("expected duplicate execution evidence to fail") }
}

func TestJoinAdaptiveDecisionObserveAndPersistDoesNotAdvanceOnRepositoryFailure(t *testing.T) {
	now:=time.Date(2026,12,10,15,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","base-exec",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-exec",[]int{2,0,1},[]uint64{80,0})
	failure:=errors.New("disk unavailable")
	if _,err:=journal.ObserveAndPersist(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2},failingJoinAdaptiveDecisionRepository{err:failure});err==nil {
		t.Fatal("expected repository failure")
	}
	store:=&JoinAdaptiveDecisionStore{}
	record,err:=journal.ObserveAndPersist(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2},store)
	if err!=nil { t.Fatal(err) }
	if record.Sequence!=1 || record.ConsecutiveWins!=1 { t.Fatalf("failed persistence advanced journal state: %+v",record) }
}

func TestJoinAdaptiveDecisionRestoreRejectsBrokenHistory(t *testing.T) {
	now:=time.Date(2026,12,10,16,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","base-exec",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-exec",[]int{2,0,1},[]uint64{80,0})
	record,err:=journal.Observe(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2})
	if err!=nil { t.Fatal(err) }
	broken:=record
	broken.Sequence=2
	broken.IncumbentPlanID="wrong-incumbent"
	if err:=(&JoinAdaptiveDecisionJournal{}).Restore(record.WorkloadID,[]JoinAdaptiveDecisionRecord{record,broken});err==nil {
		t.Fatal("expected broken sequence and lineage to fail")
	}
}


func TestJoinAdaptiveDecisionRestoreSupportsBoundedHistoryAndEmptyRepository(t *testing.T) {
	now:=time.Date(2026,12,10,17,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	policy:=JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:100,MaxHistory:2}
	var workloadID string
	for i:=0;i<4;i++ {
		base:=outcomeTestReport("base","base-"+string(rune('a'+i)),[]int{0,1,2},[]uint64{100,0})
		candidate:=outcomeTestReport("candidate","candidate-"+string(rune('a'+i)),[]int{2,0,1},[]uint64{80,0})
		record,err:=journal.Observe(base,candidate,now.Add(time.Duration(i)*time.Minute),policy)
		if err!=nil { t.Fatal(err) }
		workloadID=record.WorkloadID
	}
	history,err:=journal.Snapshot(workloadID)
	if err!=nil || len(history)!=2 || history[0].Sequence!=3 { t.Fatalf("bounded history = %+v, %v",history,err) }
	restored:=&JoinAdaptiveDecisionJournal{}
	if err:=restored.Restore(workloadID,history);err!=nil { t.Fatal(err) }
	base:=outcomeTestReport("base","base-next",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-next",[]int{2,0,1},[]uint64{80,0})
	next,err:=restored.Observe(base,candidate,now.Add(5*time.Minute),policy)
	if err!=nil { t.Fatal(err) }
	if next.Sequence!=5 || next.ConsecutiveWins!=5 { t.Fatalf("restored bounded journal lost sequence/streak: %+v",next) }

	empty:=&JoinAdaptiveDecisionJournal{}
	if err:=empty.RestoreFromRepository(&JoinAdaptiveDecisionStore{},workloadID);err!=nil { t.Fatal(err) }
	firstBase:=outcomeTestReport("first","first-base",[]int{0,1,2},[]uint64{10,0})
	firstCandidate:=outcomeTestReport("second","first-candidate",[]int{2,0,1},[]uint64{5,0})
	first,err:=empty.Observe(firstBase,firstCandidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:1})
	if err!=nil || first.Sequence!=1 { t.Fatalf("empty restore should allow fresh journal: %+v, %v",first,err) }
}

func TestJoinAdaptiveDecisionStoreRejectsIncumbentLineageBreak(t *testing.T) {
	now:=time.Date(2026,12,10,18,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","base-1",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","candidate-1",[]int{2,0,1},[]uint64{80,0})
	record,err:=journal.Observe(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2})
	if err!=nil { t.Fatal(err) }
	store:=&JoinAdaptiveDecisionStore{}
	if err:=store.Append(record);err!=nil { t.Fatal(err) }
	wrongBase:=outcomeTestReport("wrong-base","wrong-base-exec",[]int{0,1,2},[]uint64{100,0})
	nextCandidate:=outcomeTestReport("next-candidate","next-candidate-exec",[]int{2,0,1},[]uint64{70,0})
	wrong,err:=(&JoinAdaptiveDecisionJournal{}).Observe(wrongBase,nextCandidate,now.Add(time.Minute),JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2})
	if err!=nil { t.Fatal(err) }
	wrong.Sequence=2
	wrong.WorkloadID=record.WorkloadID
	if err:=store.Append(wrong);err==nil { t.Fatal("expected incumbent lineage break to be rejected") }
}
