package runtime

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/jilieryuyi/go-m/semantic"
)

var (
	ErrInvalidNativeFunction = errors.New("invalid native function")
	ErrDuplicateNative       = errors.New("native function already registered")
	ErrUnknownNative         = errors.New("native function not registered")
	ErrNativeArgumentType    = errors.New("native argument type mismatch")
	ErrNativeReturnType      = errors.New("native return type mismatch")
)

// NativeParameter describes one named parameter accepted by a NativeFunction.
// Validate is optional; when present it must return nil for accepted values.
type NativeParameter struct {
	Name     string
	Optional bool
	Type     *semantic.Type
	Validate func(Value) error

	// validationType preserves the runtime validation contract captured before
	// registry generic signatures replaced Type for inference.
	validationType *semantic.Type
}

// NativeImplementation executes a native function without evaluator context.
type NativeImplementation func(arguments []Value) (Value, error)

// ContextualNativeImplementation can participate in the caller's lazy
// evaluation chain and should be preferred for context-aware host functions.
type ContextualNativeImplementation func(arguments []Value, context *EvaluationContext) (Value, error)

// LazyNativeImplementation receives memoizing argument thunks. It decides
// which arguments to force and can avoid evaluating unused expressions.
type LazyNativeImplementation func(arguments []*Thunk, context *EvaluationContext) (Value, error)

// PresenceAwareNativeImplementation receives normalized argument values and a
// parameter-aligned bitmap indicating which arguments were explicitly supplied.
// This distinguishes an omitted optional argument from an explicit M null.
type PresenceAwareNativeImplementation func(arguments []Value, supplied []bool, context *EvaluationContext) (Value, error)

// NativeFunction is a Go implementation exposed as an M callable. It keeps
// the legacy Callable interface while the evaluator detects NativeFunction
// and uses Invoke to preserve Go errors instead of encoding them as Values.
type NativeFunction struct {
	Name           string
	Parameters     []NativeParameter
	Implementation NativeImplementation
	Contextual     ContextualNativeImplementation
	PresenceAware  PresenceAwareNativeImplementation
	Lazy           LazyNativeImplementation
	ReturnType     *semantic.Type

	// relaxGenericInference marks standard-library functions whose registry
	// contracts are richer than their runtime callables: callback shapes and
	// table row types may not be statically inferable from evaluated values.
	relaxGenericInference bool
	// validationReturnType preserves the pre-registry primitive return
	// contract used to validate implementation results at runtime.
	validationReturnType *semantic.Type
}

func (f *NativeFunction) effectiveReturnType() *semantic.Type {
	if f.relaxGenericInference {
		// Standard-library registry contracts describe inference shapes such
		// as table<record{...}>; validating those at runtime would force lazy
		// rows and reject implementations that legally reshape results. Use
		// only the legacy primitive contract captured before specialization.
		return f.validationReturnType
	}
	return f.ReturnType
}

// FunctionType exposes the callable shape of a native function. Declarative
// type metadata is preserved; parameters without it remain unknown because
// executable validators cannot be converted into semantic type descriptors.
func (f *NativeFunction) FunctionType() semantic.Type {
	if f == nil {
		return semantic.UnknownType()
	}
	result := semantic.Type{Kind: semantic.TypeFunction}
	for _, parameter := range f.Parameters {
		result.Parameters = append(result.Parameters, semantic.FunctionTypeParameter{
			Name: parameter.Name, Type: nativeParameterType(parameter), Optional: parameter.Optional,
		})
	}
	returnType := semantic.UnknownType()
	if f.ReturnType != nil {
		returnType = cloneType(*f.ReturnType)
	}
	result.Return = &returnType
	return result
}

// Instantiate returns an isolated native callable whose declarative parameter
// and return types have generic variables replaced by the supplied semantic
// substitution. The implementation and host validators are retained; the
// registered/original descriptor is never mutated. Partial substitutions are
// allowed so callers can specialize a generic signature in multiple stages.
func (f *NativeFunction) Instantiate(substitution map[string]semantic.Type) (*NativeFunction, error) {
	if f == nil {
		return nil, ErrInvalidNativeFunction
	}
	if err := f.validateSignature(); err != nil {
		return nil, err
	}
	instantiated := *f
	instantiated.Parameters = cloneNativeParameters(f.Parameters)
	for index := range instantiated.Parameters {
		if instantiated.Parameters[index].Type == nil {
			continue
		}
		typeInfo := semantic.SubstituteType(*instantiated.Parameters[index].Type, substitution)
		instantiated.Parameters[index].Type = &typeInfo
	}
	if f.ReturnType != nil {
		returnType := semantic.SubstituteType(*f.ReturnType, substitution)
		instantiated.ReturnType = &returnType
	}
	if f.validationReturnType != nil {
		returnType := semantic.SubstituteType(*f.validationReturnType, substitution)
		instantiated.validationReturnType = &returnType
	}
	return &instantiated, nil
}

func (f *NativeFunction) Call(arguments []Value) Value {
	value, err := f.Invoke(arguments, NewEvaluationContext())
	if err != nil {
		return ErrorValue(err.Error(), TextValue(err.Error()))
	}
	return value
}

// Invoke executes the function after validating its signature and arguments.
func (f *NativeFunction) Invoke(arguments []Value, context *EvaluationContext) (Value, error) {
	if f == nil {
		return Value{}, ErrInvalidNativeFunction
	}
	supplied := make([]bool, len(f.Parameters))
	for i := 0; i < len(arguments) && i < len(supplied); i++ {
		supplied[i] = true
	}
	return f.invokeWithPresence(arguments, supplied, context)
}

func (f *NativeFunction) invokeForCompletionBoundary(arguments []Value, context *EvaluationContext) (Value, error) {
	if f == nil {
		return Value{}, ErrInvalidNativeFunction
	}
	supplied := make([]bool, len(f.Parameters))
	for i := 0; i < len(arguments) && i < len(supplied); i++ {
		supplied[i] = true
	}
	return f.invokeWithPresenceAndCompletionCheck(arguments, supplied, context, false)
}

func (f *NativeFunction) invokeWithPresence(arguments []Value, supplied []bool, context *EvaluationContext) (Value, error) {
	return f.invokeWithPresenceAndCompletionCheck(arguments, supplied, context, true)
}

func (f *NativeFunction) invokeWithPresenceAndCompletionCheck(arguments []Value, supplied []bool, context *EvaluationContext, checkCompletion bool) (Value, error) {
	if f == nil || f.Name == "" || (f.Implementation == nil && f.Contextual == nil && f.PresenceAware == nil && f.Lazy == nil) {
		return Value{}, ErrInvalidNativeFunction
	}
	if err := f.validateSignature(); err != nil {
		return Value{}, err
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := checkInvocationContext(context); err != nil {
		return Value{}, err
	}
	if err := f.validateArguments(arguments, supplied, context); err != nil {
		return Value{}, err
	}
	leaveDepth, depthErr := context.enterEvaluationDepth()
	if depthErr != nil {
		return Value{}, depthErr
	}
	defer leaveDepth()
	var value Value
	var err error
	if f.Lazy != nil {
		return Value{}, fmt.Errorf("%w: %s requires lazy invocation", ErrInvalidNativeFunction, f.Name)
	} else if f.PresenceAware != nil {
		// Direct Invoke callers may provide only the positional prefix. Keep
		// the presence-aware contract parameter-aligned by materializing the
		// omitted optional suffix as null values.
		normalized := make([]Value, len(f.Parameters))
		copy(normalized, arguments)
		for index := len(arguments); index < len(normalized); index++ {
			normalized[index] = NullValue()
		}
		presence := append([]bool(nil), supplied...)
		value, err = f.PresenceAware(normalized, presence, context)
	} else if f.Contextual != nil {
		value, err = f.Contextual(arguments, context)
	} else {
		value, err = f.Implementation(arguments)
	}
	if err != nil {
		return Value{}, err
	}
	// A callback that completed successfully inside a scoped deferral must
	// publish its result before the owner observes cancellation, so its
	// validation runs on the completion-boundary path. Validation errors are
	// still reported, never replaced by cancellation.
	if !checkCompletion || context.postCancellationDeferred() {
		return validateNativeResultForCompletionBoundary(f.Name, value, f.effectiveReturnType(), context)
	}
	if err := checkInvocationCompletionContext(context); err != nil {
		return Value{}, err
	}
	return validateNativeResult(f.Name, value, f.effectiveReturnType(), context)
}

// InvokeWithThunks invokes a native function that explicitly opted into
// lazy arguments. Parameter validators run when their corresponding thunk is
// forced, not when the call is bound.
func (f *NativeFunction) InvokeWithThunks(arguments []*Thunk, context *EvaluationContext) (Value, error) {
	if f == nil || f.Name == "" || f.Lazy == nil {
		return Value{}, ErrInvalidNativeFunction
	}
	if err := f.validateSignature(); err != nil {
		return Value{}, err
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := checkInvocationContext(context); err != nil {
		return Value{}, err
	}
	leaveDepth, depthErr := context.enterEvaluationDepth()
	if depthErr != nil {
		return Value{}, depthErr
	}
	defer leaveDepth()
	frame, frameErr := prepareCallableArgumentFrame(nativeCallParameters(f.Parameters), arguments, f.Name)
	if frameErr != nil {
		return Value{}, frameErr
	}
	instantiated, instantiateErr := f.InstantiateForThunks(frame.Thunks, frame.Supplied)
	if instantiateErr != nil {
		return Value{}, instantiateErr
	}
	target := instantiated
	checked := frame.Thunks
	for i, parameter := range target.Parameters {
		if !frame.Supplied[i] {
			continue
		}
		param := parameter
		functionName := f.Name
		validate := param.Validate
		parameterType := param.Type
		if param.validationType != nil {
			parameterType = param.validationType
		}
		if target.relaxGenericInference && parameterType != nil && parameterType.Kind == semantic.TypeFunction {
			validate = func(value Value) error {
				if value.Kind() != KindFunction {
					return ErrTypeMismatch
				}
				return nil
			}
			parameterType = nil
		}
		checked[i] = validatedNativeArgumentThunk(checked[i], parameterType, validate,
			func(value Value, cause error) error {
				if cause != nil {
					return fmt.Errorf("%w: %w: %s.%s: %v", ErrNativeArgumentType, ErrTypeMismatch, functionName, param.Name, cause)
				}
				if parameterType == nil {
					return fmt.Errorf("%w: %w: %s.%s expects function, got %v", ErrNativeArgumentType, ErrTypeMismatch, functionName, param.Name, value.Kind())
				}
				return fmt.Errorf("%w: %w: %s.%s expects %s, got %v", ErrNativeArgumentType, ErrTypeMismatch, functionName, param.Name, parameterType.String(), value.Kind())
			})
	}
	value, err := target.Lazy(checked, context)
	if err != nil {
		return Value{}, err
	}
	if err := checkInvocationCompletionContext(context); err != nil {
		return Value{}, err
	}
	return validateNativeResult(target.Name, value, target.effectiveReturnType(), context)
}

// validateNativeResult is shared by eager and lazy native invocation so that
// invalid values, M error values, and declared return types have one contract.
func validateNativeResultForCompletionBoundary(name string, value Value, returnType *semantic.Type, context *EvaluationContext) (Value, error) {
	if value.Kind() == KindInvalid {
		return Value{}, fmt.Errorf("%w: %s returned an invalid value", ErrInvalidNativeFunction, name)
	}
	if value.Kind() == KindError {
		return Value{}, mErrorFromValue(value)
	}
	if returnType != nil {
		matches, err := valueMatchesTypeForCompletionBoundary(value, *returnType, context)
		if err != nil {
			return Value{}, err
		}
		if !matches {
			return Value{}, fmt.Errorf("%w: %s promises %s, got %v", ErrNativeReturnType, name, returnType.String(), value.Kind())
		}
	}
	return value, nil
}

func validateNativeResult(name string, value Value, returnType *semantic.Type, context *EvaluationContext) (Value, error) {
	if value.Kind() == KindInvalid {
		return Value{}, fmt.Errorf("%w: %s returned an invalid value", ErrInvalidNativeFunction, name)
	}
	if value.Kind() == KindError {
		return Value{}, mErrorFromValue(value)
	}
	if returnType != nil {
		matches, err := valueMatchesType(value, *returnType, context)
		if err != nil {
			return Value{}, err
		}
		if !matches {
			return Value{}, fmt.Errorf("%w: %s promises %s, got %v", ErrNativeReturnType, name, returnType.String(), value.Kind())
		}
	}
	return value, nil
}

func (f *NativeFunction) validateSignature() error {
	if f == nil || f.Name == "" {
		return ErrInvalidNativeFunction
	}
	// A native function has one invocation contract. Accepting multiple
	// implementations makes behavior depend on dispatch precedence and can
	// silently hide a mistakenly configured implementation.
	implementationModes := 0
	if f.Implementation != nil {
		implementationModes++
	}
	if f.Contextual != nil {
		implementationModes++
	}
	if f.PresenceAware != nil {
		implementationModes++
	}
	if f.Lazy != nil {
		implementationModes++
	}
	if implementationModes != 1 {
		return fmt.Errorf("%w: %s must configure exactly one implementation mode", ErrInvalidNativeFunction, f.Name)
	}
	if err := validateCallParameters(nativeCallParameters(f.Parameters)); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidNativeFunction, err)
	}
	return nil
}

func isFunctionParameterType(expected *semantic.Type) bool {
	if expected == nil {
		return false
	}
	if expected.Kind == semantic.TypeFunction {
		return true
	}
	return expected.Kind == semantic.TypePrimitive && expected.Name == "function"
}

func (f *NativeFunction) validateArguments(arguments []Value, supplied []bool, context *EvaluationContext) error {
	if f == nil {
		return ErrInvalidNativeFunction
	}
	if err := f.validateSignature(); err != nil {
		return err
	}
	required := requiredNativeArguments(f.Parameters)
	if len(arguments) < required || len(arguments) > len(f.Parameters) {
		return fmt.Errorf("%w: %s got %d argument(s), want %d..%d", ErrInvalidArity, f.Name, len(arguments), required, len(f.Parameters))
	}
	for index, value := range arguments {
		if index >= len(supplied) || !supplied[index] {
			continue
		}
		parameter := f.Parameters[index]
		if parameter.Validate != nil {
			if err := parameter.Validate(value); err != nil {
				return fmt.Errorf("%w: %w: %s.%s: %v", ErrNativeArgumentType, ErrTypeMismatch, f.Name, parameter.Name, err)
			}
		}
		parameterType := parameter.Type
		if parameter.validationType != nil {
			parameterType = parameter.validationType
		}
		if parameterType != nil {
			// Optional function parameters accept an explicit null (for example
			// List.Generate's selector) as equivalent to omission.
			if parameter.Optional && value.Kind() == KindNull && isFunctionParameterType(parameterType) {
				continue
			}
			if f.relaxGenericInference && parameterType.Kind == semantic.TypeFunction {
				if value.Kind() != KindFunction {
					return fmt.Errorf("%w: %w: %s.%s expects %s, got %v", ErrNativeArgumentType, ErrTypeMismatch, f.Name, parameter.Name, parameterType.String(), value.Kind())
				}
				continue
			}
			matches, err := valueMatchesNativeArgumentType(value, *parameterType, context)
			if err != nil {
				return err
			}
			if !matches {
				return fmt.Errorf("%w: %w: %s.%s expects %s, got %v", ErrNativeArgumentType, ErrTypeMismatch, f.Name, parameter.Name, parameterType.String(), value.Kind())
			}
		}
	}
	return nil
}

var nextNativeRegistryIdentity atomic.Uint64

// NativeRegistry is a concurrency-safe registry of named native functions.
// Its identity is process-local and is used only to track bindings it installs
// into individual Environment instances.
type NativeRegistry struct {
	mu        sync.RWMutex
	functions map[string]*NativeFunction
	revision  uint64
	identity  uint64
}

// NativeRegistrySnapshot is an immutable-by-convention view of one registry
// revision. Function descriptors are detached from the live registry.
type NativeRegistrySnapshot struct {
	Revision  uint64
	Functions []*NativeFunction
}

func NewNativeRegistry() *NativeRegistry {
	return &NativeRegistry{
		functions: make(map[string]*NativeFunction),
		identity:  nextNativeRegistryIdentity.Add(1),
	}
}

// registryIdentity returns a stable process-local owner token. It also
// initializes the token for registries created through their zero value.
func (r *NativeRegistry) registryIdentity() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	if r.identity == 0 {
		r.identity = nextNativeRegistryIdentity.Add(1)
	}
	identity := r.identity
	r.mu.Unlock()
	return identity
}

func (r *NativeRegistry) Register(function *NativeFunction) error {
	return r.RegisterBatch([]*NativeFunction{function})
}

// RegisterBatch validates and publishes a set of native functions atomically.
// Duplicate names within the batch or against the registry reject the entire
// batch. The registry stores detached copies of all declarative type metadata.
func (r *NativeRegistry) RegisterBatch(functions []*NativeFunction) error {
	if r == nil {
		return ErrInvalidNativeFunction
	}
	pending := make(map[string]*NativeFunction, len(functions))
	for index, function := range functions {
		if function == nil || function.Name == "" {
			return fmt.Errorf("%w: function at index %d has no name", ErrInvalidNativeFunction, index)
		}
		copyOfFunction := cloneNativeFunction(function)
		if err := copyOfFunction.validateSignature(); err != nil {
			return err
		}
		if _, exists := pending[copyOfFunction.Name]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateNative, copyOfFunction.Name)
		}
		pending[copyOfFunction.Name] = copyOfFunction
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range pending {
		if _, exists := r.functions[name]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateNative, name)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if r.functions == nil {
		r.functions = make(map[string]*NativeFunction, len(pending))
	}
	for name, function := range pending {
		r.functions[name] = function
	}
	r.revision++
	return nil
}

// ReplaceBatch atomically adds or replaces the supplied native functions.
// Unlike RegisterBatch, existing names are intentionally overwritten. The
// registry revision advances once for every successful non-empty batch.
func (r *NativeRegistry) ReplaceBatch(functions []*NativeFunction) error {
	if r == nil {
		return ErrInvalidNativeFunction
	}
	pending := make(map[string]*NativeFunction, len(functions))
	for index, function := range functions {
		if function == nil || function.Name == "" {
			return fmt.Errorf("%w: function at index %d has no name", ErrInvalidNativeFunction, index)
		}
		copyOfFunction := cloneNativeFunction(function)
		if err := copyOfFunction.validateSignature(); err != nil {
			return err
		}
		if _, exists := pending[copyOfFunction.Name]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateNative, copyOfFunction.Name)
		}
		pending[copyOfFunction.Name] = copyOfFunction
	}
	if len(pending) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.functions == nil {
		r.functions = make(map[string]*NativeFunction, len(pending))
	}
	for name, function := range pending {
		r.functions[name] = function
	}
	r.revision++
	return nil
}

// Revision returns the monotonically increasing registry revision.
func (r *NativeRegistry) Revision() uint64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	revision := r.revision
	r.mu.RUnlock()
	return revision
}

// VersionedSnapshot returns detached descriptors and the revision observed
// under the same read lock.
func (r *NativeRegistry) VersionedSnapshot() NativeRegistrySnapshot {
	if r == nil {
		return NativeRegistrySnapshot{}
	}
	r.mu.RLock()
	snapshot := NativeRegistrySnapshot{
		Revision:  r.revision,
		Functions: make([]*NativeFunction, 0, len(r.functions)),
	}
	for _, function := range r.functions {
		snapshot.Functions = append(snapshot.Functions, cloneNativeFunction(function))
	}
	r.mu.RUnlock()
	sortNativeFunctions(snapshot.Functions)
	return snapshot
}

// Unregister removes a function by name. Functions already installed in an
// Environment are independent callable snapshots and are not affected.
func (r *NativeRegistry) Unregister(name string) error {
	if r == nil || name == "" {
		return ErrUnknownNative
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.functions[name]; !exists {
		return fmt.Errorf("%w: %s", ErrUnknownNative, name)
	}
	delete(r.functions, name)
	r.revision++
	return nil
}

// UnregisterBatch removes a set of names atomically. An empty name,
// duplicate name, or missing registration rejects the entire operation.
func (r *NativeRegistry) UnregisterBatch(names []string) error {
	if r == nil {
		return ErrUnknownNative
	}
	unique := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" {
			return ErrUnknownNative
		}
		if _, exists := unique[name]; exists {
			return fmt.Errorf("%w: %s", ErrDuplicateNative, name)
		}
		unique[name] = struct{}{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range unique {
		if _, exists := r.functions[name]; !exists {
			return fmt.Errorf("%w: %s", ErrUnknownNative, name)
		}
	}
	for name := range unique {
		delete(r.functions, name)
	}
	if len(unique) != 0 {
		r.revision++
	}
	return nil
}

// Names returns the registered function names in deterministic lexical order.
func (r *NativeRegistry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	names := make([]string, 0, len(r.functions))
	for name := range r.functions {
		names = append(names, name)
	}
	r.mu.RUnlock()
	sortStrings(names)
	return names
}

// Snapshot returns detached function descriptors from one consistent registry
// revision. Callers may safely modify returned type metadata without changing
// the registry.
func (r *NativeRegistry) Snapshot() []*NativeFunction {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	functions := make([]*NativeFunction, 0, len(r.functions))
	for _, function := range r.functions {
		functions = append(functions, cloneNativeFunction(function))
	}
	r.mu.RUnlock()
	sortNativeFunctions(functions)
	return functions
}

func requiredNativeArguments(parameters []NativeParameter) int {
	return requiredCallParameters(nativeCallParameters(parameters))
}

func (r *NativeRegistry) Get(name string) (*NativeFunction, error) {
	if r == nil {
		return nil, ErrUnknownNative
	}
	r.mu.RLock()
	function := r.functions[name]
	if function != nil {
		function = cloneNativeFunction(function)
	}
	r.mu.RUnlock()
	if function == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownNative, name)
	}
	return function, nil
}

// Install atomically defines all registered functions in an environment.
// Existing local bindings are not overwritten; on any conflict, no function
// from this registry is installed. Parent bindings may be shadowed.
func (r *NativeRegistry) Install(environment *Environment) error {
	_, err := r.InstallVersioned(environment)
	return err
}

// InstallVersioned installs one consistent registry snapshot and returns the
// exact registry revision represented by the environment's new bindings.
// The returned revision can be retained by a host to detect later registry
// changes; installation itself never mutates an already populated environment.
func (r *NativeRegistry) InstallVersioned(environment *Environment) (uint64, error) {
	if r == nil || environment == nil {
		return 0, ErrInvalidNativeFunction
	}
	snapshot := r.VersionedSnapshot()
	names := make([]string, len(snapshot.Functions))
	values := make([]Value, len(snapshot.Functions))
	for index, function := range snapshot.Functions {
		names[index] = function.Name
		values[index] = FunctionValue(function)
	}
	if err := environment.DefineValues(names, values); err != nil {
		return 0, err
	}
	return snapshot.Revision, nil
}

// ReconcileVersioned atomically makes the environment's local bindings owned
// by this registry match one consistent registry snapshot. It replaces updated
// callables, removes names unregistered since the previous reconciliation, and
// preserves unrelated host bindings. A name owned by another registry or by
// the host causes the whole operation to fail without changing the environment.
func (r *NativeRegistry) ReconcileVersioned(environment *Environment) (uint64, error) {
	if r == nil || environment == nil {
		return 0, ErrInvalidNativeFunction
	}
	snapshot := r.VersionedSnapshot()
	names := make([]string, len(snapshot.Functions))
	values := make([]Value, len(snapshot.Functions))
	for index, function := range snapshot.Functions {
		names[index] = function.Name
		values[index] = FunctionValue(function)
	}
	if err := environment.ReplaceNativeValues(r.registryIdentity(), snapshot.Revision, names, values); err != nil {
		return 0, err
	}
	return snapshot.Revision, nil
}

func sortNativeFunctions(functions []*NativeFunction) {
	for i := 1; i < len(functions); i++ {
		for j := i; j > 0 && functions[j].Name < functions[j-1].Name; j-- {
			functions[j], functions[j-1] = functions[j-1], functions[j]
		}
	}
}

// cloneNativeFunction detaches all mutable declarative metadata while keeping
// the host implementation callbacks and validators as function values.
func cloneNativeFunction(function *NativeFunction) *NativeFunction {
	if function == nil {
		return nil
	}
	copyOfFunction := *function
	copyOfFunction.Parameters = cloneNativeParameters(function.Parameters)
	if function.ReturnType != nil {
		returnType := cloneType(*function.ReturnType)
		copyOfFunction.ReturnType = &returnType
	}
	if function.validationReturnType != nil {
		returnType := cloneType(*function.validationReturnType)
		copyOfFunction.validationReturnType = &returnType
	}
	return &copyOfFunction
}

// cloneNativeParameters isolates declarative type metadata across registry
// boundaries while retaining host validator function values.
func cloneNativeParameters(parameters []NativeParameter) []NativeParameter {
	result := append([]NativeParameter(nil), parameters...)
	for index := range result {
		if parameters[index].Type != nil {
			typeInfo := cloneType(*parameters[index].Type)
			result[index].Type = &typeInfo
		}
		if parameters[index].validationType != nil {
			typeInfo := cloneType(*parameters[index].validationType)
			result[index].validationType = &typeInfo
		}
	}
	return result
}

// InstantiateForArguments infers generic variables from already evaluated
// arguments and returns an isolated specialized descriptor. Omitted optional
// arguments and values whose runtime shape is unknown contribute no evidence.
func (f *NativeFunction) InstantiateForArguments(arguments []Value, supplied []bool, context *EvaluationContext) (*NativeFunction, error) {
	if f == nil {
		return nil, ErrInvalidNativeFunction
	}
	if len(arguments) != len(f.Parameters) {
		return nil, fmt.Errorf("generic invocation argument count mismatch: got %d, want %d", len(arguments), len(f.Parameters))
	}
	patterns := make([]semantic.Type, 0, len(arguments))
	actuals := make([]semantic.Type, 0, len(arguments))
	for index, parameter := range f.Parameters {
		if parameter.Type == nil || !runtimeTypeContainsVariable(*parameter.Type) {
			continue
		}
		patterns = append(patterns, *parameter.Type)
		if index < len(supplied) && supplied[index] {
			actuals = append(actuals, semanticTypeFromRuntimeValue(arguments[index], context, 0))
		} else {
			actuals = append(actuals, semantic.UnknownType())
		}
	}
	if len(patterns) == 0 {
		return f, nil
	}
	substitution, err := semantic.InferTypeArguments(patterns, actuals)
	if err != nil {
		if !f.relaxGenericInference {
			return nil, err
		}
		substitution = inferRelaxedTypeArguments(patterns, actuals)
	}
	if substitution == nil {
		substitution = map[string]semantic.Type{}
	}
	return f.Instantiate(substitution)
}

// inferRelaxedTypeArguments collects directly compatible evidence from each
// argument independently. Standard-library registry contracts describe
// callbacks and table schemas more precisely than runtime values can reveal
// (legacy callables or lazy list comprehensions), so shape mismatches on one
// argument must not fail evaluation of an otherwise valid call.
func inferRelaxedTypeArguments(patterns, actuals []semantic.Type) map[string]semantic.Type {
	substitution := map[string]semantic.Type{}
	for index := range patterns {
		if index >= len(actuals) || actuals[index].Kind == semantic.TypeUnknown {
			continue
		}
		evidence, err := semantic.InferTypeArguments(patterns[index:index+1], actuals[index:index+1])
		if err != nil {
			continue
		}
		for name, typ := range evidence {
			existing, exists := substitution[name]
			if !exists || semantic.IsAssignable(typ, existing) && semantic.IsAssignable(existing, typ) {
				substitution[name] = typ
			}
		}
	}
	return substitution
}

// InstantiateForThunks specializes a lazy native callable using only
// argument thunks that have already completed. Pending thunks are deliberately
// left untouched and contribute unknown evidence, preserving call-by-need.
func (f *NativeFunction) InstantiateForThunks(arguments []*Thunk, supplied []bool) (*NativeFunction, error) {
	if f == nil {
		return nil, ErrInvalidNativeFunction
	}
	if len(arguments) != len(f.Parameters) {
		return nil, fmt.Errorf("generic thunk argument count mismatch: got %d, want %d", len(arguments), len(f.Parameters))
	}
	patterns := make([]semantic.Type, len(f.Parameters))
	for index, parameter := range f.Parameters {
		if parameter.Type == nil {
			patterns[index] = semantic.UnknownType()
		} else {
			patterns[index] = semantic.CloneType(*parameter.Type)
		}
	}
	_, substitution, err := specializeCallableTypes(patterns, arguments, supplied)
	if err != nil {
		return nil, err
	}
	if len(substitution) == 0 {
		return f, nil
	}
	return f.Instantiate(substitution)
}

const maxRuntimeGenericTypeDepth = 64

// semanticTypeFromRuntimeValue deliberately inspects only already materialized
// containers. It never forces lazy List or Record fields merely to infer a type.
func semanticTypeFromRuntimeValue(value Value, context *EvaluationContext, depth int) semantic.Type {
	if depth > maxRuntimeGenericTypeDepth {
		return semantic.UnknownType()
	}
	if declared, ok := value.DeclaredType(); ok {
		return declared
	}
	switch value.Kind() {
	case KindNull:
		return semantic.Type{Kind: semantic.TypeNull}
	case KindLogical:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}
	case KindNumber:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	case KindText:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	case KindType:
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "type"}
	case KindFunction:
		if callable, ok := value.Function(); ok {
			if typed, ok := callable.(interface{ FunctionType() semantic.Type }); ok {
				return typed.FunctionType()
			}
		}
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "function"}
	case KindList:
		items, ok := value.List()
		if !ok {
			return semantic.Type{Kind: semantic.TypeList, Item: runtimeSemanticTypePointer(semantic.UnknownType())}
		}
		itemType := semantic.UnknownType()
		for index, item := range items {
			current := semanticTypeFromRuntimeValue(item, context, depth+1)
			if index == 0 {
				itemType = current
			} else if !semantic.IsAssignable(current, itemType) || !semantic.IsAssignable(itemType, current) {
				itemType = semantic.UnknownType()
				break
			}
		}
		return semantic.Type{Kind: semantic.TypeList, Item: runtimeSemanticTypePointer(itemType)}
	case KindRecord:
		fields, ok := value.Fields()
		if !ok {
			return semantic.UnknownType()
		}
		typedFields := make([]semantic.TypeField, 0, len(fields))
		for _, field := range fields {
			typedFields = append(typedFields, semantic.TypeField{
				Name: field.Name,
				Type: semanticTypeFromRuntimeValue(field.Value, context, depth+1),
			})
		}
		return semantic.Type{Kind: semantic.TypeRecord, Fields: typedFields}
	case KindTable:
		if table, ok := value.Table(); ok && table != nil {
			columns := table.Columns()
			fields := make([]semantic.TypeField, 0, len(columns))
			for _, column := range columns {
				columnType := semanticTypeFromName(column.TypeName)
				if column.Type != nil {
					columnType = *column.Type
				}
				fields = append(fields, semantic.TypeField{Name: column.Name, Type: columnType})
			}
			return semantic.Type{Kind: semantic.TypeTable, Row: runtimeSemanticTypePointer(semantic.Type{Kind: semantic.TypeRecord, Fields: fields, Open: true})}
		}
	}
	return semantic.UnknownType()
}

func nativeParameterType(parameter NativeParameter) semantic.Type {
	if parameter.Type == nil {
		return semantic.UnknownType()
	}
	return cloneType(*parameter.Type)
}

func runtimeSemanticTypePointer(value semantic.Type) *semantic.Type {
	return &value
}

func runtimeTypeContainsVariable(root semantic.Type) bool {
	seen := make(map[*semantic.Type]bool)
	values := []semantic.Type{root}
	for len(values) > 0 {
		last := len(values) - 1
		current := values[last]
		values = values[:last]
		if current.Kind == semantic.TypeVariable {
			return true
		}
		push := func(pointer *semantic.Type) {
			if pointer != nil && !seen[pointer] {
				seen[pointer] = true
				values = append(values, *pointer)
			}
		}
		push(current.Item)
		push(current.Row)
		push(current.Return)
		for index := range current.Fields {
			values = append(values, current.Fields[index].Type)
		}
		for index := range current.Parameters {
			values = append(values, current.Parameters[index].Type)
		}
	}
	return false
}
