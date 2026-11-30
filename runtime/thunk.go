package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrCyclicThunk indicates that forcing a thunk already active in the current
// evaluation chain would create a recursive value dependency.
var ErrCyclicThunk = errors.New("cyclic thunk evaluation")

// ErrInvalidThunk indicates that a thunk has no evaluator.
var ErrInvalidThunk = errors.New("thunk evaluator is nil")

type thunkState uint8

const (
	thunkPending thunkState = iota
	thunkEvaluating
	thunkEvaluated
	thunkFailed
)

// EvaluationContext tracks the active thunk chain for one logical evaluation.
// A context may be passed through nested evaluator calls, but should not be
// shared by independent goroutines.
type EvaluationContext struct {
	mu          sync.Mutex
	active      map[*Thunk]bool
	hostContext context.Context
}

// NewEvaluationContext creates an empty evaluation-chain context.
func NewEvaluationContext() *EvaluationContext {
	return NewEvaluationContextWithContext(context.Background())
}

// NewEvaluationContextWithContext creates an evaluation chain bound to a
// host cancellation/deadline context.
func NewEvaluationContextWithContext(hostContext context.Context) *EvaluationContext {
	if hostContext == nil {
		hostContext = context.Background()
	}
	return &EvaluationContext{active: make(map[*Thunk]bool), hostContext: hostContext}
}

// HostContext returns the cancellation/deadline context supplied by the host.
func (c *EvaluationContext) HostContext() context.Context {
	if c == nil || c.hostContext == nil {
		return context.Background()
	}
	return c.hostContext
}

func (c *EvaluationContext) enter(thunk *Thunk) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil {
		c.active = make(map[*Thunk]bool)
	}
	if c.active[thunk] {
		return false
	}
	c.active[thunk] = true
	return true
}

func (c *EvaluationContext) leave(thunk *Thunk) {
	c.mu.Lock()
	delete(c.active, thunk)
	c.mu.Unlock()
}

// ThunkEvaluator computes a value on first demand. The same evaluation
// context must be forwarded to nested Force calls to detect recursive cycles.
type ThunkEvaluator func(context *EvaluationContext) (Value, error)

// Thunk is a thread-safe, memoizing delayed computation. Concurrent callers
// share one evaluation and receive the same cached value or error.
type Thunk struct {
	mu        sync.Mutex
	cond      *sync.Cond
	state     thunkState
	evaluator ThunkEvaluator
	value     Value
	err       error
}

// NewThunk creates a pending delayed computation.
func NewThunk(evaluator ThunkEvaluator) *Thunk {
	t := &Thunk{evaluator: evaluator}
	t.cond = sync.NewCond(&t.mu)
	return t
}

// Force evaluates the thunk at most once. Errors are memoized as well as
// successful values. Panics are recovered and cached as evaluation errors.
func (t *Thunk) Force(context *EvaluationContext) (Value, error) {
	if t == nil {
		return Value{}, ErrInvalidThunk
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if !context.enter(t) {
		return Value{}, ErrCyclicThunk
	}
	defer context.leave(t)

	t.mu.Lock()
	for t.state == thunkEvaluating {
		t.cond.Wait()
	}
	switch t.state {
	case thunkEvaluated:
		value := t.value
		t.mu.Unlock()
		return value, nil
	case thunkFailed:
		err := t.err
		t.mu.Unlock()
		return Value{}, err
	case thunkPending:
		if t.evaluator == nil {
			t.state = thunkFailed
			t.err = ErrInvalidThunk
			t.cond.Broadcast()
			t.mu.Unlock()
			return Value{}, ErrInvalidThunk
		}
		t.state = thunkEvaluating
		evaluator := t.evaluator
		t.mu.Unlock()

		value, err := evaluateThunk(evaluator, context)

		t.mu.Lock()
		if err != nil {
			t.state = thunkFailed
			t.err = err
		} else {
			t.state = thunkEvaluated
			t.value = value
		}
		t.evaluator = nil
		t.cond.Broadcast()
		t.mu.Unlock()
		return value, err
	default:
		t.mu.Unlock()
		return Value{}, fmt.Errorf("invalid thunk state")
	}
}

func evaluateThunk(evaluator ThunkEvaluator, context *EvaluationContext) (value Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			err = fmt.Errorf("thunk evaluator panic: %v", recovered)
		}
	}()
	return evaluator(context)
}
