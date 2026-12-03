package runtime

import "github.com/jilieryuyi/go-m/semantic"

// mergeSemanticTypes computes a conservative common supertype for values from
// multiple table inputs. It preserves structural information where possible;
// incompatible or unknown shapes widen to any.
func mergeSemanticTypes(left, right semantic.Type) semantic.Type {
	// Any/unknown already admit null and every concrete shape. Handle them
	// before nullable lifting; otherwise merge(any, number?) incorrectly
	// becomes any? and leaks a meaningless outer nullable wrapper.
	if left.Kind == semantic.TypeAny || right.Kind == semantic.TypeAny ||
		left.Kind == semantic.TypeUnknown || right.Kind == semantic.TypeUnknown {
		return semantic.AnyType()
	}
	// A nullable wrapper around any/unknown is redundant for the same reason:
	// these types already include null in their accepted value domain.
	if left.Kind == semantic.TypeNullable && left.Item != nil &&
		(left.Item.Kind == semantic.TypeAny || left.Item.Kind == semantic.TypeUnknown) {
		left = semantic.AnyType()
	}
	if right.Kind == semantic.TypeNullable && right.Item != nil &&
		(right.Item.Kind == semantic.TypeAny || right.Item.Kind == semantic.TypeUnknown) {
		right = semantic.AnyType()
	}
	if left.Kind == semantic.TypeNullable || right.Kind == semantic.TypeNullable {
		leftNullable := left.Kind == semantic.TypeNullable
		rightNullable := right.Kind == semantic.TypeNullable
		if leftNullable {
			if left.Item == nil { left = semantic.UnknownType() } else { left = *left.Item }
		}
		if rightNullable {
			if right.Item == nil { right = semantic.UnknownType() } else { right = *right.Item }
		}
		merged := mergeSemanticTypes(left, right)
		// An incompatible join widens to any, which already includes null.
		// Wrapping it as nullable-any is redundant and breaks canonical type
		// equality with the non-nullable any result.
		if merged.Kind == semantic.TypeAny || merged.Kind == semantic.TypeUnknown ||
			merged.Kind == semantic.TypeNull || merged.Kind == semantic.TypeNullable {
			return merged
		}
		return semantic.Type{Kind: semantic.TypeNullable, Item: &merged}
	}
	if left.Kind == semantic.TypeNull {
		if right.Kind == semantic.TypeNull { return left }
		if right.Kind == semantic.TypeAny || right.Kind == semantic.TypeUnknown { return semantic.AnyType() }
		if right.Kind == semantic.TypeNullable { return right }
		merged := right
		return semantic.Type{Kind: semantic.TypeNullable, Item: &merged}
	}
	if right.Kind == semantic.TypeNull {
		if left.Kind == semantic.TypeAny || left.Kind == semantic.TypeUnknown { return semantic.AnyType() }
		if left.Kind == semantic.TypeNullable { return left }
		merged := left
		return semantic.Type{Kind: semantic.TypeNullable, Item: &merged}
	}
	if left.Kind == semantic.TypeAny || right.Kind == semantic.TypeAny ||
		left.Kind == semantic.TypeUnknown || right.Kind == semantic.TypeUnknown {
		return semantic.AnyType()
	}
	if left.Kind != right.Kind { return semantic.AnyType() }

	switch left.Kind {
	case semantic.TypePrimitive:
		if left.Name == right.Name { return left }
		return semantic.AnyType()
	case semantic.TypeList:
		if left.Item == nil || right.Item == nil { return semantic.AnyType() }
		item := mergeSemanticTypes(*left.Item, *right.Item)
		return semantic.Type{Kind: semantic.TypeList, Item: &item}
	case semantic.TypeRecord:
		fields := make([]semantic.TypeField, 0, len(left.Fields)+len(right.Fields))
		rightByName := make(map[string]semantic.TypeField, len(right.Fields))
		leftNames := make(map[string]struct{}, len(left.Fields))
		for _, field := range right.Fields { rightByName[field.Name] = field }
		for _, field := range left.Fields {
			leftNames[field.Name] = struct{}{}
			if other, ok := rightByName[field.Name]; ok {
				fields = append(fields, semantic.TypeField{
					Name: field.Name,
					Type: mergeSemanticTypes(field.Type, other.Type),
					Optional: field.Optional || other.Optional,
				})
			} else {
				fields = append(fields, semantic.TypeField{Name:field.Name, Type:field.Type, Optional:true})
			}
		}
		for _, field := range right.Fields {
			if _, exists := leftNames[field.Name]; !exists {
				fields = append(fields, semantic.TypeField{Name:field.Name, Type:field.Type, Optional:true})
			}
		}
		return semantic.Type{Kind:semantic.TypeRecord, Fields:fields, Open:left.Open || right.Open}
	case semantic.TypeTable:
		if left.Row == nil || right.Row == nil { return semantic.AnyType() }
		row := mergeSemanticTypes(*left.Row, *right.Row)
		if row.Kind != semantic.TypeRecord && row.Kind != semantic.TypeAny { return semantic.AnyType() }
		return semantic.Type{Kind:semantic.TypeTable, Row:&row}
	case semantic.TypeFunction:
		return mergeFunctionSemanticTypes(left, right)
	default:
		if left.String() == right.String() { return left }
		return semantic.AnyType()
	}
}


// mergeFunctionSemanticTypes computes a conservative common supertype for
// function values. Parameter types must agree: widening a parameter to any
// would incorrectly claim that every source function accepts every argument.
// Optionality is intersected so the merged signature only promises omission
// when both source functions support it. Return types are covariant and merge
// recursively.
func mergeFunctionSemanticTypes(left, right semantic.Type) semantic.Type {
	if len(left.Parameters) != len(right.Parameters) { return semantic.AnyType() }
	merged := semantic.Type{Kind: semantic.TypeFunction}
	for index := range left.Parameters {
		lp, rp := left.Parameters[index], right.Parameters[index]
		parameterType, compatible := intersectFunctionParameterTypes(lp.Type, rp.Type)
		if !compatible { return semantic.AnyType() }
		name := lp.Name
		if name != rp.Name { name = "" }
		merged.Parameters = append(merged.Parameters, semantic.FunctionTypeParameter{
			Name: name, Type: parameterType, Optional: lp.Optional && rp.Optional,
		})
	}
	result := mergeSemanticTypes(typeOrUnknownSemantic(left.Return), typeOrUnknownSemantic(right.Return))
	merged.Return = &result
	return merged
}


// intersectFunctionParameterTypes finds a safe common parameter domain. A
// function accepting a wider domain can be used where a narrower one is
// required, so the joined callable contract uses the narrower compatible
// parameter type. Incomparable domains have no representable safe meet here.
func intersectFunctionParameterTypes(left, right semantic.Type) (semantic.Type, bool) {
	// Any/unknown are permissive in IsAssignable for error recovery, so handle
	// them explicitly before using assignability to identify the narrower side.
	if left.Kind == semantic.TypeAny || left.Kind == semantic.TypeUnknown { return right, true }
	if right.Kind == semantic.TypeAny || right.Kind == semantic.TypeUnknown { return left, true }
	if semantic.IsAssignable(left, right) { return left, true }
	if semantic.IsAssignable(right, left) { return right, true }
	return semantic.UnknownType(), false
}

func typeOrUnknownSemantic(value *semantic.Type) semantic.Type {
	if value == nil { return semantic.UnknownType() }
	return *value
}

// aggregationResultColumn keeps the legacy TypeName and structural Type
// metadata synchronized for all Group execution strategies.
func aggregationResultColumn(name, typeName string, typeInfo *semantic.Type) TableColumn {
	var copied *semantic.Type
	if typeInfo != nil {
		value := cloneType(*typeInfo)
		copied = &value
		if typeName == "" { typeName = value.String() }
	}
	if typeName == "" { typeName = "any" }
	return TableColumn{Name:name, TypeName:typeName, Type:copied}
}
