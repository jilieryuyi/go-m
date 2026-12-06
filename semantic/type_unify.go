package semantic

import (
	"fmt"
	"sort"
)

// GenericUnificationError classifies a structural generic-unification failure.
// Constraint solver errors are preserved directly for errors.As inspection.
type GenericUnificationError struct {
	Stage string
	Path string
	Cause error
}

func (e *GenericUnificationError) Error() string {
	if e == nil { return "generic unification failed" }
	if e.Path == "" { return fmt.Sprintf("generic unification %s failed: %v", e.Stage, e.Cause) }
	return fmt.Sprintf("generic unification %s failed at %s: %v", e.Stage, e.Path, e.Cause)
}

func (e *GenericUnificationError) Unwrap() error {
	if e == nil { return nil }
	return e.Cause
}

// unifyTypeVariables preserves the historical bool API.
func unifyTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	return unifyTypeVariablesDetailed(pattern, actual, variables) == nil
}

// unifyTypeVariablesDetailed applies generic constraints atomically and
// returns inspectable diagnostics without publishing partial substitutions.
func unifyTypeVariablesDetailed(pattern, actual Type, variables map[string]Type) error {
	// Work on a detached candidate so structural or constraint failures
	// never publish partial generic bindings. Graph-aware cloning preserves
	// recursive and shared type nodes.
	candidate := make(map[string]Type, len(variables))
	for name, typ := range variables { candidate[name] = cloneTypeGraph(typ) }
	constraints := NewGenericConstraintSet()
	if pattern.Kind == TypeFunction && actual.Kind == TypeFunction {
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			return &GenericUnificationError{Stage: "constraint collection", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("function signature shape or optionality mismatch")}
		}
		if !unifyFunctionSignatureTypeVariables(pattern, actual, candidate) {
			return &GenericUnificationError{Stage: "structural unification", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("function signature types are incompatible")}
		}
	} else if !unifyTypeVariablesInto(pattern, actual, candidate) {
		return &GenericUnificationError{Stage: "structural unification", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("pattern and actual types are structurally incompatible")}
	}
	if err := solveGenericSubstitutionConstraints(candidate, constraints); err != nil {
		return err
	}
	for name := range variables { delete(variables, name) }
	for name, typ := range candidate { variables[name] = typ }
	return nil
}

// solveGenericSubstitutionConstraints routes concrete generic evidence through
// the bound solver before publishing a unification result. Alias bindings are
// represented as equality (two subtype edges), allowing evidence discovered
// for either variable to resolve the other without choosing an arbitrary type.
func solveGenericSubstitutionConstraints(candidate map[string]Type, constraints *GenericConstraintSet) error {
	if constraints == nil { constraints = NewGenericConstraintSet() }
	names := make([]string, 0, len(candidate))
	for name := range candidate { names = append(names, name) }
	sort.Strings(names)
	for _, name := range names {
		typ := candidate[name]
		resolved := substituteKnownTypeVariables(typ, candidate)
		// Cyclic structural bounds are not representable in the current
		// finite-tree constraint store. Keep the graph-preserving binding;
		// structural unification and occurs checks have already validated it.
		if typeGraphHasCycle(resolved) { continue }
		switch resolved.Kind {
		case TypeUnknown:
			// Preserve unresolved/cyclic aliases as-is; the occurs check and
			// alias resolver own their diagnostics and safety.
			continue
		case TypeVariable:
			if resolved.Name == "" { return fmt.Errorf("generic %s resolves to an unnamed type variable", name) }
			if err := constraints.AddSubtypeRelation(name, resolved.Name); err != nil { return err }
			if err := constraints.AddSubtypeRelation(resolved.Name, name); err != nil { return err }
		default:
			if err := constraints.AddLowerBound(name, resolved); err != nil { return err }
		}
	}
	solved, err := constraints.Solve()
	if err != nil { return err }
	for name, typ := range solved { candidate[name] = cloneType(typ) }
	return nil
}

// unifyFunctionSignatureTypeVariables unifies a function signature at the
// root of a generic function-type constraint. Its declared parameter types
// provide ordinary argument evidence; callback types nested within those
// parameters use callback variance rules in unifyTypeVariablesInto.
func unifyFunctionSignatureTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if len(pattern.Parameters) != len(actual.Parameters) { return false }
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional { return false }
		if !unifyTypeVariablesInto(effectiveFunctionParameterType(pattern.Parameters[index]), effectiveFunctionParameterType(actual.Parameters[index]), variables) { return false }
	}
	if (pattern.Return == nil) != (actual.Return == nil) { return false }
	if pattern.Return != nil { return unifyTypeVariablesInto(*pattern.Return, *actual.Return, variables) }
	return true
}

// unifyNestedCallbackTypeVariables treats a function encountered inside
// another type as a callback: parameter domains are checked for shape only,
// while covariant return positions can contribute generic evidence.
func unifyNestedCallbackTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if len(pattern.Parameters) != len(actual.Parameters) { return false }
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional { return false }
	}
	if (pattern.Return == nil) != (actual.Return == nil) { return false }
	if pattern.Return != nil { return unifyCovariantTypeVariables(*pattern.Return, *actual.Return, variables) }
	return true
}

func unifyTypeVariablesInto(pattern, actual Type, variables map[string]Type) bool {
	return unifyTypeVariablesGraph(&pattern, &actual, variables, make(map[genericUnificationNodePair]bool))
}

type genericUnificationNodePair struct {
	pattern *Type
	actual *Type
}

// unifyTypeVariablesGraph performs coinductive structural unification. The
// active node-pair set closes recursive edges while preserving ordinary
// variable occurs checks and the existing callback variance policy.
// unifyTypeVariablesGraph evaluates structural unification with an explicit
// depth-first work stack. Exit frames preserve the former path-local active
// pair semantics, while variable binding remains atomic at the public API.
func unifyTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	return unifyTypeVariablesIterative(pattern, actual, variables, active, false)
}

func unifyTypeVariablesIterative(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool, rootCovariant bool) bool {
	type task struct {
		pattern, actual *Type
		covariant bool
		exit bool
	}
	stack := []task{{pattern: pattern, actual: actual, covariant: rootCovariant}}
	push := func(p, a *Type, covariant bool) {
		stack = append(stack, task{pattern: p, actual: a, covariant: covariant})
	}
	for len(stack) > 0 {
		index := len(stack)-1
		current := stack[index]
		stack = stack[:index]
		pattern, actual := current.pattern, current.actual
		if current.exit {
			delete(active, genericUnificationNodePair{pattern: pattern, actual: actual})
			continue
		}
		if pattern == nil || actual == nil {
			if pattern != actual { return false }
			continue
		}
		pair := genericUnificationNodePair{pattern: pattern, actual: actual}
		if active[pair] { continue }
		active[pair] = true
		stack = append(stack, task{pattern: pattern, actual: actual, exit: true})
		p, a := *pattern, *actual

		if p.Kind == TypeUnknown || a.Kind == TypeUnknown { continue }
		if p.Kind == TypeVariable {
			if p.Name == "" { return false }
			if a.Kind == TypeVariable {
				if a.Name == p.Name { continue }
				seenAliases := make(map[string]bool)
				for a.Kind == TypeVariable && a.Name != "" && !seenAliases[a.Name] {
					seenAliases[a.Name] = true
					bound, exists := variables[a.Name]
					if !exists { break }
					a = substituteKnownTypeVariables(bound, variables)
					if a.Kind == TypeUnknown { break }
				}
				if a.Kind == TypeUnknown { continue }
				if a.Kind == TypeVariable {
					if a.Name == p.Name { continue }
					if previous, alreadyBound := variables[p.Name]; alreadyBound {
						previous = substituteKnownTypeVariables(previous, variables)
						if previous.Kind == TypeUnknown { continue }
						if typeContainsVariableThroughBindings(previous, a.Name, variables, make(map[string]bool)) { return false }
						variables[a.Name] = cloneTypeGraph(previous)
						continue
					}
					variables[p.Name] = cloneTypeGraph(a)
					continue
				}
			}
			if typeContainsVariableThroughBindings(a, p.Name, variables, make(map[string]bool)) { return false }
			resolved := substituteKnownTypeVariables(a, variables)
			if previous, exists := variables[p.Name]; exists {
				previous = substituteKnownTypeVariables(previous, variables)
				if previous.Kind == TypeUnknown { variables[p.Name] = cloneTypeGraph(resolved); continue }
				if resolved.Kind == TypeUnknown { continue }
				merged, compatible := mergeGenericConstraintTypes(previous, resolved)
				if !compatible { return false }
				variables[p.Name] = cloneTypeGraph(merged)
				continue
			}
			variables[p.Name] = cloneTypeGraph(resolved)
			continue
		}

		if current.covariant {
			// Callback parameter domains are deliberately excluded from
			// evidence; only the callback result contributes constraints.
			if p.Kind == TypeFunction {
				if a.Kind != TypeFunction || len(p.Parameters) != len(a.Parameters) || (p.Return == nil) != (a.Return == nil) { return false }
				for i := range p.Parameters {
					if p.Parameters[i].Optional && !a.Parameters[i].Optional { return false }
				}
				if p.Return != nil { push(p.Return, a.Return, true) }
				continue
			}
			if p.Kind == TypeNullable && p.Kind != a.Kind {
				if a.Kind == TypeNull { continue }
				if p.Item != nil { push(p.Item, actual, true) }
				continue
			}
		}

		if p.Kind != a.Kind {
			if p.Kind == TypeNullable && p.Item != nil {
				if a.Kind == TypeNull { continue }
				push(p.Item, actual, current.covariant)
				continue
			}
			return false
		}
		switch p.Kind {
		case TypeNullable, TypeList:
			if p.Item != nil && a.Item != nil { push(p.Item, a.Item, current.covariant) }
		case TypeTable:
			if p.Row != nil && a.Row != nil { push(p.Row, a.Row, current.covariant) }
		case TypeRecord:
			actualFields := make(map[string]TypeField, len(a.Fields))
			actualIndexes := make(map[string]int, len(a.Fields))
			for i := range a.Fields {
				actualFields[a.Fields[i].Name] = a.Fields[i]
				actualIndexes[a.Fields[i].Name] = i
			}
			if !recordUnificationShapeCompatible(p, a, actualFields) { return false }
			for i := len(p.Fields)-1; i >= 0; i-- {
				field := &p.Fields[i]
				if otherIndex, exists := actualIndexes[field.Name]; exists {
					push(&field.Type, &a.Fields[otherIndex].Type, current.covariant)
				}
			}
		case TypeFunction:
			if len(p.Parameters) != len(a.Parameters) { return false }
			for i := range p.Parameters {
				if p.Parameters[i].Optional && !a.Parameters[i].Optional { return false }
			}
			if (p.Return == nil) != (a.Return == nil) { return false }
			if p.Return != nil { push(p.Return, a.Return, true) }
		case TypePrimitive:
			if p.Name != a.Name { return false }
		}
	}
	return true
}

// unifyCovariantTypeVariablesGraph shares the iterative unification engine,
// restricting evidence to covariant callback result positions.
func unifyCovariantTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	return unifyTypeVariablesIterative(pattern, actual, variables, active, true)
}

// substituteKnownTypeVariables resolves aliases that have bindings while
// preserving unbound generic variables. Constraint solving must not turn a
// partially known structure such as list<U> into list<unknown>, because U may
// receive evidence later or remain a meaningful unresolved type parameter.
func substituteKnownTypeVariables(source Type, variables map[string]Type) Type {
	return substituteKnownTypeVariablesGraph(source, variables, make(map[string]bool), make(map[*Type]*Type))
}

// substituteKnownTypeVariablesGraph preserves recursive/shared pointer nodes
// while resolving variable aliases. An alias cycle remains a variable node;
// it is not expanded into an invalid infinite tree.
func substituteKnownTypeVariablesGraph(source Type, variables map[string]Type, active map[string]bool, pointers map[*Type]*Type) Type {
	if source.Kind == TypeVariable {
		value, ok := variables[source.Name]
		if !ok || active[source.Name] { return cloneTypeGraph(source) }
		active[source.Name] = true
		resolved := substituteKnownTypeVariablesGraph(value, variables, active, pointers)
		delete(active, source.Name)
		return resolved
	}
	result := source
	result.Item = substituteKnownTypeVariablesPointer(source.Item, variables, active, pointers)
	result.Row = substituteKnownTypeVariablesPointer(source.Row, variables, active, pointers)
	result.Return = substituteKnownTypeVariablesPointer(source.Return, variables, active, pointers)
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields {
			result.Fields[index] = TypeField{Name:field.Name, Type:substituteKnownTypeVariablesGraph(field.Type, variables, active, pointers), Optional:field.Optional}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			result.Parameters[index] = FunctionTypeParameter{Name:parameter.Name, Type:substituteKnownTypeVariablesGraph(parameter.Type, variables, active, pointers), Optional:parameter.Optional}
		}
	}
	return result
}

func substituteKnownTypeVariablesPointer(source *Type, variables map[string]Type, active map[string]bool, pointers map[*Type]*Type) *Type {
	if source == nil { return nil }
	if existing, ok := pointers[source]; ok { return existing }
	clone := new(Type)
	pointers[source] = clone
	*clone = substituteKnownTypeVariablesGraph(*source, variables, active, pointers)
	return clone
}

// substituteTypeVariables returns a detached type tree with all known generic
// variables replaced. Alias chains are resolved transitively; unresolved or
// cyclic aliases become unknown rather than recursing indefinitely.
func substituteTypeVariables(source Type, variables map[string]Type) Type {
	return substituteTypeVariablesSeen(source, variables, make(map[string]bool))
}

func substituteTypeVariablesSeen(source Type, variables map[string]Type, active map[string]bool) Type {
	if source.Kind == TypeVariable {
		if active[source.Name] { return UnknownType() }
		value, ok := variables[source.Name]
		if !ok { return UnknownType() }
		active[source.Name] = true
		resolved := substituteTypeVariablesSeen(value, variables, active)
		delete(active, source.Name)
		return resolved
	}
	result := cloneType(source)
	if result.Item != nil { item := substituteTypeVariablesSeen(*result.Item, variables, active); result.Item = &item }
	if result.Row != nil { row := substituteTypeVariablesSeen(*result.Row, variables, active); result.Row = &row }
	if result.Return != nil { returned := substituteTypeVariablesSeen(*result.Return, variables, active); result.Return = &returned }
	for index := range result.Fields { result.Fields[index].Type = substituteTypeVariablesSeen(result.Fields[index].Type, variables, active) }
	for index := range result.Parameters { result.Parameters[index].Type = substituteTypeVariablesSeen(result.Parameters[index].Type, variables, active) }
	return result
}

// callbackAssignable checks a function value supplied as a callback. Unlike
// ordinary M function-value assignment, the callback's local parameter names
// are irrelevant because the host invokes it positionally.
func callbackAssignable(actual, expected Type) bool {
	// Callback values obey the same structural variance and optional-parameter
	// rules as ordinary function values. Parameter names are ignored by
	// functionAssignable; callback invocation is positional as well.
	return IsAssignable(actual, expected)
}


// genericUnificationMismatchPath locates the first structural mismatch while
// respecting the inference rule that nested callback parameter domains are
// shape-checked but are not generic evidence.
func genericUnificationMismatchPath(pattern, actual Type) string {
	if typeGraphHasCycle(pattern) || typeGraphHasCycle(actual) { return "recursive" }
	if pattern.Kind == TypeFunction && actual.Kind == TypeFunction {
		if len(pattern.Parameters) != len(actual.Parameters) { return "parameters" }
		for index := range pattern.Parameters {
			p, a := pattern.Parameters[index], actual.Parameters[index]
			path := "parameter." + p.Name
			if p.Optional && !a.Optional { return path + ".optional" }
			if mismatch := genericUnificationTypeMismatchPath(effectiveFunctionParameterType(p), effectiveFunctionParameterType(a), path); mismatch != "" { return mismatch }
		}
		if (pattern.Return == nil) != (actual.Return == nil) { return "return" }
		if pattern.Return != nil { return genericUnificationTypeMismatchPath(*pattern.Return, *actual.Return, "return") }
		return ""
	}
	if mismatch := genericUnificationTypeMismatchPath(pattern, actual, "type"); mismatch != "" { return mismatch }
	return "type"
}

func genericUnificationTypeMismatchPath(pattern, actual Type, path string) string {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown || pattern.Kind == TypeAny || actual.Kind == TypeAny { return "" }
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil && actual.Kind != TypeNull {
			return genericUnificationTypeMismatchPath(*pattern.Item, actual, path+".item")
		}
		return path
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		if pattern.Item == nil || actual.Item == nil { return "" }
		return genericUnificationTypeMismatchPath(*pattern.Item, *actual.Item, path+".item")
	case TypeTable:
		if pattern.Row == nil || actual.Row == nil { return "" }
		return genericUnificationTypeMismatchPath(*pattern.Row, *actual.Row, path+".row")
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields { actualFields[field.Name] = field }
		if actual.Open && !pattern.Open { return path+".open" }
		patternNames := make(map[string]struct{}, len(pattern.Fields))
		for _, field := range pattern.Fields {
			patternNames[field.Name] = struct{}{}
			other, ok := actualFields[field.Name]
			if !ok {
				if !field.Optional { return path+".field."+field.Name }
				continue
			}
			if !field.Optional && other.Optional { return path+".field."+field.Name+".optional" }
			if mismatch := genericUnificationTypeMismatchPath(field.Type, other.Type, path+".field."+field.Name); mismatch != "" { return mismatch }
		}
		if !pattern.Open {
			for _, field := range actual.Fields {
				if _, ok := patternNames[field.Name]; !ok { return path+".field."+field.Name+".extra" }
			}
		}
		return ""
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) { return path+".parameters" }
		for index := range pattern.Parameters {
			p, a := pattern.Parameters[index], actual.Parameters[index]
			parameterPath := path+".callback.parameter."+p.Name
			if p.Optional && !a.Optional { return parameterPath+".optional" }
			if mismatch := genericUnificationTypeMismatchPath(effectiveFunctionParameterType(p), effectiveFunctionParameterType(a), parameterPath); mismatch != "" { return mismatch }
		}
		if (pattern.Return == nil) != (actual.Return == nil) { return path+".callback.return" }
		if pattern.Return != nil {
			return genericUnificationTypeMismatchPath(*pattern.Return, *actual.Return, path+".callback.return")
		}
	case TypePrimitive:
		if pattern.Name != actual.Name { return path }
	}
	return ""
}
