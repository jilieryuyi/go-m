package runtime

import (
	"testing"
)

func TestIncrementalExecutionCheckpointRestoreAndContinue(t *testing.T) {
	schedule:=incrementalTestSchedule()
	run,err:=NewTableIncrementalExecutionRun("restore-1",schedule);if err!=nil{t.Fatal(err)}
	task,ok,err:=run.ClaimReadyTask();if err!=nil||!ok||task.PlanNodeID!="source"{t.Fatalf("claim = %#v %v %v",task,ok,err)}
	if err:=run.CompleteTask("source",nil);err!=nil{t.Fatal(err)}
	store:=NewTableIncrementalExecutionMemoryStore()
	if err:=run.Checkpoint(store);err!=nil{t.Fatal(err)}
	snapshot,err:=store.Load("restore-1");if err!=nil{t.Fatal(err)}
	restored,err:=RestoreTableIncrementalExecutionRun(snapshot,schedule,TableIncrementalExecutionRecoveryOptions{});if err!=nil{t.Fatal(err)}
	left,ok,err:=restored.ClaimReadyTask();if err!=nil||!ok||left.PlanNodeID!="left"{t.Fatalf("restored claim = %#v %v %v",left,ok,err)}
	if err:=restored.CompleteTask("left",nil);err!=nil{t.Fatal(err)}
	right,ok,err:=restored.ClaimReadyTask();if err!=nil||!ok||right.PlanNodeID!="right"{t.Fatalf("right claim = %#v %v %v",right,ok,err)}
}

func TestIncrementalExecutionRestoreRequiresExplicitRunningTaskPolicy(t *testing.T) {
	schedule:=incrementalTestSchedule()
	run,err:=NewTableIncrementalExecutionRun("restore-running",schedule);if err!=nil{t.Fatal(err)}
	if _,ok,err:=run.ClaimReadyTask();err!=nil||!ok{t.Fatal("expected claimed source")}
	snapshot:=run.Snapshot()
	if _,err:=RestoreTableIncrementalExecutionRun(snapshot,schedule,TableIncrementalExecutionRecoveryOptions{});err==nil{t.Fatal("expected explicit recovery policy error")}
	restored,err:=RestoreTableIncrementalExecutionRun(snapshot,schedule,TableIncrementalExecutionRecoveryOptions{RecoverRunningTasks:true});if err!=nil{t.Fatal(err)}
	task,ok,err:=restored.ClaimReadyTask();if err!=nil||!ok||task.PlanNodeID!="source"||task.Attempt!=2{t.Fatalf("recovered task = %#v %v %v",task,ok,err)}
}

func TestIncrementalExecutionRestoreRejectsChangedSchedule(t *testing.T) {
	schedule:=incrementalTestSchedule()
	run,err:=NewTableIncrementalExecutionRun("restore-mismatch",schedule);if err!=nil{t.Fatal(err)}
	snapshot:=run.Snapshot()
	changed:=incrementalTestSchedule()
	changed.Stages[1].Tasks[0].Operation="Different"
	if _,err:=RestoreTableIncrementalExecutionRun(snapshot,changed,TableIncrementalExecutionRecoveryOptions{});err==nil{t.Fatal("expected schedule fingerprint mismatch")}
}

func TestIncrementalExecutionMemoryStoreReturnsDetachedSnapshots(t *testing.T) {
	store:=NewTableIncrementalExecutionMemoryStore()
	snapshot:=TableIncrementalExecutionRunSnapshot{RunID:"detached",Tasks:[]TableIncrementalTaskStatus{{PlanNodeID:"node",State:TableIncrementalTaskPending}}}
	if err:=store.Save(snapshot);err!=nil{t.Fatal(err)}
	loaded,err:=store.Load("detached");if err!=nil{t.Fatal(err)}
	loaded.Tasks[0].PlanNodeID="mutated"
	again,err:=store.Load("detached");if err!=nil{t.Fatal(err)}
	if again.Tasks[0].PlanNodeID!="node"{t.Fatal("store exposed internal snapshot")}
}
