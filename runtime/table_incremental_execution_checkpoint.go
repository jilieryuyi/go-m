package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// TableIncrementalExecutionRunStore persists detached run snapshots. Implementations
// should make Save atomic for a given RunID to avoid torn checkpoints.
type TableIncrementalExecutionRunStore interface {
	Save(snapshot TableIncrementalExecutionRunSnapshot) error
	Load(runID string) (TableIncrementalExecutionRunSnapshot, error)
}

type TableIncrementalExecutionRecoveryOptions struct {
	// RecoverRunningTasks returns tasks left in Running to Ready. Enable only
	// when task side effects are idempotent or externally fenced by a lease.
	RecoverRunningTasks bool
}

// TableIncrementalExecutionMemoryStore is a concurrency-safe reference store.
// It is useful for tests and embedding; it is not durable across process exit.
type TableIncrementalExecutionMemoryStore struct {
	mu sync.RWMutex
	snapshots map[string]TableIncrementalExecutionRunSnapshot
}

func NewTableIncrementalExecutionMemoryStore() *TableIncrementalExecutionMemoryStore {
	return &TableIncrementalExecutionMemoryStore{snapshots:make(map[string]TableIncrementalExecutionRunSnapshot)}
}

func (s *TableIncrementalExecutionMemoryStore) Save(snapshot TableIncrementalExecutionRunSnapshot) error {
	if s==nil{return fmt.Errorf("execution snapshot store is nil")}
	if snapshot.RunID==""{return fmt.Errorf("snapshot run ID must not be empty")}
	s.mu.Lock();defer s.mu.Unlock()
	if s.snapshots==nil{s.snapshots=make(map[string]TableIncrementalExecutionRunSnapshot)}
	s.snapshots[snapshot.RunID]=cloneIncrementalRunSnapshot(snapshot)
	return nil
}

func (s *TableIncrementalExecutionMemoryStore) Load(runID string) (TableIncrementalExecutionRunSnapshot,error) {
	if s==nil{return TableIncrementalExecutionRunSnapshot{},fmt.Errorf("execution snapshot store is nil")}
	s.mu.RLock();defer s.mu.RUnlock()
	snapshot,ok:=s.snapshots[runID]
	if !ok{return TableIncrementalExecutionRunSnapshot{},fmt.Errorf("execution run %q not found",runID)}
	return cloneIncrementalRunSnapshot(snapshot),nil
}

// Checkpoint writes a consistent snapshot while holding the run's transition lock.
func (r *TableIncrementalExecutionRun) Checkpoint(store TableIncrementalExecutionRunStore) error {
	if r==nil{return fmt.Errorf("execution run is nil")}
	if store==nil{return fmt.Errorf("execution snapshot store is nil")}
	r.mu.Lock();defer r.mu.Unlock()
	return store.Save(cloneIncrementalRunSnapshot(r.snapshot))
}

// RestoreTableIncrementalExecutionRun reconstructs runtime indexes from a
// checkpoint and the exact schedule used to create it. The schedule fingerprint
// prevents restoring a run against a structurally different DAG.
func RestoreTableIncrementalExecutionRun(
	snapshot TableIncrementalExecutionRunSnapshot,
	schedule TableIncrementalExecutionSchedule,
	options TableIncrementalExecutionRecoveryOptions,
) (*TableIncrementalExecutionRun,error) {
	if snapshot.RevisionExecutionContext != "" || snapshot.RevisionGeneration != 0 {
		return nil, fmt.Errorf("snapshot is revision-bound; use RestoreTableIncrementalExecutionRunWithRevision")
	}
	if err := validateIncrementalRunSnapshot(snapshot); err != nil { return nil, err }
	fingerprint,err:=tableIncrementalScheduleFingerprint(schedule)
	if err!=nil{return nil,err}
	if snapshot.ScheduleFingerprint==""||snapshot.ScheduleFingerprint!=fingerprint{
		return nil,fmt.Errorf("execution schedule fingerprint mismatch")
	}
	if snapshot.BeforeVersionID!=schedule.BeforeVersionID||snapshot.AfterVersionID!=schedule.AfterVersionID{
		return nil,fmt.Errorf("execution snapshot version IDs do not match schedule")
	}
	run,err:=NewTableIncrementalExecutionRun(snapshot.RunID,schedule)
	if err!=nil{return nil,err}
	if len(snapshot.Tasks)!=len(run.snapshot.Tasks){return nil,fmt.Errorf("snapshot contains %d tasks; schedule contains %d",len(snapshot.Tasks),len(run.snapshot.Tasks))}
	states:=make(map[string]TableIncrementalTaskStatus,len(snapshot.Tasks))
	for _,status:=range snapshot.Tasks{
		if _,ok:=run.taskIndex[status.PlanNodeID];!ok{return nil,fmt.Errorf("snapshot contains unknown task %q",status.PlanNodeID)}
		if _,duplicate:=states[status.PlanNodeID];duplicate{return nil,fmt.Errorf("snapshot contains duplicate task %q",status.PlanNodeID)}
		if !validIncrementalTaskState(status.State){return nil,fmt.Errorf("task %q has invalid state %q",status.PlanNodeID,status.State)}
		if status.Attempt<0{return nil,fmt.Errorf("task %q has negative attempt count",status.PlanNodeID)}
		states[status.PlanNodeID]=cloneIncrementalTaskStatus(status)
	}
	now:=time.Now().UTC()
	for id,index:=range run.taskIndex{
		status,ok:=states[id];if !ok{return nil,fmt.Errorf("snapshot is missing task %q",id)}
		if status.State==TableIncrementalTaskRunning{
			if !options.RecoverRunningTasks{return nil,fmt.Errorf("task %q was running at checkpoint; explicit recovery policy required",id)}
			status.State=TableIncrementalTaskReady
			status.Error=""
			status.FinishedAt=nil
			status.LeaseOwner=""
			status.LeaseToken=0
			status.LeaseExpiresAt=nil
		}
		run.snapshot.Tasks[index]=status
	}
	run.rebuildTaskStateCountsLocked()
	run.snapshot.State=snapshot.State
	if !validIncrementalRunState(snapshot.State){return nil,fmt.Errorf("snapshot has invalid run state %q",snapshot.State)}
	run.snapshot.UpdatedAt=snapshot.UpdatedAt
	if run.snapshot.UpdatedAt.IsZero(){run.snapshot.UpdatedAt=now}
	if snapshot.State==TableIncrementalRunCancelled{
		for _,status:=range run.snapshot.Tasks{if status.State!=TableIncrementalTaskCancelled&&status.State!=TableIncrementalTaskSucceeded&&status.State!=TableIncrementalTaskFailed&&status.State!=TableIncrementalTaskSkipped{return nil,fmt.Errorf("cancelled run contains nonterminal task %q",status.PlanNodeID)}}
	}else{
		// Recompute readiness from restored terminal dependencies, but preserve
		// already Ready/Running/Succeeded states and never resurrect terminal tasks.
		if err:=run.refreshReadyLocked();err!=nil{return nil,err}
		run.snapshot.State=TableIncrementalRunPending
		run.updateRunStateLocked()
	}
	run.rebuildReadyIndexLocked()
	run.rebuildLeaseExpiryIndexLocked()
	return run,nil
}

func tableIncrementalScheduleFingerprint(schedule TableIncrementalExecutionSchedule)(string,error){
	data,err:=json.Marshal(schedule);if err!=nil{return "",fmt.Errorf("marshal execution schedule: %w",err)}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}

func validIncrementalTaskState(state TableIncrementalTaskState)bool{
	switch state{case TableIncrementalTaskPending,TableIncrementalTaskReady,TableIncrementalTaskRunning,TableIncrementalTaskSucceeded,TableIncrementalTaskFailed,TableIncrementalTaskSkipped,TableIncrementalTaskCancelled:return true};return false
}
func validIncrementalRunState(state TableIncrementalRunState)bool{
	switch state{case TableIncrementalRunPending,TableIncrementalRunRunning,TableIncrementalRunSucceeded,TableIncrementalRunFailed,TableIncrementalRunCancelled:return true};return false
}
func cloneIncrementalRunSnapshot(in TableIncrementalExecutionRunSnapshot)TableIncrementalExecutionRunSnapshot{
	out:=in
	out.Tasks=make([]TableIncrementalTaskStatus,len(in.Tasks))
	for i,status:=range in.Tasks{out.Tasks[i]=cloneIncrementalTaskStatus(status)}
	return out
}

