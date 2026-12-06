package runtime

import (
	"fmt"
	"testing"
)

func TestIncrementalExecutionLegacyClaimRejectsAttemptCounterOverflow(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("attempt-overflow", TableIncrementalExecutionSchedule{
		UniqueTaskCount: 1,
		Stages: []TableIncrementalExecutionStage{{Index: 0, Tasks: []TableIncrementalExecutionTask{{PlanNodeID: "only"}}}},
	})
	if err != nil { t.Fatal(err) }
	run.mu.Lock()
	run.snapshot.Tasks[0].Attempt = int(^uint(0) >> 1)
	run.mu.Unlock()
	if _, ok, err := run.ClaimReadyTask(); err == nil || ok {
		t.Fatalf("claim with exhausted attempt counter = ok %v, err %v; want rejection", ok, err)
	}
	if got := run.Snapshot().Tasks[0].State; got != TableIncrementalTaskReady {
		t.Fatalf("task state after rejected claim = %q, want ready", got)
	}
}

func TestIncrementalExecutionCompletionReleasesOnlyReadyFanInSuccessors(t *testing.T) {
	schedule := TableIncrementalExecutionSchedule{
		UniqueTaskCount: 5,
		Stages: []TableIncrementalExecutionStage{
			{Index: 0, Tasks: []TableIncrementalExecutionTask{{PlanNodeID: "source-a"}, {PlanNodeID: "source-b"}, {PlanNodeID: "unrelated"}}},
			{Index: 1, Tasks: []TableIncrementalExecutionTask{{PlanNodeID: "join", DependsOn: []string{"source-a", "source-b"}}}},
			{Index: 2, Tasks: []TableIncrementalExecutionTask{{PlanNodeID: "tail", DependsOn: []string{"join"}}}},
		},
	}
	run, err := NewTableIncrementalExecutionRun("fan-in-release", schedule)
	if err != nil { t.Fatal(err) }
	complete := func(id string) {
		t.Helper()
		task, ok, err := run.ClaimReadyTask()
		if err != nil || !ok { t.Fatalf("claim %q: task=%#v ok=%v err=%v", id, task, ok, err) }
		if task.PlanNodeID != id { t.Fatalf("claimed %q, want %q", task.PlanNodeID, id) }
		if err := run.CompleteTask(id, nil); err != nil { t.Fatal(err) }
	}
	complete("source-a")
	states := make(map[string]TableIncrementalTaskState)
	for _, task := range run.Snapshot().Tasks { states[task.PlanNodeID] = task.State }
	if states["join"] != TableIncrementalTaskPending || states["tail"] != TableIncrementalTaskPending {
		t.Fatalf("fan-in released too early: %#v", states)
	}
	complete("source-b")
	states = make(map[string]TableIncrementalTaskState)
	for _, task := range run.Snapshot().Tasks { states[task.PlanNodeID] = task.State }
	if states["join"] != TableIncrementalTaskReady || states["tail"] != TableIncrementalTaskPending {
		t.Fatalf("unexpected fan-in release: %#v", states)
	}
}

func BenchmarkIncrementalExecutionReadinessPropagation(b *testing.B) {
	for _, count := range []int{128, 1024, 8192} {
		b.Run(fmt.Sprintf("tasks-%d/full-scan", count), func(b *testing.B) {
			run := readinessBenchmarkRun(b, count)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run.snapshot.Tasks[run.taskIndex["child"]].State = TableIncrementalTaskPending
				_ = run.refreshReadyLocked()
			}
		})
		b.Run(fmt.Sprintf("tasks-%d/direct-successors", count), func(b *testing.B) {
			run := readinessBenchmarkRun(b, count)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run.snapshot.Tasks[run.taskIndex["child"]].State = TableIncrementalTaskPending
				run.refreshDependentsLocked("root", run.snapshot.UpdatedAt)
			}
		})
	}
}

func readinessBenchmarkRun(b *testing.B, count int) *TableIncrementalExecutionRun {
	b.Helper()
	tasks := make([]TableIncrementalExecutionTask, 0, count+1)
	tasks = append(tasks,
		TableIncrementalExecutionTask{PlanNodeID: "root"},
		TableIncrementalExecutionTask{PlanNodeID: "other-root"},
		TableIncrementalExecutionTask{PlanNodeID: "child", DependsOn: []string{"root"}},
	)
	for i := 3; i < count+1; i++ {
		tasks = append(tasks, TableIncrementalExecutionTask{PlanNodeID: fmt.Sprintf("task-%05d", i), DependsOn: []string{"other-root"}})
	}
	run, err := NewTableIncrementalExecutionRun("readiness-benchmark", TableIncrementalExecutionSchedule{
		UniqueTaskCount: count,
		Stages: []TableIncrementalExecutionStage{{Index: 0, Tasks: tasks}},
	})
	if err != nil { b.Fatal(err) }
	run.snapshot.Tasks[run.taskIndex["root"]].State = TableIncrementalTaskSucceeded
	run.snapshot.Tasks[run.taskIndex["other-root"]].State = TableIncrementalTaskSucceeded
	for i := 3; i < len(run.snapshot.Tasks); i++ { run.snapshot.Tasks[i].State = TableIncrementalTaskReady }
	return run
}
