package semantic

// MergeTypes returns a conservative common supertype for values of left and
// right. It preserves structural information where possible and widens
// incompatible shapes to any. The operation is intended for schema inference
// and table-column reconciliation, not as a replacement for IsAssignable.
func MergeTypes(left, right Type) Type {
	// Scalar descriptors have no graph edges or structural collections. Handle
	// them without allocating equality/cycle-detection worklists or encoding a
	// fingerprint; this is the hot path for primitive List inference.
	if isAtomicTypeDescriptor(left) && isAtomicTypeDescriptor(right) {
		if left.Kind == right.Kind && left.Name == right.Name && left.Open == right.Open {
			return left
		}
		if left.Kind == TypePrimitive && right.Kind == TypePrimitive && left.Name == right.Name {
			return left
		}
		if left.Kind == TypeAny || right.Kind == TypeAny ||
			left.Kind == TypeUnknown || right.Kind == TypeUnknown {
			return AnyType()
		}
		if left.Kind == TypeNever { return right }
		if right.Kind == TypeNever { return left }
		if left.Kind == TypeNull { return NullableType(right) }
		if right.Kind == TypeNull { return NullableType(left) }
		if left.Kind != right.Kind { return AnyType() }
		if left.Kind == TypePrimitive { return AnyType() }
	}
	// Equal recursive graphs can be preserved exactly. When distinct cyclic
	// graphs are merged, widen conservatively rather than expanding forever or
	// manufacturing a recursive result whose variance has not been proven.
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) {
		if TypesEqual(left, right) {
			return cloneTypeGraph(left)
		}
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


// isAtomicTypeDescriptor identifies descriptors that cannot reference other
// type nodes and have no field or parameter collections. It intentionally
// accepts scalar kinds only; composite kinds may carry meaning in their
// structural members even when those members are malformed or empty.
func isAtomicTypeDescriptor(value Type) bool {
	if value.Item != nil || value.Row != nil || value.Return != nil ||
		len(value.Fields) != 0 || len(value.Parameters) != 0 {
		return false
	}
	switch value.Kind {
	case TypeUnknown, TypeAny, TypeNull, TypePrimitive, TypeNever, TypeVariable:
		return true
	default:
		return false
	}
}
