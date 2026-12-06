package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ResourceRecoveryTaskConsumerCoordinationSnapshot is one atomic durable
// boundary for group state, leases, task owners, and committed effects.
type ResourceRecoveryTaskConsumerCoordinationSnapshot struct {
	Revision uint64 `json:"revision"`
	Groups map[string]ResourceRecoveryTaskConsumerGroupState `json:"groups"`
	Leases map[string]ResourceRecoveryTaskEventConsumerLease `json:"leases"`
	Owners []ResourceRecoveryTaskConsumerOwnershipToken `json:"owners"`
	Effects []ResourceRecoveryTaskConsumerFencedEffect `json:"effects"`
}

// ResourceRecoveryTaskConsumerCoordinationStore atomically replaces the whole
// coordination snapshot using a single global revision.
type ResourceRecoveryTaskConsumerCoordinationStore interface {
	Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshot, error)
	CompareAndSwap(ctx context.Context, expectedRevision uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshot) error
}

func cloneResourceRecoveryTaskConsumerCoordinationSnapshot(in ResourceRecoveryTaskConsumerCoordinationSnapshot) ResourceRecoveryTaskConsumerCoordinationSnapshot {
	out:=in
	out.Groups=make(map[string]ResourceRecoveryTaskConsumerGroupState,len(in.Groups))
	for id,state:=range in.Groups { out.Groups[id]=cloneResourceRecoveryTaskConsumerGroupState(state) }
	out.Leases=make(map[string]ResourceRecoveryTaskEventConsumerLease,len(in.Leases))
	for id,lease:=range in.Leases { out.Leases[id]=lease }
	out.Owners=append([]ResourceRecoveryTaskConsumerOwnershipToken(nil),in.Owners...)
	out.Effects=make([]ResourceRecoveryTaskConsumerFencedEffect,len(in.Effects))
	for i,effect:=range in.Effects { out.Effects[i]=cloneResourceRecoveryTaskConsumerFencedEffect(effect) }
	return out
}

func validateResourceRecoveryTaskConsumerCoordinationSnapshot(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot) error {
	if snapshot.Groups==nil || snapshot.Leases==nil { return fmt.Errorf("coordination groups and leases maps must not be nil") }
	for id,state:=range snapshot.Groups {
		if id=="" || id!=state.GroupID { return fmt.Errorf("coordination group key mismatch %q",id) }
		if err:=validateResourceRecoveryTaskConsumerGroupState(state); err!=nil { return fmt.Errorf("invalid group %q: %w",id,err) }
	}
	for id,lease:=range snapshot.Leases {
		if id=="" || lease.GroupID!=id || lease.ConsumerID=="" || lease.Generation==0 { return fmt.Errorf("invalid coordination lease %q",id) }
	}
	owners:=make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken,len(snapshot.Owners))
	for _,token:=range snapshot.Owners {
		if err:=validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err!=nil { return fmt.Errorf("invalid coordination owner: %w",err) }
		key:=resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID,taskID:token.TaskID}
		if _,ok:=owners[key]; ok { return fmt.Errorf("duplicate coordination owner for group %q task %q",token.GroupID,token.TaskID) }
		owners[key]=token
		group,ok:=snapshot.Groups[token.GroupID]
		if !ok { return fmt.Errorf("owner references missing consumer group %q",token.GroupID) }
		member,ok:=group.Members[token.ConsumerID]
		if !ok || member.Generation!=token.MemberGeneration { return fmt.Errorf("owner references missing or stale group member %q",token.ConsumerID) }
		lease,ok:=snapshot.Leases[token.GroupID]
		if !ok || lease.ConsumerID!=token.ConsumerID || lease.Generation!=token.LeaseGeneration { return fmt.Errorf("owner references missing or stale group lease %q",token.GroupID) }
	}
	effects:=make(map[resourceRecoveryTaskConsumerEffectKey]struct{},len(snapshot.Effects))
	for _,effect:=range snapshot.Effects {
		token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:effect.GroupID,ConsumerID:effect.ConsumerID,TaskID:effect.TaskID,AssignmentEpoch:effect.AssignmentEpoch,MemberGeneration:effect.MemberGeneration,LeaseGeneration:effect.LeaseGeneration}
		if err:=validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err!=nil || effect.EffectID=="" { return fmt.Errorf("invalid coordination effect identity") }
		if sha256.Sum256(effect.Payload)!=effect.PayloadHash { return fmt.Errorf("coordination effect payload hash mismatch") }
		key:=resourceRecoveryTaskConsumerEffectKey{groupID:effect.GroupID,taskID:effect.TaskID,effectID:effect.EffectID}
		if _,ok:=effects[key]; ok { return fmt.Errorf("duplicate coordination effect %q",effect.EffectID) }
		effects[key]=struct{}{}
		owner,ok:=owners[resourceRecoveryTaskConsumerTaskKey{groupID:effect.GroupID,taskID:effect.TaskID}]
		if !ok || owner.AssignmentEpoch<effect.AssignmentEpoch || (owner.AssignmentEpoch==effect.AssignmentEpoch && (owner.ConsumerID!=effect.ConsumerID || owner.MemberGeneration<effect.MemberGeneration || owner.LeaseGeneration<effect.LeaseGeneration)) {
			return fmt.Errorf("coordination effect has no compatible owner history")
		}
	}
	return nil
}

// MemoryResourceRecoveryTaskConsumerCoordinationStore is the atomic in-memory
// reference implementation of the unified coordination transaction boundary.
type MemoryResourceRecoveryTaskConsumerCoordinationStore struct {
	mu sync.RWMutex
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot
}

func NewMemoryResourceRecoveryTaskConsumerCoordinationStore() *MemoryResourceRecoveryTaskConsumerCoordinationStore {
	return &MemoryResourceRecoveryTaskConsumerCoordinationStore{snapshot:ResourceRecoveryTaskConsumerCoordinationSnapshot{Groups:map[string]ResourceRecoveryTaskConsumerGroupState{},Leases:map[string]ResourceRecoveryTaskEventConsumerLease{},Owners:[]ResourceRecoveryTaskConsumerOwnershipToken{},Effects:[]ResourceRecoveryTaskConsumerFencedEffect{}}}
}

func (s *MemoryResourceRecoveryTaskConsumerCoordinationStore) Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshot,error) {
	if s==nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},fmt.Errorf("nil coordination store") }
	if ctx==nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},fmt.Errorf("nil coordination context") }
	if err:=ctx.Err(); err!=nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},err }
	s.mu.RLock(); defer s.mu.RUnlock()
	return cloneResourceRecoveryTaskConsumerCoordinationSnapshot(s.snapshot),nil
}

func (s *MemoryResourceRecoveryTaskConsumerCoordinationStore) CompareAndSwap(ctx context.Context, expected uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshot) error {
	if s==nil { return fmt.Errorf("nil coordination store") }
	if ctx==nil { return fmt.Errorf("nil coordination context") }
	if err:=ctx.Err(); err!=nil { return err }
	if err:=validateResourceRecoveryTaskConsumerCoordinationSnapshot(next); err!=nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	if err:=ctx.Err(); err!=nil { return err }
	if s.snapshot.Revision!=expected { return fmt.Errorf("coordination revision conflict: expected %d, actual %d",expected,s.snapshot.Revision) }
	if expected == ^uint64(0) { return fmt.Errorf("coordination revision overflow: cannot advance beyond %d", expected) }
	if next.Revision!=expected+1 { return fmt.Errorf("next coordination revision must equal expected revision plus one") }
	s.snapshot=cloneResourceRecoveryTaskConsumerCoordinationSnapshot(next)
	return nil
}

type resourceRecoveryTaskConsumerCoordinationFile struct {
	Version int `json:"version"`
	Snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot `json:"snapshot"`
}

// FileResourceRecoveryTaskConsumerCoordinationStore persists every coordination
// domain in one snapshot and one atomic replacement. Locking is local-filesystem
// only; stale lock directories require operator inspection.
type FileResourceRecoveryTaskConsumerCoordinationStore struct {
	mu sync.Mutex
	path string
	snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot
}

func NewFileResourceRecoveryTaskConsumerCoordinationStore(path string) (*FileResourceRecoveryTaskConsumerCoordinationStore,error) {
	if path=="" { return nil,fmt.Errorf("coordination store path must not be empty") }
	absolute,err:=filepath.Abs(path); if err!=nil { return nil,fmt.Errorf("resolve coordination store path: %w",err) }
	if err:=os.MkdirAll(filepath.Dir(absolute),0700); err!=nil { return nil,fmt.Errorf("create coordination store directory: %w",err) }
	s:=&FileResourceRecoveryTaskConsumerCoordinationStore{path:absolute,snapshot:ResourceRecoveryTaskConsumerCoordinationSnapshot{Groups:map[string]ResourceRecoveryTaskConsumerGroupState{},Leases:map[string]ResourceRecoveryTaskEventConsumerLease{},Owners:[]ResourceRecoveryTaskConsumerOwnershipToken{},Effects:[]ResourceRecoveryTaskConsumerFencedEffect{}}}
	ctx,cancel:=context.WithTimeout(context.Background(),5_000_000_000); defer cancel()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,absolute+".lock"); if err!=nil { return nil,err }; defer lock.release()
	if err:=s.refreshLocked(); err!=nil { return nil,err }
	return s,nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStore) refreshLocked() error {
	data,err:=os.ReadFile(s.path)
	if os.IsNotExist(err) { s.snapshot=ResourceRecoveryTaskConsumerCoordinationSnapshot{Groups:map[string]ResourceRecoveryTaskConsumerGroupState{},Leases:map[string]ResourceRecoveryTaskEventConsumerLease{},Owners:[]ResourceRecoveryTaskConsumerOwnershipToken{},Effects:[]ResourceRecoveryTaskConsumerFencedEffect{}}; return nil }
	if err!=nil { return fmt.Errorf("read coordination snapshot: %w",err) }
	if err:=os.Chmod(s.path,0600); err!=nil { return fmt.Errorf("secure coordination snapshot: %w",err) }
	var file resourceRecoveryTaskConsumerCoordinationFile
	if err:=json.Unmarshal(data,&file); err!=nil { return fmt.Errorf("decode coordination snapshot: %w",err) }
	if file.Version!=1 { return fmt.Errorf("unsupported coordination snapshot version %d",file.Version) }
	if err:=validateResourceRecoveryTaskConsumerCoordinationSnapshot(file.Snapshot); err!=nil { return fmt.Errorf("invalid coordination snapshot: %w",err) }
	s.snapshot=cloneResourceRecoveryTaskConsumerCoordinationSnapshot(file.Snapshot)
	return nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStore) Load(ctx context.Context) (ResourceRecoveryTaskConsumerCoordinationSnapshot,error) {
	if s==nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},fmt.Errorf("nil coordination store") }
	if ctx==nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},fmt.Errorf("nil coordination context") }
	s.mu.Lock(); defer s.mu.Unlock()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,s.path+".lock"); if err!=nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},err }; defer lock.release()
	if err:=s.refreshLocked(); err!=nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},err }
	if err:=ctx.Err(); err!=nil { return ResourceRecoveryTaskConsumerCoordinationSnapshot{},err }
	return cloneResourceRecoveryTaskConsumerCoordinationSnapshot(s.snapshot),nil
}


func syncResourceRecoveryTaskConsumerCoordinationDirectory(dir string) error {
	directory, err := os.Open(dir)
	if err != nil { return fmt.Errorf("open coordination snapshot directory: %w", err) }
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		return fmt.Errorf("sync coordination snapshot directory: %w", err)
	}
	if err := directory.Close(); err != nil { return fmt.Errorf("close coordination snapshot directory: %w", err) }
	return nil
}

func (s *FileResourceRecoveryTaskConsumerCoordinationStore) CompareAndSwap(ctx context.Context, expected uint64, next ResourceRecoveryTaskConsumerCoordinationSnapshot) error {
	if s==nil { return fmt.Errorf("nil coordination store") }
	if ctx==nil { return fmt.Errorf("nil coordination context") }
	if err:=ctx.Err(); err!=nil { return err }
	if err:=validateResourceRecoveryTaskConsumerCoordinationSnapshot(next); err!=nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,s.path+".lock"); if err!=nil { return err }; defer lock.release()
	if err:=s.refreshLocked(); err!=nil { return err }
	if s.snapshot.Revision!=expected { return fmt.Errorf("coordination revision conflict: expected %d, actual %d",expected,s.snapshot.Revision) }
	if expected == ^uint64(0) { return fmt.Errorf("coordination revision overflow: cannot advance beyond %d", expected) }
	if next.Revision!=expected+1 { return fmt.Errorf("next coordination revision must equal expected revision plus one") }
	if err:=ctx.Err(); err!=nil { return err }
	file:=resourceRecoveryTaskConsumerCoordinationFile{Version:1,Snapshot:cloneResourceRecoveryTaskConsumerCoordinationSnapshot(next)}
	data,err:=json.MarshalIndent(file,"","  "); if err!=nil { return fmt.Errorf("encode coordination snapshot: %w",err) }
	dir:=filepath.Dir(s.path)
	tmp,err:=os.CreateTemp(dir,".consumer-coordination-*.tmp"); if err!=nil { return fmt.Errorf("create coordination temporary file: %w",err) }
	tmpName:=tmp.Name(); defer os.Remove(tmpName)
	if err:=tmp.Chmod(0600); err!=nil { _=tmp.Close(); return fmt.Errorf("secure coordination temporary file: %w",err) }
	written,err:=tmp.Write(data); if err!=nil { _=tmp.Close(); return fmt.Errorf("write coordination snapshot: %w",err) }; if written!=len(data) { _=tmp.Close(); return fmt.Errorf("write coordination snapshot: %w",io.ErrShortWrite) }
	if err:=tmp.Sync(); err!=nil { _=tmp.Close(); return fmt.Errorf("sync coordination snapshot: %w",err) }
	if err:=tmp.Close(); err!=nil { return fmt.Errorf("close coordination snapshot: %w",err) }
	if err:=ctx.Err(); err!=nil { return err }
	if err:=replaceRecoveryTaskStoreFile(tmpName,s.path); err!=nil { return fmt.Errorf("install coordination snapshot: %w",err) }
	s.snapshot=cloneResourceRecoveryTaskConsumerCoordinationSnapshot(next)
	if err:=syncResourceRecoveryTaskConsumerCoordinationDirectory(dir); err!=nil { return fmt.Errorf("coordination snapshot was installed at revision %d but directory durability is uncertain: %w",next.Revision,err) }
	return nil
}

func sortedResourceRecoveryTaskConsumerCoordinationGroups(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshot) []string {
	ids:=make([]string,0,len(snapshot.Groups)); for id:=range snapshot.Groups { ids=append(ids,id) }; sort.Strings(ids); return ids
}

var (
	_ ResourceRecoveryTaskConsumerCoordinationStore = (*MemoryResourceRecoveryTaskConsumerCoordinationStore)(nil)
	_ ResourceRecoveryTaskConsumerCoordinationStore = (*FileResourceRecoveryTaskConsumerCoordinationStore)(nil)
)
