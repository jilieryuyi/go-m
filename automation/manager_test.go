package automation

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestTaskLifecycleAndRecovery(t *testing.T) {
	store := NewFileStore(filepath.Join(t.TempDir(), "tasks.json"))
	m := NewManager(store)
	task, err := m.Create("implement browser automation")
	if err != nil { t.Fatal(err) }
	if _, err = m.Transition(task.ID, StateLocating, nil); err != nil { t.Fatal(err) }
	if _, err = m.Transition(task.ID, StateCreating, nil); err != nil { t.Fatal(err) }
	if _, err = m.Transition(task.ID, StateSending, nil); err != nil { t.Fatal(err) }
	recovered, err := m.Recover()
	if err != nil { t.Fatal(err) }
	if len(recovered) != 1 || recovered[0].State != StateInterrupted { t.Fatalf("unexpected recovery: %#v", recovered) }
	got, err := store.Get(task.ID)
	if err != nil { t.Fatal(err) }
	if got.State != StateInterrupted { t.Fatalf("state = %s", got.State) }
}

func TestRejectsInvalidTransition(t *testing.T) {
	task := Task{State: StateQueued}
	if err := task.Transition(StateRunning, task.CreatedAt); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition, got %v", err)
	}
}
