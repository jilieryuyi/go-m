package automation

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

var ErrEmptyPrompt = errors.New("task prompt is empty")

type Manager struct {
	store Store
	mu sync.Mutex
	now func() time.Time
}

func NewManager(store Store) *Manager {
	return &Manager{store: store, now: time.Now}
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil { return "", err }
	return hex.EncodeToString(b[:]), nil
}

func (m *Manager) Create(prompt string) (Task, error) {
	if strings.TrimSpace(prompt) == "" { return Task{}, ErrEmptyPrompt }
	id, err := newID(); if err != nil { return Task{}, err }
	now := m.now()
	t := Task{ID:id, Prompt:prompt, State:StateQueued, CreatedAt:now, UpdatedAt:now}
	m.mu.Lock(); defer m.mu.Unlock()
	if err := m.store.Save(t); err != nil { return Task{}, err }
	return t, nil
}

func (m *Manager) Transition(id string, next TaskState, mutate func(*Task)) (Task, error) {
	m.mu.Lock(); defer m.mu.Unlock()
	t, err := m.store.Get(id); if err != nil { return Task{}, err }
	if err := t.Transition(next, m.now()); err != nil { return Task{}, err }
	if mutate != nil { mutate(&t) }
	if err := m.store.Save(t); err != nil { return Task{}, err }
	return t, nil
}

// Recover marks non-terminal in-flight work as interrupted. It never resends a
// prompt automatically: the caller must reconcile the tab and conversation first.
func (m *Manager) Recover() ([]Task, error) {
	m.mu.Lock(); defer m.mu.Unlock()
	tasks, err := m.store.List(); if err != nil { return nil, err }
	recovered := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		if t.Terminal() || t.State == StateQueued || t.State == StateInterrupted { continue }
		t.State = StateInterrupted
		t.LastError = "process restarted; reconcile browser state before resuming"
		t.UpdatedAt = m.now()
		if err := m.store.Save(t); err != nil { return nil, err }
		recovered = append(recovered, t)
	}
	return recovered, nil
}
