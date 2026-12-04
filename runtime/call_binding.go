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
	if err := validateCallParameters(parameters); err != nil { return nil, err }
	var parameterIndexes map[string]int
	if len(callArguments) != len(values) {
		return nil, fmt.Errorf("invocation argument/value count mismatch")
	}
	ordered := make([]Value, len(parameters))
	supplied := make([]bool, len(parameters))
	next := 0
	namedStarted := false
	for index, argument := range callArguments {
		if argument == nil || argument.Value == nil {
			return nil, fmt.Errorf("invalid invocation argument")
		}
		position := -1
		if argument.Name != nil {
			namedStarted = true
			if parameterIndexes == nil {
				parameterIndexes = make(map[string]int, len(parameters))
				for index, parameter := range parameters { parameterIndexes[parameter.name] = index }
			}
			if candidate, exists := parameterIndexes[argument.Name.Name]; exists {
				position = candidate
			}
			if position < 0 {
				return nil, fmt.Errorf("unknown named argument %q", argument.Name.Name)
			}
		} else {
			if namedStarted {
				return nil, fmt.Errorf("positional argument cannot follow a named argument")
			}
			for next < len(parameters) && supplied[next] {
				next++
			}
			position = next
			next++
		}
		if position < 0 || position >= len(parameters) {
			return nil, ErrInvalidArity
		}
		if supplied[position] {
			return nil, fmt.Errorf("argument for parameter %q supplied more than once", parameters[position].name)
		}
		ordered[position] = values[index]
		supplied[position] = true
	}
	for index, parameter := range parameters {
		if supplied[index] {
			continue
		}
		if !parameter.optional {
			return nil, fmt.Errorf("%w: missing parameter %q", ErrInvalidArity, parameter.name)
		}
		ordered[index] = NullValue()
	}
	return ordered, nil
}

func bindCallArgumentsWithPresence(parameters []callParameter, callArguments []*ast.Argument, values []Value) ([]Value, []bool, error) {
	ordered, err := bindCallArguments(parameters, callArguments, values)
	if err != nil { return nil, nil, err }
	supplied := make([]bool, len(parameters))
	parameterIndexes := make(map[string]int, len(parameters))
	for index, parameter := range parameters { parameterIndexes[parameter.name] = index }
	next := 0
	for _, argument := range callArguments {
		position := next
		if argument.Name != nil {
			position = parameterIndexes[argument.Name.Name]
		} else {
			for position < len(supplied) && supplied[position] { position++ }
			next = position + 1
		}
		if position >= 0 && position < len(supplied) { supplied[position] = true }
	}
	return ordered, supplied, nil
}

func bindNativeArgumentsWithPresence(parameters []NativeParameter, callArguments []*ast.Argument, values []Value) ([]Value, []bool, error) {
	signature := make([]callParameter, len(parameters))
	for i, parameter := range parameters { signature[i] = callParameter{name: parameter.Name, optional: parameter.Optional} }
	return bindCallArgumentsWithPresence(signature, callArguments, values)
}

func bindNativeArguments(parameters []NativeParameter, callArguments []*ast.Argument, values []Value) ([]Value, error) {
	signature := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		signature[i] = callParameter{name: parameter.Name, optional: parameter.Optional}
	}
	return bindCallArguments(signature, callArguments, values)
}

func bindClosureArguments(parameters []*ast.Parameter, callArguments []*ast.Argument, values []Value) ([]Value, error) {
	signature := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		if parameter == nil || parameter.Name == nil || parameter.Name.Name == "" {
			return nil, fmt.Errorf("invalid closure parameter at index %d", i)
		}
		signature[i] = callParameter{name: parameter.Name.Name, optional: parameter.Optional}
	}
	return bindCallArguments(signature, callArguments, values)
}


// bindCallArgumentThunks binds delayed argument expressions without forcing
// them. Each parameter receives its own memoizing thunk; omitted optional
// parameters receive a thunk yielding M null.
func bindCallArgumentThunks(parameters []callParameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	if err := validateCallParameters(parameters); err != nil { return nil, err }
	parameterIndexes := make(map[string]int, len(parameters))
	for index, parameter := range parameters { parameterIndexes[parameter.name] = index }
	if len(callArguments) != len(values) {
		return nil, fmt.Errorf("invocation argument/thunk count mismatch")
	}
	ordered := make([]*Thunk, len(parameters))
	supplied := make([]bool, len(parameters))
	next := 0
	namedStarted := false
	for index, argument := range callArguments {
		if argument == nil || argument.Value == nil || values[index] == nil {
			return nil, fmt.Errorf("invalid invocation argument thunk")
		}
		position := -1
		if argument.Name != nil {
			namedStarted = true
			if candidate, exists := parameterIndexes[argument.Name.Name]; exists {
				position = candidate
			}
			if position < 0 { return nil, fmt.Errorf("unknown named argument %q", argument.Name.Name) }
		} else {
			if namedStarted { return nil, fmt.Errorf("positional argument cannot follow a named argument") }
			for next < len(parameters) && supplied[next] { next++ }
			position = next
			next++
		}
		if position < 0 || position >= len(parameters) { return nil, ErrInvalidArity }
		if supplied[position] { return nil, fmt.Errorf("argument for parameter %q supplied more than once", parameters[position].name) }
		ordered[position] = values[index]
		supplied[position] = true
	}
	for index, parameter := range parameters {
		if supplied[index] { continue }
		if !parameter.optional { return nil, fmt.Errorf("%w: missing parameter %q", ErrInvalidArity, parameter.name) }
		ordered[index] = nil
	}
	return ordered, nil
}

func bindClosureArgumentThunks(parameters []*ast.Parameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	signature := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		if parameter == nil || parameter.Name == nil || parameter.Name.Name == "" {
			return nil, fmt.Errorf("invalid closure parameter at index %d", i)
		}
		signature[i] = callParameter{name: parameter.Name.Name, optional: parameter.Optional}
	}
	return bindCallArgumentThunks(signature, callArguments, values)
}

func bindNativeArgumentThunks(parameters []NativeParameter, callArguments []*ast.Argument, values []*Thunk) ([]*Thunk, error) {
	signature := make([]callParameter, len(parameters))
	for i, parameter := range parameters {
		signature[i] = callParameter{name: parameter.Name, optional: parameter.Optional}
	}
	return bindCallArgumentThunks(signature, callArguments, values)
}
