package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	Owners []resourceRecoveryTaskConsumerFenceOwnerRecord `json:"owners"`
	Effects []ResourceRecoveryTaskConsumerFencedEffect `json:"effects"`
}

// FileResourceRecoveryTaskConsumerFencedEffectStore is a restart-persistent
// single-process fencing authority and idempotent effect sink. One instance
// serializes all operations and atomically replaces its snapshot file. It is
// not a cross-process CAS store; do not share its path between processes.
type FileResourceRecoveryTaskConsumerFencedEffectStore struct {
	mu sync.Mutex
	path string
	owners map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken
	effects map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect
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
	data, err := os.ReadFile(absolute)
	if err != nil && !os.IsNotExist(err) { return nil, fmt.Errorf("read fenced effect store: %w", err) }
	if err == nil {
		if err := os.Chmod(absolute, 0600); err != nil { return nil, fmt.Errorf("secure fenced effect store: %w", err) }
		var snapshot resourceRecoveryTaskConsumerFenceFile
		if err := json.Unmarshal(data, &snapshot); err != nil { return nil, fmt.Errorf("decode fenced effect store: %w", err) }
		if snapshot.Version != 1 { return nil, fmt.Errorf("unsupported fenced effect store version %d", snapshot.Version) }
		for _, record := range snapshot.Owners {
			token := record.Token
			if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return nil, fmt.Errorf("invalid persisted owner token: %w", err) }
			key := resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID}
			if _, exists := s.owners[key]; exists { return nil, fmt.Errorf("duplicate persisted owner for group %q task %q", token.GroupID, token.TaskID) }
			s.owners[key] = token
		}
		for _, effect := range snapshot.Effects {
			if effect.GroupID == "" || effect.TaskID == "" || effect.EffectID == "" { return nil, fmt.Errorf("invalid persisted effect identity") }
			token := ResourceRecoveryTaskConsumerOwnershipToken{
				GroupID:effect.GroupID, ConsumerID:effect.ConsumerID, TaskID:effect.TaskID,
				AssignmentEpoch:effect.AssignmentEpoch, MemberGeneration:effect.MemberGeneration,
				LeaseGeneration:effect.LeaseGeneration,
			}
			if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return nil, fmt.Errorf("invalid persisted effect owner: %w", err) }
			if sha256.Sum256(effect.Payload) != effect.PayloadHash { return nil, fmt.Errorf("persisted effect payload hash mismatch") }
			key := resourceRecoveryTaskConsumerEffectKey{groupID:effect.GroupID, taskID:effect.TaskID, effectID:effect.EffectID}
			if _, exists := s.effects[key]; exists { return nil, fmt.Errorf("duplicate persisted effect %q", effect.EffectID) }
			s.effects[key] = cloneResourceRecoveryTaskConsumerFencedEffect(effect)
		}
		for key, effect := range s.effects {
			owner, ok := s.owners[resourceRecoveryTaskConsumerTaskKey{groupID:key.groupID, taskID:key.taskID}]
			if !ok || owner.ConsumerID != effect.ConsumerID || owner.AssignmentEpoch < effect.AssignmentEpoch ||
				(owner.AssignmentEpoch == effect.AssignmentEpoch && (owner.MemberGeneration < effect.MemberGeneration || owner.LeaseGeneration < effect.LeaseGeneration)) {
				return nil, fmt.Errorf("persisted effect has no compatible ownership history")
			}
		}
	}
	return s, nil
}

func cloneResourceRecoveryTaskConsumerFencedEffect(in ResourceRecoveryTaskConsumerFencedEffect) ResourceRecoveryTaskConsumerFencedEffect {
	out := in
	out.Payload = append([]byte(nil), in.Payload...)
	return out
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) ActivateOwnership(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken) error {
	if s == nil { return fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return fmt.Errorf("nil fenced effect context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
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
	if err := s.persist(ctx, nextOwners, s.effects); err != nil { return err }
	s.owners = nextOwners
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
	if err := s.persist(ctx, s.owners, nextEffects); err != nil { return err }
	s.effects = nextEffects
	return nil
}

func (s *FileResourceRecoveryTaskConsumerFencedEffectStore) GetEffect(groupID, taskID, effectID string) (ResourceRecoveryTaskConsumerFencedEffect, bool) {
	if s == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false }
	s.mu.Lock()
	defer s.mu.Unlock()
	effect, ok := s.effects[resourceRecoveryTaskConsumerEffectKey{groupID:groupID, taskID:taskID, effectID:effectID}]
	if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false }
	return cloneResourceRecoveryTaskConsumerFencedEffect(effect), true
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
	snapshot := resourceRecoveryTaskConsumerFenceFile{Version:1, Owners:make([]resourceRecoveryTaskConsumerFenceOwnerRecord,0,len(owners)), Effects:make([]ResourceRecoveryTaskConsumerFencedEffect,0,len(effects))}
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
	if _,err:=tmp.Write(data); err!=nil { _=tmp.Close(); return fmt.Errorf("write fenced effect store: %w",err) }
	if err:=tmp.Sync(); err!=nil { _=tmp.Close(); return fmt.Errorf("sync fenced effect store: %w",err) }
	if err:=tmp.Close(); err!=nil { return fmt.Errorf("close fenced effect store: %w",err) }
	if err:=ctx.Err(); err!=nil { return err }
	if err:=replaceRecoveryTaskStoreFile(tmpName,s.path); err!=nil { return fmt.Errorf("install fenced effect store: %w",err) }
	if directory,err:=os.Open(dir); err==nil { _=directory.Sync(); _=directory.Close() }
	return nil
}

var (
	_ ResourceRecoveryTaskConsumerOwnershipActivator = (*FileResourceRecoveryTaskConsumerFencedEffectStore)(nil)
	_ ResourceRecoveryTaskConsumerFencedEffectStore = (*FileResourceRecoveryTaskConsumerFencedEffectStore)(nil)
)
