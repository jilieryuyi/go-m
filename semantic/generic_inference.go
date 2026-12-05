package semantic

import "fmt"

// CollectFunctionSignatureGenericConstraints adds type evidence from an actual
// function value to a generic function signature. The operation is atomic: if
// the signatures are structurally incompatible, constraints is unchanged.
//
// Pattern is the declared generic signature and actual is the supplied
// function type. Function parameter positions are contravariant; return
// positions are covariant.
func CollectFunctionSignatureGenericConstraints(pattern, actual Type, constraints *GenericConstraintSet) error {
	if constraints == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	if err := ValidateAcyclicType(pattern); err != nil {
		return fmt.Errorf("invalid generic function signature: %w", err)
	}
	if err := ValidateAcyclicType(actual); err != nil {
		return fmt.Errorf("invalid actual function signature: %w", err)
	}
	if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
		return fmt.Errorf("function type %s is incompatible with generic signature %s", actual.String(), pattern.String())
	}
	return nil
}

// InferFunctionTypeArguments infers generic substitutions by matching an
// actual function type against a generic function signature. The optional
// cache reuses successful solves; failed collection and solving are never
// cached. An empty substitution is returned when the signature contains no
// inferable generic variables.
func InferFunctionTypeArguments(pattern, actual Type, cache *GenericInferenceCache) (map[string]Type, error) {
	constraints := NewGenericConstraintSet()
	if err := CollectFunctionSignatureGenericConstraints(pattern, actual, constraints); err != nil {
		return nil, err
	}
	return constraints.SolveCached(cache)
}
