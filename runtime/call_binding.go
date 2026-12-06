package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

// callParameter is the common signature shape used by both Go-native and
// interpreted M callables.
type callParameter struct {
	name     string
	optional bool
}

// nativeCallParameters projects host descriptors onto the common M callable signature.
func nativeCallParameters(parameters []NativeParameter) []callParameter {
	result := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		result[i] = callParameter{name: parameter.Name, optional: parameter.Optional}
	}
	return result
}

// closureCallParameters projects AST declarations onto the common M callable signature.
func closureCallParameters(parameters []*ast.Parameter) ([]callParameter, error) {
	result := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		if parameter == nil || parameter.Name == nil || parameter.Name.Name == "" {
			return nil, fmt.Errorf("%w: parameter name is empty at index %d", ErrInvalidClosure, i)
		}
		result[i] = callParameter{name: parameter.Name.Name, optional: parameter.Optional}
	}
	if err := validateCallParameters(result); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDuplicateParameter, err)
	}
	return result, nil
}

func requiredCallParameters(parameters []callParameter) int {
	required := 0
	for _, parameter := range parameters {
		if !parameter.optional { required++ }
	}
	return required
}

// validateCallParameters rejects ambiguous signatures before argument binding.
// A duplicate name is especially dangerous for named calls: silently choosing
// the first parameter makes eager and lazy invocation paths behave unpredictably.
func validateCallParameters(parameters []callParameter) error {
	seen := make(map[string]struct{}, len(parameters))
	for index, parameter := range parameters {
		if parameter.name == "" {
			return fmt.Errorf("invalid callable parameter at index %d: empty name", index)
		}
		if _, exists := seen[parameter.name]; exists {
			return fmt.Errorf("duplicate callable parameter %q", parameter.name)
		}
		seen[parameter.name] = struct{}{}
	}
	return nil
}

// bindCallArguments applies M invocation binding rules consistently:
// positional arguments precede named arguments, names are unique, and
// omitted optional parameters materialize as null while the presence bitmap retains omission provenance.
func bindCallArguments(parameters []callParameter, callArguments []*ast.Argument, values []Value) ([]Value, error) {
	ordered, _, err := bindCallArgumentsWithPresence(parameters, callArguments, values)
	return ordered, err
}

// bindCallArgumentsWithPresence performs argument placement once and retains
// whether each parameter was explicitly supplied. Omitted optional parameters
// materialize as null, but their presence bit remains false.
func bindCallArgumentsWithPresence(parameters []callParameter, callArguments []*ast.Argument, values []Value) ([]Value, []bool, error) {
	if len(callArguments) != len(values) {
		return nil, nil, fmt.Errorf("invocation argument/value count mismatch")
	}
	positions, supplied, err := bindArgumentPositions(parameters, callArguments)
	if err != nil {
		return nil, nil, err
	}
	ordered := make([]Value, len(parameters))
	for argumentIndex, parameterIndex := range positions {
		ordered[parameterIndex] = values[argumentIndex]
	}
	for index := range parameters {
		if !supplied[index] {
			// The shared position binder has already rejected omitted required
			// parameters. Eager invocation materializes omitted optionals as null.
			ordered[index] = NullValue()
		}
	}
	return ordered, supplied, nil
}

// bindArgumentPositions is the single source of truth for M argument placement.
// Both eager values and lazy thunks use the same positions and validation rules,
// so named/positional mixing cannot drift between callable invocation modes.
func bindArgumentPositions(parameters []callParameter, callArguments []*ast.Argument) ([]int, []bool, error) {
	if err := validateCallParameters(parameters); err != nil {
		return nil, nil, err
	}
	parameterIndexes := make(map[string]int, len(parameters))
	for index, parameter := range parameters {
		parameterIndexes[parameter.name] = index
	}
	positions := make([]int, len(callArguments))
	for index := range positions {
		positions[index] = -1
	}
	supplied := make([]bool, len(parameters))
	next := 0
	namedStarted := false
	for index, argument := range callArguments {
		if argument == nil || argument.Value == nil {
			return nil, nil, fmt.Errorf("invalid invocation argument")
		}
		position := -1
		if argument.Name != nil {
			namedStarted = true
			if candidate, exists := parameterIndexes[argument.Name.Name]; exists {
				position = candidate
			}
			if position < 0 {
				return nil, nil, fmt.Errorf("unknown named argument %q", argument.Name.Name)
			}
		} else {
			if namedStarted {
				return nil, nil, fmt.Errorf("positional argument cannot follow a named argument")
			}
			for next < len(parameters) && supplied[next] {
				next++
			}
			position = next
			next++
		}
		if position < 0 || position >= len(parameters) {
			return nil, nil, ErrInvalidArity
		}
		if supplied[position] {
			return nil, nil, fmt.Errorf("argument for parameter %q supplied more than once", parameters[position].name)
		}
		positions[index] = position
		supplied[position] = true
	}
	for index, parameter := range parameters {
		if !supplied[index] && !parameter.optional {
			return nil, nil, fmt.Errorf("%w: missing parameter %q", ErrInvalidArity, parameter.name)
		}
	}
	return positions, supplied, nil
}

func bindNativeArgumentsWithPresence(parameters []NativeParameter, callArguments []*ast.Argument, values []Value) ([]Value, []bool, error) {
	return bindCallArgumentsWithPresence(nativeCallParameters(parameters), callArguments, values)
}

func bindNativeArguments(parameters []NativeParameter, callArguments []*ast.Argument, values []Value) ([]Value, error) {
	return bindCallArguments(nativeCallParameters(parameters), callArguments, values)
}

func bindClosureArguments(parameters []*ast.Parameter, callArguments []*ast.Argument, values []Value) ([]Value, error) {
	signature, err := closureCallParameters(parameters)
	if err != nil { return nil, err }
	return bindCallArguments(signature, callArguments, values)
}

// bindCallArgumentThunks binds delayed argument expressions without forcing
// them. Each parameter receives its own memoizing thunk; omitted optional
// parameters receive a thunk yielding M null.
func bindCallArgumentThunks(parameters []callParameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	if len(callArguments) != len(values) {
		return nil, fmt.Errorf("invocation argument/thunk count mismatch")
	}
	positions, supplied, err := bindArgumentPositions(parameters, callArguments)
	if err != nil {
		return nil, err
	}
	for _, value := range values {
		if value == nil {
			return nil, fmt.Errorf("invalid invocation argument thunk")
		}
	}
	ordered := make([]*Thunk, len(parameters))
	for argumentIndex, parameterIndex := range positions {
		ordered[parameterIndex] = values[argumentIndex]
	}
	// A nil slot intentionally preserves omission provenance. The closure and
	// native lazy invocation layers turn it into a null thunk without running
	// validators for a parameter that was not supplied.
	for index := range ordered {
		if !supplied[index] {
			ordered[index] = nil
		}
	}
	return ordered, nil
}

func bindClosureArgumentThunks(parameters []*ast.Parameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	signature, err := closureCallParameters(parameters)
	if err != nil { return nil, err }
	return bindCallArgumentThunks(signature, callArguments, values)
}

func bindNativeArgumentThunks(parameters []NativeParameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	return bindCallArgumentThunks(nativeCallParameters(parameters), callArguments, values)
}

 
// callableArgumentFrame is the normalized argument state shared by every
// callable implementation. Supplied records source-level presence while
// Thunks contains a usable lazy value for every declared parameter.
type callableArgumentFrame struct {
	Thunks   []*Thunk
	Supplied []bool
}

// prepareCallableArgumentFrame validates positional arity and normalizes
// omitted optional parameters without forcing any supplied argument.
func prepareCallableArgumentFrame(parameters []callParameter, arguments []*Thunk, callableName string) (*callableArgumentFrame, error) {
	if err := validateCallParameters(parameters); err != nil {
		return nil, err
	}
	required := requiredCallParameters(parameters)
	if len(arguments) < required || len(arguments) > len(parameters) {
		if callableName == "" {
			return nil, fmt.Errorf("%w: got %d argument(s), want %d..%d", ErrInvalidArity, len(arguments), required, len(parameters))
		}
		return nil, fmt.Errorf("%w: %s got %d argument(s), want %d..%d", ErrInvalidArity, callableName, len(arguments), required, len(parameters))
	}
	frame := &callableArgumentFrame{
		Thunks: make([]*Thunk, len(parameters)),
		Supplied: make([]bool, len(parameters)),
	}
	for index, parameter := range parameters {
		if index < len(arguments) && arguments[index] != nil {
			frame.Thunks[index] = arguments[index]
			frame.Supplied[index] = true
			continue
		}
		if !parameter.optional {
			return nil, fmt.Errorf("%w: missing parameter %q", ErrInvalidArity, parameter.name)
		}
		frame.Thunks[index] = omittedOptionalArgumentThunk()
	}
	return frame, nil
}
