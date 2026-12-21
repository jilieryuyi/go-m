package runtime

import (
	"sync"
	"testing"
	"time"
)

func TestJoinAdaptiveDecisionJournalRequiresConsecutiveMeasuredWins(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{
		OutcomePolicy: JoinExecutionOutcomePolicy{MinImprovementPercent: 5},
		MinConsecutiveWins: 3,
		MaxHistory: 8,
	}
	for i := 0; i < 2; i++ {
		baseline := outcomeTestReport("incumbent", "base-"+string(rune('a'+i)), []int{0,1,2}, []uint64{100,0})
		candidate := outcomeTestReport("challenger", "candidate-"+string(rune('a'+i)), []int{2,0,1}, []uint64{80,0})
		record, err := journal.Observe(baseline, candidate, now.Add(time.Duration(i)*time.Minute), policy)
		if err != nil { t.Fatal(err) }
		if record.Accepted || record.Switched || record.ConsecutiveWins != i+1 {
			t.Fatalf("premature plan promotion: %+v", record)
		}
	}
	baseline := outcomeTestReport("incumbent", "base-c", []int{0,1,2}, []uint64{100,0})
	candidate := outcomeTestReport("challenger", "candidate-c", []int{1,2,0}, []uint64{80,0})
	record, err := journal.Observe(baseline, candidate, now.Add(2*time.Minute), policy)
	if err != nil { t.Fatal(err) }
	if !record.Accepted || !record.Switched {
		t.Fatalf("third consecutive win did not promote candidate: %+v", record)
	}
	workloadID := record.WorkloadID
	if incumbent, ok, err := journal.Incumbent(workloadID); err != nil || !ok || incumbent != "challenger" {
		t.Fatalf("incumbent = %q, %v, %v", incumbent, ok, err)
	}
	history, err := journal.Snapshot(workloadID)
	if err != nil { t.Fatal(err) }
	if len(history) != 3 || history[2].Sequence != 3 || !history[2].Switched {
		t.Fatalf("unexpected decision history: %+v", history)
	}
	history[0].CandidatePlanID = "mutated"
	again, _ := journal.Snapshot(workloadID)
	if again[0].CandidatePlanID != "challenger" {
		t.Fatal("journal snapshot aliases internal history")
	}
}

func TestJoinAdaptiveDecisionJournalResetsStreakAndHonorsCooldown(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	seedPolicy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:1}
	seedBase := outcomeTestReport("base","seed-base",[]int{0,1,2},[]uint64{100,0})
	seedCandidate := outcomeTestReport("candidate-a","seed-candidate",[]int{2,0,1},[]uint64{80,0})
	seed,err:=journal.Observe(seedBase,seedCandidate,now,seedPolicy)
	if err!=nil || !seed.Switched { t.Fatalf("failed to establish initial incumbent: %+v, %v",seed,err) }

	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:2,Cooldown:time.Hour}
	observe := func(baseExec, candidateID, candidateExec string, baseWork, candidateWork uint64, at time.Time) JoinAdaptiveDecisionRecord {
		t.Helper()
		baseline := outcomeTestReport("candidate-a",baseExec,[]int{0,1,2},[]uint64{baseWork,0})
		candidate := outcomeTestReport(candidateID,candidateExec,[]int{2,0,1},[]uint64{candidateWork,0})
		record, err := journal.Observe(baseline,candidate,at,policy)
		if err != nil { t.Fatal(err) }
		return record
	}
	first := observe("b1","candidate-b","a1",100,80,now.Add(time.Minute))
	if first.ConsecutiveWins != 1 || first.Switched { t.Fatalf("first observation: %+v",first) }
	neutral := observe("b2","candidate-b","a2",100,100,now.Add(2*time.Minute))
	if neutral.ConsecutiveWins != 0 || neutral.Switched { t.Fatalf("neutral did not reset streak: %+v",neutral) }
	one := observe("b3","candidate-b","a3",100,80,now.Add(3*time.Minute))
	if one.ConsecutiveWins != 1 || one.Switched { t.Fatalf("streak did not restart: %+v",one) }
	two := observe("b4","candidate-b","a4",100,80,now.Add(4*time.Minute))
	if two.Switched || two.ConsecutiveWins != 2 { t.Fatalf("cooldown should prevent switch while preserving evidence: %+v",two) }
	three := observe("b5","candidate-b","a5",100,80,now.Add(61*time.Minute))
	if !three.Switched { t.Fatalf("candidate should switch after cooldown: %+v",three) }
}

func TestJoinAdaptiveDecisionJournalRejectsStaleIncumbentAndDifferentWorkload(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:1}
	base := outcomeTestReport("base","b1",[]int{0,1,2},[]uint64{100,0})
	candidate := outcomeTestReport("candidate","c1",[]int{2,0,1},[]uint64{80,0})
	if _, err := journal.Observe(base,candidate,now,policy); err != nil { t.Fatal(err) }
	stale := outcomeTestReport("base","b2",[]int{0,1,2},[]uint64{100,0})
	other := outcomeTestReport("other","o1",[]int{0,1,2},[]uint64{70,0})
	if _, err := journal.Observe(stale,other,now.Add(time.Minute),policy); err == nil {
		t.Fatal("expected stale incumbent rejection")
	}
	different := outcomeTestReport("candidate","c2",[]int{0,1,3},[]uint64{70,0})
	if _, err := journal.Observe(candidate,different,now.Add(time.Minute),policy); err == nil {
		t.Fatal("expected different workload rejection")
	}
}

func TestJoinAdaptiveDecisionJournalBoundsHistoryAndSupportsConcurrentSnapshots(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:100,MaxHistory:4}
	var workloadID string
	for i:=0;i<6;i++ {
		base := outcomeTestReport("base","b"+string(rune('a'+i)),[]int{0,1,2},[]uint64{100,0})
		candidate := outcomeTestReport("candidate","c"+string(rune('a'+i)),[]int{2,0,1},[]uint64{80,0})
		record,err:=journal.Observe(base,candidate,now.Add(time.Duration(i)*time.Minute),policy)
		if err!=nil { t.Fatal(err) }
		workloadID=record.WorkloadID
	}
	var wg sync.WaitGroup
	for i:=0;i<8;i++ {
		wg.Add(1)
		go func(){defer wg.Done(); for j:=0;j<25;j++ { if _,err:=journal.Snapshot(workloadID);err!=nil { t.Error(err);return } }}()
	}
	wg.Wait()
	history,err:=journal.Snapshot(workloadID)
	if err!=nil { t.Fatal(err) }
	if len(history)!=4 || history[0].Sequence!=3 || history[3].Sequence!=6 {
		t.Fatalf("bounded history = %+v",history)
	}
}


func TestJoinAdaptiveDecisionJournalRejectsDuplicateAndOutOfOrderExecutions(t *testing.T) {
	now := time.Date(2026,12,10,12,0,0,0,time.UTC)
	journal := &JoinAdaptiveDecisionJournal{}
	policy := JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:3}
	base := outcomeTestReport("base","base-1",[]int{0,1,2},[]uint64{100,0})
	candidate := outcomeTestReport("candidate","candidate-1",[]int{2,0,1},[]uint64{80,0})
	first,err:=journal.Observe(base,candidate,now,policy)
	if err!=nil || first.ConsecutiveWins!=1 { t.Fatalf("first decision: %+v %v",first,err) }
	if _,err:=journal.Observe(base,candidate,now.Add(time.Minute),policy);err==nil {
		t.Fatal("expected duplicate candidate execution to be rejected")
	}
	olderBase := outcomeTestReport("base","base-2",[]int{0,1,2},[]uint64{100,0})
	olderCandidate := outcomeTestReport("candidate","candidate-2",[]int{2,0,1},[]uint64{80,0})
	if _,err:=journal.Observe(olderBase,olderCandidate,now.Add(-time.Second),policy);err==nil {
		t.Fatal("expected out-of-order decision timestamp to be rejected")
	}
}


func TestJoinAdaptiveDecisionJournalRejectsInvalidStageMapping(t *testing.T) {
	now:=time.Date(2026,12,10,12,0,0,0,time.UTC)
	journal:=&JoinAdaptiveDecisionJournal{}
	base:=outcomeTestReport("base","b1",[]int{0,1,2},[]uint64{100,0})
	candidate:=outcomeTestReport("candidate","c1",[]int{2,0,1},[]uint64{80,0})
	candidate.Stages[0].RelationIndex=1
	if _,err:=journal.Observe(base,candidate,now,JoinAdaptiveDecisionJournalPolicy{MinConsecutiveWins:1});err==nil {
		t.Fatal("expected stage-to-relation mapping mismatch to be rejected")
	}
}
