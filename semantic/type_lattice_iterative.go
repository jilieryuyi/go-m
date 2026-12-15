package semantic

import "sort"

type glbRecordFieldPlan struct {
	name     string
	fixed    Type
	child    int
	optional bool
}

// greatestLowerBoundIterative evaluates structural intersections with the
// shared post-order worklist. The public entry point handles cyclic graphs.
func greatestLowerBoundIterative(left, right Type) Type {
	return runTypeComposition(left, right, prepareGLBFrame, NeverType())
}

func prepareGLBFrame(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	immediate := func(value Type) (*Type, []typeCompositionPair, func([]Type) Type) {
		return &value, nil, nil
	}
	if left.Kind == TypeNever || right.Kind == TypeNever {
		return immediate(NeverType())
	}
	if left.Kind == TypeAny || left.Kind == TypeUnknown {
		return immediate(cloneType(right))
	}
	if right.Kind == TypeAny || right.Kind == TypeUnknown {
		return immediate(cloneType(left))
	}
	if left.Kind == TypeNull {
		if right.Kind == TypeNull || right.Kind == TypeNullable {
			return immediate(Type{Kind: TypeNull})
		}
		return immediate(NeverType())
	}
	if right.Kind == TypeNull {
		if left.Kind == TypeNullable {
			return immediate(Type{Kind: TypeNull})
		}
		return immediate(NeverType())
	}

	if left.Kind == TypeNullable || right.Kind == TypeNullable {
		leftInner, leftNullable := unwrapNullable(left)
		rightInner, rightNullable := unwrapNullable(right)
		return nil, []typeCompositionPair{{left: leftInner, right: rightInner}}, func(results []Type) Type {
			inner := results[0]
			if inner.Kind == TypeNever {
				if leftNullable && rightNullable {
					return Type{Kind: TypeNull}
				}
				return NeverType()
			}
			if leftNullable && rightNullable {
				return Type{Kind: TypeNullable, Item: typePointer(inner)}
			}
			return inner
		}
	}

	if left.Kind != right.Kind {
		if IsAssignable(left, right) {
			return immediate(cloneType(left))
		}
		if IsAssignable(right, left) {
			return immediate(cloneType(right))
		}
		return immediate(NeverType())
	}

	switch left.Kind {
	case TypePrimitive:
		if left.Name == right.Name {
			return immediate(left)
		}
		return immediate(NeverType())
	case TypeList:
		if left.Item == nil || right.Item == nil {
			return immediate(NeverType())
		}
		return nil, []typeCompositionPair{{left: *left.Item, right: *right.Item}}, func(results []Type) Type {
			return Type{Kind: TypeList, Item: typePointer(results[0])}
		}
	case TypeTable:
		if left.Row == nil || right.Row == nil {
			return immediate(NeverType())
		}
		return nil, []typeCompositionPair{{left: *left.Row, right: *right.Row}}, func(results []Type) Type {
			row := results[0]
			if row.Kind != TypeRecord && row.Kind != TypeNever {
				return NeverType()
			}
			return Type{Kind: TypeTable, Row: typePointer(row)}
		}
	case TypeRecord:
		return prepareRecordGLB(left, right)
	case TypeFunction:
		// Function intersections are not limited to choosing one operand:
		// parameter domains compose contravariantly and return domains
		// covariantly. The callable composer uses an explicit work stack, so
		// this remains safe for deeply nested finite signatures.
		combined, ok := combineNestedTypes(left, right, true)
		if !ok {
			return immediate(NeverType())
		}
		return immediate(combined)
	default:
		if TypesEqual(left, right) {
			return immediate(cloneType(left))
		}
		return immediate(NeverType())
	}
}

func prepareRecordGLB(left, right Type) (*Type, []typeCompositionPair, func([]Type) Type) {
	leftByName := make(map[string]TypeField, len(left.Fields))
	rightByName := make(map[string]TypeField, len(right.Fields))
	for _, field := range left.Fields {
		if _, exists := leftByName[field.Name]; exists {
			value := NeverType()
			return &value, nil, nil
		}
		leftByName[field.Name] = field
	}
	for _, field := range right.Fields {
		if _, exists := rightByName[field.Name]; exists {
			value := NeverType()
			return &value, nil, nil
		}
		rightByName[field.Name] = field
	}

	if !left.Open && !right.Open {
		if len(leftByName) != len(rightByName) {
			value := NeverType()
			return &value, nil, nil
		}
		for name := range leftByName {
			if _, exists := rightByName[name]; !exists {
				value := NeverType()
				return &value, nil, nil
			}
		}
	}
	if !left.Open {
		for name, field := range rightByName {
			if _, exists := leftByName[name]; !exists && !field.Optional {
				value := NeverType()
				return &value, nil, nil
			}
		}
	}
	if !right.Open {
		for name, field := range leftByName {
			if _, exists := rightByName[name]; !exists && !field.Optional {
				value := NeverType()
				return &value, nil, nil
			}
		}
	}

	plans := make([]glbRecordFieldPlan, 0, len(left.Fields)+len(right.Fields))
	children := make([]typeCompositionPair, 0)
	add := func(name string, lf TypeField, hasLeft bool, rf TypeField, hasRight bool) {
		if hasLeft && hasRight {
			childIndex := len(children)
			children = append(children, typeCompositionPair{left: lf.Type, right: rf.Type})
			plans = append(plans, glbRecordFieldPlan{
				name: name, child: childIndex, optional: lf.Optional && rf.Optional,
			})
			return
		}
		if hasLeft {
			plans = append(plans, glbRecordFieldPlan{name: name, fixed: lf.Type, child: -1, optional: lf.Optional})
		} else if hasRight {
			plans = append(plans, glbRecordFieldPlan{name: name, fixed: rf.Type, child: -1, optional: rf.Optional})
		}
	}

	if !left.Open {
		for name, lf := range leftByName {
			rf, exists := rightByName[name]
			add(name, lf, true, rf, exists)
		}
	} else if !right.Open {
		for name, rf := range rightByName {
			lf, exists := leftByName[name]
			add(name, lf, exists, rf, true)
		}
	} else {
		for name, lf := range leftByName {
			rf, exists := rightByName[name]
			add(name, lf, true, rf, exists)
		}
		for name, rf := range rightByName {
			if _, exists := leftByName[name]; !exists {
				add(name, TypeField{}, false, rf, true)
			}
		}
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].name < plans[j].name })

	return nil, children, func(results []Type) Type {
		fields := make([]TypeField, 0, len(plans))
		for _, plan := range plans {
			fieldType := plan.fixed
			if plan.child >= 0 {
				fieldType = results[plan.child]
				if fieldType.Kind == TypeNever && !plan.optional && left.Open && right.Open {
					// Open record intersections retain nested layers even when a
					// required field narrows to the empty domain.
				} else if fieldType.Kind == TypeNever && !plan.optional {
					return NeverType()
				}
			}
			fields = append(fields, TypeField{
				Name: plan.name, Type: fieldType, Optional: plan.optional,
			})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: left.Open && right.Open}
	}
}
