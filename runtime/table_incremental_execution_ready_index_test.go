package runtime

import (
	"errors"
	"sort"
	"testing"
	"time"
)

func assertReadyIndexMatchesSnapshot(t *testing.T, run *TableIncrementalExecutionRun) {
	t.Helper()
	snapshot := run.Snapshot()
	want := make([]string, 0)
	for _, task := range snapshot.Tasks {
		if task.State == TableIncrementalTaskReady { want = append(want, task.PlanNodeID) }
	}
	sort.Strings(want)
	run.mu.Lock()
	got := append([]string(nil), run.readyTaskIDs...)
	run.mu.Unlock()
	if len(got) != len(want) { t.Fatalf("ready index=%v, want %v", got, want) }
	for i := range want {
		if got[i] != want[i] { t.Fatalf("ready index=%v, want %v", got, want) }
	}
}

func TestReadyIndexTracksClaimsCompletionAndCancellation(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("ready-index-transitions", TableIncrementalExecutionSchedule{
		UniqueTaskCount:3,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:[]TableIncrementalExecutionTask{
			{PlanNodeID:"a-root"}, {PlanNodeID:"b-child",DependsOn:[]string{"a-root"}}, {PlanNodeID:"c-independent"},
		}}},
	})
	if err != nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,run)
	first,ok,err:=run.ClaimReadyTask()
	if err!=nil||!ok||first.PlanNodeID!="a-root" { t.Fatalf("claim=%#v ok=%v err=%v",first,ok,err) }
	assertReadyIndexMatchesSnapshot(t,run)
	if err:=run.CompleteTask("a-root",nil);err!=nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,run)
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Minute)
	if err!=nil||!ok||lease.PlanNodeID!="b-child" { t.Fatalf("lease=%#v ok=%v err=%v",lease,ok,err) }
	assertReadyIndexMatchesSnapshot(t,run)
	if err:=run.CompleteTaskWithLease(lease,nil);err!=nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,run)
	if err:=run.Cancel();err!=nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,run)
}

func TestReadyIndexRebuildsAfterCheckpointRestore(t *testing.T) {
	run,err:=NewTableIncrementalExecutionRun("ready-index-restore",TableIncrementalExecutionSchedule{
		UniqueTaskCount:2,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"z"},{PlanNodeID:"a"}}}},
	})
	if err!=nil { t.Fatal(err) }
	store:=NewTableIncrementalExecutionMemoryStore()
	if err:=run.Checkpoint(store);err!=nil { t.Fatal(err) }
	snapshot,err:=store.Load("ready-index-restore")
	if err!=nil { t.Fatal(err) }
	restored,err:=RestoreTableIncrementalExecutionRun(snapshot,run.schedule,TableIncrementalExecutionRecoveryOptions{})
	if err!=nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,restored)
	lease,ok,err:=restored.ClaimReadyTaskWithLease("worker",time.Minute)
	if err!=nil||!ok||lease.PlanNodeID!="a" { t.Fatalf("lease=%#v ok=%v err=%v",lease,ok,err) }
}

func TestReadyIndexClaimOverflowDoesNotLoseReadyTask(t *testing.T) {
	run,err:=NewTableIncrementalExecutionRun("ready-index-overflow",TableIncrementalExecutionSchedule{
		UniqueTaskCount:1,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"a"}}}},
	})
	if err!=nil { t.Fatal(err) }
	run.mu.Lock()
	run.snapshot.Tasks[0].Attempt=int(^uint(0)>>1)
	run.mu.Unlock()
	_,ok,err:=run.ClaimReadyTask()
	if ok||err==nil { t.Fatalf("ok=%v err=%v, want overflow rejection",ok,err) }
	assertReadyIndexMatchesSnapshot(t,run)
	// Repair the synthetic counter and ensure the task remains claimable.
	run.mu.Lock()
	run.snapshot.Tasks[0].Attempt=0
	run.mu.Unlock()
	claimed,ok,err:=run.ClaimReadyTask()
	if err!=nil||!ok||claimed.PlanNodeID!="a" { t.Fatalf("claim=%#v ok=%v err=%v",claimed,ok,err) }
}

func TestReadyIndexRemovesFailedDescendants(t *testing.T) {
	run,err:=NewTableIncrementalExecutionRun("ready-index-failure",TableIncrementalExecutionSchedule{
		UniqueTaskCount:3,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:[]TableIncrementalExecutionTask{
			{PlanNodeID:"a-root"},{PlanNodeID:"b-child",DependsOn:[]string{"a-root"}},{PlanNodeID:"z-independent"},
		}}},
	})
	if err!=nil { t.Fatal(err) }
	first,ok,err:=run.ClaimReadyTask()
	if err!=nil||!ok||first.PlanNodeID!="a-root" { t.Fatalf("claim=%#v ok=%v err=%v, want a-root",first,ok,err) }
	if err:=run.CompleteTask("a-root",errors.New("boom"));err!=nil { t.Fatal(err) }
	assertReadyIndexMatchesSnapshot(t,run)
}

