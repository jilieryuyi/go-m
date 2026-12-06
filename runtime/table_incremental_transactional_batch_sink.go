package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

var (
	ErrTableIncrementalBatchConflict = errors.New("incremental sink batch conflict")
	ErrTableIncrementalBatchFenced = errors.New("incremental sink batch fenced")
)

type TableIncrementalSinkWrite struct {
	IdempotencyKey string `json:"idempotencyKey"`
	Payload []byte `json:"payload"`
}

type TableIncrementalSinkBatchReceipt struct {
	BatchKey string `json:"batchKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Applied bool `json:"applied"`
	Duplicate bool `json:"duplicate"`
	Items int `json:"items"`
}

type TableIncrementalTransactionalBatchSink interface {
	ApplyBatch(batchKey string, fencingToken uint64, writes []TableIncrementalSinkWrite) (TableIncrementalSinkBatchReceipt, error)
	LoadBatch(batchKey string) (TableIncrementalSinkBatchReceipt, []TableIncrementalSinkWrite, error)
}

type tableIncrementalSinkBatchRecord struct {
	BatchKey string `json:"batchKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Writes []TableIncrementalSinkWrite `json:"writes"`
}

type MemoryTableIncrementalTransactionalBatchSink struct {
	mu sync.Mutex
	records map[string]tableIncrementalSinkBatchRecord
}

func NewMemoryTableIncrementalTransactionalBatchSink() *MemoryTableIncrementalTransactionalBatchSink {
	return &MemoryTableIncrementalTransactionalBatchSink{records:make(map[string]tableIncrementalSinkBatchRecord)}
}

func (s *MemoryTableIncrementalTransactionalBatchSink) ApplyBatch(key string, token uint64, writes []TableIncrementalSinkWrite) (TableIncrementalSinkBatchReceipt,error) {
	if s==nil{return TableIncrementalSinkBatchReceipt{},fmt.Errorf("batch sink is nil")}
	hash,normalized,err:=validateAndHashSinkBatch(key,token,writes);if err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	s.mu.Lock();defer s.mu.Unlock()
	if s.records==nil{s.records=make(map[string]tableIncrementalSinkBatchRecord)}
	old,ok:=s.records[key]
	if ok {
		if token<old.FencingToken{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchFenced}
		if hash!=old.PayloadHash{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchConflict}
		if token>old.FencingToken{old.FencingToken=token;s.records[key]=old}
		return sinkBatchReceipt(old,true),nil
	}
	record:=tableIncrementalSinkBatchRecord{BatchKey:key,FencingToken:token,PayloadHash:hash,Writes:normalized}
	s.records[key]=record
	return sinkBatchReceipt(record,false),nil
}

func (s *MemoryTableIncrementalTransactionalBatchSink) LoadBatch(key string)(TableIncrementalSinkBatchReceipt,[]TableIncrementalSinkWrite,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch sink is nil")}
	s.mu.Lock();defer s.mu.Unlock()
	record,ok:=s.records[key];if !ok{return TableIncrementalSinkBatchReceipt{},nil,os.ErrNotExist}
	return sinkBatchReceipt(record,true),cloneSinkWrites(record.Writes),nil
}

type FileTableIncrementalTransactionalBatchSink struct { mu sync.Mutex; directory string }

func NewFileTableIncrementalTransactionalBatchSink(directory string)(*FileTableIncrementalTransactionalBatchSink,error){
	if directory==""{return nil,fmt.Errorf("batch sink directory must not be empty")}
	return &FileTableIncrementalTransactionalBatchSink{directory:filepath.Clean(directory)},nil
}

func (s *FileTableIncrementalTransactionalBatchSink) ApplyBatch(key string,token uint64,writes []TableIncrementalSinkWrite)(TableIncrementalSinkBatchReceipt,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},fmt.Errorf("batch sink is nil")}
	hash,normalized,err:=validateAndHashSinkBatch(key,token,writes);if err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	s.mu.Lock();defer s.mu.Unlock()
	base:=&TableIncrementalExecutionFileStore{directory:s.directory}
	unlock,err:=base.acquireRunLock("sink-batch:"+key);if err!=nil{return TableIncrementalSinkBatchReceipt{},err};defer unlock()
	path:=s.recordPath(key)
	data,err:=os.ReadFile(path)
	if err==nil{
		record,decodeErr:=decodeSinkBatchRecord(data,key);if decodeErr!=nil{return TableIncrementalSinkBatchReceipt{},decodeErr}
		if token<record.FencingToken{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchFenced}
		if hash!=record.PayloadHash{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchConflict}
		if token>record.FencingToken{record.FencingToken=token;if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkBatchReceipt{},err}}
		return sinkBatchReceipt(record,true),nil
	}
	if !os.IsNotExist(err){return TableIncrementalSinkBatchReceipt{},err}
	record:=tableIncrementalSinkBatchRecord{BatchKey:key,FencingToken:token,PayloadHash:hash,Writes:normalized}
	if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	return sinkBatchReceipt(record,false),nil
}

func (s *FileTableIncrementalTransactionalBatchSink) LoadBatch(key string)(TableIncrementalSinkBatchReceipt,[]TableIncrementalSinkWrite,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch sink is nil")}
	if key==""{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch key must not be empty")}
	s.mu.Lock();defer s.mu.Unlock()
	data,err:=os.ReadFile(s.recordPath(key));if err!=nil{return TableIncrementalSinkBatchReceipt{},nil,err}
	record,err:=decodeSinkBatchRecord(data,key);if err!=nil{return TableIncrementalSinkBatchReceipt{},nil,err}
	return sinkBatchReceipt(record,true),cloneSinkWrites(record.Writes),nil
}

func (s *FileTableIncrementalTransactionalBatchSink) recordPath(key string)string{
	sum:=sha256.Sum256([]byte(key));return filepath.Join(s.directory,"sink-batches",hex.EncodeToString(sum[:])+".json")
}
func (s *FileTableIncrementalTransactionalBatchSink) writeRecord(record tableIncrementalSinkBatchRecord)error{
	payload,err:=json.Marshal(record);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(tableIncrementalSinkEnvelope{Version:1,Payload:payload,Checksum:hex.EncodeToString(sum[:])});if err!=nil{return err}
	path:=s.recordPath(record.BatchKey)
	if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{return err}
	file,err:=os.CreateTemp(filepath.Dir(path),".batch-*.tmp");if err!=nil{return err}
	temp:=file.Name();defer os.Remove(temp)
	if err:=file.Chmod(0600);err!=nil{file.Close();return err}
	if _,err:=file.Write(envelope);err!=nil{file.Close();return err}
	if err:=file.Sync();err!=nil{file.Close();return err}
	if err:=file.Close();err!=nil{return err}
	if err:=os.Rename(temp,path);err!=nil{return err}
	dir,err:=os.Open(filepath.Dir(path));if err!=nil{return err};defer dir.Close()
	return dir.Sync()
}

func validateAndHashSinkBatch(key string,token uint64,writes []TableIncrementalSinkWrite)(string,[]TableIncrementalSinkWrite,error){
	if key==""||token==0{return "",nil,fmt.Errorf("batch key and positive fencing token are required")}
	if len(key)>4096{return "",nil,fmt.Errorf("batch key exceeds 4 KiB")}
	if len(writes)==0{return "",nil,fmt.Errorf("sink batch must contain at least one write")}
	if len(writes)>10000{return "",nil,fmt.Errorf("sink batch exceeds 10000 writes")}
	normalized:=cloneSinkWrites(writes)
	sort.Slice(normalized,func(i,j int)bool{return normalized[i].IdempotencyKey<normalized[j].IdempotencyKey})
	seen:=make(map[string]struct{},len(normalized));total:=0
	for _,write:=range normalized{
		if write.IdempotencyKey==""{return "",nil,fmt.Errorf("batch item idempotency key must not be empty")}
		if len(write.IdempotencyKey)>4096{return "",nil,fmt.Errorf("batch item idempotency key exceeds 4 KiB")}
		if _,ok:=seen[write.IdempotencyKey];ok{return "",nil,fmt.Errorf("duplicate idempotency key %q in batch",write.IdempotencyKey)}
		seen[write.IdempotencyKey]=struct{}{}
		total+=len(write.Payload);if total>16*1024*1024{return "",nil,fmt.Errorf("sink batch payload exceeds 16 MiB")}
	}
	encoded,err:=json.Marshal(normalized);if err!=nil{return "",nil,err}
	sum:=sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]),normalized,nil
}
func decodeSinkBatchRecord(data []byte,key string)(tableIncrementalSinkBatchRecord,error){
	if len(data)>32*1024*1024{return tableIncrementalSinkBatchRecord{},fmt.Errorf("sink batch record exceeds size limit")}
	var envelope tableIncrementalSinkEnvelope
	if err:=json.Unmarshal(data,&envelope);err!=nil{return tableIncrementalSinkBatchRecord{},err}
	if envelope.Version!=1{return tableIncrementalSinkBatchRecord{},fmt.Errorf("unsupported sink batch version %d",envelope.Version)}
	sum:=sha256.Sum256(envelope.Payload);if hex.EncodeToString(sum[:])!=envelope.Checksum{return tableIncrementalSinkBatchRecord{},fmt.Errorf("sink batch checksum mismatch")}
	var record tableIncrementalSinkBatchRecord
	if err:=json.Unmarshal(envelope.Payload,&record);err!=nil{return record,err}
	hash,_,err:=validateAndHashSinkBatch(record.BatchKey,record.FencingToken,record.Writes)
	if err!=nil||record.BatchKey!=key||record.FencingToken==0||hash!=record.PayloadHash{return record,fmt.Errorf("sink batch identity or payload hash is invalid")}
	return record,nil
}
func sinkBatchReceipt(record tableIncrementalSinkBatchRecord,duplicate bool)TableIncrementalSinkBatchReceipt{
	return TableIncrementalSinkBatchReceipt{BatchKey:record.BatchKey,FencingToken:record.FencingToken,PayloadHash:record.PayloadHash,Applied:!duplicate,Duplicate:duplicate,Items:len(record.Writes)}
}
func cloneSinkWrites(writes []TableIncrementalSinkWrite)[]TableIncrementalSinkWrite{
	out:=make([]TableIncrementalSinkWrite,len(writes));for i,w:=range writes{out[i]=TableIncrementalSinkWrite{IdempotencyKey:w.IdempotencyKey,Payload:append([]byte(nil),w.Payload...)}};return out
}
package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

var (
	ErrTableIncrementalBatchConflict = errors.New("incremental sink batch conflict")
	ErrTableIncrementalBatchFenced = errors.New("incremental sink batch fenced")
)

type TableIncrementalSinkWrite struct {
	IdempotencyKey string `json:"idempotencyKey"`
	Payload []byte `json:"payload"`
}

type TableIncrementalSinkBatchReceipt struct {
	BatchKey string `json:"batchKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Applied bool `json:"applied"`
	Duplicate bool `json:"duplicate"`
	Items int `json:"items"`
}

type TableIncrementalTransactionalBatchSink interface {
	ApplyBatch(batchKey string, fencingToken uint64, writes []TableIncrementalSinkWrite) (TableIncrementalSinkBatchReceipt, error)
	LoadBatch(batchKey string) (TableIncrementalSinkBatchReceipt, []TableIncrementalSinkWrite, error)
}

type tableIncrementalSinkBatchRecord struct {
	BatchKey string `json:"batchKey"`
	FencingToken uint64 `json:"fencingToken"`
	PayloadHash string `json:"payloadHash"`
	Writes []TableIncrementalSinkWrite `json:"writes"`
}

type MemoryTableIncrementalTransactionalBatchSink struct {
	mu sync.Mutex
	records map[string]tableIncrementalSinkBatchRecord
}

func NewMemoryTableIncrementalTransactionalBatchSink() *MemoryTableIncrementalTransactionalBatchSink {
	return &MemoryTableIncrementalTransactionalBatchSink{records:make(map[string]tableIncrementalSinkBatchRecord)}
}

func (s *MemoryTableIncrementalTransactionalBatchSink) ApplyBatch(key string, token uint64, writes []TableIncrementalSinkWrite) (TableIncrementalSinkBatchReceipt,error) {
	if s==nil{return TableIncrementalSinkBatchReceipt{},fmt.Errorf("batch sink is nil")}
	hash,normalized,err:=validateAndHashSinkBatch(key,token,writes);if err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	s.mu.Lock();defer s.mu.Unlock()
	if s.records==nil{s.records=make(map[string]tableIncrementalSinkBatchRecord)}
	old,ok:=s.records[key]
	if ok {
		if token<old.FencingToken{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchFenced}
		if hash!=old.PayloadHash{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchConflict}
		if token>old.FencingToken{old.FencingToken=token;s.records[key]=old}
		return sinkBatchReceipt(old,true),nil
	}
	record:=tableIncrementalSinkBatchRecord{BatchKey:key,FencingToken:token,PayloadHash:hash,Writes:normalized}
	s.records[key]=record
	return sinkBatchReceipt(record,false),nil
}

func (s *MemoryTableIncrementalTransactionalBatchSink) LoadBatch(key string)(TableIncrementalSinkBatchReceipt,[]TableIncrementalSinkWrite,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch sink is nil")}
	s.mu.Lock();defer s.mu.Unlock()
	record,ok:=s.records[key];if !ok{return TableIncrementalSinkBatchReceipt{},nil,os.ErrNotExist}
	return sinkBatchReceipt(record,true),cloneSinkWrites(record.Writes),nil
}

type FileTableIncrementalTransactionalBatchSink struct { mu sync.Mutex; directory string }

func NewFileTableIncrementalTransactionalBatchSink(directory string)(*FileTableIncrementalTransactionalBatchSink,error){
	if directory==""{return nil,fmt.Errorf("batch sink directory must not be empty")}
	return &FileTableIncrementalTransactionalBatchSink{directory:filepath.Clean(directory)},nil
}

func (s *FileTableIncrementalTransactionalBatchSink) ApplyBatch(key string,token uint64,writes []TableIncrementalSinkWrite)(TableIncrementalSinkBatchReceipt,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},fmt.Errorf("batch sink is nil")}
	hash,normalized,err:=validateAndHashSinkBatch(key,token,writes);if err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	s.mu.Lock();defer s.mu.Unlock()
	base:=&TableIncrementalExecutionFileStore{directory:s.directory}
	unlock,err:=base.acquireRunLock("sink-batch:"+key);if err!=nil{return TableIncrementalSinkBatchReceipt{},err};defer unlock()
	path:=s.recordPath(key)
	data,err:=os.ReadFile(path)
	if err==nil{
		record,decodeErr:=decodeSinkBatchRecord(data,key);if decodeErr!=nil{return TableIncrementalSinkBatchReceipt{},decodeErr}
		if token<record.FencingToken{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchFenced}
		if hash!=record.PayloadHash{return TableIncrementalSinkBatchReceipt{},ErrTableIncrementalBatchConflict}
		if token>record.FencingToken{record.FencingToken=token;if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkBatchReceipt{},err}}
		return sinkBatchReceipt(record,true),nil
	}
	if !os.IsNotExist(err){return TableIncrementalSinkBatchReceipt{},err}
	record:=tableIncrementalSinkBatchRecord{BatchKey:key,FencingToken:token,PayloadHash:hash,Writes:normalized}
	if err:=s.writeRecord(record);err!=nil{return TableIncrementalSinkBatchReceipt{},err}
	return sinkBatchReceipt(record,false),nil
}

func (s *FileTableIncrementalTransactionalBatchSink) LoadBatch(key string)(TableIncrementalSinkBatchReceipt,[]TableIncrementalSinkWrite,error){
	if s==nil{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch sink is nil")}
	if key==""{return TableIncrementalSinkBatchReceipt{},nil,fmt.Errorf("batch key must not be empty")}
	s.mu.Lock();defer s.mu.Unlock()
	data,err:=os.ReadFile(s.recordPath(key));if err!=nil{return TableIncrementalSinkBatchReceipt{},nil,err}
	record,err:=decodeSinkBatchRecord(data,key);if err!=nil{return TableIncrementalSinkBatchReceipt{},nil,err}
	return sinkBatchReceipt(record,true),cloneSinkWrites(record.Writes),nil
}

func (s *FileTableIncrementalTransactionalBatchSink) recordPath(key string)string{
	sum:=sha256.Sum256([]byte(key));return filepath.Join(s.directory,"sink-batches",hex.EncodeToString(sum[:])+".json")
}
func (s *FileTableIncrementalTransactionalBatchSink) writeRecord(record tableIncrementalSinkBatchRecord)error{
	payload,err:=json.Marshal(record);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(tableIncrementalSinkEnvelope{Version:1,Payload:payload,Checksum:hex.EncodeToString(sum[:])});if err!=nil{return err}
	path:=s.recordPath(record.BatchKey)
	if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{return err}
	file,err:=os.CreateTemp(filepath.Dir(path),".batch-*.tmp");if err!=nil{return err}
	temp:=file.Name();defer os.Remove(temp)
	if err:=file.Chmod(0600);err!=nil{file.Close();return err}
	if _,err:=file.Write(envelope);err!=nil{file.Close();return err}
	if err:=file.Sync();err!=nil{file.Close();return err}
	if err:=file.Close();err!=nil{return err}
	if err:=os.Rename(temp,path);err!=nil{return err}
	dir,err:=os.Open(filepath.Dir(path));if err!=nil{return err};defer dir.Close()
	return dir.Sync()
}

func validateAndHashSinkBatch(key string,token uint64,writes []TableIncrementalSinkWrite)(string,[]TableIncrementalSinkWrite,error){
	if key==""||token==0{return "",nil,fmt.Errorf("batch key and positive fencing token are required")}
	if len(key)>4096{return "",nil,fmt.Errorf("batch key exceeds 4 KiB")}
	if len(writes)==0{return "",nil,fmt.Errorf("sink batch must contain at least one write")}
	if len(writes)>10000{return "",nil,fmt.Errorf("sink batch exceeds 10000 writes")}
	normalized:=cloneSinkWrites(writes)
	sort.Slice(normalized,func(i,j int)bool{return normalized[i].IdempotencyKey<normalized[j].IdempotencyKey})
	seen:=make(map[string]struct{},len(normalized));total:=0
	for _,write:=range normalized{
		if write.IdempotencyKey==""{return "",nil,fmt.Errorf("batch item idempotency key must not be empty")}
		if len(write.IdempotencyKey)>4096{return "",nil,fmt.Errorf("batch item idempotency key exceeds 4 KiB")}
		if _,ok:=seen[write.IdempotencyKey];ok{return "",nil,fmt.Errorf("duplicate idempotency key %q in batch",write.IdempotencyKey)}
		seen[write.IdempotencyKey]=struct{}{}
		total+=len(write.Payload);if total>16*1024*1024{return "",nil,fmt.Errorf("sink batch payload exceeds 16 MiB")}
	}
	encoded,err:=json.Marshal(normalized);if err!=nil{return "",nil,err}
	sum:=sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]),normalized,nil
}
func decodeSinkBatchRecord(data []byte,key string)(tableIncrementalSinkBatchRecord,error){
	if len(data)>32*1024*1024{return tableIncrementalSinkBatchRecord{},fmt.Errorf("sink batch record exceeds size limit")}
	var envelope tableIncrementalSinkEnvelope
	if err:=json.Unmarshal(data,&envelope);err!=nil{return tableIncrementalSinkBatchRecord{},err}
	if envelope.Version!=1{return tableIncrementalSinkBatchRecord{},fmt.Errorf("unsupported sink batch version %d",envelope.Version)}
	sum:=sha256.Sum256(envelope.Payload);if hex.EncodeToString(sum[:])!=envelope.Checksum{return tableIncrementalSinkBatchRecord{},fmt.Errorf("sink batch checksum mismatch")}
	var record tableIncrementalSinkBatchRecord
	if err:=json.Unmarshal(envelope.Payload,&record);err!=nil{return record,err}
	hash,_,err:=validateAndHashSinkBatch(record.BatchKey,record.FencingToken,record.Writes)
	if err!=nil||record.BatchKey!=key||record.FencingToken==0||hash!=record.PayloadHash{return record,fmt.Errorf("sink batch identity or payload hash is invalid")}
	return record,nil
}
func sinkBatchReceipt(record tableIncrementalSinkBatchRecord,duplicate bool)TableIncrementalSinkBatchReceipt{
	return TableIncrementalSinkBatchReceipt{BatchKey:record.BatchKey,FencingToken:record.FencingToken,PayloadHash:record.PayloadHash,Applied:!duplicate,Duplicate:duplicate,Items:len(record.Writes)}
}
func cloneSinkWrites(writes []TableIncrementalSinkWrite)[]TableIncrementalSinkWrite{
	out:=make([]TableIncrementalSinkWrite,len(writes));for i,w:=range writes{out[i]=TableIncrementalSinkWrite{IdempotencyKey:w.IdempotencyKey,Payload:append([]byte(nil),w.Payload...)}};return out
}
func sinkBatchPayloadsEqual(a,b []TableIncrementalSinkWrite)bool{
	if len(a)!=len(b){return false};for i:=range a{if a[i].IdempotencyKey!=b[i].IdempotencyKey||!bytes.Equal(a[i].Payload,b[i].Payload){return false}};return true
}


// ApplyCommittedTableIncrementalTaskResultsAsBatch gathers committed journal
// entries and submits them as one atomic batch. Every entry must carry the
// caller's current fencing token; mixed attempts are rejected.
func ApplyCommittedTableIncrementalTaskResultsAsBatch(results TableIncrementalTaskResultStore, sink TableIncrementalTransactionalBatchSink, batchKey string, fencingToken uint64, idempotencyKeys []string) (TableIncrementalSinkBatchReceipt, error) {
	if results == nil || sink == nil { return TableIncrementalSinkBatchReceipt{}, fmt.Errorf("task result store and batch sink are required") }
	if batchKey == "" || fencingToken == 0 || len(idempotencyKeys) == 0 { return TableIncrementalSinkBatchReceipt{}, fmt.Errorf("batch key, positive fencing token, and result keys are required") }
	writes := make([]TableIncrementalSinkWrite, 0, len(idempotencyKeys))
	seen := make(map[string]struct{}, len(idempotencyKeys))
	for _, key := range idempotencyKeys {
		if _, ok := seen[key]; ok { return TableIncrementalSinkBatchReceipt{}, fmt.Errorf("duplicate task result key %q", key) }
		seen[key] = struct{}{}
		record, err := results.Load(key)
		if err != nil { return TableIncrementalSinkBatchReceipt{}, err }
		if record.State != TableIncrementalTaskResultCommitted { return TableIncrementalSinkBatchReceipt{}, fmt.Errorf("task result %q is not committed", key) }
		if record.FencingToken != fencingToken { return TableIncrementalSinkBatchReceipt{}, ErrTableIncrementalBatchFenced }
		writes = append(writes, TableIncrementalSinkWrite{IdempotencyKey: key, Payload: append([]byte(nil), record.Result...)})
	}
	return sink.ApplyBatch(batchKey, fencingToken, writes)
}
