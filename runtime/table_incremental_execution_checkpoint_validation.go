package runtime

import "fmt"

// validateIncrementalRunSnapshot checks invariants that must hold before a
// persisted execution snapshot is allowed to influence a restored run.
func validateIncrementalRunSnapshot(snapshot TableIncrementalExecutionRunSnapshot) error {
	if snapshot.RunID == "" {
		return fmt.Errorf("snapshot run ID must not be empty")
	}
	if !validIncrementalRunState(snapshot.State) {
		return fmt.Errorf("snapshot has invalid run state %q", snapshot.State)
	}
	if (snapshot.RevisionExecutionContext == "") != (snapshot.RevisionGeneration == 0) {
		return fmt.Errorf("snapshot has incomplete lineage revision identity")
	}

	seen := make(map[string]struct{}, len(snapshot.Tasks))
	allTerminal := true
	hasFailure := false
	hasRunning := false
	hasReady := false
	hasCancelled := false
	hasSkipped := false

	for _, task := range snapshot.Tasks {
		if task.PlanNodeID == "" {
			return fmt.Errorf("snapshot contains task with empty plan node ID")
		}
		if _, ok := seen[task.PlanNodeID]; ok {
			return fmt.Errorf("snapshot contains duplicate task %q", task.PlanNodeID)
		}
		seen[task.PlanNodeID] = struct{}{}
		if !validIncrementalTaskState(task.State) {
			return fmt.Errorf("task %q has invalid state %q", task.PlanNodeID, task.State)
		}
		if task.Attempt < 0 {
			return fmt.Errorf("task %q has negative attempt count", task.PlanNodeID)
		}
		hasLease := task.LeaseOwner != "" || task.LeaseToken != 0 || task.LeaseExpiresAt != nil
		if hasLease {
			if task.State != TableIncrementalTaskRunning || task.LeaseOwner == "" ||
				task.LeaseToken == 0 || task.LeaseExpiresAt == nil ||
				task.LeaseToken < uint64(task.Attempt) {
				return fmt.Errorf("task %q has inconsistent lease metadata", task.PlanNodeID)
			}
		}

		switch task.State {
		case TableIncrementalTaskPending:
			allTerminal = false
			if task.Attempt != 0 || task.StartedAt != nil || task.FinishedAt != nil {
				return fmt.Errorf("pending task %q contains execution history", task.PlanNodeID)
			}
		case TableIncrementalTaskReady:
			allTerminal = false
			hasReady = true
			if task.FinishedAt != nil || (task.Attempt == 0 && task.StartedAt != nil) || (task.Attempt > 0 && task.StartedAt == nil) {
				return fmt.Errorf("ready task %q has inconsistent execution history", task.PlanNodeID)
			}
		case TableIncrementalTaskRunning:
			allTerminal = false
			hasRunning = true
			if task.Attempt == 0 || task.StartedAt == nil || task.FinishedAt != nil {
				return fmt.Errorf("running task %q has inconsistent execution history", task.PlanNodeID)
			}
		case TableIncrementalTaskSucceeded, TableIncrementalTaskFailed:
			if task.Attempt == 0 || task.StartedAt == nil || task.FinishedAt == nil {
				return fmt.Errorf("terminal task %q has incomplete execution history", task.PlanNodeID)
			}
			if task.State == TableIncrementalTaskFailed {
				hasFailure = true
			}
		case TableIncrementalTaskSkipped:
			hasSkipped = true
			if task.FinishedAt == nil {
				return fmt.Errorf("skipped task %q has no finish time", task.PlanNodeID)
			}
		case TableIncrementalTaskCancelled:
			hasCancelled = true
			if task.FinishedAt == nil {
				return fmt.Errorf("cancelled task %q has no finish time", task.PlanNodeID)
			}
		}
	}

	switch snapshot.State {
	case TableIncrementalRunPending:
		if hasRunning {
			return fmt.Errorf("pending run contains a running task")
		}
		if allTerminal {
			return fmt.Errorf("pending run contains no nonterminal tasks")
		}
	case TableIncrementalRunRunning:
		if !hasRunning && !hasReady {
			return fmt.Errorf("running run has no running or ready tasks")
		}
	case TableIncrementalRunSucceeded:
		if len(snapshot.Tasks) == 0 {
			return fmt.Errorf("succeeded run contains no tasks")
		}
		if !allTerminal || hasFailure || hasCancelled || hasSkipped {
			return fmt.Errorf("succeeded run contains nonterminal or unsuccessful tasks")
		}
	case TableIncrementalRunFailed:
		if len(snapshot.Tasks) == 0 {
			return fmt.Errorf("failed run is not backed by terminal failed tasks")
		}
		if !allTerminal || !hasFailure || hasCancelled {
			return fmt.Errorf("failed run is not backed by terminal failed tasks")
		}
	case TableIncrementalRunCancelled:
		if !allTerminal || (!hasCancelled && len(snapshot.Tasks) != 0) {
			return fmt.Errorf("cancelled run contains active tasks or no cancelled task")
		}
	}
	return nil
}
