package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

func assertTaskStateCountersMatchSnapshot(t *testing.T, run *TableIncrementalExecutionRun) {
	t.Helper()
	snapshot := run.Snapshot()
	want := map[TableIncrementalTaskState]int{
		TableIncrementalTaskPending: 0,
		TableIncrementalTaskReady: 0,
		TableIncrementalTaskRunning: 0,
		TableIncrementalTaskSucceeded: 0,
		TableIncrementalTaskFailed: 0,
		TableIncrementalTaskSkipped: 0,
		TableIncrementalTaskCancelled: 0,
	}
	for _, task := range snapshot.Tasks { want[task.State]++ }
	run.mu.Lock()
	got := make(map[TableIncrementalTaskState]int, len(run.stateCounts))
	for state, count := range run.stateCounts { got[state] = count }
	run.mu.Unlock()
	if !reflect.DeepEqual(got, want) { t.Fatalf("state counters=%v, want %v", got, want) }
}

func TestTaskStateCountersTrackLifecycleAndRestore(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("state-counters-lifecycle", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 3,
		Stages: []TableIncrementalExecutionStage{{Index:0, Tasks:[]TableIncrementalExecutionTask{
			{PlanNodeID:"root"}, {PlanNodeID:"child",DependsOn:[]string{"root"}}, {PlanNodeID:"independent"},
		}}},
	})
	if err != nil { t.Fatal(err) }
	assertTaskStateCountersMatchSnapshot(t,run)
	claimed,ok,err:=run.ClaimReadyTask()
	if err!=nil||!ok { t.Fatalf("claim ok=%v err=%v",ok,err) }
	assertTaskStateCountersMatchSnapshot(t,run)
	if err:=run.CompleteTask(claimed.PlanNodeID,nil);err!=nil { t.Fatal(err) }
	assertTaskStateCountersMatchSnapshot(t,run)
	lease,ok,err:=run.ClaimReadyTaskWithLease("worker",time.Minute)
	if err!=nil||!ok { t.Fatalf("lease claim ok=%v err=%v",ok,err) }
	assertTaskStateCountersMatchSnapshot(t,run)
	if err:=run.CompleteTaskWithLease(lease,nil);err!=nil { t.Fatal(err) }
	assertTaskStateCountersMatchSnapshot(t,run)
	store:=NewTableIncrementalExecutionMemoryStore()
	if err:=run.Checkpoint(store);err!=nil { t.Fatal(err) }
	snapshot,err:=store.Load("state-counters-lifecycle")
	if err!=nil { t.Fatal(err) }
	restored,err:=RestoreTableIncrementalExecutionRun(snapshot,run.schedule,TableIncrementalExecutionRecoveryOptions{})
	if err!=nil { t.Fatal(err) }
	assertTaskStateCountersMatchSnapshot(t,restored)
	if err:=restored.Cancel();err!=nil { t.Fatal(err) }
	assertTaskStateCountersMatchSnapshot(t,restored)
}

func TestTaskStateCountersRandomizedTransitionsMatchSnapshot(t *testing.T) {
	const taskCount=128
	tasks:=make([]TableIncrementalExecutionTask,taskCount)
	for i:=range tasks { tasks[i]=TableIncrementalExecutionTask{PlanNodeID:fmt.Sprintf("task-%03d",i)} }
	run,err:=NewTableIncrementalExecutionRun("state-counters-randomized",TableIncrementalExecutionSchedule{
		UniqueTaskCount:taskCount,Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}},
	})
	if err!=nil { t.Fatal(err) }
	rng:=rand.New(rand.NewSource(42))
	for step:=0;step<taskCount*3;step++ {
		switch rng.Intn(3) {
		case 0:
			_,_,_ = run.ClaimReadyTask()
		case 1:
			snapshot:=run.Snapshot()
			for _,task:=range snapshot.Tasks {
				if task.State==TableIncrementalTaskRunning && task.LeaseOwner=="" {
					_ = run.CompleteTask(task.PlanNodeID,nil)
					break
				}
			}
		case 2:
			_,_ = run.ClaimReadyTasksWithLease("worker",time.Minute,1)
			snapshot:=run.Snapshot()
			for _,task:=range snapshot.Tasks {
				if task.State==TableIncrementalTaskRunning && task.LeaseOwner!="" {
					lease:=TableIncrementalTaskLease{RunID:snapshot.RunID,PlanNodeID:task.PlanNodeID,WorkerID:task.LeaseOwner,Token:task.LeaseToken,ExpiresAt:*task.LeaseExpiresAt}
					_ = run.CompleteTaskWithLease(lease,nil)
					break
				}
			}
		}
		assertTaskStateCountersMatchSnapshot(t,run)
	}
}

func BenchmarkUpdateRunStateWithCounters(b *testing.B) {
	for _,count:=range []int{256,4096,16384} {
		b.Run(fmt.Sprintf("tasks-%d",count),func(b *testing.B) {
			tasks:=make([]TableIncrementalExecutionTask,count)
			for i:=range tasks { tasks[i]=TableIncrementalExecutionTask{PlanNodeID:fmt.Sprintf("task-%06d",i)} }
			run,err:=NewTableIncrementalExecutionRun(fmt.Sprintf("state-counter-bench-%d",count),TableIncrementalExecutionSchedule{
				UniqueTaskCount:count,Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}},
			})
			if err!=nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for i:=0;i<b.N;i++ { run.mu.Lock();run.updateRunStateLocked();run.mu.Unlock() }
		})
	}
}
