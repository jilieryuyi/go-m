package runtime

import (
	"errors"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"
)

// TableIncrementalExecutionActionReceipt is durable evidence that one recovery
// action reached the transactional sink. It does not imply scheduler success.
type TableIncrementalExecutionActionReceipt struct {
	Version int `json:"version"`
	RunID string `json:"runId"`
	PlanID string `json:"planId"`
	PlanNodeID string `json:"planNodeId"`
	IdempotencyKey string `json:"idempotencyKey"`
	PayloadHash string `json:"payloadHash"`
	Sink TableIncrementalSinkReceipt `json:"sink"`
	RecordedAt time.Time `json:"recordedAt"`
}

// TableIncrementalExecutionActionReceiptStore persists immutable action receipts.
type TableIncrementalExecutionActionReceiptStore interface {
	SaveActionReceipt(receipt TableIncrementalExecutionActionReceipt) error
	LoadActionReceipt(runID, planID, idempotencyKey string) (TableIncrementalExecutionActionReceipt, error)
}

type MemoryTableIncrementalExecutionActionReceiptStore struct {
	mu sync.RWMutex
	receipts map[string]TableIncrementalExecutionActionReceipt
}

func NewMemoryTableIncrementalExecutionActionReceiptStore() *MemoryTableIncrementalExecutionActionReceiptStore {
	return &MemoryTableIncrementalExecutionActionReceiptStore{receipts: make(map[string]TableIncrementalExecutionActionReceipt)}
}

func actionReceiptKey(runID, planID, key string) string {
	return runID + "\x00" + planID + "\x00" + key
}

func validateActionReceipt(r TableIncrementalExecutionActionReceipt) error {
	if r.Version != 1 || r.RunID == "" || !validAuditSnapshotDigest(r.PlanID) ||
		r.PlanNodeID == "" || r.IdempotencyKey == "" ||
		!validAuditSnapshotDigest(r.PayloadHash) || r.RecordedAt.IsZero() {
		return fmt.Errorf("recovery action receipt identity is invalid")
	}
	if r.Sink.IdempotencyKey != r.IdempotencyKey ||
		r.Sink.PayloadHash != r.PayloadHash || r.Sink.FencingToken == 0 ||
		r.Sink.Applied == r.Sink.Duplicate {
		return fmt.Errorf("recovery action receipt does not match sink receipt")
	}
	return nil
}

func cloneActionReceipt(r TableIncrementalExecutionActionReceipt) TableIncrementalExecutionActionReceipt {
	return r
}

func (s *MemoryTableIncrementalExecutionActionReceiptStore) SaveActionReceipt(r TableIncrementalExecutionActionReceipt) error {
	if s == nil { return fmt.Errorf("action receipt store is nil") }
	if err := validateActionReceipt(r); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.receipts == nil { s.receipts = make(map[string]TableIncrementalExecutionActionReceipt) }
	key := actionReceiptKey(r.RunID, r.PlanID, r.IdempotencyKey)
	if old, ok := s.receipts[key]; ok {
		if !reflect.DeepEqual(old, r) { return fmt.Errorf("recovery action receipt is immutable") }
		return nil
	}
	s.receipts[key] = cloneActionReceipt(r)
	return nil
}

func (s *MemoryTableIncrementalExecutionActionReceiptStore) LoadActionReceipt(runID, planID, key string) (TableIncrementalExecutionActionReceipt, error) {
	if s == nil { return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt store is nil") }
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.receipts[actionReceiptKey(runID, planID, key)]
	if !ok { return TableIncrementalExecutionActionReceipt{}, os.ErrNotExist }
	return cloneActionReceipt(r), nil
}

type FileTableIncrementalExecutionActionReceiptStore struct {
	mu sync.Mutex
	directory string
}

type actionReceiptEnvelope struct {
	Version int `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Checksum string `json:"checksum"`
}

const maxActionReceiptBytes = 1024 * 1024

func NewFileTableIncrementalExecutionActionReceiptStore(directory string) (*FileTableIncrementalExecutionActionReceiptStore, error) {
	if directory == "" { return nil, fmt.Errorf("action receipt directory must not be empty") }
	return &FileTableIncrementalExecutionActionReceiptStore{directory: filepath.Clean(directory)}, nil
}

func (s *FileTableIncrementalExecutionActionReceiptStore) receiptPath(runID, planID, key string) string {
	identity := sha256.Sum256([]byte(actionReceiptKey(runID, planID, key)))
	return filepath.Join(s.directory, "recovery-action-receipts", hex.EncodeToString(identity[:])+".json")
}

func (s *FileTableIncrementalExecutionActionReceiptStore) SaveActionReceipt(r TableIncrementalExecutionActionReceipt) error {
	if s == nil { return fmt.Errorf("action receipt store is nil") }
	if err := validateActionReceipt(r); err != nil { return err }
	payload, err := json.Marshal(r)
	if err != nil { return fmt.Errorf("marshal action receipt: %w", err) }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(actionReceiptEnvelope{Version: 1, Payload: payload, Checksum: hex.EncodeToString(sum[:])})
	if err != nil { return err }
	if len(data) > maxActionReceiptBytes { return fmt.Errorf("action receipt exceeds size limit") }

	s.mu.Lock()
	defer s.mu.Unlock()
	base := &TableIncrementalExecutionFileStore{directory: s.directory}
	unlock, err := base.acquireRunLock("recovery-action-receipt:" + actionReceiptKey(r.RunID, r.PlanID, r.IdempotencyKey))
	if err != nil { return err }
	defer unlock()

	path := s.receiptPath(r.RunID, r.PlanID, r.IdempotencyKey)
	if old, readErr := os.ReadFile(path); readErr == nil {
		existing, decodeErr := decodeActionReceipt(old)
		if decodeErr != nil { return decodeErr }
		if !reflect.DeepEqual(existing, r) { return fmt.Errorf("recovery action receipt is immutable") }
		return nil
	} else if !errors.Is(readErr, os.ErrNotExist) { return readErr }

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil { return err }
	file, err := os.CreateTemp(filepath.Dir(path), ".action-receipt-*.tmp")
	if err != nil { return err }
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0600); err != nil { file.Close(); return err }
	if _, err := file.Write(data); err != nil { file.Close(); return err }
	if err := file.Sync(); err != nil { file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	if err := os.Rename(temp, path); err != nil {
		old, readErr := os.ReadFile(path)
		if readErr == nil && string(old) == string(data) { return nil }
		return fmt.Errorf("publish action receipt: %w", err)
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil { return err }
	return syncOpenedDirectory(dir)
}

func (s *FileTableIncrementalExecutionActionReceiptStore) LoadActionReceipt(runID, planID, key string) (TableIncrementalExecutionActionReceipt, error) {
	if s == nil { return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt store is nil") }
	if runID == "" || !validAuditSnapshotDigest(planID) || key == "" {
		return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt lookup identity is invalid")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.receiptPath(runID, planID, key))
	if err != nil { return TableIncrementalExecutionActionReceipt{}, err }
	r, err := decodeActionReceipt(data)
	if err != nil { return TableIncrementalExecutionActionReceipt{}, err }
	if r.RunID != runID || r.PlanID != planID || r.IdempotencyKey != key {
		return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt lookup identity mismatch")
	}
	return r, nil
}

func decodeActionReceipt(data []byte) (TableIncrementalExecutionActionReceipt, error) {
	if len(data) > maxActionReceiptBytes { return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt exceeds size limit") }
	var envelope actionReceiptEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil { return TableIncrementalExecutionActionReceipt{}, err }
	if envelope.Version != 1 { return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("unsupported action receipt envelope version %d", envelope.Version) }
	sum := sha256.Sum256(envelope.Payload)
	if hex.EncodeToString(sum[:]) != envelope.Checksum { return TableIncrementalExecutionActionReceipt{}, fmt.Errorf("action receipt checksum mismatch") }
	var r TableIncrementalExecutionActionReceipt
	if err := json.Unmarshal(envelope.Payload, &r); err != nil { return r, err }
	if err := validateActionReceipt(r); err != nil { return r, err }
	return r, nil
}
