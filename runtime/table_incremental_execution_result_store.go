package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type TableIncrementalTaskResultState string

const (
	TableIncrementalTaskResultPending TableIncrementalTaskResultState = "pending"
	TableIncrementalTaskResultExecuting TableIncrementalTaskResultState = "executing"
	TableIncrementalTaskResultCommitted TableIncrementalTaskResultState = "committed"
	TableIncrementalTaskResultRetryable TableIncrementalTaskResultState = "retryable"
	TableIncrementalTaskResultRejected TableIncrementalTaskResultState = "rejected"
)

var (
	ErrTableIncrementalTaskResultFenced = errors.New("incremental task result fenced")
	ErrTableIncrementalTaskResultAlreadyCommitted = errors.New("incremental task result already committed")
	ErrTableIncrementalTaskResultMixedFencingGeneration = errors.New("incremental task operations span multiple fencing generations")
)

// TableIncrementalTaskExecutionResult is a durable journal entry for one
// logical task operation. Result bytes are opaque to the runtime.
type TableIncrementalTaskExecutionResult struct {
	RunID string `json:"runId"`
	PlanNodeID string `json:"planNodeId"`
	IdempotencyKey string `json:"idempotencyKey"`
	State TableIncrementalTaskResultState `json:"state"`
	WorkerID string `json:"workerId,omitempty"`
	FencingToken uint64 `json:"fencingToken"`
	Result []byte `json:"result,omitempty"`
	Error string `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// TableIncrementalTaskResultStore journals execution ownership and committed
// results. Implementations must serialize transitions for each idempotency key.
type TableIncrementalTaskResultStore interface {
	Begin(lease TableIncrementalTaskLease, idempotencyKey string, now time.Time) (TableIncrementalTaskExecutionResult, bool, error)
	Commit(lease TableIncrementalTaskLease, idempotencyKey string, result []byte, now time.Time) (TableIncrementalTaskExecutionResult, error)
	MarkRetryable(lease TableIncrementalTaskLease, idempotencyKey, message string, now time.Time) error
	Load(idempotencyKey string) (TableIncrementalTaskExecutionResult, error)
}

type MemoryTableIncrementalTaskResultStore struct {
	mu sync.Mutex
	records map[string]TableIncrementalTaskExecutionResult
}

func NewMemoryTableIncrementalTaskResultStore() *MemoryTableIncrementalTaskResultStore {
	return &MemoryTableIncrementalTaskResultStore{records: make(map[string]TableIncrementalTaskExecutionResult)}
}

func (s *MemoryTableIncrementalTaskResultStore) Begin(lease TableIncrementalTaskLease, key string, now time.Time) (TableIncrementalTaskExecutionResult, bool, error) {
	if s == nil { return TableIncrementalTaskExecutionResult{}, false, fmt.Errorf("task result store is nil") }
	if err := validateTaskResultIdentity(lease, key); err != nil { return TableIncrementalTaskExecutionResult{}, false, err }
	if !lease.ExpiresAt.After(now) { return TableIncrementalTaskExecutionResult{}, false, ErrTableIncrementalTaskLeaseExpired }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records == nil { s.records = make(map[string]TableIncrementalTaskExecutionResult) }
	record, ok := s.records[key]
	if ok && !taskResultIdentityMatches(record, lease) { return TableIncrementalTaskExecutionResult{}, false, fmt.Errorf("idempotency key is already bound to another task") }
	if ok && lease.Token < record.FencingToken { return TableIncrementalTaskExecutionResult{}, false, ErrTableIncrementalTaskResultFenced }
	if ok && lease.Token == record.FencingToken && lease.WorkerID != record.WorkerID {
		return TableIncrementalTaskExecutionResult{}, false, ErrTableIncrementalTaskResultFenced
	}
	if ok && record.State == TableIncrementalTaskResultCommitted {
		// A newer lease may replay an immutable committed result, but it must
		// still advance the fencing credentials so the previous owner cannot
		// use its stale lease for any subsequent operation.
		if lease.Token > record.FencingToken {
			record.WorkerID = lease.WorkerID
			record.FencingToken = lease.Token
			record.UpdatedAt = now
			s.records[key] = cloneTaskExecutionResult(record)
		}
		return cloneTaskExecutionResult(record), true, nil
	}
	if !ok {
		record = TableIncrementalTaskExecutionResult{RunID:lease.RunID, PlanNodeID:lease.PlanNodeID, IdempotencyKey:key, CreatedAt:now}
	}
	record.State = TableIncrementalTaskResultExecuting
	record.WorkerID = lease.WorkerID
	record.FencingToken = lease.Token
	record.Error = ""
	record.UpdatedAt = now
	s.records[key] = cloneTaskExecutionResult(record)
	return cloneTaskExecutionResult(record), false, nil
}

func (s *MemoryTableIncrementalTaskResultStore) Commit(lease TableIncrementalTaskLease, key string, result []byte, now time.Time) (TableIncrementalTaskExecutionResult, error) {
	if s == nil { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("task result store is nil") }
	if err := validateTaskResultIdentity(lease, key); err != nil { return TableIncrementalTaskExecutionResult{}, err }
	if !lease.ExpiresAt.After(now) { return TableIncrementalTaskExecutionResult{}, ErrTableIncrementalTaskLeaseExpired }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if !ok || !taskResultCredentialMatches(record, lease) { return TableIncrementalTaskExecutionResult{}, ErrTableIncrementalTaskResultFenced }
	if record.State == TableIncrementalTaskResultCommitted { return cloneTaskExecutionResult(record), ErrTableIncrementalTaskResultAlreadyCommitted }
	if record.State != TableIncrementalTaskResultExecuting { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("cannot commit task result from state %q", record.State) }
	if record.State != TableIncrementalTaskResultExecuting { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("cannot commit task result from state %q", record.State) }
	record.State = TableIncrementalTaskResultCommitted
	record.Result = append([]byte(nil), result...)
	record.Error = ""
	record.UpdatedAt = now
	s.records[key] = cloneTaskExecutionResult(record)
	return cloneTaskExecutionResult(record), nil
}

func (s *MemoryTableIncrementalTaskResultStore) MarkRetryable(lease TableIncrementalTaskLease, key, message string, now time.Time) error {
	if s == nil { return fmt.Errorf("task result store is nil") }
	if err := validateTaskResultIdentity(lease, key); err != nil { return err }
	if !lease.ExpiresAt.After(now) { return ErrTableIncrementalTaskLeaseExpired }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if !ok || !taskResultOwnerMatches(record, lease) { return ErrTableIncrementalTaskResultFenced }
	if record.State != TableIncrementalTaskResultExecuting { return fmt.Errorf("cannot mark task result retryable from state %q", record.State) }
	record.State = TableIncrementalTaskResultRetryable
	record.Error = message
	record.UpdatedAt = now
	s.records[key] = cloneTaskExecutionResult(record)
	return nil
}

func (s *MemoryTableIncrementalTaskResultStore) Load(key string) (TableIncrementalTaskExecutionResult, error) {
	if s == nil { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("task result store is nil") }
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[key]
	if !ok { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("task result %q not found", key) }
	return cloneTaskExecutionResult(record), nil
}

// FileTableIncrementalTaskResultStore persists journal entries using the same
// cooperating-process lock protocol as the execution file store.
type FileTableIncrementalTaskResultStore struct {
	mu sync.Mutex
	directory string
}

type taskResultFileEnvelope struct {
	Version int `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

func NewFileTableIncrementalTaskResultStore(directory string) (*FileTableIncrementalTaskResultStore, error) {
	if directory == "" { return nil, fmt.Errorf("task result directory must not be empty") }
	return &FileTableIncrementalTaskResultStore{directory:filepath.Clean(directory)}, nil
}

func (s *FileTableIncrementalTaskResultStore) Begin(lease TableIncrementalTaskLease, key string, now time.Time) (TableIncrementalTaskExecutionResult, bool, error) {
	if err := validateTaskResultIdentity(lease, key); err != nil { return TableIncrementalTaskExecutionResult{}, false, err }
	if !lease.ExpiresAt.After(now) { return TableIncrementalTaskExecutionResult{}, false, ErrTableIncrementalTaskLeaseExpired }
	var result TableIncrementalTaskExecutionResult
	replay := false
	err := s.withLockedResult(lease, key, func(record TableIncrementalTaskExecutionResult, found bool) (TableIncrementalTaskExecutionResult, error) {
		if found && !taskResultIdentityMatches(record, lease) { return record, fmt.Errorf("idempotency key is already bound to another task") }
		if found && lease.Token < record.FencingToken { return record,ErrTableIncrementalTaskResultFenced }
		if found && lease.Token == record.FencingToken && lease.WorkerID != record.WorkerID { return record,ErrTableIncrementalTaskResultFenced }
		if found && record.State == TableIncrementalTaskResultCommitted {
			// Replay does not change the committed payload, but a newer lease
			// becomes the current fencing owner.
			if lease.Token > record.FencingToken {
				record.WorkerID = lease.WorkerID
				record.FencingToken = lease.Token
				record.UpdatedAt = now
			}
			result=cloneTaskExecutionResult(record)
			replay=true
			return record,nil
		}
		if !found { record=TableIncrementalTaskExecutionResult{RunID:lease.RunID,PlanNodeID:lease.PlanNodeID,IdempotencyKey:key,CreatedAt:now} }
		record.State=TableIncrementalTaskResultExecuting
		record.WorkerID=lease.WorkerID
		record.FencingToken=lease.Token
		record.Error=""
		record.UpdatedAt=now
		result=cloneTaskExecutionResult(record)
		return record,nil
	})
	return result,replay,err
}

func (s *FileTableIncrementalTaskResultStore) Commit(lease TableIncrementalTaskLease, key string, resultBytes []byte, now time.Time) (TableIncrementalTaskExecutionResult,error) {
	if err := validateTaskResultIdentity(lease, key); err != nil { return TableIncrementalTaskExecutionResult{}, err }
	if !lease.ExpiresAt.After(now) { return TableIncrementalTaskExecutionResult{}, ErrTableIncrementalTaskLeaseExpired }
	var result TableIncrementalTaskExecutionResult
	err:=s.withLockedResult(lease,key,func(record TableIncrementalTaskExecutionResult,found bool)(TableIncrementalTaskExecutionResult,error){
		if !found || !taskResultCredentialMatches(record,lease) { return record,ErrTableIncrementalTaskResultFenced }
		if record.State==TableIncrementalTaskResultCommitted { result=record; return record,ErrTableIncrementalTaskResultAlreadyCommitted }
		if record.State!=TableIncrementalTaskResultExecuting { return record,fmt.Errorf("cannot commit task result from state %q",record.State) }
		record.State=TableIncrementalTaskResultCommitted
		record.Result=append([]byte(nil),resultBytes...)
		record.Error=""
		record.UpdatedAt=now
		result=cloneTaskExecutionResult(record)
		return record,nil
	})
	return result,err
}

func (s *FileTableIncrementalTaskResultStore) MarkRetryable(lease TableIncrementalTaskLease,key,message string,now time.Time)error{
	if err := validateTaskResultIdentity(lease, key); err != nil { return err }
	if !lease.ExpiresAt.After(now) { return ErrTableIncrementalTaskLeaseExpired }
	return s.withLockedResult(lease,key,func(record TableIncrementalTaskExecutionResult,found bool)(TableIncrementalTaskExecutionResult,error){
		if !found || !taskResultOwnerMatches(record,lease) { return record,ErrTableIncrementalTaskResultFenced }
		if record.State!=TableIncrementalTaskResultExecuting { return record,fmt.Errorf("cannot mark task result retryable from state %q",record.State) }
		record.State=TableIncrementalTaskResultRetryable
		record.Error=message
		record.UpdatedAt=now
		return record,nil
	})
}

func (s *FileTableIncrementalTaskResultStore) Load(key string)(TableIncrementalTaskExecutionResult,error){
	if s==nil{return TableIncrementalTaskExecutionResult{},fmt.Errorf("task result store is nil")}
	s.mu.Lock();defer s.mu.Unlock()
	data,err:=os.ReadFile(s.recordPath(key))
	if err!=nil{return TableIncrementalTaskExecutionResult{},err}
	record,err:=decodeTaskResultRecord(data,key)
	if err!=nil{return TableIncrementalTaskExecutionResult{},err}
	return cloneTaskExecutionResult(record),nil
}

func (s *FileTableIncrementalTaskResultStore) withLockedResult(lease TableIncrementalTaskLease,key string,update func(TableIncrementalTaskExecutionResult,bool)(TableIncrementalTaskExecutionResult,error))error{
	if s==nil{return fmt.Errorf("task result store is nil")}
	if err:=validateTaskResultIdentity(lease,key);err!=nil{return err}
	s.mu.Lock();defer s.mu.Unlock()
	base:=&TableIncrementalExecutionFileStore{directory:s.directory}
	unlock,err:=base.acquireRunLock("task-result:"+key);if err!=nil{return err};defer unlock()
	path:=s.recordPath(key)
	data,err:=os.ReadFile(path)
	found:=err==nil
	if err!=nil&&!errors.Is(err, os.ErrNotExist){return err}
	var record TableIncrementalTaskExecutionResult
	if found { record,err=decodeTaskResultRecord(data,key);if err!=nil{return err} }
	next,err:=update(record,found);if err!=nil{return err}
	if !found || !taskExecutionResultEqual(record,next) { return s.writeRecordWithIndex(next) }
	return nil
}

func (s *FileTableIncrementalTaskResultStore) recordPath(key string)string{
	sum:=sha256.Sum256([]byte(key))
	return filepath.Join(s.directory,"task-results",hex.EncodeToString(sum[:])+".json")
}

func (s *FileTableIncrementalTaskResultStore) writeRecord(record TableIncrementalTaskExecutionResult)error{
	payload,err:=json.Marshal(record);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(taskResultFileEnvelope{Version:1,Payload:payload,Checksum:hex.EncodeToString(sum[:])});if err!=nil{return err}
	path:=s.recordPath(record.IdempotencyKey)
	if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{return err}
	file,err:=os.CreateTemp(filepath.Dir(path),".result-*.tmp");if err!=nil{return err}
	temp:=file.Name();defer os.Remove(temp)
	if err:=file.Chmod(0600);err!=nil{file.Close();return err}
	if _,err:=file.Write(envelope);err!=nil{file.Close();return err}
	if err:=file.Sync();err!=nil{file.Close();return err}
	if err:=file.Close();err!=nil{return err}
	if err:=os.Rename(temp,path);err!=nil{return err}
	dir,err:=os.Open(filepath.Dir(path));if err!=nil{return err}
	return syncOpenedDirectory(dir)
}

func decodeTaskResultRecord(data []byte,key string)(TableIncrementalTaskExecutionResult,error){
	if len(data)>16*1024*1024{return TableIncrementalTaskExecutionResult{},fmt.Errorf("task result record exceeds size limit")}
	var envelope taskResultFileEnvelope
	if err:=json.Unmarshal(data,&envelope);err!=nil{return TableIncrementalTaskExecutionResult{},err}
	if envelope.Version!=1{return TableIncrementalTaskExecutionResult{},fmt.Errorf("unsupported task result version %d",envelope.Version)}
	sum:=sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:])!=envelope.Checksum{return TableIncrementalTaskExecutionResult{},fmt.Errorf("task result checksum mismatch")}
	var record TableIncrementalTaskExecutionResult
	if err:=json.Unmarshal(envelope.Payload,&record);err!=nil{return record,err}
	if record.IdempotencyKey!=key||record.RunID==""||record.PlanNodeID==""||record.FencingToken==0||record.WorkerID==""||!validTaskResultState(record.State){return record,fmt.Errorf("task result record identity or state is invalid")}
	return record,nil
}

func validateTaskResultIdentity(lease TableIncrementalTaskLease,key string)error{
	if lease.RunID==""||lease.PlanNodeID==""||lease.WorkerID==""||lease.Token==0||lease.ExpiresAt.IsZero()||key==""{return fmt.Errorf("lease identity and idempotency key must not be empty")}
	return nil
}
func taskResultIdentityMatches(record TableIncrementalTaskExecutionResult,lease TableIncrementalTaskLease)bool{return record.RunID==lease.RunID&&record.PlanNodeID==lease.PlanNodeID}
func taskResultCredentialMatches(record TableIncrementalTaskExecutionResult,lease TableIncrementalTaskLease)bool{return taskResultIdentityMatches(record,lease)&&record.WorkerID==lease.WorkerID&&record.FencingToken==lease.Token}
func taskResultOwnerMatches(record TableIncrementalTaskExecutionResult,lease TableIncrementalTaskLease)bool{return taskResultCredentialMatches(record,lease)&&record.State==TableIncrementalTaskResultExecuting}
func validTaskResultState(state TableIncrementalTaskResultState)bool{switch state{case TableIncrementalTaskResultPending,TableIncrementalTaskResultExecuting,TableIncrementalTaskResultCommitted,TableIncrementalTaskResultRetryable,TableIncrementalTaskResultRejected:return true};return false}
func cloneTaskExecutionResult(in TableIncrementalTaskExecutionResult)TableIncrementalTaskExecutionResult{out:=in;out.Result=append([]byte(nil),in.Result...);return out}
func taskExecutionResultEqual(a,b TableIncrementalTaskExecutionResult)bool{
	if a.RunID!=b.RunID||a.PlanNodeID!=b.PlanNodeID||a.IdempotencyKey!=b.IdempotencyKey||a.State!=b.State||a.WorkerID!=b.WorkerID||a.FencingToken!=b.FencingToken||a.Error!=b.Error||!a.CreatedAt.Equal(b.CreatedAt)||!a.UpdatedAt.Equal(b.UpdatedAt)||len(a.Result)!=len(b.Result){return false}
	for i:=range a.Result{if a.Result[i]!=b.Result[i]{return false}}
	return true
}


// BeginTaskExecutionResult derives the stable operation key and records the
// current worker/token before it starts producing an external result.
func (r *TableIncrementalExecutionRun) BeginTaskExecutionResult(store TableIncrementalTaskResultStore, lease TableIncrementalTaskLease, operationIdentity string, now time.Time) (TableIncrementalTaskExecutionResult, bool, error) {
	if r == nil || store == nil { return TableIncrementalTaskExecutionResult{}, false, fmt.Errorf("execution run and task result store are required") }
	r.mu.Lock()
	_, leaseErr := r.validateTaskLeaseLocked(lease, now)
	r.mu.Unlock()
	if leaseErr != nil { return TableIncrementalTaskExecutionResult{}, false, leaseErr }
	key, err := TableIncrementalTaskIdempotencyKey(lease.RunID, lease.PlanNodeID, operationIdentity)
	if err != nil { return TableIncrementalTaskExecutionResult{}, false, err }
	return store.Begin(lease, key, now)
}

// CommitTaskExecutionResult durably records opaque output bytes. It deliberately
// does not complete the scheduler task: a crash between journal commit and
// scheduler checkpoint is repaired by ApplyCommittedTaskExecutionResult.
func (r *TableIncrementalExecutionRun) CommitTaskExecutionResult(store TableIncrementalTaskResultStore, lease TableIncrementalTaskLease, operationIdentity string, result []byte, now time.Time) (TableIncrementalTaskExecutionResult, error) {
	if r == nil || store == nil { return TableIncrementalTaskExecutionResult{}, fmt.Errorf("execution run and task result store are required") }
	r.mu.Lock()
	_, leaseErr := r.validateTaskLeaseLocked(lease, now)
	r.mu.Unlock()
	if leaseErr != nil { return TableIncrementalTaskExecutionResult{}, leaseErr }
	key, err := TableIncrementalTaskIdempotencyKey(lease.RunID, lease.PlanNodeID, operationIdentity)
	if err != nil { return TableIncrementalTaskExecutionResult{}, err }
	return store.Commit(lease, key, result, now)
}

// ApplyCommittedTaskExecutionResult repairs the crash window where a result
// journal reached Committed but the run snapshot did not record task success.
func (r *TableIncrementalExecutionRun) ApplyCommittedTaskExecutionResult(store TableIncrementalTaskResultStore, planNodeID, operationIdentity string, now time.Time) error {
	if r == nil || store == nil { return fmt.Errorf("execution run and task result store are required") }
	snapshot := r.Snapshot()
	key, err := TableIncrementalTaskIdempotencyKey(snapshot.RunID, planNodeID, operationIdentity)
	if err != nil { return err }
	record, err := store.Load(key)
	if err != nil { return err }
	if record.RunID != snapshot.RunID || record.PlanNodeID != planNodeID || record.State != TableIncrementalTaskResultCommitted {
		return fmt.Errorf("task %q has no matching committed execution result", planNodeID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	index, ok := r.taskIndex[planNodeID]
	if !ok { return fmt.Errorf("unknown task %q", planNodeID) }
	status := &r.snapshot.Tasks[index]
	if status.State == TableIncrementalTaskSucceeded { return nil }
	if status.State != TableIncrementalTaskReady && status.State != TableIncrementalTaskRunning {
		return fmt.Errorf("cannot apply committed result to task %q in state %q", planNodeID, status.State)
	}
	status.State = TableIncrementalTaskSucceeded
	status.Error = ""
	status.FinishedAt = &now
	status.LeaseOwner = ""
	status.LeaseToken = 0
	status.LeaseExpiresAt = nil
	if r.snapshot.State != TableIncrementalRunCancelled {
		if err := r.refreshReadyLocked(); err != nil { return err }
	}
	r.snapshot.UpdatedAt = now
	r.updateRunStateLocked()
	return nil
}
