package semantic

import "sort"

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

func greatestLowerBoundAcyclic(left, right Type) Type {
	if left.Kind == TypeNever || right.Kind == TypeNever { return NeverType() }
	if left.Kind == TypeAny { return cloneType(right) }
	if right.Kind == TypeAny { return cloneType(left) }
	if left.Kind == TypeUnknown { return cloneType(right) }
	if right.Kind == TypeUnknown { return cloneType(left) }
	if left.Kind == TypeNull {
		if right.Kind == TypeNull || right.Kind == TypeNullable { return Type{Kind:TypeNull} }
		return NeverType()
	}
	if right.Kind == TypeNull {
		if left.Kind == TypeNullable { return Type{Kind:TypeNull} }
		return NeverType()
	}
	if left.Kind == TypeNullable || right.Kind == TypeNullable {
		leftInner, leftNullable := unwrapNullable(left)
		rightInner, rightNullable := unwrapNullable(right)
		inner := greatestLowerBoundAcyclic(leftInner, rightInner)
		if inner.Kind == TypeNever {
			if leftNullable && rightNullable { return Type{Kind:TypeNull} }
			return NeverType()
		}
		if leftNullable && rightNullable { return NullableType(inner) }
		return inner
	}
	if left.Kind != right.Kind {
		if IsAssignable(left, right) { return cloneType(left) }
		if IsAssignable(right, left) { return cloneType(right) }
		return NeverType()
	}
	switch left.Kind {
	case TypePrimitive:
		if left.Name == right.Name { return left }
		return NeverType()
	case TypeList:
		if left.Item == nil || right.Item == nil { return NeverType() }
		// The intersection of two list domains may still contain the empty
		// list even when their element domains are disjoint. list<never> is
		// therefore a valid and more precise lower bound than never.
		item := greatestLowerBoundAcyclic(*left.Item, *right.Item)
		return Type{Kind:TypeList, Item:typePointer(item)}
	case TypeRecord:
		return greatestLowerBoundRecords(left, right)
	case TypeTable:
		if left.Row == nil || right.Row == nil { return NeverType() }
		row := greatestLowerBoundAcyclic(*left.Row, *right.Row)
		if row.Kind != TypeRecord && row.Kind != TypeNever { return NeverType() }
		// Like lists, tables can be empty. Even when two row schemas have no
		// common row, the empty table inhabits both table domains.
		return Type{Kind:TypeTable, Row:typePointer(row)}
	case TypeFunction:
		// The current grammar has no overload/intersection function node.
		// Keep a directly comparable operand when possible; otherwise the
		// intersection is not representable.
		if IsAssignable(left, right) { return cloneType(left) }
		if IsAssignable(right, left) { return cloneType(right) }
		return NeverType()
	default:
		if TypesEqual(left, right) { return cloneType(left) }
		return NeverType()
	}
}

func unwrapNullable(value Type) (Type, bool) {
	if value.Kind != TypeNullable { return value, false }
	if value.Item == nil { return UnknownType(), true }
	return *value.Item, true
}

func greatestLowerBoundRecords(left, right Type) Type {
	leftByName := make(map[string]TypeField, len(left.Fields))
	rightByName := make(map[string]TypeField, len(right.Fields))
	for _, field := range left.Fields {
		if _, duplicate := leftByName[field.Name]; duplicate { return NeverType() }
		leftByName[field.Name] = field
	}
	for _, field := range right.Fields {
		if _, duplicate := rightByName[field.Name]; duplicate { return NeverType() }
		rightByName[field.Name] = field
	}

	// Closed records require an exact field set. An open operand can add
	// constraints, but it cannot force a required field absent from a closed
	// operand's shape.
	if !left.Open && !right.Open {
		if len(leftByName) != len(rightByName) { return NeverType() }
		for name := range leftByName {
			if _, exists := rightByName[name]; !exists { return NeverType() }
		}
	}
	if !left.Open {
		for name, field := range rightByName {
			if _, exists := leftByName[name]; !exists && !field.Optional { return NeverType() }
		}
	}
	if !right.Open {
		for name, field := range leftByName {
			if _, exists := rightByName[name]; !exists && !field.Optional { return NeverType() }
		}
	}

	fields := make([]TypeField, 0, len(left.Fields)+len(right.Fields))
	appendField := func(name string, lf TypeField, hasLeft bool, rf TypeField, hasRight bool) bool {
		if hasLeft && hasRight {
			fieldType := greatestLowerBoundAcyclic(lf.Type, rf.Type)
			optional := lf.Optional && rf.Optional
			if fieldType.Kind == TypeNever && !optional { return false }
			fields = append(fields, TypeField{Name:name, Type:fieldType, Optional:optional})
			return true
		}
		if hasLeft { fields = append(fields, lf); return true }
		if hasRight { fields = append(fields, rf); return true }
		return true
	}

	if !left.Open {
		for name, lf := range leftByName {
			rf, exists := rightByName[name]
			if !appendField(name, lf, true, rf, exists) { return NeverType() }
		}
	} else if !right.Open {
		for name, rf := range rightByName {
			lf, exists := leftByName[name]
			if !appendField(name, lf, exists, rf, true) { return NeverType() }
		}
	} else {
		for name, lf := range leftByName {
			rf, exists := rightByName[name]
			if !appendField(name, lf, true, rf, exists) { return NeverType() }
		}
		for name, rf := range rightByName {
			if _, exists := leftByName[name]; !exists { fields = append(fields, rf) }
		}
	}
	sort.Slice(fields, func(i,j int) bool { return fields[i].Name < fields[j].Name })
	return Type{Kind:TypeRecord, Fields:fields, Open:left.Open && right.Open}
}
