package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestIncrementalExecutionRestoreRejectsInconsistentSnapshot(t *testing.T) {
	schedule := incrementalTestSchedule()
	run, err := NewTableIncrementalExecutionRun("invalid-snapshot", schedule)
	if err != nil { t.Fatal(err) }

	tests := []struct {
		name string
		mutate func(*TableIncrementalExecutionRunSnapshot)
		want string
	}{
		{
			name: "succeeded run with ready task",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) { s.State = TableIncrementalRunSucceeded },
			want: "succeeded run contains",
		},
		{
			name: "running task without start time",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) {
				s.Tasks[0].State = TableIncrementalTaskRunning
				s.Tasks[0].Attempt = 1
			},
			want: "inconsistent execution history",
		},
		{
			name: "duplicate task",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) { s.Tasks = append(s.Tasks, s.Tasks[0]) },
			want: "duplicate task",
		},
		{
			name: "pending task with attempt",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) {
				s.Tasks[0].State = TableIncrementalTaskPending
				s.Tasks[0].Attempt = 1
			},
			want: "contains execution history",
		},
		{
			name: "succeeded run with skipped task",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) {
				s.State = TableIncrementalRunSucceeded
				now := time.Now().UTC()
				s.Tasks[0].State = TableIncrementalTaskSkipped
				s.Tasks[0].FinishedAt = &now
			},
			want: "succeeded run contains",
		},
		{
			name: "pending run with only terminal tasks",
			mutate: func(s *TableIncrementalExecutionRunSnapshot) {
				now := time.Now().UTC()
				for i := range s.Tasks {
					s.Tasks[i].State = TableIncrementalTaskSkipped
					s.Tasks[i].FinishedAt = &now
				}
			},
			want: "pending run contains no nonterminal tasks",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := run.Snapshot()
			tc.mutate(&snapshot)
			_, err := RestoreTableIncrementalExecutionRun(snapshot, schedule, TableIncrementalExecutionRecoveryOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("restore error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestIncrementalExecutionRestoreAcceptsRecoveredReadyTaskHistory(t *testing.T) {
	schedule := incrementalTestSchedule()
	run, err := NewTableIncrementalExecutionRun("ready-history", schedule)
	if err != nil { t.Fatal(err) }
	if _, ok, err := run.ClaimReadyTask(); err != nil || !ok { t.Fatal("expected claimed task") }
	snapshot := run.Snapshot()
	// This is the exact state produced by an explicit Running -> Ready recovery.
	snapshot.Tasks[0].State = TableIncrementalTaskReady
	snapshot.Tasks[0].FinishedAt = nil
	if err := validateIncrementalRunSnapshot(snapshot); err != nil { t.Fatal(err) }
}

func TestIncrementalExecutionSnapshotTerminalTimestamps(t *testing.T) {
	now := time.Now().UTC()
	snapshot := TableIncrementalExecutionRunSnapshot{
		RunID: "timestamps", State: TableIncrementalRunSucceeded,
		Tasks: []TableIncrementalTaskStatus{{
			PlanNodeID: "done", State: TableIncrementalTaskSucceeded,
			Attempt: 1, StartedAt: &now, FinishedAt: &now,
		}},
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil { t.Fatal(err) }
	snapshot.Tasks[0].FinishedAt = nil
	if err := validateIncrementalRunSnapshot(snapshot); err == nil { t.Fatal("expected missing finish time error") }
}
