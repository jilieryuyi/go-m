package runtime

import (
	"errors"
	"fmt"
	"sync"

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
	Name              string
	Parameters        []NativeParameter
	Implementation    NativeImplementation
	Contextual        ContextualNativeImplementation
	PresenceAware     PresenceAwareNativeImplementation
	Lazy              LazyNativeImplementation
	ReturnType        *semantic.Type
}

// FunctionType exposes the callable shape of a native function. Declarative
// type metadata is preserved; parameters without it remain unknown because
// executable validators cannot be converted into semantic type descriptors.
func (f *NativeFunction) FunctionType() semantic.Type {
	if f == nil { return semantic.UnknownType() }
	result := semantic.Type{Kind: semantic.TypeFunction}
	for _, parameter := range f.Parameters {
		result.Parameters = append(result.Parameters, semantic.FunctionTypeParameter{
			Name: parameter.Name, Type: nativeParameterType(parameter), Optional: parameter.Optional,
		})
	}
	returnType := semantic.UnknownType()
	if f.ReturnType != nil { returnType = cloneType(*f.ReturnType) }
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
	if f == nil { return Value{}, ErrInvalidNativeFunction }
	supplied := make([]bool, len(f.Parameters))
	for i := 0; i < len(arguments) && i < len(supplied); i++ { supplied[i] = true }
	return f.invokeWithPresence(arguments, supplied, context)
}

func (f *NativeFunction) invokeWithPresence(arguments []Value, supplied []bool, context *EvaluationContext) (Value, error) {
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
	if err := checkInvocationContext(context); err != nil {
		return Value{}, err
	}
	return validateNativeResult(f.Name, value, f.ReturnType, context)
}

// InvokeWithThunks invokes a native function that explicitly opted into
// lazy arguments. Parameter validators run when their corresponding thunk is
// forced, not when the call is bound.
func (f *NativeFunction) InvokeWithThunks(arguments []*Thunk, context *EvaluationContext) (Value, error) {
	if f == nil || f.Name == "" || f.Lazy == nil { return Value{}, ErrInvalidNativeFunction }
	if err := f.validateSignature(); err != nil { return Value{}, err }
	if context == nil { context = NewEvaluationContext() }
	if err := checkInvocationContext(context); err != nil { return Value{}, err }
	leaveDepth, depthErr := context.enterEvaluationDepth()
	if depthErr != nil { return Value{}, depthErr }
	defer leaveDepth()
	frame, frameErr := prepareCallableArgumentFrame(nativeCallParameters(f.Parameters), arguments, f.Name)
	if frameErr != nil {
		return Value{}, frameErr
	}
	checked := frame.Thunks
	for i, parameter := range f.Parameters {
		if !frame.Supplied[i] {
			continue
		}
		param := parameter
		functionName := f.Name
		checked[i] = validatedArgumentThunk(checked[i], param.Type, param.Validate,
			func(value Value, cause error) error {
				if cause != nil {
					return fmt.Errorf("%w: %s.%s: %v", ErrNativeArgumentType, functionName, param.Name, cause)
				}
				return fmt.Errorf("%w: %s.%s expects %s, got %v", ErrNativeArgumentType, functionName, param.Name, param.Type.String(), value.Kind())
			})
	}
	value, err := f.Lazy(checked, context)
	if err != nil { return Value{}, err }
	if err := checkInvocationContext(context); err != nil { return Value{}, err }
	return validateNativeResult(f.Name, value, f.ReturnType, context)
}


// validateNativeResult is shared by eager and lazy native invocation so that
// invalid values, M error values, and declared return types have one contract.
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
	if f.Implementation != nil { implementationModes++ }
	if f.Contextual != nil { implementationModes++ }
	if f.PresenceAware != nil { implementationModes++ }
	if f.Lazy != nil { implementationModes++ }
	if implementationModes != 1 {
		return fmt.Errorf("%w: %s must configure exactly one implementation mode", ErrInvalidNativeFunction, f.Name)
	}
	if err := validateCallParameters(nativeCallParameters(f.Parameters)); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidNativeFunction, err)
	}
	return nil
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
		if index >= len(supplied) || !supplied[index] { continue }
		parameter := f.Parameters[index]
		if parameter.Validate != nil {
			if err := parameter.Validate(value); err != nil {
				return fmt.Errorf("%w: %s.%s: %v", ErrNativeArgumentType, f.Name, parameter.Name, err)
			}
		}
		if parameter.Type != nil {
			matches, err := valueMatchesType(value, *parameter.Type, context)
			if err != nil { return err }
			if !matches { return fmt.Errorf("%w: %s.%s expects %s, got %v", ErrNativeArgumentType, f.Name, parameter.Name, parameter.Type.String(), value.Kind()) }
		}
	}
	return nil
}

// NativeRegistry is a concurrency-safe registry of named native functions.
type NativeRegistry struct {
	mu        sync.RWMutex
	functions map[string]*NativeFunction
}

func NewNativeRegistry() *NativeRegistry {
	return &NativeRegistry{functions: make(map[string]*NativeFunction)}
}

func (r *NativeRegistry) Register(function *NativeFunction) error {
	if r == nil || function == nil || function.Name == "" {
		return ErrInvalidNativeFunction
	}
	if function.Implementation == nil && function.Contextual == nil && function.PresenceAware == nil && function.Lazy == nil {
		return ErrInvalidNativeFunction
	}
	// Validate signature metadata before publishing the function.
	if err := function.validateSignature(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.functions == nil {
		r.functions = make(map[string]*NativeFunction)
	}
	if _, exists := r.functions[function.Name]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateNative, function.Name)
	}
	copyOfFunction := *function
	copyOfFunction.Parameters = cloneNativeParameters(function.Parameters)
	if function.ReturnType != nil { returnType := cloneType(*function.ReturnType); copyOfFunction.ReturnType = &returnType }
	r.functions[function.Name] = &copyOfFunction
	return nil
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
	r.mu.RUnlock()
	if function == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownNative, name)
	}
	copyOfFunction := *function
	copyOfFunction.Parameters = cloneNativeParameters(function.Parameters)
	if function.ReturnType != nil { returnType := cloneType(*function.ReturnType); copyOfFunction.ReturnType = &returnType }
	return &copyOfFunction, nil
}

// Install defines all registered functions in an environment. Existing local
// bindings are not overwritten; installation stops at the first conflict.
func (r *NativeRegistry) Install(environment *Environment) error {
	if r == nil || environment == nil {
		return ErrInvalidNativeFunction
	}
	r.mu.RLock()
	functions := make([]*NativeFunction, 0, len(r.functions))
	for _, function := range r.functions {
		functions = append(functions, function)
	}
	r.mu.RUnlock()
	sortNativeFunctions(functions)
	for _, function := range functions {
		if err := environment.Define(function.Name, FunctionValue(function)); err != nil {
			return err
		}
	}
	return nil
}

func sortNativeFunctions(functions []*NativeFunction) {
	for i := 1; i < len(functions); i++ {
		for j := i; j > 0 && functions[j].Name < functions[j-1].Name; j-- {
			functions[j], functions[j-1] = functions[j-1], functions[j]
		}
	}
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
	}
	return result
}

func nativeParameterType(parameter NativeParameter) semantic.Type {
	if parameter.Type == nil { return semantic.UnknownType() }
	return cloneType(*parameter.Type)
}
