package semantic

import "sort"

type mergePair struct {
	left  Type
	right Type
}

type mergeRecordFieldPlan struct {
	name     string
	fixed    Type
	child    int
	optional bool
}

type mergeFrame struct {
	pair        mergePair
	initialized bool
	children    []mergePair
	results     []Type
	nextChild   int
	build       func([]Type) Type
}

// mergeTypesIterative computes structural common supertypes in post-order.
// The explicit frame stack keeps deeply nested container, record, nullable,
// and function-return structures independent of Go call-stack depth.
func mergeTypesIterative(left, right Type) Type {
	stack := []mergeFrame{{pair: mergePair{left: left, right: right}}}
	var completed Type
	hasCompleted := false

	for len(stack) > 0 {
		last := len(stack) - 1
		frame := &stack[last]
		if !frame.initialized {
			immediate, children, build := prepareMergeFrame(frame.pair.left, frame.pair.right)
			frame.initialized = true
			if immediate != nil {
				completed = *immediate
				stack = stack[:last]
				hasCompleted = true
			} else {
				frame.children = children
				frame.results = make([]Type, 0, len(children))
				frame.build = build
			}
		} else if frame.nextChild < len(frame.children) {
			child := frame.children[frame.nextChild]
			frame.nextChild++
			stack = append(stack, mergeFrame{pair: child})
			hasCompleted = false
			continue
		} else {
			completed = frame.build(frame.results)
			stack = stack[:last]
			hasCompleted = true
		}

		if hasCompleted {
			if len(stack) == 0 {
				return completed
			}
			parent := &stack[len(stack)-1]
			parent.results = append(parent.results, completed)
			hasCompleted = false
		}
	}
	return AnyType()
}

func prepareMergeFrame(left, right Type) (*Type, []mergePair, func([]Type) Type) {
	immediate := func(value Type) (*Type, []mergePair, func([]Type) Type) {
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
		return nil, []mergePair{{left: left, right: right}}, func(results []Type) Type {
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
		return nil, []mergePair{{left: *left.Item, right: *right.Item}}, func(results []Type) Type {
			return Type{Kind: TypeList, Item: typePointer(results[0])}
		}
	case TypeTable:
		if left.Row == nil || right.Row == nil {
			return immediate(AnyType())
		}
		return nil, []mergePair{{left: *left.Row, right: *right.Row}}, func(results []Type) Type {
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

func prepareRecordMerge(left, right Type) (*Type, []mergePair, func([]Type) Type) {
	plans := make([]mergeRecordFieldPlan, 0, len(left.Fields)+len(right.Fields))
	children := make([]mergePair, 0)
	rightByName := make(map[string]TypeField, len(right.Fields))
	leftNames := make(map[string]struct{}, len(left.Fields))
	for _, field := range right.Fields {
		rightByName[field.Name] = field
	}
	for _, field := range left.Fields {
		leftNames[field.Name] = struct{}{}
		if other, exists := rightByName[field.Name]; exists {
			child := len(children)
			children = append(children, mergePair{left: field.Type, right: other.Type})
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
		if _, exists := leftNames[field.Name]; !exists {
			plans = append(plans, mergeRecordFieldPlan{
				name: field.Name, fixed: field.Type, child: -1, optional: true,
			})
		}
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].name < plans[j].name })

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

func prepareFunctionMerge(left, right Type) (*Type, []mergePair, func([]Type) Type) {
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
	returnType := mergePair{left: typeOrUnknown(left.Return), right: typeOrUnknown(right.Return)}
	return nil, []mergePair{returnType}, func(results []Type) Type {
		result := results[0]
		return Type{Kind: TypeFunction, Parameters: mergedParameters, Return: typePointer(result)}
	}
}
