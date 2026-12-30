package automation

import (
	"errors"
	"fmt"
	"time"
)

type TaskState string

const (
	StateQueued      TaskState = "queued"
	StateLocating    TaskState = "locating_chat"
	StateCreating    TaskState = "creating_chat"
	StateOpening     TaskState = "opening_chat"
	StateSending     TaskState = "sending"
	StateRunning     TaskState = "running"
	StateVerifying   TaskState = "verifying"
	StateCompleted   TaskState = "completed"
	StateFailed      TaskState = "failed"
	StateInterrupted TaskState = "interrupted"
)

var ErrInvalidTransition = errors.New("invalid task state transition")

type Task struct {
	ID             string    `json:"id"`
	Prompt         string    `json:"prompt"`
	State          TaskState `json:"state"`
	ConversationID string    `json:"conversationId,omitempty"`
	TabID          int       `json:"tabId,omitempty"`
	Attempt        int       `json:"attempt"`
	LastError      string    `json:"lastError,omitempty"`
	LastEvent      string    `json:"lastEvent,omitempty"`
	LastResponse   string    `json:"lastResponse,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (t Task) Terminal() bool {
	return t.State == StateCompleted || t.State == StateFailed
}

func CanTransition(from, to TaskState) bool {
	allowed := map[TaskState]map[TaskState]bool{
		StateQueued:      {StateLocating: true, StateFailed: true},
		StateLocating:    {StateCreating: true, StateOpening: true, StateFailed: true, StateInterrupted: true},
		StateCreating:    {StateSending: true, StateFailed: true, StateInterrupted: true},
		StateOpening:     {StateSending: true, StateFailed: true, StateInterrupted: true},
		StateSending:     {StateRunning: true, StateFailed: true, StateInterrupted: true},
		StateRunning:     {StateVerifying: true, StateFailed: true, StateInterrupted: true},
		StateVerifying:   {StateCompleted: true, StateRunning: true, StateFailed: true, StateInterrupted: true},
		StateInterrupted: {StateQueued: true, StateLocating: true, StateFailed: true},
	}
	return allowed[from][to]
}

func (t *Task) Transition(next TaskState, now time.Time) error {
	if !CanTransition(t.State, next) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, t.State, next)
	}
	t.State = next
	t.UpdatedAt = now
	return nil
}
