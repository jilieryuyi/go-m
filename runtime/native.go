package runtime

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrInvalidNativeFunction = errors.New("invalid native function")
	ErrDuplicateNative       = errors.New("native function already registered")
	ErrUnknownNative         = errors.New("native function not registered")
	ErrNativeArgumentType    = errors.New("native argument type mismatch")
)

// NativeParameter describes one named parameter accepted by a NativeFunction.
// Validate is optional; when present it must return nil for accepted values.
type NativeParameter struct {
	Name     string
	Optional bool
	Validate func(Value) error
}

// NativeImplementation executes a native function without evaluator context.
type NativeImplementation func(arguments []Value) (Value, error)

// ContextualNativeImplementation can participate in the caller's lazy
// evaluation chain and should be preferred for context-aware host functions.
type ContextualNativeImplementation func(arguments []Value, context *EvaluationContext) (Value, error)

// NativeFunction is a Go implementation exposed as an M callable. It keeps
// the legacy Callable interface while the evaluator detects NativeFunction
// and uses Invoke to preserve Go errors instead of encoding them as Values.
type NativeFunction struct {
	Name              string
	Parameters        []NativeParameter
	Implementation    NativeImplementation
	Contextual        ContextualNativeImplementation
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
	if f == nil || f.Name == "" || (f.Implementation == nil && f.Contextual == nil) {
		return Value{}, ErrInvalidNativeFunction
	}
	if err := f.validateArguments(arguments); err != nil {
		return Value{}, err
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	var value Value
	var err error
	if f.Contextual != nil {
		value, err = f.Contextual(arguments, context)
	} else {
		value, err = f.Implementation(arguments)
	}
	if err != nil {
		return Value{}, err
	}
	if value.Kind() == KindInvalid {
		return Value{}, fmt.Errorf("%w: %s returned an invalid value", ErrInvalidNativeFunction, f.Name)
	}
	if value.Kind() == KindError {
		return Value{}, mErrorFromValue(value)
	}
	return value, nil
}

func (f *NativeFunction) validateSignature() error {
	if f == nil || f.Name == "" || (f.Implementation == nil && f.Contextual == nil) {
		return ErrInvalidNativeFunction
	}
	seen := make(map[string]struct{}, len(f.Parameters))
	for _, parameter := range f.Parameters {
		if parameter.Name == "" {
			return fmt.Errorf("%w: empty parameter name", ErrInvalidNativeFunction)
		}
		if _, exists := seen[parameter.Name]; exists {
			return fmt.Errorf("%w: duplicate parameter %q", ErrInvalidNativeFunction, parameter.Name)
		}
		seen[parameter.Name] = struct{}{}
	}
	return nil
}

func (f *NativeFunction) validateArguments(arguments []Value) error {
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
		if index < len(f.Parameters) && f.Parameters[index].Validate != nil && !(f.Parameters[index].Optional && value.Kind() == KindNull) {
			if err := f.Parameters[index].Validate(value); err != nil {
				return fmt.Errorf("%w: %s.%s: %v", ErrNativeArgumentType, f.Name, f.Parameters[index].Name, err)
			}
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
	if function.Implementation == nil && function.Contextual == nil {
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
	copyOfFunction.Parameters = append([]NativeParameter(nil), function.Parameters...)
	r.functions[function.Name] = &copyOfFunction
	return nil
}

func requiredNativeArguments(parameters []NativeParameter) int {
	required := 0
	for _, parameter := range parameters {
		if !parameter.Optional {
			required++
		}
	}
	return required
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
	copyOfFunction.Parameters = append([]NativeParameter(nil), function.Parameters...)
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
