package runtime

import (
	"fmt"
	"sort"
	"sync"

	"github.com/jilieryuyi/go-m/semantic"
)

// IncrementalStepState describes the scheduler lifecycle of one SCC step.
type IncrementalStepState uint8

const (
	IncrementalStepPending IncrementalStepState = iota
	IncrementalStepReady
	IncrementalStepRunning
	IncrementalStepCompleted
	IncrementalStepFailed
	IncrementalStepBlocked
	IncrementalStepCanceled
)

func (s IncrementalStepState) String() string {
	switch s {
	case IncrementalStepPending: return "pending"
	case IncrementalStepReady: return "ready"
	case IncrementalStepRunning: return "running"
	case IncrementalStepCompleted: return "completed"
	case IncrementalStepFailed: return "failed"
	case IncrementalStepBlocked: return "blocked"
	case IncrementalStepCanceled: return "canceled"
	default: return "unknown"
	}
}

// IncrementalStepStatus is a detached scheduler-state snapshot.
type IncrementalStepStatus struct {
	Index int
	State IncrementalStepState
	Prerequisites []int
	Dependents []int
	Error string
}

// IncrementalExecutionTracker coordinates SCC steps without evaluating them.
// A prerequisite is considered satisfied only after its step completes.
// If a step fails, all transitive dependents become blocked.
type IncrementalExecutionTracker struct {
	mu sync.Mutex
	steps []IncrementalStepStatus
	remainingPrerequisites []int
	readyQueue []int
	readyQueueHead int
	blockedQueue []int
}

// NewIncrementalExecutionTracker creates a dependency-aware state tracker.
// Dependencies outside the plan are treated as already satisfied because
// they belong to the unaffected portion of the current session.
func NewIncrementalExecutionTracker(plan IncrementalExecutionPlan) *IncrementalExecutionTracker {
	tracker := &IncrementalExecutionTracker{steps: make([]IncrementalStepStatus, len(plan.Steps))}
	stepOf := make(map[semantic.MemberIdentity]int)
	for index, step := range plan.Steps {
		tracker.steps[index] = IncrementalStepStatus{Index: index, State: IncrementalStepPending}
		for _, member := range step.Members {
			stepOf[member.Identity] = index
		}
	}
	prerequisiteSets := make([]map[int]struct{}, len(plan.Steps))
	dependentSets := make([]map[int]struct{}, len(plan.Steps))
	for i := range plan.Steps {
		prerequisiteSets[i] = make(map[int]struct{})
		dependentSets[i] = make(map[int]struct{})
	}
	for index, step := range plan.Steps {
		for _, member := range step.Members {
			for _, dependency := range member.Dependencies {
				dependencyStep, exists := stepOf[dependency]
				if !exists || dependencyStep == index { continue }
				prerequisiteSets[index][dependencyStep] = struct{}{}
				dependentSets[dependencyStep][index] = struct{}{}
			}
		}
	}
	tracker.remainingPrerequisites = make([]int, len(tracker.steps))
	for index := range tracker.steps {
		tracker.remainingPrerequisites[index] = len(prerequisiteSets[index])
		for prerequisite := range prerequisiteSets[index] {
			tracker.steps[index].Prerequisites = append(tracker.steps[index].Prerequisites, prerequisite)
		}
		for dependent := range dependentSets[index] {
			tracker.steps[index].Dependents = append(tracker.steps[index].Dependents, dependent)
		}
		sort.Ints(tracker.steps[index].Prerequisites)
		sort.Ints(tracker.steps[index].Dependents)
	}
	for index := range tracker.steps {
		if tracker.remainingPrerequisites[index] == 0 {
			tracker.steps[index].State = IncrementalStepReady
			tracker.readyQueue = append(tracker.readyQueue, index)
		}
	}
	return tracker
}

// Snapshot returns detached step states in stable plan order.
func (t *IncrementalExecutionTracker) Snapshot() []IncrementalStepStatus {
	if t == nil { return nil }
	t.mu.Lock()
	defer t.mu.Unlock()
	result := make([]IncrementalStepStatus, len(t.steps))
	for i, step := range t.steps {
		result[i] = step
		result[i].Prerequisites = append([]int(nil), step.Prerequisites...)
		result[i].Dependents = append([]int(nil), step.Dependents...)
	}
	return result
}

// Ready returns indexes that can start now. It does not reserve or mutate them.
func (t *IncrementalExecutionTracker) Ready() []int {
	if t == nil { return nil }
	t.mu.Lock()
	defer t.mu.Unlock()
	var ready []int
	for _, step := range t.steps {
		if step.State == IncrementalStepReady { ready = append(ready, step.Index) }
	}
	return ready
}

// Start atomically claims a ready step for execution.
func (t *IncrementalExecutionTracker) Start(index int) error {
	if t == nil { return fmt.Errorf("nil incremental execution tracker") }
	t.mu.Lock()
	defer t.mu.Unlock()
	step, err := t.stepLocked(index)
	if err != nil { return err }
	if step.State != IncrementalStepReady {
		return fmt.Errorf("incremental step %d cannot start from %s", index, step.State)
	}
	step.State = IncrementalStepRunning
	return nil
}

// StartNext atomically claims the next dependency-ready step in plan order.
// It lets the executor avoid repeatedly scanning every step in large plans.
func (t *IncrementalExecutionTracker) StartNext() (int, bool) {
	if t == nil { return 0, false }
	t.mu.Lock()
	defer t.mu.Unlock()
	for t.readyQueueHead < len(t.readyQueue) {
		index := t.readyQueue[t.readyQueueHead]
		t.readyQueueHead++
		if t.steps[index].State != IncrementalStepReady {
			t.compactReadyQueueLocked()
			continue
		}
		t.steps[index].State = IncrementalStepRunning
		t.compactReadyQueueLocked()
		return index, true
	}
	t.readyQueue = nil
	t.readyQueueHead = 0
	return 0, false
}

// compactReadyQueueLocked releases consumed queue entries. It is called only
// while mu is held; compaction is amortized because it runs after at least
// half of the backing slice has been consumed.
func (t *IncrementalExecutionTracker) compactReadyQueueLocked() {
	if t.readyQueueHead == len(t.readyQueue) {
		t.readyQueue = nil
		t.readyQueueHead = 0
		return
	}
	if t.readyQueueHead < 1024 || t.readyQueueHead*2 < len(t.readyQueue) {
		return
	}
	remaining := copy(t.readyQueue, t.readyQueue[t.readyQueueHead:])
	t.readyQueue = t.readyQueue[:remaining]
	t.readyQueueHead = 0
}

// Complete marks a running step complete and releases newly-ready dependents.
func (t *IncrementalExecutionTracker) Complete(index int) error {
	if t == nil { return fmt.Errorf("nil incremental execution tracker") }
	t.mu.Lock()
	defer t.mu.Unlock()
	step, err := t.stepLocked(index)
	if err != nil { return err }
	if step.State != IncrementalStepRunning {
		return fmt.Errorf("incremental step %d cannot complete from %s", index, step.State)
	}
	step.State = IncrementalStepCompleted
	// Release only direct dependents; scanning the whole graph after each
	// completion makes long chains quadratic in the number of plan steps.
	for _, dependentIndex := range step.Dependents {
		dependent := &t.steps[dependentIndex]
		if dependent.State != IncrementalStepPending {
			continue
		}
		t.remainingPrerequisites[dependentIndex]--
		if t.remainingPrerequisites[dependentIndex] == 0 {
			dependent.State = IncrementalStepReady
			t.readyQueue = append(t.readyQueue, dependentIndex)
		}
	}
	return nil
}

// Fail marks a running step failed and blocks every transitive dependent.
func (t *IncrementalExecutionTracker) Fail(index int, cause error) error {
	if t == nil { return fmt.Errorf("nil incremental execution tracker") }
	t.mu.Lock()
	defer t.mu.Unlock()
	step, err := t.stepLocked(index)
	if err != nil { return err }
	if step.State != IncrementalStepRunning {
		return fmt.Errorf("incremental step %d cannot fail from %s", index, step.State)
	}
	step.State = IncrementalStepFailed
	if cause != nil { step.Error = cause.Error() }
	t.blockDependentsLocked(index, fmt.Sprintf("blocked by failed prerequisite step %d", index))
	return nil
}

// Cancel marks a running step canceled and blocks every transitive dependent.
// Cancellation is distinct from evaluation failure so callers can retry work
// without interpreting an interrupted computation as a semantic error.
func (t *IncrementalExecutionTracker) Cancel(index int, cause error) error {
	if t == nil { return fmt.Errorf("nil incremental execution tracker") }
	t.mu.Lock()
	defer t.mu.Unlock()
	step, err := t.stepLocked(index)
	if err != nil { return err }
	if step.State != IncrementalStepRunning {
		return fmt.Errorf("incremental step %d cannot cancel from %s", index, step.State)
	}
	step.State = IncrementalStepCanceled
	if cause != nil { step.Error = cause.Error() }
	t.blockDependentsLocked(index, fmt.Sprintf("blocked by canceled prerequisite step %d", index))
	return nil
}


// CancelUnstarted marks every queued or dependency-pending step canceled.
// It is used only after an execution has started and its context is canceled;
// a pre-canceled invocation deliberately leaves the untouched plan snapshot intact.
func (t *IncrementalExecutionTracker) CancelUnstarted(cause error) {
	if t == nil { return }
	t.mu.Lock()
	defer t.mu.Unlock()
	reason := "execution canceled before step start"
	if cause != nil { reason = cause.Error() }
	for index := range t.steps {
		step := &t.steps[index]
		if step.State != IncrementalStepPending && step.State != IncrementalStepReady { continue }
		step.State = IncrementalStepCanceled
		step.Error = reason
	}
}

// blockDependentsLocked marks the transitive dependent closure as blocked.
// Nodes are marked when enqueued, rather than when dequeued, so a diamond or
// other converging DAG frontier cannot enqueue the same node more than once.
// The head-index queue also avoids repeated slice reslicing during traversal.
func (t *IncrementalExecutionTracker) blockDependentsLocked(index int, reason string) {
	// Fail and Cancel are serialized by mu, so one scratch queue can safely be
	// reused across propagation calls on this tracker.
	queue := t.blockedQueue[:0]
	for _, dependentIndex := range t.steps[index].Dependents {
		dependent := &t.steps[dependentIndex]
		if isTerminalIncrementalStep(dependent.State) {
			continue
		}
		dependent.State = IncrementalStepBlocked
		dependent.Error = reason
		queue = append(queue, dependentIndex)
	}
	for head := 0; head < len(queue); head++ {
		current := queue[head]
		for _, dependentIndex := range t.steps[current].Dependents {
			dependent := &t.steps[dependentIndex]
			if isTerminalIncrementalStep(dependent.State) {
				continue
			}
			dependent.State = IncrementalStepBlocked
			dependent.Error = reason
			queue = append(queue, dependentIndex)
		}
	}
	// Retain capacity for the next failure/cancellation, but release logical
	// contents so snapshots and subsequent traversals never observe stale work.
	t.blockedQueue = queue[:0]
}

func isTerminalIncrementalStep(state IncrementalStepState) bool {
	return state == IncrementalStepCompleted ||
		state == IncrementalStepFailed ||
		state == IncrementalStepCanceled ||
		state == IncrementalStepBlocked
}

func (t *IncrementalExecutionTracker) stepLocked(index int) (*IncrementalStepStatus, error) {
	if index < 0 || index >= len(t.steps) {
		return nil, fmt.Errorf("incremental step index %d out of range", index)
	}
	return &t.steps[index], nil
}

