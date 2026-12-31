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
	policy:=JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:3}
	base1:=outcomeTestReport("base","base-exec-1",[]int{0,1,2},[]uint64{100,0})
	candidate1:=outcomeTestReport("candidate","candidate-exec-1",[]int{2,0,1},[]uint64{80,0})
	first,err:=journal.Observe(base1,candidate1,now,policy)
	if err!=nil { t.Fatal(err) }
	base2:=outcomeTestReport("base","base-exec-2",[]int{0,1,2},[]uint64{100,0})
	candidate2:=outcomeTestReport("candidate","candidate-exec-2",[]int{2,0,1},[]uint64{80,0})
	second,err:=journal.Observe(base2,candidate2,now.Add(time.Minute),policy)
	if err!=nil { t.Fatal(err) }
	store:=&JoinAdaptiveDecisionStore{}
	if err:=store.Append(first);err!=nil { t.Fatal(err) }
	if err:=store.Append(second);err!=nil { t.Fatal(err) }
	if err:=store.Append(first);err!=nil { t.Fatalf("older identical retry: %v",err) }
	conflict:=first
	conflict.Reason="different record at same sequence"
	if err:=store.Append(conflict);err==nil { t.Fatal("expected conflicting sequence to fail") }
	duplicate:=first
	duplicate.Sequence=3
	duplicate.ObservedAt=now.Add(2*time.Minute)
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
	if _,ok,err:=journal.Incumbent(mustJoinWorkloadID(t,base));err!=nil || ok {
		t.Fatalf("failed persistence initialized journal state: ok=%v err=%v",ok,err)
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


func TestJoinAdaptiveDecisionRestorePreservesCooldownCheckpointInBoundedSuffix(t *testing.T) {
	start:=time.Date(2026,12,10,19,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	policy:=JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:1,Cooldown:time.Hour,MaxHistory:2}
	firstBase:=outcomeTestReport("base","base-1",[]int{0,1,2},[]uint64{100,0})
	firstCandidate:=outcomeTestReport("candidate-a","candidate-a-1",[]int{2,0,1},[]uint64{80,0})
	first,err:=journal.Observe(firstBase,firstCandidate,start,policy)
	if err!=nil || !first.Switched { t.Fatalf("initial promotion: %+v %v",first,err) }
	observeChallenger:=func(baseExec,candidateExec string,at time.Time) JoinAdaptiveDecisionRecord {
		t.Helper()
		base:=outcomeTestReport("candidate-a",baseExec,[]int{0,1,2},[]uint64{80,0})
		candidate:=outcomeTestReport("candidate-b",candidateExec,[]int{2,0,1},[]uint64{60,0})
		record,err:=journal.Observe(base,candidate,at,policy)
		if err!=nil { t.Fatal(err) }
		return record
	}
	observeChallenger("base-2","candidate-b-2",start.Add(10*time.Minute))
	observeChallenger("base-3","candidate-b-3",start.Add(20*time.Minute))
	history,err:=journal.Snapshot(first.WorkloadID)
	if err!=nil || len(history)!=2 || history[0].LastSwitchAt!=start { t.Fatalf("bounded suffix lost cooldown checkpoint: %+v %v",history,err) }

	restored:=&JoinAdaptiveDecisionJournal{}
	if err:=restored.Restore(first.WorkloadID,history);err!=nil { t.Fatal(err) }
	stillCooling:=func(at time.Time,baseExec,candidateExec string) JoinAdaptiveDecisionRecord {
		t.Helper()
		base:=outcomeTestReport("candidate-a",baseExec,[]int{0,1,2},[]uint64{80,0})
		candidate:=outcomeTestReport("candidate-b",candidateExec,[]int{2,0,1},[]uint64{60,0})
		record,err:=restored.Observe(base,candidate,at,policy)
		if err!=nil { t.Fatal(err) }
		return record
	}
	record:=stillCooling(start.Add(30*time.Minute),"base-4","candidate-b-4")
	if record.Switched { t.Fatalf("restore bypassed active cooldown: %+v",record) }
	record=stillCooling(start.Add(61*time.Minute),"base-5","candidate-b-5")
	if !record.Switched { t.Fatalf("restored cooldown did not expire: %+v",record) }
}

func mustJoinWorkloadID(t *testing.T, report JoinExecutionReport) string {
	t.Helper()
	id,err:=joinExecutionWorkloadFingerprint(report)
	if err!=nil { t.Fatal(err) }
	return id
}
