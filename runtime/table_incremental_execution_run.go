package runtime

import (
	"container/heap"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

type TableIncrementalTaskState string

const (
	TableIncrementalTaskPending   TableIncrementalTaskState = "pending"
	TableIncrementalTaskReady     TableIncrementalTaskState = "ready"
	TableIncrementalTaskRunning   TableIncrementalTaskState = "running"
	TableIncrementalTaskSucceeded TableIncrementalTaskState = "succeeded"
	TableIncrementalTaskFailed    TableIncrementalTaskState = "failed"
	TableIncrementalTaskSkipped   TableIncrementalTaskState = "skipped"
	TableIncrementalTaskCancelled TableIncrementalTaskState = "cancelled"
)

// TableIncrementalTaskLease is a fencing credential for one task attempt.
// LeaseToken is monotonically increased whenever ownership changes.
type TableIncrementalTaskLease struct {
	RunID string
	PlanNodeID string
	WorkerID string
	Token uint64
	ExpiresAt time.Time
}

type TableIncrementalRunState string

const (
	TableIncrementalRunPending   TableIncrementalRunState = "pending"
	TableIncrementalRunRunning   TableIncrementalRunState = "running"
	TableIncrementalRunSucceeded TableIncrementalRunState = "succeeded"
	TableIncrementalRunFailed    TableIncrementalRunState = "failed"
	TableIncrementalRunCancelled TableIncrementalRunState = "cancelled"
)

type TableIncrementalTaskStatus struct {
	PlanNodeID string `json:"planNodeId"`
	State TableIncrementalTaskState `json:"state"`
	Attempt int `json:"attempt"`
	Error string `json:"error,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	LeaseOwner string `json:"leaseOwner,omitempty"`
	LeaseToken uint64 `json:"leaseToken,omitempty"`
	LeaseExpiresAt *time.Time `json:"leaseExpiresAt,omitempty"`
}

type TableIncrementalExecutionRunSnapshot struct {
	RunID string `json:"runId"`
	BeforeVersionID string `json:"beforeVersionId"`
	AfterVersionID string `json:"afterVersionId"`
	State TableIncrementalRunState `json:"state"`
	Tasks []TableIncrementalTaskStatus `json:"tasks"`
	UpdatedAt time.Time `json:"updatedAt"`
	ScheduleFingerprint string `json:"scheduleFingerprint"`
	RevisionExecutionContext string `json:"revisionExecutionContext,omitempty"`
	RevisionGeneration uint64 `json:"revisionGeneration,omitempty"`
}


type leaseExpiryEntry struct {
	planNodeID string
	token uint64
	expiresAt time.Time
}

type leaseExpiryHeap []leaseExpiryEntry

func (h leaseExpiryHeap) Len() int { return len(h) }
func (h leaseExpiryHeap) Less(i, j int) bool {
	if !h[i].expiresAt.Equal(h[j].expiresAt) { return h[i].expiresAt.Before(h[j].expiresAt) }
	return h[i].planNodeID < h[j].planNodeID
}
func (h leaseExpiryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *leaseExpiryHeap) Push(value any) { *h = append(*h, value.(leaseExpiryEntry)) }
func (h *leaseExpiryHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
}

type TableIncrementalExecutionRun struct {
	// operationCommitGate coordinates producer commit batches with strict recovery audits.
	// Producers must publish through CommitTaskExecutionOperations for this barrier to apply.
	operationCommitGate sync.RWMutex
	recoveryExecutionGate sync.Mutex
	mu sync.Mutex
	schedule TableIncrementalExecutionSchedule
	snapshot TableIncrementalExecutionRunSnapshot
	taskIndex map[string]int
	dependencies map[string][]string
	dependents map[string][]string
	readyTaskIDs []string // sorted lexical index; guarded by mu
	leaseExpiry leaseExpiryHeap // min-heap; stale entries are discarded lazily
	stateCounts map[TableIncrementalTaskState]int // guarded by mu
	revision *TableLineageRevision
	checkpointVersion uint64
}

// NewTableIncrementalExecutionRun creates an in-memory, concurrency-safe run
// controller from a validated DAG schedule. Run IDs must be unique to the
// caller's persistence domain.
func NewTableIncrementalExecutionRun(runID string, schedule TableIncrementalExecutionSchedule) (*TableIncrementalExecutionRun, error) {
	if runID == "" { return nil, fmt.Errorf("run ID must not be empty") }
	run := &TableIncrementalExecutionRun{
		schedule:schedule,
		taskIndex:make(map[string]int),
		dependencies:make(map[string][]string),
		dependents:make(map[string][]string),
		snapshot:TableIncrementalExecutionRunSnapshot{
			RunID:runID, BeforeVersionID:schedule.BeforeVersionID,
			AfterVersionID:schedule.AfterVersionID, State:TableIncrementalRunPending,
			Tasks:make([]TableIncrementalTaskStatus,0,schedule.UniqueTaskCount),
			UpdatedAt:time.Now().UTC(),
		},
	}
	for _, stage := range schedule.Stages {
		for _, task := range stage.Tasks {
			if task.PlanNodeID == "" { return nil, fmt.Errorf("scheduled task has empty plan node ID") }
			if _, exists := run.taskIndex[task.PlanNodeID]; exists { return nil, fmt.Errorf("duplicate scheduled task %q",task.PlanNodeID) }
			run.taskIndex[task.PlanNodeID]=len(run.snapshot.Tasks)
			run.snapshot.Tasks=append(run.snapshot.Tasks,TableIncrementalTaskStatus{PlanNodeID:task.PlanNodeID,State:TableIncrementalTaskPending})
			run.dependencies[task.PlanNodeID]=dedupeSortedStrings(append([]string(nil),task.DependsOn...))
		}
	}
	if schedule.UniqueTaskCount != len(run.taskIndex) { return nil, fmt.Errorf("schedule declares %d tasks but contains %d",schedule.UniqueTaskCount,len(run.taskIndex)) }
	for id,deps:=range run.dependencies {
		for _,dep:=range deps {
			if _,ok:=run.taskIndex[dep];!ok { return nil,fmt.Errorf("task %q depends on unknown task %q",id,dep) }
			run.dependents[dep]=append(run.dependents[dep],id)
		}
	}
	for id:=range run.dependents { sort.Strings(run.dependents[id]) }
	run.rebuildTaskStateCountsLocked()
	if err:=run.refreshReadyLocked();err!=nil{return nil,err}
	run.rebuildReadyIndexLocked()
	fingerprint, err := tableIncrementalScheduleFingerprint(schedule)
	if err != nil { return nil, err }
	run.snapshot.ScheduleFingerprint = fingerprint
	run.updateRunStateLocked()
	return run,nil
}

// ClaimReadyTask atomically claims the lexically first ready task. Only one
// worker can claim a task; callers may invoke this method concurrently.
func (r *TableIncrementalExecutionRun) ClaimReadyTask() (TableIncrementalTaskStatus,bool,error) {
	if r==nil{return TableIncrementalTaskStatus{},false,fmt.Errorf("execution run is nil")}
	r.mu.Lock();defer r.mu.Unlock()
	if r.snapshot.State==TableIncrementalRunCancelled{return TableIncrementalTaskStatus{},false,nil}
	id := r.firstReadyTaskIDLocked()
	if id == "" { return TableIncrementalTaskStatus{}, false, nil }
	index:=r.taskIndex[id];now:=time.Now().UTC()
	status:=&r.snapshot.Tasks[index]
	if status.Attempt == int(^uint(0)>>1) { return TableIncrementalTaskStatus{}, false, fmt.Errorf("task %q attempt counter exhausted", id) }
	r.popFirstReadyTaskIDLocked()
	r.setTaskStateLocked(index, TableIncrementalTaskRunning);status.Attempt++;status.StartedAt=&now
	r.snapshot.UpdatedAt=now;r.updateRunStateLocked()
	return cloneIncrementalTaskStatus(*status),true,nil
}

// CompleteTask records a terminal result and releases dependents only after
// every dependency has succeeded. Failure skips all transitive descendants;
// unrelated branches remain runnable.
func (r *TableIncrementalExecutionRun) CompleteTask(planNodeID string, taskErr error) error {
	if r==nil{return fmt.Errorf("execution run is nil")}
	r.mu.Lock();defer r.mu.Unlock()
	index,ok:=r.taskIndex[planNodeID];if !ok{return fmt.Errorf("unknown task %q",planNodeID)}
	status:=&r.snapshot.Tasks[index]
	if status.State!=TableIncrementalTaskRunning{return fmt.Errorf("task %q cannot complete from state %q",planNodeID,status.State)}
	if status.LeaseOwner != "" {
		return fmt.Errorf("%w: task %q requires its lease credential", ErrTableIncrementalTaskLeaseFenced, planNodeID)
	}
	now:=time.Now().UTC();status.FinishedAt=&now
	if taskErr!=nil {
		r.setTaskStateLocked(index, TableIncrementalTaskFailed)
		status.Error=taskErr.Error()
		r.skipDescendantsLocked(planNodeID,now)
	} else {
		r.setTaskStateLocked(index, TableIncrementalTaskSucceeded)
		status.Error=""
		if r.snapshot.State!=TableIncrementalRunCancelled { r.refreshDependentsLocked(planNodeID,now) }
	}
	r.snapshot.UpdatedAt=now;r.updateRunStateLocked()
	return nil
}

func (r *TableIncrementalExecutionRun) Cancel() error {
	if r==nil{return fmt.Errorf("execution run is nil")}
	r.mu.Lock();defer r.mu.Unlock()
	if r.snapshot.State==TableIncrementalRunSucceeded||r.snapshot.State==TableIncrementalRunFailed{return fmt.Errorf("cannot cancel terminal run %q",r.snapshot.State)}
	now:=time.Now().UTC()
	for i:=range r.snapshot.Tasks {
		state:=r.snapshot.Tasks[i].State
		if state==TableIncrementalTaskPending||state==TableIncrementalTaskReady||state==TableIncrementalTaskRunning {
			r.setTaskStateLocked(i, TableIncrementalTaskCancelled);r.snapshot.Tasks[i].FinishedAt=&now
			r.snapshot.Tasks[i].LeaseOwner=""
			r.snapshot.Tasks[i].LeaseToken=0
			r.snapshot.Tasks[i].LeaseExpiresAt=nil
		}
	}
	r.leaseExpiry = nil
	r.snapshot.State=TableIncrementalRunCancelled;r.snapshot.UpdatedAt=now
	return nil
}

func (r *TableIncrementalExecutionRun) Snapshot() TableIncrementalExecutionRunSnapshot {
	if r==nil{return TableIncrementalExecutionRunSnapshot{}}
	r.mu.Lock();defer r.mu.Unlock()
	out:=r.snapshot
	out.Tasks=make([]TableIncrementalTaskStatus,len(r.snapshot.Tasks))
	for i,status:=range r.snapshot.Tasks{out.Tasks[i]=cloneIncrementalTaskStatus(status)}
	return out
}

func (r *TableIncrementalExecutionRun) skipDescendantsLocked(failedID string,now time.Time) {
	queue:=append([]string(nil),r.dependents[failedID]...)
	seen:=make(map[string]struct{})
	for len(queue)>0 {
		id:=queue[0];queue=queue[1:]
		if _,ok:=seen[id];ok{continue};seen[id]=struct{}{}
		index:=r.taskIndex[id];status:=&r.snapshot.Tasks[index]
		if status.State==TableIncrementalTaskPending||status.State==TableIncrementalTaskReady {
			r.setTaskStateLocked(index, TableIncrementalTaskSkipped);status.Error="dependency_failed";status.FinishedAt=&now
		}
		queue=append(queue,r.dependents[id]...)
	}
}

// refreshDependentsLocked updates only the direct successors of a task that
// has just succeeded. A successor becomes ready only when every dependency
// has succeeded. This keeps completion propagation proportional to the local
// out-degree instead of rescanning the entire execution graph.
func (r *TableIncrementalExecutionRun) refreshDependentsLocked(completedID string, now time.Time) {
	for _, dependentID := range r.dependents[completedID] {
		index, exists := r.taskIndex[dependentID]
		if !exists { continue }
		status := &r.snapshot.Tasks[index]
		if status.State != TableIncrementalTaskPending { continue }
		allSucceeded := true
		for _, dependencyID := range r.dependencies[dependentID] {
			dependencyIndex, exists := r.taskIndex[dependencyID]
			if !exists { allSucceeded = false; break }
			dependencyState := r.snapshot.Tasks[dependencyIndex].State
			if dependencyState == TableIncrementalTaskFailed || dependencyState == TableIncrementalTaskSkipped || dependencyState == TableIncrementalTaskCancelled {
				r.setTaskStateLocked(index, TableIncrementalTaskSkipped)
				status.Error = "dependency_not_successful"
				status.FinishedAt = timePointer(now)
				r.skipDescendantsLocked(dependentID, now)
				allSucceeded = false
				break
			}
			if dependencyState != TableIncrementalTaskSucceeded { allSucceeded = false }
		}
		if allSucceeded { r.setTaskStateLocked(index, TableIncrementalTaskReady) }
	}
}

func (r *TableIncrementalExecutionRun) refreshReadyLocked() error {
	for i:=range r.snapshot.Tasks {
		status:=&r.snapshot.Tasks[i]
		if status.State!=TableIncrementalTaskPending{continue}
		allSucceeded:=true
		for _,dependency:=range r.dependencies[status.PlanNodeID] {
			dependencyState:=r.snapshot.Tasks[r.taskIndex[dependency]].State
			if dependencyState==TableIncrementalTaskFailed||dependencyState==TableIncrementalTaskSkipped||dependencyState==TableIncrementalTaskCancelled {
				r.setTaskStateLocked(i, TableIncrementalTaskSkipped);status.Error="dependency_not_successful";status.FinishedAt=timePointer(time.Now().UTC());allSucceeded=false;break
			}
			if dependencyState!=TableIncrementalTaskSucceeded{allSucceeded=false}
		}
		if allSucceeded{r.setTaskStateLocked(i, TableIncrementalTaskReady)}
	}
	return nil
}

// setTaskStateLocked maintains the sorted Ready index for every scheduler transition.
func (r *TableIncrementalExecutionRun) setTaskStateLocked(index int, state TableIncrementalTaskState) {
	status := &r.snapshot.Tasks[index]
	if status.State == state { return }
	if r.stateCounts == nil { r.rebuildTaskStateCountsLocked() }
	r.stateCounts[status.State]--
	r.stateCounts[state]++
	if status.State == TableIncrementalTaskReady {
		position := sort.SearchStrings(r.readyTaskIDs, status.PlanNodeID)
		if position < len(r.readyTaskIDs) && r.readyTaskIDs[position] == status.PlanNodeID {
			r.readyTaskIDs = append(r.readyTaskIDs[:position], r.readyTaskIDs[position+1:]...)
		}
	}
	status.State = state
	if state == TableIncrementalTaskReady {
		position := sort.SearchStrings(r.readyTaskIDs, status.PlanNodeID)
		r.readyTaskIDs = append(r.readyTaskIDs, "")
		copy(r.readyTaskIDs[position+1:], r.readyTaskIDs[position:])
		r.readyTaskIDs[position] = status.PlanNodeID
	}
}

// rebuildTaskStateCountsLocked reconstructs the state aggregate from the
// authoritative snapshot. It is used only at construction and restoration;
// ordinary transitions maintain the counters incrementally.
func (r *TableIncrementalExecutionRun) rebuildTaskStateCountsLocked() {
	// Keep a stable seven-state shape even when a state has no tasks. This
	// makes counter snapshots directly comparable across lifecycle phases.
	r.stateCounts = map[TableIncrementalTaskState]int{
		TableIncrementalTaskPending: 0,
		TableIncrementalTaskReady: 0,
		TableIncrementalTaskRunning: 0,
		TableIncrementalTaskSucceeded: 0,
		TableIncrementalTaskFailed: 0,
		TableIncrementalTaskSkipped: 0,
		TableIncrementalTaskCancelled: 0,
	}
	for _, status := range r.snapshot.Tasks {
		r.stateCounts[status.State]++
	}
}

func (r *TableIncrementalExecutionRun) rebuildReadyIndexLocked() {
	r.readyTaskIDs = r.readyTaskIDs[:0]
	for _, status := range r.snapshot.Tasks {
		if status.State == TableIncrementalTaskReady { r.readyTaskIDs = append(r.readyTaskIDs, status.PlanNodeID) }
	}
	sort.Strings(r.readyTaskIDs)
}

func (r *TableIncrementalExecutionRun) firstReadyTaskIDLocked() string {
	for len(r.readyTaskIDs) > 0 {
		id := r.readyTaskIDs[0]
		index, ok := r.taskIndex[id]
		if ok && r.snapshot.Tasks[index].State == TableIncrementalTaskReady { return id }
		r.readyTaskIDs = r.readyTaskIDs[1:]
	}
	return ""
}

func (r *TableIncrementalExecutionRun) popFirstReadyTaskIDLocked() string {
	id := r.firstReadyTaskIDLocked()
	if id != "" { r.readyTaskIDs = r.readyTaskIDs[1:] }
	return id
}

func (r *TableIncrementalExecutionRun) pushLeaseExpiryLocked(status *TableIncrementalTaskStatus) {
	if status == nil || status.State != TableIncrementalTaskRunning || status.LeaseExpiresAt == nil || status.LeaseToken == 0 { return }
	heap.Push(&r.leaseExpiry, leaseExpiryEntry{planNodeID:status.PlanNodeID, token:status.LeaseToken, expiresAt:*status.LeaseExpiresAt})
	// Renewals leave obsolete heap entries until their former deadline. Bound
	// that lazy-deletion backlog so repeated long leases cannot grow forever.
	if len(r.leaseExpiry) > 4*len(r.snapshot.Tasks)+64 {
		r.rebuildLeaseExpiryIndexLocked()
	}
}

func (r *TableIncrementalExecutionRun) rebuildLeaseExpiryIndexLocked() {
	r.leaseExpiry = r.leaseExpiry[:0]
	for i := range r.snapshot.Tasks { r.pushLeaseExpiryLocked(&r.snapshot.Tasks[i]) }
	heap.Init(&r.leaseExpiry)
}

func (r *TableIncrementalExecutionRun) leaseExpiryEntryIsCurrentLocked(entry leaseExpiryEntry) bool {
	index, ok := r.taskIndex[entry.planNodeID]
	if !ok { return false }
	status := &r.snapshot.Tasks[index]
	return status.State == TableIncrementalTaskRunning &&
		status.LeaseToken == entry.token &&
		status.LeaseExpiresAt != nil && status.LeaseExpiresAt.Equal(entry.expiresAt)
}

// expiredLeaseTaskIndicesLocked returns the lexical minima among all live
// expired leases. It examines only the expired heap prefix, discards stale
// entries, and restores live candidates so callers can validate the complete
// batch before changing any task state.
func (r *TableIncrementalExecutionRun) expiredLeaseTaskIndicesLocked(now time.Time, limit int) []int {
	live := make([]leaseExpiryEntry, 0)
	selected := make([]int, 0)
	for r.leaseExpiry.Len() > 0 {
		entry := r.leaseExpiry[0]
		if entry.expiresAt.After(now) { break }
		entry = heap.Pop(&r.leaseExpiry).(leaseExpiryEntry)
		if !r.leaseExpiryEntryIsCurrentLocked(entry) { continue }
		live = append(live, entry)
		index := r.taskIndex[entry.planNodeID]
		selected = retainLexicalMinTaskIndices(selected, index, limit, r.snapshot.Tasks)
	}
	for _, entry := range live { heap.Push(&r.leaseExpiry, entry) }
	sort.Slice(selected, func(i, j int) bool {
		return r.snapshot.Tasks[selected[i]].PlanNodeID < r.snapshot.Tasks[selected[j]].PlanNodeID
	})
	return selected
}

func (r *TableIncrementalExecutionRun) firstExpiredLeaseTaskIDLocked(now time.Time) string {
	indices := r.expiredLeaseTaskIndicesLocked(now, 1)
	if len(indices) == 0 { return "" }
	return r.snapshot.Tasks[indices[0]].PlanNodeID
}

func (r *TableIncrementalExecutionRun) updateRunStateLocked() {
	if r.snapshot.State == TableIncrementalRunCancelled { return }
	if r.stateCounts == nil { r.rebuildTaskStateCountsLocked() }
	counts := r.stateCounts
	total := len(r.snapshot.Tasks)
	terminal := counts[TableIncrementalTaskSucceeded] + counts[TableIncrementalTaskFailed] +
		counts[TableIncrementalTaskSkipped] + counts[TableIncrementalTaskCancelled]
	allTerminal := terminal == total
	hasFailure := counts[TableIncrementalTaskFailed] > 0
	hasRunning := counts[TableIncrementalTaskRunning] > 0
	switch {
	case allTerminal && hasFailure:
		r.snapshot.State = TableIncrementalRunFailed
	case allTerminal:
		r.snapshot.State = TableIncrementalRunSucceeded
	case hasRunning || r.snapshot.State == TableIncrementalRunRunning:
		r.snapshot.State = TableIncrementalRunRunning
	default:
		r.snapshot.State = TableIncrementalRunPending
	}
}


// ClaimReadyTaskWithLease atomically claims the lexically first ready task, or
// reclaims the lexically first task whose previous lease has expired. The
// returned token fences all later renew/complete operations by prior workers.
func (r *TableIncrementalExecutionRun) ClaimReadyTaskWithLease(workerID string, duration time.Duration) (TableIncrementalTaskLease, bool, error) {
	if r == nil {
		return TableIncrementalTaskLease{}, false, fmt.Errorf("execution run is nil")
	}
	if workerID == "" {
		return TableIncrementalTaskLease{}, false, fmt.Errorf("worker ID must not be empty")
	}
	if duration <= 0 {
		return TableIncrementalTaskLease{}, false, fmt.Errorf("lease duration must be positive")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshot.State == TableIncrementalRunCancelled || r.snapshot.State == TableIncrementalRunSucceeded || r.snapshot.State == TableIncrementalRunFailed {
		return TableIncrementalTaskLease{}, false, nil
	}
	now := time.Now().UTC()
	// Expired leases take priority over never-claimed ready tasks. The expiry
	// heap limits discovery to the expired prefix; selection remains lexical.
	expiredID := r.firstExpiredLeaseTaskIDLocked(now)
	readyID := r.firstReadyTaskIDLocked()
	id := expiredID
	if id == "" { id = readyID }
	if id == "" { return TableIncrementalTaskLease{}, false, nil }
	status := &r.snapshot.Tasks[r.taskIndex[id]]
	if status.Attempt == int(^uint(0)>>1) {
		return TableIncrementalTaskLease{}, false, fmt.Errorf("task %q attempt counter exhausted", id)
	}
	status.Attempt++
	r.setTaskStateLocked(r.taskIndex[id], TableIncrementalTaskRunning)
	status.Error = ""
	status.StartedAt = &now
	status.FinishedAt = nil
	status.LeaseOwner = workerID
	status.LeaseToken = uint64(status.Attempt)
	expires := now.Add(duration)
	status.LeaseExpiresAt = &expires
	r.pushLeaseExpiryLocked(status)
	r.snapshot.UpdatedAt = now
	r.updateRunStateLocked()
	return TableIncrementalTaskLease{RunID:r.snapshot.RunID, PlanNodeID:id, WorkerID:workerID, Token:status.LeaseToken, ExpiresAt:expires}, true, nil
}

// ClaimReadyTasksWithLease claims up to limit tasks under one scheduler lock.
// Expired leases are reclaimed before never-claimed ready tasks; each priority
// class is ordered lexically by PlanNodeID for deterministic assignment.
func (r *TableIncrementalExecutionRun) ClaimReadyTasksWithLease(workerID string, duration time.Duration, limit int) ([]TableIncrementalTaskLease, error) {
	if r == nil { return nil, fmt.Errorf("execution run is nil") }
	if workerID == "" { return nil, fmt.Errorf("worker ID must not be empty") }
	if duration <= 0 { return nil, fmt.Errorf("lease duration must be positive") }
	if limit <= 0 { return nil, fmt.Errorf("claim limit must be positive") }
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshot.State == TableIncrementalRunCancelled || r.snapshot.State == TableIncrementalRunSucceeded || r.snapshot.State == TableIncrementalRunFailed {
		return nil, nil
	}
	now := time.Now().UTC()
	// Bound both candidate heaps by the number of tasks, not the caller's
	// arbitrary limit. Keeping only the lexical minima avoids sorting every
	// eligible task when a worker requests a small batch.
	capacity := limit
	if capacity > len(r.snapshot.Tasks) { capacity = len(r.snapshot.Tasks) }
	expired := make([]int, 0, capacity)
	ready := make([]int, 0, capacity)
	expired = r.expiredLeaseTaskIndicesLocked(now, capacity)
	for _, id := range r.readyTaskIDs {
		index, ok := r.taskIndex[id]
		if !ok || r.snapshot.Tasks[index].State != TableIncrementalTaskReady { continue }
		ready = append(ready, index)
		if len(ready) == capacity { break }
	}
	less := func(indices []int) {
		sort.Slice(indices, func(i, j int) bool {
			return r.snapshot.Tasks[indices[i]].PlanNodeID < r.snapshot.Tasks[indices[j]].PlanNodeID
		})
	}
	less(expired)
	less(ready)
	selected := make([]int, 0, capacity)
	for _, group := range [][]int{expired, ready} {
		remaining := capacity - len(selected)
		if remaining <= 0 { break }
		if remaining > len(group) { remaining = len(group) }
		selected = append(selected, group[:remaining]...)
	}
	for _, index := range selected {
		if r.snapshot.Tasks[index].Attempt == int(^uint(0)>>1) {
			return nil, fmt.Errorf("task %q attempt counter exhausted", r.snapshot.Tasks[index].PlanNodeID)
		}
	}
	leases := make([]TableIncrementalTaskLease, 0, len(selected))
	for _, index := range selected {
		status := &r.snapshot.Tasks[index]
		status.Attempt++
		r.setTaskStateLocked(index, TableIncrementalTaskRunning)
		status.Error = ""
		status.StartedAt = &now
		status.FinishedAt = nil
		status.LeaseOwner = workerID
		status.LeaseToken = uint64(status.Attempt)
		expiresAt := now.Add(duration)
		status.LeaseExpiresAt = &expiresAt
		r.pushLeaseExpiryLocked(status)
		leases = append(leases, TableIncrementalTaskLease{RunID:r.snapshot.RunID, PlanNodeID:status.PlanNodeID, WorkerID:workerID, Token:status.LeaseToken, ExpiresAt:expiresAt})
	}
	if len(leases) > 0 {
		r.snapshot.UpdatedAt = now
		r.updateRunStateLocked()
	}
	return leases, nil
}

// retainLexicalMinTaskIndices maintains a bounded max-heap of task indices.
// The root is the lexically greatest retained ID, allowing O(log limit)
// replacement when a smaller candidate is encountered.
func retainLexicalMinTaskIndices(heap []int, candidate, limit int, tasks []TableIncrementalTaskStatus) []int {
	if limit <= 0 { return heap }
	less := func(i, j int) bool { return tasks[heap[i]].PlanNodeID > tasks[heap[j]].PlanNodeID }
	if len(heap) < limit {
		heap = append(heap, candidate)
		for child := len(heap)-1; child > 0; {
			parent := (child-1)/2
			if !less(child, parent) { break }
			heap[child], heap[parent] = heap[parent], heap[child]
			child = parent
		}
		return heap
	}
	if tasks[candidate].PlanNodeID >= tasks[heap[0]].PlanNodeID { return heap }
	heap[0] = candidate
	for parent := 0; ; {
		left := parent*2+1
		if left >= len(heap) { break }
		right := left+1
		largest := left
		if right < len(heap) && less(right, left) { largest = right }
		if !less(largest, parent) { break }
		heap[parent], heap[largest] = heap[largest], heap[parent]
		parent = largest
	}
	return heap
}

// RenewTaskLease extends a lease only while its current fencing token is valid.
func (r *TableIncrementalExecutionRun) RenewTaskLease(lease TableIncrementalTaskLease, duration time.Duration) (TableIncrementalTaskLease, error) {
	if r == nil {
		return TableIncrementalTaskLease{}, fmt.Errorf("execution run is nil")
	}
	if duration <= 0 {
		return TableIncrementalTaskLease{}, fmt.Errorf("lease duration must be positive")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	status, err := r.validateTaskLeaseLocked(lease, time.Now().UTC())
	if err != nil {
		return TableIncrementalTaskLease{}, err
	}
	expires := time.Now().UTC().Add(duration)
	status.LeaseExpiresAt = &expires
	r.pushLeaseExpiryLocked(status)
	r.snapshot.UpdatedAt = time.Now().UTC()
	lease.ExpiresAt = expires
	return lease, nil
}

// CompleteTaskWithLease rejects expired or superseded workers. Downstream
// systems must also validate the fencing token before accepting side effects.
func (r *TableIncrementalExecutionRun) CompleteTaskWithLease(lease TableIncrementalTaskLease, taskErr error) error {
	if r == nil {
		return fmt.Errorf("execution run is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	status, err := r.validateTaskLeaseLocked(lease, time.Now().UTC())
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	status.FinishedAt = &now
	status.LeaseOwner = ""
	status.LeaseToken = 0
	status.LeaseExpiresAt = nil
	if taskErr != nil {
		r.setTaskStateLocked(r.taskIndex[lease.PlanNodeID], TableIncrementalTaskFailed)
		status.Error = taskErr.Error()
		r.skipDescendantsLocked(lease.PlanNodeID, now)
	} else {
		r.setTaskStateLocked(r.taskIndex[lease.PlanNodeID], TableIncrementalTaskSucceeded)
		status.Error = ""
	}
	if r.snapshot.State != TableIncrementalRunCancelled {
		if taskErr == nil { r.refreshDependentsLocked(lease.PlanNodeID, now) }
	}
	r.snapshot.UpdatedAt = now
	r.updateRunStateLocked()
	return nil
}

func (r *TableIncrementalExecutionRun) validateTaskLeaseLocked(lease TableIncrementalTaskLease, now time.Time) (*TableIncrementalTaskStatus, error) {
	if lease.RunID == "" || lease.RunID != r.snapshot.RunID {
		return nil, fmt.Errorf("task lease run ID mismatch")
	}
	index, ok := r.taskIndex[lease.PlanNodeID]
	if !ok {
		return nil, fmt.Errorf("unknown task %q", lease.PlanNodeID)
	}
	status := &r.snapshot.Tasks[index]
	if status.State != TableIncrementalTaskRunning ||
		status.LeaseOwner != lease.WorkerID ||
		status.LeaseToken != lease.Token ||
		status.LeaseExpiresAt == nil {
		return nil, fmt.Errorf("%w: task %q lease has been superseded", ErrTableIncrementalTaskLeaseFenced, lease.PlanNodeID)
	}
	if !status.LeaseExpiresAt.After(now) {
		return nil, fmt.Errorf("%w: task %q lease expired", ErrTableIncrementalTaskLeaseExpired, lease.PlanNodeID)
	}
	return status, nil
}

var (
	ErrTableIncrementalTaskLeaseFenced = errors.New("incremental task lease fenced")
	ErrTableIncrementalTaskLeaseExpired = errors.New("incremental task lease expired")
)

func cloneIncrementalTaskStatus(in TableIncrementalTaskStatus)TableIncrementalTaskStatus {
	out:=in
	if in.StartedAt!=nil{v:=*in.StartedAt;out.StartedAt=&v}
	if in.FinishedAt!=nil{v:=*in.FinishedAt;out.FinishedAt=&v}
	if in.LeaseExpiresAt!=nil{v:=*in.LeaseExpiresAt;out.LeaseExpiresAt=&v}
	return out
}
func timePointer(v time.Time)*time.Time{return &v}
