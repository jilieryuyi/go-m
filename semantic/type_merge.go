package semantic

import "sort"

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

func mergeAcyclicTypes(left, right Type) Type {
	if left.Kind == TypeAny || right.Kind == TypeAny || left.Kind == TypeUnknown || right.Kind == TypeUnknown {
		return AnyType()
	}
	// Never contributes no values to a common supertype, so concrete
	// evidence on the other side determines the merged result.
	if left.Kind == TypeNever { return cloneType(right) }
	if right.Kind == TypeNever { return cloneType(left) }
	if left.Kind == TypeNullable && left.Item != nil && (left.Item.Kind == TypeAny || left.Item.Kind == TypeUnknown) { left = AnyType() }
	if right.Kind == TypeNullable && right.Item != nil && (right.Item.Kind == TypeAny || right.Item.Kind == TypeUnknown) { right = AnyType() }
	if left.Kind == TypeNullable || right.Kind == TypeNullable {
		if left.Kind == TypeNullable {
			if left.Item == nil { left = UnknownType() } else { left = *left.Item }
		}
		if right.Kind == TypeNullable {
			if right.Item == nil { right = UnknownType() } else { right = *right.Item }
		}
		merged := MergeTypes(left, right)
		if merged.Kind == TypeAny || merged.Kind == TypeUnknown || merged.Kind == TypeNull || merged.Kind == TypeNullable { return merged }
		return NullableType(merged)
	}
	if left.Kind == TypeNull {
		if right.Kind == TypeNull { return left }
		return NullableType(right)
	}
	if right.Kind == TypeNull { return NullableType(left) }
	if left.Kind != right.Kind { return AnyType() }

	switch left.Kind {
	case TypePrimitive:
		if left.Name == right.Name { return left }
		return AnyType()
	case TypeList:
		if left.Item == nil || right.Item == nil { return AnyType() }
		item := MergeTypes(*left.Item, *right.Item)
		return Type{Kind: TypeList, Item: typePointer(item)}
	case TypeRecord:
		fields := make([]TypeField, 0, len(left.Fields)+len(right.Fields))
		rightByName := make(map[string]TypeField, len(right.Fields))
		leftNames := make(map[string]struct{}, len(left.Fields))
		for _, field := range right.Fields { rightByName[field.Name] = field }
		for _, field := range left.Fields {
			leftNames[field.Name] = struct{}{}
			if other, ok := rightByName[field.Name]; ok {
				fields = append(fields, TypeField{Name: field.Name, Type: MergeTypes(field.Type, other.Type), Optional: field.Optional || other.Optional})
			} else {
				fields = append(fields, TypeField{Name: field.Name, Type: field.Type, Optional: true})
			}
		}
		for _, field := range right.Fields {
			if _, exists := leftNames[field.Name]; !exists { fields = append(fields, TypeField{Name: field.Name, Type: field.Type, Optional: true}) }
		}
		// Canonical field ordering keeps equivalent schema merges stable when
		// input rows arrive in a different column order.
		sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
		return Type{Kind: TypeRecord, Fields: fields, Open: left.Open || right.Open}
	case TypeTable:
		if left.Row == nil || right.Row == nil { return AnyType() }
		row := MergeTypes(*left.Row, *right.Row)
		if row.Kind != TypeRecord && row.Kind != TypeAny { return AnyType() }
		return Type{Kind: TypeTable, Row: &row}
	case TypeFunction:
		return mergeFunctionTypes(left, right)
	default:
		if left.String() == right.String() { return left }
		return AnyType()
	}
}

func mergeFunctionTypes(left, right Type) Type {
	if len(left.Parameters) != len(right.Parameters) { return AnyType() }
	merged := Type{Kind: TypeFunction}
	for index := range left.Parameters {
		lp, rp := left.Parameters[index], right.Parameters[index]
		parameterType, compatible := intersectParameterDomains(effectiveFunctionParameterType(lp), effectiveFunctionParameterType(rp))
		if !compatible { return AnyType() }
		name := lp.Name
		if name != rp.Name { name = "" }
		merged.Parameters = append(merged.Parameters, FunctionTypeParameter{Name: name, Type: parameterType, Optional: lp.Optional && rp.Optional})
	}
	result := MergeTypes(typeOrUnknown(left.Return), typeOrUnknown(right.Return))
	merged.Return = &result
	return merged
}

func intersectParameterDomains(left, right Type) (Type, bool) {
	// Keep this operation aligned with the inference engine's structural
	// intersection rules. A parameter in a common function type must accept
	// only values accepted by both source functions; records and containers
	// can often express that intersection even when neither side is directly
	// assignable to the other.
	return narrowerFunctionParameterType(left, right)
}
