package semantic

// MergeTypes returns a conservative common supertype for values of left and
// right. It preserves structural information where possible and widens
// incompatible shapes to any. The operation is intended for schema inference
// and table-column reconciliation, not as a replacement for IsAssignable.
func MergeTypes(left, right Type) Type {
	// Equal recursive graphs can be preserved exactly. When distinct cyclic
	// graphs are merged, widen conservatively rather than expanding forever or
	// manufacturing a recursive result whose variance has not been proven.
	if TypesEqual(left, right) {
		return cloneTypeGraph(left)
	}
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) {
		return AnyType()
	}
	return mergeTypesIterative(left, right)
}

func intersectParameterDomains(left, right Type) (Type, bool) {
	// Keep this operation aligned with the inference engine's structural
	// intersection rules. A parameter in a common function type must accept
	// only values accepted by both source functions; records and containers
	// can often express that intersection even when neither side is directly
	// assignable to the other.
	return narrowerFunctionParameterType(left, right)
}
