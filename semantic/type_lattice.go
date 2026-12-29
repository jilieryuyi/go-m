package semantic

// LeastUpperBound returns the narrowest currently representable type that
// accepts values from both input types. It shares the schema-inference merge
// rules and is kept as a named lattice operation for constraint solvers.
func LeastUpperBound(left, right Type) Type {
	return MergeTypes(left, right)
}

// GreatestLowerBound returns the broadest currently representable type that
// is assignable to both inputs. When an intersection cannot be represented by
// the current type grammar, it returns never rather than widening unsafely.
func GreatestLowerBound(left, right Type) Type {
	if TypesEqual(left, right) { return cloneTypeGraph(left) }
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) {
		if IsAssignable(left, right) { return cloneTypeGraph(left) }
		if IsAssignable(right, left) { return cloneTypeGraph(right) }
		return NeverType()
	}
	return greatestLowerBoundIterative(left, right)
}

func unwrapNullable(value Type) (Type, bool) {
	if value.Kind != TypeNullable { return value, false }
	if value.Item == nil { return UnknownType(), true }
	return *value.Item, true
}

