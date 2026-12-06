package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"sync"
	"time"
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

type hostGeneration struct {
	id        uint64
	name      string
	executor  HostExecutor
	inflight    int
	retired     bool
	drained     chan struct{}
	nextCallID  uint64
	activeCalls map[uint64]context.CancelFunc
	closeOnce   sync.Once
	closeErr       error
	totalCalls     uint64
	successes      uint64
	failures       uint64
	cancellations  uint64
	totalDuration  time.Duration
}

type hostEntry struct {
	generation   *hostGeneration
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

// HostExecutorStatus is a point-in-time snapshot of one executor generation.
type HostExecutorStatus struct {
	Name       string
	Generation uint64
	State      string
	InFlight   int
}

// HostExecutorMetrics is an immutable point-in-time counter snapshot.
type HostExecutorMetrics struct {
	Name           string
	Generation     uint64
	State          string
	TotalCalls     uint64
	ActiveCalls    int
	Successes      uint64
	Failures       uint64
	Cancellations  uint64
	TotalDuration  time.Duration
	AverageDuration time.Duration
}

// HostRegistry owns named host executors and closes registered resources once.
type HostRegistry struct {
	mu             sync.RWMutex
	entries        map[string]hostEntry
	installations  map[uint64]map[string]struct{}
	generations    map[uint64]*hostGeneration
	metricHistory       map[uint64]HostExecutorMetrics
	metricsHistoryLimit int
	nextGeneration      uint64
	closed         bool
	shutdownOnce   sync.Once
	inflight       sync.WaitGroup
	closeDone      chan struct{}
	closeErr       error
}

func NewHostRegistry() *HostRegistry {
	return &HostRegistry{
		entries:     make(map[string]hostEntry),
		generations: make(map[uint64]*hostGeneration),
		metricHistory: make(map[uint64]HostExecutorMetrics),
		metricsHistoryLimit: 128,
		closeDone:   make(chan struct{}),
	}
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
	if r.executorInUseLocked(executor) {
		return fmt.Errorf("%w: executor instance is already owned by this registry", ErrInvalidHostExecutor)
	}
	generation := r.newGenerationLocked(name, executor)
	r.entries[name] = hostEntry{generation: generation, capabilities: allowed}
	return nil
}

// newGenerationLocked creates a generation while r.mu is held.
func (r *HostRegistry) newGenerationLocked(name string, executor HostExecutor) *hostGeneration {
	r.nextGeneration++
	generation := &hostGeneration{
		id:       r.nextGeneration,
		name:     name,
		executor: executor,
		drained:  make(chan struct{}),
	}
	if r.generations == nil {
		r.generations = make(map[uint64]*hostGeneration)
	}
	r.generations[generation.id] = generation
	return generation
}

// ExecutorGeneration returns the active generation for a registered host.
func (r *HostRegistry) ExecutorGeneration(name string) (uint64, error) {
	if r == nil {
		return 0, ErrUnknownHost
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return 0, ErrHostRegistryClosed
	}
	entry, ok := r.entries[name]
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrUnknownHost, name)
	}
	return entry.generation.id, nil
}

// ReplaceExecutor publishes a new generation and waits until the old one drains.
func (r *HostRegistry) ReplaceExecutor(name string, executor HostExecutor, capabilities ...string) error {
	return r.ReplaceExecutorContext(context.Background(), name, executor, capabilities...)
}

// ReplaceExecutorContext publishes a new executor generation. If ctx is
// canceled while old calls are still running, the new generation remains
// active and old-generation cleanup continues in the background.
func (r *HostRegistry) ReplaceExecutorContext(ctx context.Context, name string, executor HostExecutor, capabilities ...string) error {
	if r == nil || name == "" || executor == nil {
		return ErrInvalidHostExecutor
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	requested := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if capability == "" {
			return fmt.Errorf("%w: empty capability", ErrInvalidHostExecutor)
		}
		if _, exists := requested[capability]; exists {
			return fmt.Errorf("%w: duplicate capability %q", ErrInvalidHostExecutor, capability)
		}
		requested[capability] = struct{}{}
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ErrHostRegistryClosed
	}
	entry, exists := r.entries[name]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownHost, name)
	}
	if !sameCapabilities(entry.capabilities, requested) {
		r.mu.Unlock()
		return fmt.Errorf("%w: replacement must preserve capability grants", ErrInvalidHostExecutor)
	}
	old := entry.generation
	if r.executorInUseLocked(executor) {
		r.mu.Unlock()
		return fmt.Errorf("%w: replacement executor instance is already owned by this registry", ErrInvalidHostExecutor)
	}
	old.retired = true
	if old.inflight == 0 {
		close(old.drained)
	}
	entry.generation = r.newGenerationLocked(name, executor)
	r.entries[name] = entry
	r.mu.Unlock()

	select {
	case <-old.drained:
		return r.finalizeGeneration(old)
	case <-ctx.Done():
		go func() { _ = r.finalizeGeneration(old) }()
		return ctx.Err()
	}
}

// finalizeGeneration closes a drained generation and removes it from tracking.
// closeHostGeneration is idempotent so it can safely race HostRegistry.Close.
func (r *HostRegistry) finalizeGeneration(generation *hostGeneration) error {
	<-generation.drained
	err := closeHostGeneration(generation)
	r.mu.Lock()
	r.recordGenerationMetricsLocked(generation, "closed")
	delete(r.generations, generation.id)
	r.mu.Unlock()
	return err
}

// SetMetricsHistoryLimit configures how many closed-generation snapshots
// are retained. The default is 128. A limit of zero disables history retention;
// active and draining generation metrics remain available regardless.
func (r *HostRegistry) SetMetricsHistoryLimit(limit int) error {
	if r == nil || limit < 0 {
		return fmt.Errorf("%w: metrics history limit must be non-negative", ErrInvalidHostExecutor)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrHostRegistryClosed
	}
	r.metricsHistoryLimit = limit
	r.pruneMetricHistoryLocked()
	return nil
}

// MetricsHistoryLimit returns the configured closed-generation retention limit.
func (r *HostRegistry) MetricsHistoryLimit() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.metricsHistoryLimit
}

func (r *HostRegistry) pruneMetricHistoryLocked() {
	if r.metricsHistoryLimit <= 0 {
		clear(r.metricHistory)
		return
	}
	if len(r.metricHistory) <= r.metricsHistoryLimit {
		return
	}
	ids := make([]uint64, 0, len(r.metricHistory))
	for id := range r.metricHistory {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids[:len(ids)-r.metricsHistoryLimit] {
		delete(r.metricHistory, id)
	}
}

// ExecutorMetrics returns active, draining, and retained closed-generation
// metrics. Results are immutable snapshots sorted by executor name and ID.
func (r *HostRegistry) ExecutorMetrics() []HostExecutorMetrics {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	metrics := make([]HostExecutorMetrics, 0, len(r.generations)+len(r.metricHistory))
	for _, generation := range r.generations {
		state := "active"
		if generation.retired {
			state = "draining"
		}
		metrics = append(metrics, generationMetrics(generation, state))
	}
	for _, snapshot := range r.metricHistory {
		metrics = append(metrics, snapshot)
	}
	sort.Slice(metrics, func(i, j int) bool {
		if metrics[i].Name == metrics[j].Name {
			return metrics[i].Generation < metrics[j].Generation
		}
		return metrics[i].Name < metrics[j].Name
	})
	return metrics
}

func generationMetrics(generation *hostGeneration, state string) HostExecutorMetrics {
	metrics := HostExecutorMetrics{
		Name: generation.name, Generation: generation.id, State: state,
		TotalCalls: generation.totalCalls, ActiveCalls: generation.inflight,
		Successes: generation.successes, Failures: generation.failures,
		Cancellations: generation.cancellations, TotalDuration: generation.totalDuration,
	}
	if metrics.TotalCalls > 0 {
		metrics.AverageDuration = metrics.TotalDuration / time.Duration(metrics.TotalCalls)
	}
	return metrics
}

// recordGenerationMetricsLocked retains the final snapshot before removing a
// retired generation. Caller holds r.mu.
func (r *HostRegistry) recordGenerationMetricsLocked(generation *hostGeneration, state string) {
	if r.metricHistory == nil {
		r.metricHistory = make(map[uint64]HostExecutorMetrics)
	}
	if r.metricsHistoryLimit > 0 {
		r.metricHistory[generation.id] = generationMetrics(generation, state)
		r.pruneMetricHistoryLocked()
	}
}

// ExecutorStatuses returns a stable snapshot of active and draining generations.
func (r *HostRegistry) ExecutorStatuses() []HostExecutorStatus {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	statuses := make([]HostExecutorStatus, 0, len(r.generations))
	for _, generation := range r.generations {
		state := "active"
		if generation.retired {
			state = "draining"
		}
		statuses = append(statuses, HostExecutorStatus{
			Name: generation.name, Generation: generation.id,
			State: state, InFlight: generation.inflight,
		})
	}
	sort.Slice(statuses, func(i, j int) bool {
		if statuses[i].Name == statuses[j].Name {
			return statuses[i].Generation < statuses[j].Generation
		}
		return statuses[i].Name < statuses[j].Name
	})
	return statuses
}

// executorInUseLocked prevents a single closable instance from being owned by
// multiple names or generations in one registry. Caller holds r.mu.
func (r *HostRegistry) executorInUseLocked(executor HostExecutor) bool {
	for _, generation := range r.generations {
		if sameHostExecutor(generation.executor, executor) {
			return true
		}
	}
	return false
}

func sameHostExecutor(left, right HostExecutor) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	leftType, rightType := reflect.TypeOf(left), reflect.TypeOf(right)
	if leftType != rightType || !leftType.Comparable() {
		return false
	}
	return left == right
}

func sameCapabilities(left, right map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for capability := range left {
		if _, exists := right[capability]; !exists {
			return false
		}
	}
	return true
}

func closeHostGeneration(generation *hostGeneration) error {
	if generation == nil {
		return nil
	}
	generation.closeOnce.Do(func() {
		if closer, ok := generation.executor.(io.Closer); ok {
			generation.closeErr = closer.Close()
		}
	})
	return generation.closeErr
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

// functionLocked creates an adapter while the caller holds r.mu. This keeps
// the selected executor registered while the adapter is being published.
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
			if evaluation == nil {
				evaluation = NewEvaluationContext()
			}
			hostContext := evaluation.HostContext()
			if err := hostContext.Err(); err != nil {
				return Value{}, err
			}
			callContext, cancelCall := context.WithCancel(hostContext)
			r.mu.Lock()
			if r.closed {
				r.mu.Unlock()
				cancelCall()
				return Value{}, ErrHostRegistryClosed
			}
			current, exists := r.entries[executorName]
			if !exists {
				r.mu.Unlock()
				cancelCall()
				return Value{}, fmt.Errorf("%w: %s", ErrUnknownHost, executorName)
			}
			generation := current.generation
			generation.inflight++
			generation.totalCalls++
			startedAt := time.Now()
			generation.nextCallID++
			callID := generation.nextCallID
			if generation.activeCalls == nil {
				generation.activeCalls = make(map[uint64]context.CancelFunc)
			}
			generation.activeCalls[callID] = cancelCall
			r.inflight.Add(1)
			r.mu.Unlock()
			var callErr error
			defer func() {
				cancelCall()
				elapsed := time.Since(startedAt)
				r.mu.Lock()
				delete(generation.activeCalls, callID)
				generation.inflight--
				generation.totalDuration += elapsed
				if callErr == nil {
					generation.successes++
				} else if errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) {
					generation.cancellations++
				} else {
					generation.failures++
				}
				if generation.retired && generation.inflight == 0 {
					close(generation.drained)
				}
				r.mu.Unlock()
				r.inflight.Done()
			}()
			call := HostCall{
				Function:     functionName,
				Arguments:    append([]Value(nil), arguments...),
				Capabilities: append([]string(nil), requested...),
				Evaluation:   evaluation,
			}
			value, err := executeHostSafely(generation.executor, callContext, call)
			callErr = err
			if err != nil {
				return Value{}, fmt.Errorf("host %s function %s: %w", executorName, functionName, err)
			}
			return value, nil
		},
	}, nil
}

// RegisterNativeFunctions builds and atomically registers a batch of host-backed
// M functions. The HostRegistry exclusive lock spans adapter construction and the
// NativeRegistry commit, so Close cannot shut down an executor halfway through
// a successful registration. Any invalid spec or NativeRegistry conflict
// leaves the target registry unchanged.
func (r *HostRegistry) RegisterNativeFunctions(target *NativeRegistry, specs []HostFunctionSpec) error {
	if r == nil || target == nil {
		return ErrInvalidHostExecutor
	}
	r.mu.Lock()
	defer r.mu.Unlock()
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
	if err := target.RegisterBatch(functions); err != nil {
		return err
	}
	if len(functions) != 0 {
		owner := target.registryIdentity()
		if r.installations == nil {
			r.installations = make(map[uint64]map[string]struct{})
		}
		owned := r.installations[owner]
		if owned == nil {
			owned = make(map[string]struct{})
			r.installations[owner] = owned
		}
		for _, function := range functions {
			owned[function.Name] = struct{}{}
		}
	}
	return nil
}

// UnregisterNativeFunctions removes only functions previously installed by
// this HostRegistry into the specified NativeRegistry. The whole removal is
// atomic; unknown or foreign names leave both registries unchanged.
func (r *HostRegistry) UnregisterNativeFunctions(target *NativeRegistry, names []string) error {
	if r == nil || target == nil {
		return ErrInvalidHostExecutor
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrHostRegistryClosed
	}
	owner := target.registryIdentity()
	owned := r.installations[owner]
	unique := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			return ErrInvalidHostExecutor
		}
		if _, duplicate := unique[name]; duplicate {
			return fmt.Errorf("%w: duplicate host function %q", ErrInvalidHostExecutor, name)
		}
		if _, exists := owned[name]; !exists {
			return fmt.Errorf("%w: host function %q is not owned by this registry", ErrUnknownHost, name)
		}
		unique[name] = struct{}{}
	}
	if len(unique) == 0 {
		return nil
	}
	if err := target.UnregisterBatch(names); err != nil {
		return err
	}
	for name := range unique {
		delete(owned, name)
	}
	if len(owned) == 0 {
		delete(r.installations, owner)
	}
	return nil
}

// ReplaceNativeFunctions atomically updates descriptors for functions already
// owned by this HostRegistry in target. It cannot overwrite unrelated native
// functions or implicitly claim new names; use RegisterNativeFunctions for
// first-time installation.
func (r *HostRegistry) ReplaceNativeFunctions(target *NativeRegistry, specs []HostFunctionSpec) error {
	if r == nil || target == nil {
		return ErrInvalidHostExecutor
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrHostRegistryClosed
	}
	owner := target.registryIdentity()
	owned := r.installations[owner]
	functions := make([]*NativeFunction, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for index, spec := range specs {
		if spec.FunctionName == "" || spec.ExecutorName == "" {
			return fmt.Errorf("%w: host function spec at index %d has an empty name", ErrInvalidHostExecutor, index)
		}
		if _, duplicate := seen[spec.FunctionName]; duplicate {
			return fmt.Errorf("%w: duplicate host function name %q", ErrDuplicateNative, spec.FunctionName)
		}
		seen[spec.FunctionName] = struct{}{}
		if _, exists := owned[spec.FunctionName]; !exists {
			return fmt.Errorf("%w: host function %q is not owned by this registry", ErrUnknownHost, spec.FunctionName)
		}
		function, err := r.functionLocked(spec.FunctionName, spec.ExecutorName, spec.Parameters, spec.Capabilities)
		if err != nil {
			return fmt.Errorf("host function spec %q: %w", spec.FunctionName, err)
		}
		functions[index] = function
	}
	return target.ReplaceBatch(functions)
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

// Close waits without a deadline for all in-flight calls and executor cleanup.
func (r *HostRegistry) Close() error {
	return r.CloseContext(context.Background())
}

// CloseContext stops new calls immediately and waits for active calls to drain.
// If ctx expires, active HostExecutor call contexts are canceled and the method
// returns; shutdown continues asynchronously and closes resources only after
// all calls have actually returned.
func (r *HostRegistry) CloseContext(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.shutdownOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		if r.closeDone == nil {
			r.closeDone = make(chan struct{})
		}
		generations := make([]*hostGeneration, 0, len(r.generations))
		for _, generation := range r.generations {
			generation.retired = true
			if generation.inflight == 0 {
				select {
				case <-generation.drained:
				default:
					close(generation.drained)
				}
			}
			generations = append(generations, generation)
		}
		done := r.closeDone
		r.mu.Unlock()

		go func() {
			// closed is published under r.mu, so no later call can increment inflight.
			r.inflight.Wait()
			var closeErrors []error
			for _, generation := range generations {
				<-generation.drained
				if err := closeHostGeneration(generation); err != nil {
					closeErrors = append(closeErrors, err)
				}
			}
			closeErr := errors.Join(closeErrors...)
			r.mu.Lock()
			for _, generation := range generations {
				r.recordGenerationMetricsLocked(generation, "closed")
			}
			clear(r.generations)
			r.closeErr = closeErr
			close(done)
			r.mu.Unlock()
		}()
	})

	r.mu.RLock()
	done := r.closeDone
	r.mu.RUnlock()
	select {
	case <-done:
		r.mu.RLock()
		err := r.closeErr
		r.mu.RUnlock()
		return err
	default:
	}
	select {
	case <-done:
		r.mu.RLock()
		err := r.closeErr
		r.mu.RUnlock()
		return err
	case <-ctx.Done():
		r.cancelInFlightCalls()
		return ctx.Err()
	}
}

// cancelInFlightCalls snapshots cancellation functions while holding r.mu and
// invokes them after unlocking so executor cancellation callbacks cannot
// re-enter the registry while its lock is held.
func (r *HostRegistry) cancelInFlightCalls() {
	r.mu.RLock()
	cancels := make([]context.CancelFunc, 0)
	for _, generation := range r.generations {
		for _, cancel := range generation.activeCalls {
			cancels = append(cancels, cancel)
		}
	}
	r.mu.RUnlock()
	for _, cancel := range cancels {
		cancel()
	}
}
