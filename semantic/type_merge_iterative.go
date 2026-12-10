package semantic

import "slices"

type mergeRecordFieldPlan struct {
	name     string
	fixed    Type
	child    int
	optional bool
}

// mergeTypesIterative evaluates common supertypes through the shared
// post-order worklist; cycle policy is enforced by MergeTypes.
func mergeTypesIterative(left, right Type) Type {
	return runTypeComposition(left, right, prepareMergeFrame, AnyType())
}

func prepareMergeFrame(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	immediate := func(value Type) (*Type, []typeCompositionPair, func([]Type) Type) {
		return &value, nil, nil
	}
	if left.Kind == TypeAny || right.Kind == TypeAny ||
		left.Kind == TypeUnknown || right.Kind == TypeUnknown {
		return immediate(AnyType())
	}
	// Never contributes no values to a common supertype.
	if left.Kind == TypeNever {
		return immediate(cloneType(right))
	}
	if right.Kind == TypeNever {
		return immediate(cloneType(left))
	}
	if left.Kind == TypeNullable && left.Item != nil &&
		(left.Item.Kind == TypeAny || left.Item.Kind == TypeUnknown) {
		left = AnyType()
	}
	if right.Kind == TypeNullable && right.Item != nil &&
		(right.Item.Kind == TypeAny || right.Item.Kind == TypeUnknown) {
		right = AnyType()
	}
	if left.Kind == TypeNullable || right.Kind == TypeNullable {
		if left.Kind == TypeNullable {
			if left.Item == nil {
				left = UnknownType()
			} else {
				left = *left.Item
			}
		}
		if right.Kind == TypeNullable {
			if right.Item == nil {
				right = UnknownType()
			} else {
				right = *right.Item
			}
		}
		return nil, []typeCompositionPair{{left: left, right: right}}, func(results []Type) Type {
			merged := results[0]
			if merged.Kind == TypeAny || merged.Kind == TypeUnknown ||
				merged.Kind == TypeNull || merged.Kind == TypeNullable {
				return merged
			}
			return NullableType(merged)
		}
	}
	if left.Kind == TypeNull {
		if right.Kind == TypeNull {
			return immediate(left)
		}
		return immediate(NullableType(right))
	}
	if right.Kind == TypeNull {
		return immediate(NullableType(left))
	}
	if left.Kind != right.Kind {
		return immediate(AnyType())
	}

	switch left.Kind {
	case TypePrimitive:
		if left.Name == right.Name {
			return immediate(left)
		}
		return immediate(AnyType())
	case TypeList:
		if left.Item == nil || right.Item == nil {
			return immediate(AnyType())
		}
		return nil, []typeCompositionPair{{left: *left.Item, right: *right.Item}}, func(results []Type) Type {
			return Type{Kind: TypeList, Item: typePointer(results[0])}
		}
	case TypeTable:
		if left.Row == nil || right.Row == nil {
			return immediate(AnyType())
		}
		return nil, []typeCompositionPair{{left: *left.Row, right: *right.Row}}, func(results []Type) Type {
			row := results[0]
			if row.Kind != TypeRecord && row.Kind != TypeAny {
				return AnyType()
			}
			return Type{Kind: TypeTable, Row: typePointer(row)}
		}
	case TypeRecord:
		return prepareRecordMerge(left, right)
	case TypeFunction:
		return prepareFunctionMerge(left, right)
	default:
		if left.String() == right.String() {
			return immediate(left)
		}
		return immediate(AnyType())
	}
}

func prepareRecordMerge(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	// For tiny records, a bounded linear scan is cheaper than allocating a
	// hash index and match bitmap. The general path below remains preferable
	// once either side grows beyond this small fixed threshold.
	if len(left.Fields) <= 8 && len(right.Fields) <= 8 {
		return prepareSmallRecordMerge(left, right)
	}
	plans := make([]mergeRecordFieldPlan, 0, len(left.Fields)+len(right.Fields))
	children := make([]typeCompositionPair, 0)
	rightIndex := make(map[string]int, len(right.Fields))
	matchedRight := make([]uint64, (len(right.Fields)+63)/64)
	for index := range right.Fields {
		rightIndex[right.Fields[index].Name] = index
	}
	for _, field := range left.Fields {
		if rightFieldIndex, exists := rightIndex[field.Name]; exists {
			other := right.Fields[rightFieldIndex]
			matchedRight[rightFieldIndex/64] |= uint64(1) << uint(rightFieldIndex%64)
			child := len(children)
			children = append(children, typeCompositionPair{left: field.Type, right: other.Type})
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, child: child, optional: field.Optional || other.Optional,
			})
		} else {
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, fixed: field.Type, child: -1, optional: true,
			})
		}
	}
	// Propagate the match bit to every occurrence of a shared right-side name.
	// This keeps duplicate-field compatibility while avoiding a map lookup for
	// each field in the output pass below.
	for index, field := range right.Fields {
		matchedIndex := rightIndex[field.Name]
		if matchedRight[matchedIndex/64]&(uint64(1)<<uint(matchedIndex%64)) != 0 {
			matchedRight[index/64] |= uint64(1) << uint(index%64)
		}
	}
	for index, field := range right.Fields {
		// Unmatched duplicate names are intentionally all preserved.
		if matchedRight[index/64]&(uint64(1)<<uint(index%64)) == 0 {
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, fixed: field.Type, child: -1, optional: true,
			})
		}
	}
	slices.SortFunc(plans, func(left, right mergeRecordFieldPlan) int {\n\t\tif left.name < right.name {\n\t\t\treturn -1\n\t\t}\n\t\tif left.name > right.name {\n\t\t\treturn 1\n\t\t}\n\t\treturn 0\n\t})

	return nil, children, func(results []Type) Type {
		fields := make([]TypeField, 0, len(plans))
		for _, plan := range plans {
			fieldType := plan.fixed
			if plan.child >= 0 {
				fieldType = results[plan.child]
			}
			fields = append(fields, TypeField{
				Name: plan.name, Type: fieldType, Optional: plan.optional,
			})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: left.Open || right.Open}
	}
}


// prepareSmallRecordMerge avoids auxiliary maps and bitmaps for tiny records.
// It deliberately scans the right side backwards so shared duplicate names
// retain the same last-occurrence-wins rule as the indexed implementation.
func prepareSmallRecordMerge(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	plans := make([]mergeRecordFieldPlan, 0, len(left.Fields)+len(right.Fields))
	children := make([]typeCompositionPair, 0)
	for _, field := range left.Fields {
		rightIndex := -1
		for index := len(right.Fields)-1; index >= 0; index-- {
			if right.Fields[index].Name == field.Name {
				rightIndex = index
				break
			}
		}
		if rightIndex >= 0 {
			other := right.Fields[rightIndex]
			child := len(children)
			children = append(children, typeCompositionPair{left: field.Type, right: other.Type})
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, child: child, optional: field.Optional || other.Optional,
			})
		} else {
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, fixed: field.Type, child: -1, optional: true,
			})
		}
	}
	for _, field := range right.Fields {
		foundOnLeft := false
		for _, leftField := range left.Fields {
			if leftField.Name == field.Name {
				foundOnLeft = true
				break
			}
		}
		if !foundOnLeft {
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, fixed: field.Type, child: -1, optional: true,
			})
		}
	}
	slices.SortFunc(plans, func(left, right mergeRecordFieldPlan) int {
		if left.name < right.name { return -1 }
		if left.name > right.name { return 1 }
		return 0
	})
	return nil, children, func(results []Type) Type {
		fields := make([]TypeField, 0, len(plans))
		for _, plan := range plans {
			fieldType := plan.fixed
			if plan.child >= 0 { fieldType = results[plan.child] }
			fields = append(fields, TypeField{Name: plan.name, Type: fieldType, Optional: plan.optional})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: left.Open || right.Open}
	}
}

func prepareFunctionMerge(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	if len(left.Parameters) != len(right.Parameters) {
		value := AnyType()
		return &value, nil, nil
	}
	mergedParameters := make([]FunctionTypeParameter, len(left.Parameters))
	for index := range left.Parameters {
		lp, rp := left.Parameters[index], right.Parameters[index]
		parameterType, compatible := intersectParameterDomains(
			effectiveFunctionParameterType(lp), effectiveFunctionParameterType(rp),
		)
		if !compatible {
			value := AnyType()
			return &value, nil, nil
		}
		name := lp.Name
		if name != rp.Name {
			name = ""
		}
		mergedParameters[index] = FunctionTypeParameter{
			Name: name, Type: parameterType, Optional: lp.Optional && rp.Optional,
		}
	}
	returnType := typeCompositionPair{left: typeOrUnknown(left.Return), right: typeOrUnknown(right.Return)}
	return nil, []typeCompositionPair{returnType}, func(results []Type) Type {
		result := results[0]
		return Type{Kind: TypeFunction, Parameters: mergedParameters, Return: typePointer(result)}
	}
}
