package runtime

import (
	"errors"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// TableIncrementalExecutionRecoveryAction is an explicit, deterministic unit
// in a recovery plan. It describes intent; it does not execute the action.
type TableIncrementalExecutionRecoveryAction struct {
	PlanNodeID string
	IdempotencyKey string
	Kind string
}

// TableIncrementalExecutionRecoveryPlan is an immutable proposal derived from
// a successful preflight and strict committed-output audit.
type TableIncrementalExecutionRecoveryPlan struct {
	Version int
	PlanID string
	RunID string
	CreatedAt time.Time
	CheckpointUpdatedAt string
	AuditDigest string
	JournalDigest string
	JournalRecordCount int
	Actions []TableIncrementalExecutionRecoveryAction
}

// BuildRecoveryPlan creates a deterministic plan. CreatedAt is derived from the
// durable checkpoint timestamp (or the run snapshot when absent), not wall time.
func (c *TableIncrementalExecutionRecoveryCoordinator) BuildRecoveryPlan() (TableIncrementalExecutionRecoveryPlan, error) {
	if c == nil || c.Run == nil {
		return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("recovery coordinator and run are required")
	}
	preflight, err := c.PreflightRecovery()
	if err != nil { return TableIncrementalExecutionRecoveryPlan{}, err }
	if !preflight.Ready { return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("recovery preflight is not ready: %v", preflight.Issues) }
	audit, err := c.AuditCommittedRun()
	if err != nil { return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("audit committed run for recovery plan: %w", err) }
	if audit.SnapshotDigest != preflight.AuditDigest || audit.JournalDigest != preflight.JournalDigest || audit.JournalRecordCount != preflight.JournalRecordCount {
		return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("journal or audit changed while building recovery plan")
	}
	actions := make([]TableIncrementalExecutionRecoveryAction, 0, audit.CommittedOperationCount)
	for _, task := range audit.Tasks {
		state, exists := incrementalTaskState(c.Run, task.PlanNodeID)
		if !exists { return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("audit references unknown task %q", task.PlanNodeID) }
		if state == TableIncrementalTaskSucceeded { continue }
		if state != TableIncrementalTaskPending && state != TableIncrementalTaskReady && state != TableIncrementalTaskRunning {
			return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("task %q is not recoverable from state %q", task.PlanNodeID, state)
		}
		for _, key := range task.OperationKeys {
			actions = append(actions, TableIncrementalExecutionRecoveryAction{
				PlanNodeID: task.PlanNodeID, IdempotencyKey: key, Kind: "apply_committed_output",
			})
		}
	}
	sort.Slice(actions, func(i,j int) bool {
		if actions[i].PlanNodeID != actions[j].PlanNodeID { return actions[i].PlanNodeID < actions[j].PlanNodeID }
		return actions[i].IdempotencyKey < actions[j].IdempotencyKey
	})
	createdAt := c.Run.Snapshot().UpdatedAt
	if preflight.CheckpointUpdatedAt != "" {
		if checkpointTime, parseErr := time.Parse(time.RFC3339Nano, preflight.CheckpointUpdatedAt); parseErr == nil { createdAt = checkpointTime }
	}
	plan := TableIncrementalExecutionRecoveryPlan{
		Version:1, RunID:preflight.RunID, CreatedAt:createdAt,
		CheckpointUpdatedAt:preflight.CheckpointUpdatedAt,
		AuditDigest:audit.SnapshotDigest, JournalDigest:audit.JournalDigest,
		JournalRecordCount:audit.JournalRecordCount, Actions:actions,
	}
	identity := struct {
		Version int
		RunID string
		CheckpointUpdatedAt string
		AuditDigest string
		JournalDigest string
		JournalRecordCount int
		Actions []TableIncrementalExecutionRecoveryAction
	}{plan.Version,plan.RunID,plan.CheckpointUpdatedAt,plan.AuditDigest,plan.JournalDigest,plan.JournalRecordCount,plan.Actions}
	data, err := json.Marshal(identity)
	if err != nil { return TableIncrementalExecutionRecoveryPlan{}, fmt.Errorf("encode recovery plan identity: %w", err) }
	sum := sha256.Sum256(data)
	plan.PlanID = hex.EncodeToString(sum[:])
	return plan,nil
}

type TableIncrementalExecutionRecoveryPlanEnvelope struct {
	Version int `json:"version"`
	Plan TableIncrementalExecutionRecoveryPlan `json:"plan"`
	Checksum string `json:"checksum"`
}

// SaveRecoveryPlan publishes a checksummed immutable plan under its content ID.
func (s *TableIncrementalExecutionFileStore) SaveRecoveryPlan(plan TableIncrementalExecutionRecoveryPlan) error {
	if s == nil { return fmt.Errorf("recovery plan store is nil") }
	if err := validateRecoveryPlan(plan); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.acquireRunLock("recovery-plan:"+plan.RunID)
	if err != nil { return err }
	defer unlock()
	payload, err := json.Marshal(plan)
	if err != nil { return fmt.Errorf("marshal recovery plan: %w", err) }
	sum := sha256.Sum256(payload)
	envelope := TableIncrementalExecutionRecoveryPlanEnvelope{Version:1,Plan:plan,Checksum:hex.EncodeToString(sum[:])}
	data, err := json.Marshal(envelope)
	if err != nil { return fmt.Errorf("marshal recovery plan envelope: %w", err) }
	if len(data) > maxIncrementalExecutionSnapshotSize { return fmt.Errorf("recovery plan exceeds %d bytes",maxIncrementalExecutionSnapshotSize) }
	path := s.recoveryPlanPath(plan.RunID,plan.PlanID)
	if existing, readErr := os.ReadFile(path); readErr == nil {
		if string(existing) != string(data) { return fmt.Errorf("recovery plan ID already exists with different content") }
		return nil
	} else if !errors.Is(readErr, os.ErrNotExist) { return fmt.Errorf("read existing recovery plan: %w",readErr) }
	if err := os.MkdirAll(s.directory,0700); err != nil { return err }
	temp, err := os.CreateTemp(s.directory,".recovery-plan-*.tmp")
	if err != nil { return err }
	name:=temp.Name()
	defer os.Remove(name)
	if err:=temp.Chmod(0600);err!=nil{temp.Close();return err}
	if _,err:=temp.Write(data);err!=nil{temp.Close();return err}
	if err:=temp.Sync();err!=nil{temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=os.Rename(name,path);err!=nil{
		existing,readErr:=os.ReadFile(path)
		if readErr==nil && string(existing)==string(data){return nil}
		return fmt.Errorf("publish recovery plan: %w",err)
	}
	return syncDirectory(s.directory)
}

// LoadRecoveryPlan validates the envelope, checksum, identity and action ordering.
func (s *TableIncrementalExecutionFileStore) LoadRecoveryPlan(runID, planID string) (TableIncrementalExecutionRecoveryPlan,error) {
	if s==nil{return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("recovery plan store is nil")}
	if runID=="" || !validAuditSnapshotDigest(planID){return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("recovery plan identity is invalid")}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock,err:=s.acquireRunLock("recovery-plan:"+runID)
	if err!=nil{return TableIncrementalExecutionRecoveryPlan{},err}
	defer unlock()
	data,err:=os.ReadFile(s.recoveryPlanPath(runID,planID));if err!=nil{return TableIncrementalExecutionRecoveryPlan{},err}
	if len(data)>maxIncrementalExecutionSnapshotSize{return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("recovery plan exceeds %d bytes",maxIncrementalExecutionSnapshotSize)}
	var envelope TableIncrementalExecutionRecoveryPlanEnvelope
	if err:=json.Unmarshal(data,&envelope);err!=nil{return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("decode recovery plan: %w",err)}
	payload,err:=json.Marshal(envelope.Plan);if err!=nil{return TableIncrementalExecutionRecoveryPlan{},err}
	sum:=sha256.Sum256(payload)
	if envelope.Version!=1 || envelope.Checksum!=hex.EncodeToString(sum[:]){return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("recovery plan envelope checksum or version invalid")}
	if envelope.Plan.RunID!=runID || envelope.Plan.PlanID!=planID{return TableIncrementalExecutionRecoveryPlan{},fmt.Errorf("recovery plan identity mismatch")}
	if err:=validateRecoveryPlan(envelope.Plan);err!=nil{return TableIncrementalExecutionRecoveryPlan{},err}
	return cloneRecoveryPlan(envelope.Plan),nil
}

func (s *TableIncrementalExecutionFileStore) recoveryPlanPath(runID,planID string) string {
	runHash:=sha256.Sum256([]byte(runID))
	return filepath.Join(s.directory,hex.EncodeToString(runHash[:])+".recovery."+planID+".json")
}

func validateRecoveryPlan(plan TableIncrementalExecutionRecoveryPlan) error {
	if plan.Version!=1 || plan.RunID=="" || !validAuditSnapshotDigest(plan.PlanID) || !validAuditSnapshotDigest(plan.AuditDigest) || !validAuditSnapshotDigest(plan.JournalDigest) || plan.JournalRecordCount<0 || plan.CreatedAt.IsZero(){return fmt.Errorf("recovery plan identity is invalid")}
	lastTask,lastKey:="",""
	for i,action:=range plan.Actions{
		if action.PlanNodeID=="" || action.IdempotencyKey=="" || action.Kind!="apply_committed_output"{return fmt.Errorf("recovery plan action %d is invalid",i)}
		if i>0 && (action.PlanNodeID<lastTask || (action.PlanNodeID==lastTask && action.IdempotencyKey<=lastKey)){return fmt.Errorf("recovery plan actions are not uniquely sorted")}
		lastTask,lastKey=action.PlanNodeID,action.IdempotencyKey
	}
	identity:=struct{Version int;RunID string;CheckpointUpdatedAt string;AuditDigest string;JournalDigest string;JournalRecordCount int;Actions []TableIncrementalExecutionRecoveryAction}{plan.Version,plan.RunID,plan.CheckpointUpdatedAt,plan.AuditDigest,plan.JournalDigest,plan.JournalRecordCount,plan.Actions}
	data,err:=json.Marshal(identity);if err!=nil{return err}
	sum:=sha256.Sum256(data)
	if hex.EncodeToString(sum[:])!=plan.PlanID{return fmt.Errorf("recovery plan content ID mismatch")}
	return nil
}

func cloneRecoveryPlan(plan TableIncrementalExecutionRecoveryPlan) TableIncrementalExecutionRecoveryPlan {
	clone:=plan
	clone.Actions=append([]TableIncrementalExecutionRecoveryAction(nil),plan.Actions...)
	return clone
}

// ValidateRecoveryPlan re-runs the read-only recovery preflight and strict
// audit immediately before a caller performs any sink side effect. A plan is
// accepted only while its content identity still matches the current durable
// checkpoint, committed-output audit, and complete journal snapshot.
func (c *TableIncrementalExecutionRecoveryCoordinator) ValidateRecoveryPlan(plan TableIncrementalExecutionRecoveryPlan) (TableIncrementalExecutionRecoveryPreflight, error) {
	if err := validateRecoveryPlan(plan); err != nil {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("validate recovery plan: %w", err)
	}
	if c == nil || c.Run == nil {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("recovery coordinator and run are required")
	}
	if plan.RunID != c.Run.Snapshot().RunID {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("recovery plan belongs to run %q, not the current run", plan.RunID)
	}
	current, err := c.BuildRecoveryPlan()
	if err != nil {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("revalidate recovery plan before execution: %w", err)
	}
	if current.PlanID != plan.PlanID {
		return TableIncrementalExecutionRecoveryPreflight{}, fmt.Errorf("recovery plan is stale: current durable state has plan ID %s", current.PlanID)
	}
	preflight, err := c.PreflightRecovery()
	if err != nil {
		return preflight, fmt.Errorf("repeat recovery preflight: %w", err)
	}
	if !preflight.Ready {
		return preflight, fmt.Errorf("recovery preflight is no longer ready: %v", preflight.Issues)
	}
	return preflight, nil
}
