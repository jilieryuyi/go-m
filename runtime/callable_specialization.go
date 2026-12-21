package runtime

import "github.com/jilieryuyi/go-m/semantic"

// specializeCallableTypes is the shared generic-instantiation boundary for
// interpreted and host callables. Evidence collection is non-forcing: static
// thunk annotations win, then already-completed values, otherwise Unknown.
func specializeCallableTypes(patterns []semantic.Type, arguments []*Thunk, supplied []bool) ([]semantic.Type, map[string]semantic.Type, error) {
	if len(patterns) != len(arguments) {
		return nil, nil, ErrInvalidArity
	}
	genericPatterns := make([]semantic.Type, 0, len(patterns))
	actuals := make([]semantic.Type, 0, len(patterns))
	for index, pattern := range patterns {
		if !runtimeTypeContainsVariable(pattern) {
			continue
		}
		genericPatterns = append(genericPatterns, pattern)
		actual := semantic.UnknownType()
		if arguments[index] != nil {
			if staticType, ok := arguments[index].StaticType(); ok && staticType.Kind != semantic.TypeUnknown {
				actual = staticType
			} else if index < len(supplied) && supplied[index] {
				if value, ok := arguments[index].CompletedValue(); ok {
					actual = semanticTypeFromRuntimeValue(value, nil, 0)
				}
			}
		}
		actuals = append(actuals, actual)
	}
	if len(genericPatterns) == 0 {
		result := make([]semantic.Type, len(patterns))
		for i := range patterns {
			result[i] = semantic.CloneType(patterns[i])
		}
		return result, map[string]semantic.Type{}, nil
	}
	substitution, err := semantic.InferTypeArguments(genericPatterns, actuals)
	if err != nil {
		return nil, nil, err
	}
	result := make([]semantic.Type, len(patterns))
	for i := range patterns {
		result[i] = semantic.SubstituteType(patterns[i], substitution)
	}
	return result, substitution, nil
}
