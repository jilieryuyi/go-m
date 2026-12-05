package semantic

// unifyTypeVariables applies a generic constraint atomically. Failed structural
// matches must not leak bindings discovered before the mismatch.
func unifyTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	candidate := make(map[string]Type, len(variables))
	for name, typ := range variables { candidate[name] = cloneType(typ) }
	if !unifyTypeVariablesInto(pattern, actual, candidate) { return false }
	for name := range variables { delete(variables, name) }
	for name, typ := range candidate { variables[name] = typ }
	return true
}

func unifyTypeVariablesInto(pattern, actual Type, variables map[string]Type) bool {
	if pattern.Kind == TypeVariable {
		if pattern.Name == "" { return false }
		if actual.Kind == TypeUnknown { return true }
		if actual.Kind == TypeVariable { return actual.Name == pattern.Name }
		if typeContainsVariable(actual, pattern.Name) { return false }
		if previous, exists := variables[pattern.Name]; exists {
			if previous.Kind == TypeUnknown { variables[pattern.Name] = cloneType(actual); return true }
			if actual.Kind == TypeUnknown { return true }
			if previous.Kind == TypeAny || actual.Kind == TypeAny { variables[pattern.Name] = AnyType(); return true }
			return previous.String() == actual.String() || (IsAssignable(previous, actual) && IsAssignable(actual, previous))
		}
		variables[pattern.Name] = cloneType(actual)
		return true
	}
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown { return true }
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil {
			if actual.Kind == TypeNull { return true }
			return unifyTypeVariablesInto(*pattern.Item, actual, variables)
		}
		return false
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		if pattern.Item == nil || actual.Item == nil { return true }
		return unifyTypeVariablesInto(*pattern.Item, *actual.Item, variables)
	case TypeTable:
		if pattern.Row == nil || actual.Row == nil { return true }
		return unifyTypeVariablesInto(*pattern.Row, *actual.Row, variables)
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields { actualFields[field.Name] = field }
		for _, field := range pattern.Fields {
			other, ok := actualFields[field.Name]
			if !ok { if field.Optional { continue }; return false }
			if !unifyTypeVariablesInto(field.Type, other.Type, variables) { return false }
		}
		return true
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) { return false }
		for index := range pattern.Parameters {
			// Callback-local parameter names are chosen by the lambda author;
			// only their positional type and optionality constrain inference.
			if pattern.Parameters[index].Optional != actual.Parameters[index].Optional { return false }
			if !unifyTypeVariablesInto(pattern.Parameters[index].Type, actual.Parameters[index].Type, variables) { return false }
		}
		if (pattern.Return == nil) != (actual.Return == nil) { return false }
		if pattern.Return != nil { return unifyTypeVariablesInto(*pattern.Return, *actual.Return, variables) }
		return true
	case TypePrimitive:
		return pattern.Name == actual.Name
	default:
		return pattern.Kind == actual.Kind
	}
}


// typeContainsVariable reports whether a type tree refers to the named
// generic variable. Binding T to a structure containing T would create an
// infinite recursive type and make substitution/formatting non-terminating.
func typeContainsVariable(typ Type, name string) bool {
	if typ.Kind == TypeVariable {
		return typ.Name == name
	}
	if typ.Item != nil && typeContainsVariable(*typ.Item, name) { return true }
	if typ.Row != nil && typeContainsVariable(*typ.Row, name) { return true }
	if typ.Return != nil && typeContainsVariable(*typ.Return, name) { return true }
	for _, field := range typ.Fields {
		if typeContainsVariable(field.Type, name) { return true }
	}
	for _, parameter := range typ.Parameters {
		if typeContainsVariable(parameter.Type, name) { return true }
	}
	return false
}

// unifyCallbackTypeVariables learns generic variables from a callback's return
// type only. Callback parameter domains are checked separately by
// callbackAssignable after ordinary arguments have established the generic
// substitutions. Treating callback parameters as invariant unification inputs
// incorrectly rejects safe contravariant callbacks and can infer T from a
// lambda-local annotation instead of the data argument.
func unifyCallbackTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown {
		return true
	}
	if pattern.Kind != TypeFunction || actual.Kind != TypeFunction {
		return false
	}
	if len(pattern.Parameters) != len(actual.Parameters) {
		return false
	}
	if (pattern.Return == nil) != (actual.Return == nil) {
		return false
	}
	candidate := make(map[string]Type, len(variables))
	for name, typ := range variables {
		candidate[name] = cloneType(typ)
	}
	if pattern.Return != nil && !unifyCovariantTypeVariables(*pattern.Return, *actual.Return, candidate) {
		return false
	}
	for name := range variables {
		delete(variables, name)
	}
	for name, typ := range candidate {
		variables[name] = typ
	}
	return true
}

// unifyCovariantTypeVariables collects generic evidence only through
// covariant result positions. Nested callbacks reverse variance again: their
// parameter domains are checked later by callbackAssignable and must not bind
// variables, while their return positions can contribute evidence.
func unifyCovariantTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown {
		return true
	}
	if pattern.Kind == TypeVariable {
		return unifyTypeVariablesInto(pattern, actual, variables)
	}
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil {
			if actual.Kind == TypeNull {
				return true
			}
			return unifyCovariantTypeVariables(*pattern.Item, actual, variables)
		}
		return false
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		if pattern.Item == nil || actual.Item == nil {
			return true
		}
		return unifyCovariantTypeVariables(*pattern.Item, *actual.Item, variables)
	case TypeTable:
		if pattern.Row == nil || actual.Row == nil {
			return true
		}
		return unifyCovariantTypeVariables(*pattern.Row, *actual.Row, variables)
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields {
			actualFields[field.Name] = field
		}
		for _, field := range pattern.Fields {
			other, ok := actualFields[field.Name]
			if !ok {
				if field.Optional {
					continue
				}
				return false
			}
			if !unifyCovariantTypeVariables(field.Type, other.Type, variables) {
				return false
			}
		}
		return true
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) {
			return false
		}
		if (pattern.Return == nil) != (actual.Return == nil) {
			return false
		}
		if pattern.Return == nil {
			return true
		}
		return unifyCovariantTypeVariables(*pattern.Return, *actual.Return, variables)
	case TypePrimitive:
		return pattern.Name == actual.Name
	default:
		return pattern.Kind == actual.Kind
	}
}

// substituteTypeVariables returns a detached type tree with all known generic
// variables replaced. Unresolved variables become unknown, not any: lack of
// evidence must not silently widen a contract to arbitrary values.
func substituteTypeVariables(source Type, variables map[string]Type) Type {
	if source.Kind == TypeVariable {
		if value, ok := variables[source.Name]; ok { return cloneType(value) }
		return UnknownType()
	}
	result := cloneType(source)
	if result.Item != nil { item := substituteTypeVariables(*result.Item, variables); result.Item = &item }
	if result.Row != nil { row := substituteTypeVariables(*result.Row, variables); result.Row = &row }
	if result.Return != nil { returned := substituteTypeVariables(*result.Return, variables); result.Return = &returned }
	for index := range result.Fields { result.Fields[index].Type = substituteTypeVariables(result.Fields[index].Type, variables) }
	for index := range result.Parameters { result.Parameters[index].Type = substituteTypeVariables(result.Parameters[index].Type, variables) }
	return result
}

// callbackAssignable checks a function value supplied as a callback. Unlike
// ordinary M function-value assignment, the callback's local parameter names
// are irrelevant because the host invokes it positionally.
func callbackAssignable(actual, expected Type) bool {
	if actual.Kind == TypeUnknown || expected.Kind == TypeUnknown { return true }
	if actual.Kind != TypeFunction || expected.Kind != TypeFunction { return false }
	if len(actual.Parameters) != len(expected.Parameters) { return false }
	for index := range actual.Parameters {
		actualParameter, expectedParameter := actual.Parameters[index], expected.Parameters[index]
		if expectedParameter.Optional && !actualParameter.Optional { return false }
		if !functionParameterDomainAssignable(expectedParameter.Type, actualParameter.Type) { return false }
	}
	return functionReturnTypeAssignable(typeOrUnknown(actual.Return), typeOrUnknown(expected.Return))
}
