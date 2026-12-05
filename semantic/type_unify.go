package semantic

// unifyTypeVariables binds variables in a generic signature pattern using an
// actual argument type. It deliberately handles only structural positions
// represented by Type; host-specific constraints can be layered above it.
func unifyTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if pattern.Kind == TypeVariable {
		if pattern.Name == "" { return false }
		if actual.Kind == TypeUnknown { return true }
		if actual.Kind == TypeVariable && actual.Name == pattern.Name { return true }
		if previous, exists := variables[pattern.Name]; exists {
			return previous.String() == actual.String() || IsAssignable(actual, previous)
		}
		variables[pattern.Name] = cloneType(actual)
		return true
	}
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown { return true }
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil {
			if actual.Kind == TypeNull { return true }
			return unifyTypeVariables(*pattern.Item, actual, variables)
		}
		return false
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		if pattern.Item == nil || actual.Item == nil { return true }
		return unifyTypeVariables(*pattern.Item, *actual.Item, variables)
	case TypeTable:
		if pattern.Row == nil || actual.Row == nil { return true }
		return unifyTypeVariables(*pattern.Row, *actual.Row, variables)
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields { actualFields[field.Name] = field }
		for _, field := range pattern.Fields {
			other, ok := actualFields[field.Name]
			if !ok {
				if field.Optional { continue }
				return false
			}
			if !unifyTypeVariables(field.Type, other.Type, variables) { return false }
		}
		return true
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) { return false }
		for index := range pattern.Parameters {
			if !unifyTypeVariables(pattern.Parameters[index].Type, actual.Parameters[index].Type, variables) { return false }
		}
		if pattern.Return != nil && actual.Return != nil {
			return unifyTypeVariables(*pattern.Return, *actual.Return, variables)
		}
		return true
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
