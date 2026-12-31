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
)

var (
	ErrTableIncrementalSinkFenced = errors.New("incremental sink write fenced")
	ErrTableIncrementalSinkConflict = errors.New("incremental sink idempotency conflict")
)

type TableIncrementalSinkReceipt struct {
	IdempotencyKey string `json:"idempotencyKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Applied bool `json:"applied"`
	Duplicate bool `json:"duplicate"`
}

// TableIncrementalTransactionalSink atomically applies one logical output.
// Implementations must persist the idempotency key, token, payload and receipt
// as one atomic unit. Repeated keys with identical payloads are harmless.
//
// An Apply error does not necessarily prove that no output was committed: a
// process or transport may fail after the durable write but before the receipt
// reaches the caller. Callers must resolve this ambiguity by retrying the same
// idempotency key and payload (or by Load), never by inventing a new key.
type TableIncrementalTransactionalSink interface {
	Apply(idempotencyKey string, fencingToken uint64, payload []byte) (TableIncrementalSinkReceipt, error)
	Load(idempotencyKey string) (TableIncrementalSinkReceipt, []byte, error)
}

type tableIncrementalSinkRecord struct {
	IdempotencyKey string `json:"idempotencyKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Payload []byte `json:"payload"`
}

type MemoryTableIncrementalTransactionalSink struct {
	mu sync.Mutex
	records map[string]tableIncrementalSinkRecord
}

func NewMemoryTableIncrementalTransactionalSink() *MemoryTableIncrementalTransactionalSink {
	return &MemoryTableIncrementalTransactionalSink{records:make(map[string]tableIncrementalSinkRecord)}
}

func (s *MemoryTableIncrementalTransactionalSink) Apply(key string, token uint64, payload []byte) (TableIncrementalSinkReceipt,error) {
	if s==nil{return TableIncrementalSinkReceipt{},fmt.Errorf("transactional sink is nil")}
	if err:=validateSinkWrite(key,token,payload);err!=nil{return TableIncrementalSinkReceipt{},err}
	hash:=sinkPayloadHash(payload)
	s.mu.Lock();defer s.mu.Unlock()
	if s.records==nil{s.records=make(map[string]tableIncrementalSinkRecord)}
	record,ok:=s.records[key]
	if ok {
		if token<record.FencingToken{return TableIncrementalSinkReceipt{},ErrTableIncrementalSinkFenced}
		if hash!=record.PayloadHash{return TableIncrementalSinkReceipt{},ErrTableIncrementalSinkConflict}
		if token>record.FencingToken{record.FencingToken=token;s.records[key]=record}
		return sinkReceipt(record,true),nil
	}
	record=tableIncrementalSinkRecord{IdempotencyKey:key,FencingToken:token,PayloadHash:hash,Payload:append([]byte(nil),payload...)}
	s.records[key]=record
	return sinkReceipt(record,false),nil
}

func (s *MemoryTableIncrementalTransactionalSink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){
	if s==nil{return TableIncrementalSinkReceipt{},nil,fmt.Errorf("transactional sink is nil")}
	s.mu.Lock();defer s.mu.Unlock()
	record,ok:=s.records[key];if !ok{return TableIncrementalSinkReceipt{},nil,os.ErrNotExist}
	return sinkReceipt(record,true),append([]byte(nil),record.Payload...),nil
}

type FileTableIncrementalTransactionalSink struct {
	mu sync.Mutex
	directory string
}

type tableIncrementalSinkEnvelope struct {
	Version int `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

func NewFileTableIncrementalTransactionalSink(directory string)(*FileTableIncrementalTransactionalSink,error){
	if directory==""{return nil,fmt.Errorf("transactional sink directory must not be empty")}
	return &FileTableIncrementalTransactionalSink{directory:filepath.Clean(directory)},nil
}

func (s *FileTableIncrementalTransactionalSink) Apply(key string,token uint64,payload []byte)(TableIncrementalSinkReceipt,error){
	if s==nil{return TableIncrementalSinkReceipt{},fmt.Errorf("transactional sink is nil")}
	if err:=validateSinkWrite(key,token,payload);err!=nil{return TableIncrementalSinkReceipt{},err}
	s.mu.Lock();defer s.mu.Unlock()
	base:=&TableIncrementalExecutionFileStore{directory:s.directory}
	unlock,err:=base.acquireRunLock("sink:"+key);if err!=nil{return TableIncrementalSinkReceipt{},err};defer unlock()
	path:=s.recordPath(key)
	data,err:=os.ReadFile(path)
	if err==nil{
		record,decodeErr:=decodeTableIncrementalSinkRecord(data,key);if decodeErr!=nil{return TableIncrementalSinkReceipt{},decodeErr}
		hash:=sinkPayloadHash(payload)
		if token<record.FencingToken{return TableIncrementalSinkReceipt{},ErrTableIncrementalSinkFenced}
		if hash!=record.PayloadHash{return TableIncrementalSinkReceipt{},ErrTableIncrementalSinkConflict}
		if token>record.FencingToken{record.FencingToken=token;if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkReceipt{},err}}
		return sinkReceipt(record,true),nil
	}
	if !errors.Is(err, os.ErrNotExist){return TableIncrementalSinkReceipt{},err}
	record:=tableIncrementalSinkRecord{IdempotencyKey:key,FencingToken:token,PayloadHash:sinkPayloadHash(payload),Payload:append([]byte(nil),payload...)}
	if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkReceipt{},err}
	return sinkReceipt(record,false),nil
}

func (s *FileTableIncrementalTransactionalSink) Load(key string)(TableIncrementalSinkReceipt,[]byte,error){
	if s==nil{return TableIncrementalSinkReceipt{},nil,fmt.Errorf("transactional sink is nil")}
	if key==""{return TableIncrementalSinkReceipt{},nil,fmt.Errorf("idempotency key must not be empty")}
	s.mu.Lock();defer s.mu.Unlock()
	data,err:=os.ReadFile(s.recordPath(key));if err!=nil{return TableIncrementalSinkReceipt{},nil,err}
	record,err:=decodeTableIncrementalSinkRecord(data,key);if err!=nil{return TableIncrementalSinkReceipt{},nil,err}
	return sinkReceipt(record,true),append([]byte(nil),record.Payload...),nil
}

func (s *FileTableIncrementalTransactionalSink) recordPath(key string)string{
	sum:=sha256.Sum256([]byte(key))
	return filepath.Join(s.directory,"sink-records",hex.EncodeToString(sum[:])+".json")
}

func (s *FileTableIncrementalTransactionalSink) writeRecord(record tableIncrementalSinkRecord)error{
	payload,err:=json.Marshal(record);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(tableIncrementalSinkEnvelope{Version:1,Payload:payload,Checksum:hex.EncodeToString(sum[:])});if err!=nil{return err}
	path:=s.recordPath(record.IdempotencyKey)
	if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{return err}
	file,err:=os.CreateTemp(filepath.Dir(path),".sink-*.tmp");if err!=nil{return err}
	temp:=file.Name();defer os.Remove(temp)
	if err:=file.Chmod(0600);err!=nil{file.Close();return err}
	if _,err:=file.Write(envelope);err!=nil{file.Close();return err}
	if err:=file.Sync();err!=nil{file.Close();return err}
	if err:=file.Close();err!=nil{return err}
	if err:=os.Rename(temp,path);err!=nil{return err}
	dir,err:=os.Open(filepath.Dir(path));if err!=nil{return err}
	return syncOpenedDirectory(dir)
}

func decodeTableIncrementalSinkRecord(data []byte,key string)(tableIncrementalSinkRecord,error){
	if len(data)>32*1024*1024{return tableIncrementalSinkRecord{},fmt.Errorf("sink record exceeds size limit")}
	var envelope tableIncrementalSinkEnvelope
	if err:=json.Unmarshal(data,&envelope);err!=nil{return tableIncrementalSinkRecord{},err}
	if envelope.Version!=1{return tableIncrementalSinkRecord{},fmt.Errorf("unsupported sink record version %d",envelope.Version)}
	sum:=sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:])!=envelope.Checksum{return tableIncrementalSinkRecord{},fmt.Errorf("sink record checksum mismatch")}
	var record tableIncrementalSinkRecord
	if err:=json.Unmarshal(envelope.Payload,&record);err!=nil{return record,err}
	if record.IdempotencyKey!=key||record.FencingToken==0||record.PayloadHash!=sinkPayloadHash(record.Payload){return record,fmt.Errorf("sink record identity or payload hash is invalid")}
	return record,nil
}

func validateSinkWrite(key string,token uint64,payload []byte)error{
	if key==""||token==0{return fmt.Errorf("idempotency key and positive fencing token are required")}
	if len(payload)>16*1024*1024{return fmt.Errorf("sink payload exceeds 16 MiB")}
	return nil
}
func sinkPayloadHash(payload []byte)string{sum:=sha256.Sum256(payload);return hex.EncodeToString(sum[:])}
func sinkReceipt(record tableIncrementalSinkRecord,duplicate bool)TableIncrementalSinkReceipt{return TableIncrementalSinkReceipt{IdempotencyKey:record.IdempotencyKey,FencingToken:record.FencingToken,PayloadHash:record.PayloadHash,Applied:!duplicate,Duplicate:duplicate}}


// ApplyCommittedTableIncrementalTaskResultToSink forwards a committed journal
// entry to a transactional sink using its stable key and fencing token. The
// sink's atomic Apply operation is the final deduplication boundary.
func ApplyCommittedTableIncrementalTaskResultToSink(results TableIncrementalTaskResultStore, sink TableIncrementalTransactionalSink, idempotencyKey string) (TableIncrementalSinkReceipt, error) {
	if results == nil || sink == nil { return TableIncrementalSinkReceipt{}, fmt.Errorf("task result store and transactional sink are required") }
	record, err := results.Load(idempotencyKey)
	if err != nil { return TableIncrementalSinkReceipt{}, err }
	if record.State != TableIncrementalTaskResultCommitted { return TableIncrementalSinkReceipt{}, fmt.Errorf("task result %q is not committed", idempotencyKey) }
	return sink.Apply(record.IdempotencyKey, record.FencingToken, record.Result)
}
