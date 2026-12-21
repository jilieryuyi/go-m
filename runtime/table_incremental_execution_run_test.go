package runtime

import (
	"errors"
	"sync"
	"testing"
)

func incrementalTestSchedule() TableIncrementalExecutionSchedule {
	return TableIncrementalExecutionSchedule{UniqueTaskCount:4,Stages:[]TableIncrementalExecutionStage{
		{Index:0,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"source"}}},
		{Index:1,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"left",DependsOn:[]string{"source"}},{PlanNodeID:"right",DependsOn:[]string{"source"}}}},
		{Index:2,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"join",DependsOn:[]string{"left","right"}}}},
	}}
}

func TestIncrementalExecutionRunLifecycleAndDependencyRelease(t *testing.T) {
	run,err:=NewTableIncrementalExecutionRun("run-1",incrementalTestSchedule());if err!=nil{t.Fatal(err)}
	task,ok,err:=run.ClaimReadyTask();if err!=nil||!ok||task.PlanNodeID!="source"{t.Fatalf("claim = %#v %v %v",task,ok,err)}
	if _,ok,err=run.ClaimReadyTask();err!=nil||ok{t.Fatalf("second claim = %v %v",ok,err)}
	if err:=run.CompleteTask("source",nil);err!=nil{t.Fatal(err)}
	left,ok,err:=run.ClaimReadyTask();if err!=nil||!ok||left.PlanNodeID!="left"{t.Fatalf("left claim = %#v %v %v",left,ok,err)}
	right,ok,err:=run.ClaimReadyTask();if err!=nil||!ok||right.PlanNodeID!="right"{t.Fatalf("right claim = %#v %v %v",right,ok,err)}
	if err:=run.CompleteTask("right",nil);err!=nil{t.Fatal(err)}
	if _,ok,_:=run.ClaimReadyTask();ok{t.Fatal("join released before left completed")}
	if err:=run.CompleteTask("left",nil);err!=nil{t.Fatal(err)}
	join,ok,err:=run.ClaimReadyTask();if err!=nil||!ok||join.PlanNodeID!="join"{t.Fatalf("join claim = %#v %v %v",join,ok,err)}
	if err:=run.CompleteTask("join",nil);err!=nil{t.Fatal(err)}
	if got:=run.Snapshot().State;got!=TableIncrementalRunSucceeded{t.Fatalf("run state = %q",got)}
}

func TestIncrementalExecutionRunFailureSkipsDescendantsButNotIndependentTasks(t *testing.T) {
	schedule:=TableIncrementalExecutionSchedule{UniqueTaskCount:4,Stages:[]TableIncrementalExecutionStage{
		{Index:0,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"bad"},{PlanNodeID:"independent"}}},
		{Index:1,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"child",DependsOn:[]string{"bad"}}}},
		{Index:2,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"grandchild",DependsOn:[]string{"child"}}}},
	}}
	run,err:=NewTableIncrementalExecutionRun("run-fail",schedule);if err!=nil{t.Fatal(err)}
	first,_,_:=run.ClaimReadyTask();second,_,_:=run.ClaimReadyTask()
	if err:=run.CompleteTask(first.PlanNodeID,errors.New("boom"));err!=nil{t.Fatal(err)}
	if err:=run.CompleteTask(second.PlanNodeID,nil);err!=nil{t.Fatal(err)}
	snapshot:=run.Snapshot();states:=map[string]TableIncrementalTaskState{}
	for _,task:=range snapshot.Tasks{states[task.PlanNodeID]=task.State}
	if states["child"]!=TableIncrementalTaskSkipped||states["grandchild"]!=TableIncrementalTaskSkipped{t.Fatalf("descendants not skipped: %#v",states)}
	if snapshot.State!=TableIncrementalRunFailed{t.Fatalf("run state = %q",snapshot.State)}
}

func TestIncrementalExecutionRunConcurrentClaimsAreUnique(t *testing.T) {
	tasks:=make([]TableIncrementalExecutionTask,64)
	for i:=range tasks{tasks[i]=TableIncrementalExecutionTask{PlanNodeID:string(rune('A'+i))}}
	run,err:=NewTableIncrementalExecutionRun("run-concurrent",TableIncrementalExecutionSchedule{UniqueTaskCount:len(tasks),Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}}});if err!=nil{t.Fatal(err)}
	var wg sync.WaitGroup
	claimed:=make(chan string,len(tasks))
	for i:=0;i<len(tasks);i++{wg.Add(1);go func(){defer wg.Done();task,ok,err:=run.ClaimReadyTask();if err==nil&&ok{claimed<-task.PlanNodeID}}()}
	wg.Wait();close(claimed)
	seen:=map[string]bool{};for id:=range claimed{if seen[id]{t.Fatalf("duplicate claim %q",id)};seen[id]=true}
	if len(seen)!=len(tasks){t.Fatalf("claimed %d tasks, want %d",len(seen),len(tasks))}
}

func TestIncrementalExecutionRunCancelIsTerminal(t *testing.T) {
	run,err:=NewTableIncrementalExecutionRun("run-cancel",incrementalTestSchedule());if err!=nil{t.Fatal(err)}
	if _,ok,err:=run.ClaimReadyTask();err!=nil||!ok{t.Fatal("expected initial task")}
	if err:=run.Cancel();err!=nil{t.Fatal(err)}
	if run.Snapshot().State!=TableIncrementalRunCancelled{t.Fatal("run was not cancelled")}
	if err:=run.CompleteTask("source",nil);err==nil{t.Fatal("cancelled running task should reject late completion")}
}
