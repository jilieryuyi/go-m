package runtime

import (
	"errors"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type resourceRecoveryTaskConsumerFenceOwnerRecord struct {
	Token ResourceRecoveryTaskConsumerOwnershipToken `json:"token"`
}

type resourceRecoveryTaskConsumerFenceFile struct {
	Version int `json:"version"`
	Revision uint64 `json:"revision"`
	Owners []resourceRecoveryTaskConsumerFenceOwnerRecord `json:"owners"`
	Effects []ResourceRecoveryTaskConsumerFencedEffect `json:"effects"`
}

// FileResourceRecoveryTaskConsumerFencedEffectStore is a restart-persistent
// cross-process fencing authority and idempotent effect sink for local filesystems.
// Operations take an atomic lock-directory claim, reload the latest revision,
// and atomically replace the snapshot. Stale lock directories fail closed and
// require operator inspection; network filesystem semantics are not guaranteed.
type FileResourceRecoveryTaskConsumerFencedEffectStore struct {
	mu sync.Mutex
	path string
	owners map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken
	effects map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect
	revision uint64
}

func NewFileResourceRecoveryTaskConsumerFencedEffectStore(path string) (*FileResourceRecoveryTaskConsumerFencedEffectStore, error) {
	if path == "" { return nil, fmt.Errorf("fenced effect store path must not be empty") }
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, fmt.Errorf("resolve fenced effect store path: %w", err) }
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { return nil, fmt.Errorf("create fenced effect store directory: %w", err) }
	s := &FileResourceRecoveryTaskConsumerFencedEffectStore{
		path:absolute,
		owners:make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken),
		effects:make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect),
	}
	initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(initCtx, absolute+".lock")
	if err != nil { return nil, err }
	defer lock.release()
	if err := s.refreshFromDisk(); err != nil { return nil, err }
	return s, nil
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) ActivateOwnership(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken) error {
	if s == nil { return fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return fmt.Errorf("nil fenced effect context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return err }
	defer lock.release()
	if err := s.refreshFromDisk(); err != nil { return err }
	if err := ctx.Err(); err != nil { return err }
	key := resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID}
	current, exists := s.owners[key]
	if exists {
		if token.AssignmentEpoch < current.AssignmentEpoch { return fmt.Errorf("ownership assignment epoch cannot move backwards") }
		if token.AssignmentEpoch == current.AssignmentEpoch {
			if token.ConsumerID != current.ConsumerID { return fmt.Errorf("task owner cannot change within assignment epoch %d", token.AssignmentEpoch) }
			if token.MemberGeneration < current.MemberGeneration { return fmt.Errorf("member generation cannot move backwards") }
			if token.LeaseGeneration < current.LeaseGeneration { return fmt.Errorf("lease generation cannot move backwards") }
			if token.MemberGeneration == current.MemberGeneration && token.LeaseGeneration == current.LeaseGeneration { return nil }
		}
	}
	nextOwners := make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken, len(s.owners)+1)
	for k, v := range s.owners { nextOwners[k] = v }
	nextOwners[key] = token
	if err := s.persist(ctx, nextOwners, s.effects); err != nil {
		if refreshErr := s.refreshFromDisk(); refreshErr != nil { return fmt.Errorf("%w; refresh after ambiguous persistence: %v", err, refreshErr) }
		return err
	}
	s.owners = nextOwners
	s.revision++
	return nil
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) CommitFenced(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken, effectID string, payload []byte) error {
	if s == nil { return fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return fmt.Errorf("nil fenced effect context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if effectID == "" { return fmt.Errorf("effect ID must not be empty") }
	hash := sha256.Sum256(payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	lock, err := acquireResourceRecoveryTaskConsumerFenceFileLock(ctx, s.path+".lock")
	if err != nil { return err }
	defer lock.release()
	if err := s.refreshFromDisk(); err != nil { return err }
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.owners[resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID}]
	if !ok || current != token { return fmt.Errorf("stale task ownership token") }
	key := resourceRecoveryTaskConsumerEffectKey{groupID:token.GroupID, taskID:token.TaskID, effectID:effectID}
	if previous, exists := s.effects[key]; exists {
		if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) { return fmt.Errorf("effect ID %q was already committed with different payload", effectID) }
		return nil
	}
	nextEffects := make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect, len(s.effects)+1)
	for k, v := range s.effects { nextEffects[k] = v }
	nextEffects[key] = ResourceRecoveryTaskConsumerFencedEffect{
		GroupID:token.GroupID, TaskID:token.TaskID, EffectID:effectID,
		ConsumerID:token.ConsumerID, AssignmentEpoch:token.AssignmentEpoch,
		MemberGeneration:token.MemberGeneration, LeaseGeneration:token.LeaseGeneration,
		Payload:append([]byte(nil), payload...), PayloadHash:hash, CommittedAt:time.Now(),
	}
	if err := s.persist(ctx, s.owners, nextEffects); err != nil {
		if refreshErr := s.refreshFromDisk(); refreshErr != nil { return fmt.Errorf("%w; refresh after ambiguous persistence: %v", err, refreshErr) }
		return err
	}
	s.effects = nextEffects
	s.revision++
	return nil
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) GetEffectContext(ctx context.Context, groupID, taskID, effectID string) (ResourceRecoveryTaskConsumerFencedEffect, bool, error) {
	if s == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("nil fenced effect context") }
	if err:=ctx.Err(); err!=nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	if groupID=="" || taskID=="" || effectID=="" { return ResourceRecoveryTaskConsumerFencedEffect{}, false, fmt.Errorf("effect lookup identity must not be empty") }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,s.path+".lock")
	if err!=nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	defer lock.release()
	if err:=s.refreshFromDisk(); err!=nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false, err }
	effect,ok:=s.effects[resourceRecoveryTaskConsumerEffectKey{groupID:groupID,taskID:taskID,effectID:effectID}]
	if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false, nil }
	return cloneResourceRecoveryTaskConsumerFencedEffect(effect),true,nil
}

// GetEffect preserves the legacy no-error lookup API. Call GetEffectContext
// when callers need to distinguish a missing record from a failed disk refresh.
func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) GetEffect(groupID, taskID, effectID string) (ResourceRecoveryTaskConsumerFencedEffect, bool) {
	effect,ok,_:=s.GetEffectContext(context.Background(),groupID,taskID,effectID)
	return effect,ok
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) persist(
	ctx context.Context,
	owners map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken,
	effects map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect,
) error {
	ownerKeys := make([]resourceRecoveryTaskConsumerTaskKey, 0, len(owners))
	for key := range owners { ownerKeys = append(ownerKeys, key) }
	sort.Slice(ownerKeys, func(i,j int) bool {
		if ownerKeys[i].groupID != ownerKeys[j].groupID { return ownerKeys[i].groupID < ownerKeys[j].groupID }
		return ownerKeys[i].taskID < ownerKeys[j].taskID
	})
	if s.revision == ^uint64(0) {
		return fmt.Errorf("fenced effect store revision overflow")
	}
	snapshot := resourceRecoveryTaskConsumerFenceFile{Version:2, Revision:s.revision+1, Owners:make([]resourceRecoveryTaskConsumerFenceOwnerRecord,0,len(owners)), Effects:make([]ResourceRecoveryTaskConsumerFencedEffect,0,len(effects))}
	for _, key := range ownerKeys { snapshot.Owners = append(snapshot.Owners, resourceRecoveryTaskConsumerFenceOwnerRecord{Token:owners[key]}) }
	effectKeys := make([]resourceRecoveryTaskConsumerEffectKey,0,len(effects))
	for key := range effects { effectKeys=append(effectKeys,key) }
	sort.Slice(effectKeys,func(i,j int) bool {
		a,b:=effectKeys[i],effectKeys[j]
		if a.groupID!=b.groupID { return a.groupID<b.groupID }
		if a.taskID!=b.taskID { return a.taskID<b.taskID }
		return a.effectID<b.effectID
	})
	for _, key := range effectKeys { snapshot.Effects=append(snapshot.Effects,cloneResourceRecoveryTaskConsumerFencedEffect(effects[key])) }
	data,err:=json.MarshalIndent(snapshot,"","  ")
	if err!=nil { return fmt.Errorf("encode fenced effect store: %w",err) }
	if err:=ctx.Err(); err!=nil { return err }
	dir:=filepath.Dir(s.path)
	tmp,err:=os.CreateTemp(dir,".fenced-effects-*.tmp")
	if err!=nil { return fmt.Errorf("create fenced effect temporary file: %w",err) }
	tmpName:=tmp.Name()
	defer os.Remove(tmpName)
	if err:=tmp.Chmod(0600); err!=nil { _=tmp.Close(); return fmt.Errorf("secure fenced effect temporary file: %w",err) }
	n,err:=tmp.Write(data)
	if err!=nil { _=tmp.Close(); return fmt.Errorf("write fenced effect store: %w",err) }
	if n!=len(data) { _=tmp.Close(); return fmt.Errorf("write fenced effect store: %w",io.ErrShortWrite) }
	if err:=tmp.Sync(); err!=nil { _=tmp.Close(); return fmt.Errorf("sync fenced effect store: %w",err) }
	if err:=tmp.Close(); err!=nil { return fmt.Errorf("close fenced effect store: %w",err) }
	if err:=ctx.Err(); err!=nil { return err }
	if err:=replaceRecoveryTaskStoreFile(tmpName,s.path); err!=nil { return fmt.Errorf("install fenced effect store: %w",err) }
	if err:=syncDirectoryPath(dir);err!=nil { return fmt.Errorf("sync fenced effect directory: %w",err) }
	return nil
}

var (
	_ ResourceRecoveryTaskConsumerOwnershipActivator = (*FileResourceRecoveryTaskConsumerFencedEffectStore)(nil)
	_ ResourceRecoveryTaskConsumerFencedEffectStore = (*FileResourceRecoveryTaskConsumerFencedEffectStore)(nil)
)


type resourceRecoveryTaskConsumerFenceProcessLock struct {
	gate chan struct{}
	refs int
}

var resourceRecoveryTaskConsumerFenceProcessLockRegistry = struct {
	sync.Mutex
	locks map[string]*resourceRecoveryTaskConsumerFenceProcessLock
}{locks: make(map[string]*resourceRecoveryTaskConsumerFenceProcessLock)}

type resourceRecoveryTaskConsumerFenceFileLock struct {
	path        string
	processLock *resourceRecoveryTaskConsumerFenceProcessLock
}

func retainResourceRecoveryTaskConsumerFenceProcessLock(path string) *resourceRecoveryTaskConsumerFenceProcessLock {
	resourceRecoveryTaskConsumerFenceProcessLockRegistry.Lock()
	defer resourceRecoveryTaskConsumerFenceProcessLockRegistry.Unlock()

	lock := resourceRecoveryTaskConsumerFenceProcessLockRegistry.locks[path]
	if lock == nil {
		lock = &resourceRecoveryTaskConsumerFenceProcessLock{gate: make(chan struct{}, 1)}
		resourceRecoveryTaskConsumerFenceProcessLockRegistry.locks[path] = lock
	}
	lock.refs++
	return lock
}

func releaseResourceRecoveryTaskConsumerFenceProcessLock(path string, lock *resourceRecoveryTaskConsumerFenceProcessLock) {
	if lock == nil {
		return
	}
	<-lock.gate
	resourceRecoveryTaskConsumerFenceProcessLockRegistry.Lock()
	lock.refs--
	if lock.refs == 0 {
		delete(resourceRecoveryTaskConsumerFenceProcessLockRegistry.locks, path)
	}
	resourceRecoveryTaskConsumerFenceProcessLockRegistry.Unlock()
}

func acquireResourceRecoveryTaskConsumerFenceFileLock(ctx context.Context, path string) (*resourceRecoveryTaskConsumerFenceFileLock, error) {
	if ctx == nil {
		return nil, fmt.Errorf("nil fence lock context")
	}
	lockPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve fence file lock path: %w", err)
	}
	processLock := retainResourceRecoveryTaskConsumerFenceProcessLock(lockPath)
	select {
	case processLock.gate <- struct{}{}:
	case <-ctx.Done():
		resourceRecoveryTaskConsumerFenceProcessLockRegistry.Lock()
		processLock.refs--
		if processLock.refs == 0 {
			delete(resourceRecoveryTaskConsumerFenceProcessLockRegistry.locks, lockPath)
		}
		resourceRecoveryTaskConsumerFenceProcessLockRegistry.Unlock()
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		releaseResourceRecoveryTaskConsumerFenceProcessLock(lockPath, processLock)
		return nil, err
	}

	for {
		err := os.Mkdir(lockPath, 0700)
		if err == nil {
			return &resourceRecoveryTaskConsumerFenceFileLock{path: lockPath, processLock: processLock}, nil
		}
		if !errors.Is(err, os.ErrExist) && !isLockDirectoryContention(err) {
			releaseResourceRecoveryTaskConsumerFenceProcessLock(lockPath, processLock)
			return nil, fmt.Errorf("claim fence file lock: %w", err)
		}
		select {
		case <-ctx.Done():
			releaseResourceRecoveryTaskConsumerFenceProcessLock(lockPath, processLock)
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (l *resourceRecoveryTaskConsumerFenceFileLock) release() {
	if l == nil {
		return
	}
	_ = os.Remove(l.path)
	releaseResourceRecoveryTaskConsumerFenceProcessLock(l.path, l.processLock)
	l.processLock = nil
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) refreshFromDisk() error {
	owners := make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken)
	effects := make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect)
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { s.owners=owners; s.effects=effects; s.revision=0; return nil }
		return fmt.Errorf("read fenced effect store: %w", err)
	}
	if err := os.Chmod(s.path,0600); err != nil { return fmt.Errorf("secure fenced effect store: %w",err) }
	var snapshot resourceRecoveryTaskConsumerFenceFile
	if err:=json.Unmarshal(data,&snapshot); err!=nil { return fmt.Errorf("decode fenced effect store: %w",err) }
	if snapshot.Version!=1 && snapshot.Version!=2 { return fmt.Errorf("unsupported fenced effect store version %d",snapshot.Version) }
	for _, record := range snapshot.Owners {
		token:=record.Token
		if err:=validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err!=nil { return fmt.Errorf("invalid persisted owner token: %w",err) }
		key:=resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID,taskID:token.TaskID}
		if _,ok:=owners[key]; ok { return fmt.Errorf("duplicate persisted owner for group %q task %q",token.GroupID,token.TaskID) }
		owners[key]=token
	}
	for _, effect := range snapshot.Effects {
		if effect.GroupID=="" || effect.TaskID=="" || effect.EffectID=="" { return fmt.Errorf("invalid persisted effect identity") }
		token:=ResourceRecoveryTaskConsumerOwnershipToken{GroupID:effect.GroupID,ConsumerID:effect.ConsumerID,TaskID:effect.TaskID,AssignmentEpoch:effect.AssignmentEpoch,MemberGeneration:effect.MemberGeneration,LeaseGeneration:effect.LeaseGeneration}
		if err:=validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err!=nil { return fmt.Errorf("invalid persisted effect owner: %w",err) }
		if sha256.Sum256(effect.Payload)!=effect.PayloadHash { return fmt.Errorf("persisted effect payload hash mismatch") }
		key:=resourceRecoveryTaskConsumerEffectKey{groupID:effect.GroupID,taskID:effect.TaskID,effectID:effect.EffectID}
		if _,ok:=effects[key]; ok { return fmt.Errorf("duplicate persisted effect %q",effect.EffectID) }
		effects[key]=cloneResourceRecoveryTaskConsumerFencedEffect(effect)
	}
	for key,effect:=range effects {
		owner,ok:=owners[resourceRecoveryTaskConsumerTaskKey{groupID:key.groupID,taskID:key.taskID}]
		if !ok || owner.AssignmentEpoch<effect.AssignmentEpoch || (owner.AssignmentEpoch==effect.AssignmentEpoch && (owner.ConsumerID!=effect.ConsumerID || owner.MemberGeneration<effect.MemberGeneration || owner.LeaseGeneration<effect.LeaseGeneration)) {
			return fmt.Errorf("persisted effect has no compatible ownership history")
		}
	}
	s.owners=owners; s.effects=effects; s.revision=snapshot.Revision
	return nil
}


// Revision returns the latest durable fencing snapshot revision.
func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) Revision(ctx context.Context) (uint64, error) {
	if s == nil { return 0, fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return 0, fmt.Errorf("nil fenced effect context") }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,s.path+".lock")
	if err!=nil { return 0,err }
	defer lock.release()
	if err:=s.refreshFromDisk(); err!=nil { return 0,err }
	return s.revision,nil
}

// ActivateOwnershipIfRevision performs a revision-checked ownership update.
// The expected revision is compared after acquiring the inter-process lock and
// reloading the durable snapshot, so independent store instances cannot both
// win the same expected revision.
func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) ActivateOwnershipIfRevision(
	ctx context.Context,
	expectedRevision uint64,
	token ResourceRecoveryTaskConsumerOwnershipToken,
) (uint64,error) {
	if s==nil { return 0,fmt.Errorf("nil fenced effect store") }
	if ctx==nil { return 0,fmt.Errorf("nil fenced effect context") }
	if err:=ctx.Err(); err!=nil { return 0,err }
	if err:=validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err!=nil { return 0,err }
	s.mu.Lock()
	defer s.mu.Unlock()
	lock,err:=acquireResourceRecoveryTaskConsumerFenceFileLock(ctx,s.path+".lock")
	if err!=nil { return 0,err }
	defer lock.release()
	if err:=s.refreshFromDisk(); err!=nil { return 0,err }
	if s.revision!=expectedRevision { return s.revision,fmt.Errorf("fence revision conflict: expected %d, actual %d",expectedRevision,s.revision) }
	key:=resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID,taskID:token.TaskID}
	current,exists:=s.owners[key]
	if exists {
		if token.AssignmentEpoch<current.AssignmentEpoch { return s.revision,fmt.Errorf("ownership assignment epoch cannot move backwards") }
		if token.AssignmentEpoch==current.AssignmentEpoch {
			if token.ConsumerID!=current.ConsumerID { return s.revision,fmt.Errorf("task owner cannot change within assignment epoch %d",token.AssignmentEpoch) }
			if token.MemberGeneration<current.MemberGeneration { return s.revision,fmt.Errorf("member generation cannot move backwards") }
			if token.LeaseGeneration<current.LeaseGeneration { return s.revision,fmt.Errorf("lease generation cannot move backwards") }
			if token.MemberGeneration==current.MemberGeneration && token.LeaseGeneration==current.LeaseGeneration { return s.revision,nil }
		}
	}
	next:=make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken,len(s.owners)+1)
	for k,v:=range s.owners { next[k]=v }
	next[key]=token
	if err:=s.persist(ctx,next,s.effects); err!=nil {
		if refreshErr:=s.refreshFromDisk(); refreshErr!=nil { return s.revision,fmt.Errorf("%w; refresh after ambiguous persistence: %v",err,refreshErr) }
		return s.revision,err
	}
	s.owners=next
	s.revision++
	return s.revision,nil
}
