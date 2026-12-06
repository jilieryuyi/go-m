package semantic

import (
	"fmt"
	"sort"
)

// GenericParameter declares one quantified type variable and its optional
// lower/upper bounds. Bounds are semantic types and may refer to other
// parameters in the same signature.
type GenericParameter struct {
	Name string
	LowerBound *Type
	UpperBound *Type
}

// GenericSignature couples an ordered binder list with the callable type
// whose variables are bound by that list.
type GenericSignature struct {
	Parameters []GenericParameter
	Function Type
}

// GenericSignatureError describes an invalid binder declaration or failed
// instantiation while retaining the offending variable and bound direction.
type GenericSignatureError struct {
	Variable string
	Reason string
}

func (e *GenericSignatureError) Error() string {
	if e == nil { return "invalid generic signature" }
	if e.Variable == "" { return e.Reason }
	return fmt.Sprintf("generic parameter %q: %s", e.Variable, e.Reason)
}

// Validate checks binder uniqueness, free-variable references, and
// lower/upper-bound consistency without mutating the signature.
func (s GenericSignature) Validate() error {
	declared := make(map[string]struct{}, len(s.Parameters))
	for _, parameter := range s.Parameters {
		if parameter.Name == "" {
			return &GenericSignatureError{Reason:"empty binder name"}
		}
		if _, exists := declared[parameter.Name]; exists {
			return &GenericSignatureError{Variable:parameter.Name, Reason:"duplicate binder"}
		}
		declared[parameter.Name] = struct{}{}
	}
	allowed := make(map[string]struct{}, len(declared))
	for name := range declared { allowed[name] = struct{}{} }
	for _, parameter := range s.Parameters {
		for _, entry := range []struct{ label string; bound *Type }{
			{label:"lower bound",bound:parameter.LowerBound},
			{label:"upper bound",bound:parameter.UpperBound},
		} {
			if entry.bound == nil { continue }
			for _, name := range freeTypeVariables(*entry.bound) {
				if _, exists := allowed[name]; !exists {
					return &GenericSignatureError{Variable:parameter.Name, Reason:entry.label+" references unbound type variable "+name}
				}
			}
		}
		if parameter.LowerBound != nil && parameter.UpperBound != nil {
			// Bounds may refer to other binders. Their compatibility cannot be
			// decided until all variables have been inferred and substituted.
			dependent := len(freeTypeVariables(*parameter.LowerBound)) > 0 ||
				len(freeTypeVariables(*parameter.UpperBound)) > 0
			if !dependent && !IsAssignable(*parameter.LowerBound, *parameter.UpperBound) {
				return &GenericSignatureError{Variable:parameter.Name, Reason:"lower bound is not assignable to upper bound"}
			}
		}
	}
	for _, name := range freeTypeVariables(s.Function) {
		if _, exists := declared[name]; !exists {
			return &GenericSignatureError{Variable:name, Reason:"function type references an unbound type variable"}
		}
	}
	return nil
}

// Instantiate checks an actual callable type against the generic function
// signature, solves its substitutions atomically, enforces declared bounds,
// and returns a detached concrete signature.
func (s GenericSignature) Instantiate(actual Type) (Type, map[string]Type, error) {
	if err := s.Validate(); err != nil { return Type{}, nil, err }
	if s.Function.Kind != TypeFunction || actual.Kind != TypeFunction {
		return Type{}, nil, &GenericSignatureError{Reason:"generic and actual signatures must both be function types"}
	}
	substitution := make(map[string]Type, len(s.Parameters))
	if err := unifyTypeVariablesDetailed(s.Function, actual, substitution); err != nil {
		return Type{}, nil, err
	}
	parameters := append([]GenericParameter(nil), s.Parameters...)
	sort.Slice(parameters, func(i, j int) bool { return parameters[i].Name < parameters[j].Name })
	for _, parameter := range parameters {
		inferred, exists := substitution[parameter.Name]
		if !exists || inferred.Kind == TypeUnknown || inferred.Kind == TypeVariable {
			return Type{}, nil, &GenericSignatureError{Variable:parameter.Name, Reason:"could not infer a concrete type"}
		}
		if parameter.LowerBound != nil {
			lower := SubstituteType(*parameter.LowerBound, substitution)
			if !IsAssignable(lower, inferred) {
				return Type{}, nil, &GenericSignatureError{Variable:parameter.Name, Reason:"inferred type "+inferred.String()+" violates lower bound "+lower.String()}
			}
		}
		if parameter.UpperBound != nil {
			upper := SubstituteType(*parameter.UpperBound, substitution)
			if !IsAssignable(inferred, upper) {
				return Type{}, nil, &GenericSignatureError{Variable:parameter.Name, Reason:"inferred type "+inferred.String()+" violates upper bound "+upper.String()}
			}
		}
	}
	return InstantiateGenericType(s.Function, substitution), cloneTypeSubstitution(substitution), nil
}

func cloneTypeSubstitution(source map[string]Type) map[string]Type {
	result := make(map[string]Type, len(source))
	for name, typ := range source { result[name] = cloneTypeGraph(typ) }
	return result
}

// freeTypeVariables returns sorted distinct variable names occurring anywhere
// in a possibly shared or recursive type graph.
func freeTypeVariables(root Type) []string {
	seen := make(map[*Type]bool)
	names := make(map[string]struct{})
	stack := []Type{root}
	for len(stack) > 0 {
		last := len(stack)-1
		current := stack[last]
		stack = stack[:last]
		if current.Kind == TypeVariable && current.Name != "" { names[current.Name] = struct{}{} }
		for _, pointer := range []*Type{current.Item,current.Row,current.Return} {
			if pointer != nil && !seen[pointer] { seen[pointer] = true; stack = append(stack,*pointer) }
		}
		for index := range current.Fields { stack = append(stack,current.Fields[index].Type) }
		for index := range current.Parameters { stack = append(stack,current.Parameters[index].Type) }
	}
	result := make([]string,0,len(names))
	for name := range names { result = append(result,name) }
	sort.Strings(result)
	return result
}
