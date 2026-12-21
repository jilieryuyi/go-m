package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jilieryuyi/go-m/automation"
)

const maxFrameSize = 1 << 20

type request struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	TaskID  string `json:"taskId,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
	State   automation.TaskState `json:"state,omitempty"`
	Event   *pageEvent `json:"event,omitempty"`
}

type pageEvent struct {
	Type           string `json:"type"`
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId,omitempty"`
	Text           string `json:"text,omitempty"`
	Error          string `json:"error,omitempty"`
}

type response struct {
	ID    string          `json:"id,omitempty"`
	OK    bool            `json:"ok"`
	Task  *automation.Task `json:"task,omitempty"`
	Tasks []automation.Task `json:"tasks,omitempty"`
	Error string          `json:"error,omitempty"`
}

func main() {
	path := os.Getenv("GO_M_TASK_STORE")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil { fatal(err) }
		path = filepath.Join(dir, "go-m", "tasks.json")
	}
	store := automation.NewFileStore(path)
	manager := automation.NewManager(store)
	for {
		req, err := readRequest(os.Stdin)
		if errors.Is(err, io.EOF) { return }
		if err != nil { fatal(err) }
		res := handle(manager, store, req)
		if err := writeResponse(os.Stdout, res); err != nil { fatal(err) }
	}
}

func readRequest(r io.Reader) (request, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil { return request{}, err }
	size := binary.LittleEndian.Uint32(header[:])
	if size == 0 || size > maxFrameSize { return request{}, fmt.Errorf("invalid native message size: %d", size) }
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil { return request{}, err }
	var req request
	if err := json.Unmarshal(data, &req); err != nil { return request{}, err }
	return req, nil
}

func writeResponse(w io.Writer, value response) error {
	data, err := json.Marshal(value); if err != nil { return err }
	if len(data) > maxFrameSize { return fmt.Errorf("response exceeds native message limit") }
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil { return err }
	_, err = w.Write(data)
	return err
}

func handle(m *automation.Manager, store automation.Store, req request) response {
	res := response{ID:req.ID, OK:false}
	switch req.Type {
	case "task.create":
		t, err := m.Create(req.Prompt)
		if err != nil { res.Error = err.Error(); return res }
		res.Task, res.OK = &t, true
	case "task.ensure":
		if strings.TrimSpace(req.TaskID) == "" || strings.TrimSpace(req.Prompt) == "" {
			res.Error = "taskId and prompt are required"; return res
		}
		t, err := store.Get(req.TaskID)
		if errors.Is(err, automation.ErrTaskNotFound) {
			now := time.Now()
			t = automation.Task{ID:req.TaskID, Prompt:req.Prompt, State:automation.StateQueued, CreatedAt:now, UpdatedAt:now}
			err = store.Save(t)
		}
		if err != nil { res.Error = err.Error(); return res }
		res.Task, res.OK = &t, true
	case "task.list":
		tasks, err := store.List()
		if err != nil { res.Error = err.Error(); return res }
		res.Tasks, res.OK = tasks, true
	case "task.recover":
		tasks, err := m.Recover()
		if err != nil { res.Error = err.Error(); return res }
		res.Tasks, res.OK = tasks, true
	case "task.transition":
		t, err := m.Transition(req.TaskID, req.State, nil)
		if err != nil { res.Error = err.Error(); return res }
		res.Task, res.OK = &t, true
	case "event":
		if req.Event == nil || req.Event.TaskID == "" { res.Error = "event.taskId is required"; return res }
		t, err := store.Get(req.Event.TaskID)
		if err != nil { res.Error = err.Error(); return res }
		t.LastEvent = req.Event.Type
		if req.Event.ConversationID != "" { t.ConversationID = req.Event.ConversationID }
		if req.Event.Type == "response.chunk" || req.Event.Type == "response.completed" { t.LastResponse = req.Event.Text }
		if req.Event.Type == "page.error" { t.LastError = req.Event.Error }
		var next automation.TaskState
		switch req.Event.Type {
		case "page.ready":
			if t.State == automation.StateQueued || t.State == automation.StateInterrupted { next = automation.StateLocating }
		case "chat.ready":
			if t.State == automation.StateLocating { next = automation.StateSending }
		case "message.already_present":
			if t.State == automation.StateLocating || t.State == automation.StateSending { next = automation.StateRunning }
		case "message.sent":
			if t.State == automation.StateSending { next = automation.StateRunning }
		case "response.completed":
			if t.State == automation.StateRunning { next = automation.StateVerifying }
		case "page.error":
			if !t.Terminal() && t.State != automation.StateInterrupted { next = automation.StateFailed }
		}
		if next != "" {
			if err := t.Transition(next, time.Now()); err != nil { res.Error = err.Error(); return res }
		} else { t.UpdatedAt = time.Now() }
		if err := store.Save(t); err != nil { res.Error = err.Error(); return res }
		res.Task, res.OK = &t, true
	default:
		res.Error = "unsupported request type: " + req.Type
	}
	return res
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "go-m-native-host:", err)
	os.Exit(1)
}
