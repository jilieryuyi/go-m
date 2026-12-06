package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
)

var (
	ErrInvalidHostExecutor = errors.New("invalid host executor")
	ErrDuplicateHost       = errors.New("host executor already registered")
	ErrUnknownHost         = errors.New("host executor not registered")
	ErrHostRegistryClosed  = errors.New("host registry is closed")
)

// HostCall is the immutable-by-convention request passed to an external host.
// Arguments are already evaluated M values; lazy M values remain owned by the
// runtime and are not implicitly materialized by this boundary.
type HostCall struct {
	Function     string
	Arguments    []Value
	Capabilities []string
	Evaluation   *EvaluationContext
}

// HostExecutor implements one external execution backend (for example, an
// RPC bridge to Python or Node.js). Implementations must honor ctx cancellation.
type HostExecutor interface {
	Execute(ctx context.Context, call HostCall) (Value, error)
}

// HostRegistryCloser is optionally implemented by executors that own resources.
type HostRegistryCloser interface {
	Close() error
}

type hostEntry struct {
	executor     HostExecutor
	capabilities map[string]struct{}
}

// HostFunctionSpec describes one M-visible function backed by a registered
// HostExecutor. Capabilities are checked against the executor's grants before
// any native registry mutation takes place.
type HostFunctionSpec struct {
	FunctionName string
	ExecutorName string
	Parameters   []NativeParameter
	Capabilities []string
}

// HostRegistry owns named host executors and closes registered resources once.
type HostRegistry struct {
	mu       sync.RWMutex
	entries  map[string]hostEntry
	closed   bool
	inflight sync.WaitGroup
	closeDone chan struct{}
	closeErr error
}

func NewHostRegistry() *HostRegistry {
	return &HostRegistry{entries: make(map[string]hostEntry), closeDone: make(chan struct{})}
}

// Register adds an executor under a stable name and declares the capabilities
// it is allowed to receive. Capabilities are checked when creating a function.
func (r *HostRegistry) Register(name string, executor HostExecutor, capabilities ...string) error {
	if r == nil || name == "" || executor == nil {
		return ErrInvalidHostExecutor
	}
	allowed := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if capability == "" {
			return fmt.Errorf("%w: empty capability", ErrInvalidHostExecutor)
		}
		if _, exists := allowed[capability]; exists {
			return fmt.Errorf("%w: duplicate capability %q", ErrInvalidHostExecutor, capability)
		}
		allowed[capability] = struct{}{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrHostRegistryClosed
	}
	if r.entries == nil {
		r.entries = make(map[string]hostEntry)
	}
	if _, exists := r.entries[name]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateHost, name)
	}
	r.entries[name] = hostEntry{executor: executor, capabilities: allowed}
	return nil
}

// Function creates a NativeFunction adapter for a registered executor. Every
// requested capability must have been granted at registration time.
func (r *HostRegistry) Function(functionName, executorName string, parameters []NativeParameter, capabilities ...string) (*NativeFunction, error) {
	if r == nil || functionName == "" || executorName == "" {
		return nil, ErrInvalidHostExecutor
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return nil, ErrHostRegistryClosed
	}
	return r.functionLocked(functionName, executorName, parameters, capabilities)
}

// functionLocked creates an adapter while the caller holds r.mu for reading.
// This keeps the selected executor alive through a batch registration and
// prevents Close from racing the transition into NativeRegistry.
func (r *HostRegistry) functionLocked(functionName, executorName string, parameters []NativeParameter, capabilities []string) (*NativeFunction, error) {
	if functionName == "" || executorName == "" {
		return nil, ErrInvalidHostExecutor
	}
	entry, exists := r.entries[executorName]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrUnknownHost, executorName)
	}
	requested := append([]string(nil), capabilities...)
	seen := make(map[string]struct{}, len(requested))
	for _, capability := range requested {
		if capability == "" {
			return nil, fmt.Errorf("%w: empty requested capability", ErrInvalidHostExecutor)
		}
		if _, duplicate := seen[capability]; duplicate {
			return nil, fmt.Errorf("%w: duplicate requested capability %q", ErrInvalidHostExecutor, capability)
		}
		seen[capability] = struct{}{}
		if _, allowed := entry.capabilities[capability]; !allowed {
			return nil, fmt.Errorf("host %q does not grant capability %q", executorName, capability)
		}
	}
	return &NativeFunction{
		Name:       functionName,
		Parameters: cloneNativeParameters(parameters),
		Contextual: func(arguments []Value, evaluation *EvaluationContext) (Value, error) {
			r.mu.Lock()
			if r.closed {
				r.mu.Unlock()
				return Value{}, ErrHostRegistryClosed
			}
			r.inflight.Add(1)
			r.mu.Unlock()
			defer r.inflight.Done()
			if evaluation == nil {
				evaluation = NewEvaluationContext()
			}
			hostContext := evaluation.HostContext()
			if err := hostContext.Err(); err != nil {
				return Value{}, err
			}
			call := HostCall{
				Function:     functionName,
				Arguments:    append([]Value(nil), arguments...),
				Capabilities: append([]string(nil), requested...),
				Evaluation:   evaluation,
			}
			value, err := executeHostSafely(entry.executor, hostContext, call)
			if err != nil {
				return Value{}, fmt.Errorf("host %s function %s: %w", executorName, functionName, err)
			}
			return value, nil
		},
	}, nil
}

// RegisterNativeFunctions builds and atomically registers a batch of host-backed
// M functions. The HostRegistry read lock spans adapter construction and the
// NativeRegistry commit, so Close cannot shut down an executor halfway through
// a successful registration. Any invalid spec or NativeRegistry conflict
// leaves the target registry unchanged.
func (r *HostRegistry) RegisterNativeFunctions(target *NativeRegistry, specs []HostFunctionSpec) error {
	if r == nil || target == nil {
		return ErrInvalidHostExecutor
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return ErrHostRegistryClosed
	}
	functions := make([]*NativeFunction, len(specs))
	seenNames := make(map[string]struct{}, len(specs))
	for index, spec := range specs {
		if spec.FunctionName == "" || spec.ExecutorName == "" {
			return fmt.Errorf("%w: host function spec at index %d has an empty name", ErrInvalidHostExecutor, index)
		}
		if _, duplicate := seenNames[spec.FunctionName]; duplicate {
			return fmt.Errorf("%w: duplicate host function name %q", ErrDuplicateNative, spec.FunctionName)
		}
		seenNames[spec.FunctionName] = struct{}{}
		function, err := r.functionLocked(spec.FunctionName, spec.ExecutorName, spec.Parameters, spec.Capabilities)
		if err != nil {
			return fmt.Errorf("host function spec %q: %w", spec.FunctionName, err)
		}
		functions[index] = function
	}
	return target.RegisterBatch(functions)
}

func executeHostSafely(executor HostExecutor, context context.Context, call HostCall) (value Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = Value{}
			err = fmt.Errorf("host executor panic: %v", recovered)
		}
	}()
	return executor.Execute(context, call)
}

// Close prevents new registrations/functions and closes all registered
// executors that implement io.Closer. It is safe to call more than once.
func (r *HostRegistry) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.closed {
		done := r.closeDone
		r.mu.Unlock()
		if done != nil {
			<-done
		}
		r.mu.RLock()
		err := r.closeErr
		r.mu.RUnlock()
		return err
	}
	r.closed = true
	if r.closeDone == nil {
		r.closeDone = make(chan struct{})
	}
	done := r.closeDone
	entries := make([]hostEntry, 0, len(r.entries))
	for _, entry := range r.entries {
		entries = append(entries, entry)
	}
	r.mu.Unlock()

	// Registration is now closed, so no new calls can increment inflight.
	r.inflight.Wait()

	var closeErrors []error
	for _, entry := range entries {
		if closer, ok := entry.executor.(io.Closer); ok {
			if err := closer.Close(); err != nil {
				closeErrors = append(closeErrors, err)
			}
		}
	}
	closeErr := errors.Join(closeErrors...)
	r.mu.Lock()
	r.closeErr = closeErr
	close(done)
	r.mu.Unlock()
	return closeErr
}
