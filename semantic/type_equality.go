package semantic

import "bytes"

// TypesEqual reports structural type identity. Record field order and function
// parameter names are ignored, matching M's structural conformance rules.
// Unlike assignability, equality does not apply Any/Unknown widening rules.
func TypesEqual(left, right Type) bool {
	if !typesEqualGraph(&left, &right, make(map[typePair]bool)) {
		return false
	}
	// Recursive pointer topology is part of the canonical identity used by
	// generic-instantiation cache keys. Keep equality and fingerprints aligned.
	return bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right))
}

func typesEqualGraph(left, right *Type, active map[typePair]bool) bool {
	if left == nil || right == nil { return left == right }
	pair := typePair{source:left, target:right}
	if active[pair] { return true }
	active[pair] = true
	defer delete(active, pair)

	l, r := *left, *right
	// TypeKind is an exported enum and callers can construct values outside
	// the declared range. Such descriptors are malformed, not equal types.
	if l.Kind > TypeNever || r.Kind > TypeNever { return false }
	if l.Kind != r.Kind || l.Name != r.Name || l.Open != r.Open { return false }
	if !typesEqualGraph(l.Item, r.Item, active) ||
		!typesEqualGraph(l.Row, r.Row, active) ||
		!typesEqualGraph(l.Return, r.Return, active) { return false }

	if len(l.Fields) != len(r.Fields) { return false }
	rightFields := make(map[string]*TypeField, len(r.Fields))
	for index := range r.Fields {
		field := &r.Fields[index]
		if _, exists := rightFields[field.Name]; exists { return false }
		rightFields[field.Name] = field
	}
	leftNames := make(map[string]struct{}, len(l.Fields))
	for index := range l.Fields {
		field := &l.Fields[index]
		if _, exists := leftNames[field.Name]; exists { return false }
		leftNames[field.Name] = struct{}{}
		other, exists := rightFields[field.Name]
		if !exists || field.Optional != other.Optional || !typesEqualGraph(&field.Type, &other.Type, active) { return false }
	}

	if len(l.Parameters) != len(r.Parameters) { return false }
	for index := range l.Parameters {
		lp, rp := l.Parameters[index], r.Parameters[index]
		if lp.Optional != rp.Optional { return false }
		// Optional parameters implicitly admit null. Compare their effective
		// argument domains, matching the canonical fingerprint encoder.
		leftParameterType := effectiveFunctionParameterType(lp)
		rightParameterType := effectiveFunctionParameterType(rp)
		if !typesEqualGraph(&leftParameterType, &rightParameterType, active) { return false }
	}
	return true
}


// typeGraphHasCycle detects pointer cycles across every graph edge without
// recursive calls. Completed shared subgraphs are visited only once.
func typeGraphHasCycle(root Type) bool {
	const (
		cycleValue uint8 = iota
		cyclePointer
		cycleExit
	)
	type task struct {
		kind uint8
		value Type
		pointer *Type
	}

	active := make(map[*Type]bool)
	visited := make(map[*Type]bool)
	stack := []task{{kind: cycleValue, value: root}}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]

		switch current.kind {
		case cycleExit:
			delete(active, current.pointer)
			visited[current.pointer] = true
		case cyclePointer:
			if current.pointer == nil {
				continue
			}
			if active[current.pointer] {
				return true
			}
			if visited[current.pointer] {
				continue
			}
			active[current.pointer] = true
			stack = append(stack,
				task{kind: cycleExit, pointer: current.pointer},
				task{kind: cycleValue, value: *current.pointer},
			)
		case cycleValue:
			node := current.value
			for index := len(node.Parameters) - 1; index >= 0; index-- {
				stack = append(stack, task{kind: cycleValue, value: node.Parameters[index].Type})
			}
			for index := len(node.Fields) - 1; index >= 0; index-- {
				stack = append(stack, task{kind: cycleValue, value: node.Fields[index].Type})
			}
			stack = append(stack,
				task{kind: cyclePointer, pointer: node.Return},
				task{kind: cyclePointer, pointer: node.Row},
				task{kind: cyclePointer, pointer: node.Item},
			)
		}
	}
	return false
}
