package automation

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var ErrTaskNotFound = errors.New("task not found")

type Store interface {
	List() ([]Task, error)
	Get(id string) (Task, error)
	Save(task Task) error
}

type FileStore struct {
	path string
	mu   sync.Mutex
}

func NewFileStore(path string) *FileStore { return &FileStore{path: path} }

func (s *FileStore) readLocked() (map[string]Task, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Task{}, nil
	}
	if err != nil { return nil, err }
	var tasks map[string]Task
	if err := json.Unmarshal(data, &tasks); err != nil { return nil, err }
	if tasks == nil { tasks = map[string]Task{} }
	return tasks, nil
}

func (s *FileStore) writeLocked(tasks map[string]Task) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil { return err }
	data, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil { return err }
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil { return err }
	if _, err = f.Write(data); err != nil { _ = f.Close(); return err }
	if err = f.Sync(); err != nil { _ = f.Close(); return err }
	if err = f.Close(); err != nil { return err }
	return os.Rename(tmp, s.path)
}

func (s *FileStore) List() ([]Task, error) {
	s.mu.Lock(); defer s.mu.Unlock()
	tasks, err := s.readLocked(); if err != nil { return nil, err }
	out := make([]Task, 0, len(tasks)); for _, t := range tasks { out = append(out, t) }
	return out, nil
}

func (s *FileStore) Get(id string) (Task, error) {
	s.mu.Lock(); defer s.mu.Unlock()
	tasks, err := s.readLocked(); if err != nil { return Task{}, err }
	t, ok := tasks[id]; if !ok { return Task{}, ErrTaskNotFound }; return t, nil
}

func (s *FileStore) Save(task Task) error {
	s.mu.Lock(); defer s.mu.Unlock()
	tasks, err := s.readLocked(); if err != nil { return err }
	tasks[task.ID] = task
	return s.writeLocked(tasks)
}
