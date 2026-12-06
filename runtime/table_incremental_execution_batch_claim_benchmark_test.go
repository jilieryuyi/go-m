package runtime

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func TestClaimReadyTasksWithLeaseRetainsLexicalMinimumForSmallBatch(t *testing.T) {
	const taskCount = 1000
	tasks := make([]TableIncrementalExecutionTask, 0, taskCount)
	for i := taskCount-1; i >= 0; i-- {
		tasks = append(tasks, TableIncrementalExecutionTask{PlanNodeID:fmt.Sprintf("node-%04d", i)})
	}
	run, err := NewTableIncrementalExecutionRun("bounded-batch-candidates", TableIncrementalExecutionSchedule{
		UniqueTaskCount:taskCount,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}},
	})
	if err != nil { t.Fatal(err) }
	leases, err := run.ClaimReadyTasksWithLease("worker", time.Minute, 3)
	if err != nil { t.Fatal(err) }
	if len(leases) != 3 { t.Fatalf("got %d leases, want 3",len(leases)) }
	for i, want := range []string{"node-0000","node-0001","node-0002"} {
		if leases[i].PlanNodeID != want { t.Fatalf("lease[%d]=%q, want %q",i,leases[i].PlanNodeID,want) }
	}
}

func TestClaimReadyTasksWithLeaseCapsHugeLimitToTaskCount(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("bounded-batch-huge-limit", TableIncrementalExecutionSchedule{
		UniqueTaskCount:2,
		Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:[]TableIncrementalExecutionTask{{PlanNodeID:"b"},{PlanNodeID:"a"}}}},
	})
	if err != nil { t.Fatal(err) }
	leases, err := run.ClaimReadyTasksWithLease("worker", time.Minute, math.MaxInt)
	if err != nil { t.Fatal(err) }
	if len(leases) != 2 || leases[0].PlanNodeID != "a" || leases[1].PlanNodeID != "b" {
		t.Fatalf("unexpected huge-limit batch: %#v",leases)
	}
}

func BenchmarkClaimReadyTasksWithLeaseBoundedCandidates(b *testing.B) {
	for _, count := range []int{256,4096,16384} {
		b.Run(fmt.Sprintf("tasks-%d/limit-8",count),func(b *testing.B) {
			tasks:=make([]TableIncrementalExecutionTask,0,count)
			for i:=count-1;i>=0;i-- { tasks=append(tasks,TableIncrementalExecutionTask{PlanNodeID:fmt.Sprintf("node-%06d",i)}) }
			schedule:=TableIncrementalExecutionSchedule{UniqueTaskCount:count,Stages:[]TableIncrementalExecutionStage{{Index:0,Tasks:tasks}}}
			b.ReportAllocs()
			for i:=0;i<b.N;i++ {
				run,err:=NewTableIncrementalExecutionRun(fmt.Sprintf("bench-%d",i),schedule)
				if err!=nil { b.Fatal(err) }
				if _,err=run.ClaimReadyTasksWithLease("worker",time.Minute,8);err!=nil { b.Fatal(err) }
			}
		})
	}
}
