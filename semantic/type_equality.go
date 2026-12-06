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

func typesEqualGraph(left, right *Type, _ map[typePair]bool) bool {
	type comparison struct { left, right *Type }
	seen := make(map[typePair]bool)
	stack := []comparison{{left: left, right: right}}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		l, r := current.left, current.right
		if l == nil || r == nil {
			if l != r { return false }
			continue
		}
		pair := typePair{source: l, target: r}
		if seen[pair] { continue }
		seen[pair] = true

		leftType, rightType := *l, *r
		// TypeKind is exported and can be constructed outside the declared
		// range. Malformed descriptors are not structurally equal.
		if leftType.Kind > TypeNever || rightType.Kind > TypeNever { return false }
		if leftType.Kind != rightType.Kind ||
			leftType.Name != rightType.Name ||
			leftType.Open != rightType.Open { return false }

		stack = append(stack,
			comparison{left: leftType.Item, right: rightType.Item},
			comparison{left: leftType.Row, right: rightType.Row},
			comparison{left: leftType.Return, right: rightType.Return},
		)

		if len(leftType.Fields) != len(rightType.Fields) { return false }
		rightFields := make(map[string]*TypeField, len(rightType.Fields))
		for index := range rightType.Fields {
			field := &rightType.Fields[index]
			if _, exists := rightFields[field.Name]; exists { return false }
			rightFields[field.Name] = field
		}
		leftNames := make(map[string]struct{}, len(leftType.Fields))
		for index := range leftType.Fields {
			field := &leftType.Fields[index]
			if _, exists := leftNames[field.Name]; exists { return false }
			leftNames[field.Name] = struct{}{}
			other, exists := rightFields[field.Name]
			if !exists || field.Optional != other.Optional { return false }
			stack = append(stack, comparison{left: &field.Type, right: &other.Type})
		}

		if len(leftType.Parameters) != len(rightType.Parameters) { return false }
		for index := range leftType.Parameters {
			leftParameter, rightParameter := leftType.Parameters[index], rightType.Parameters[index]
			if leftParameter.Optional != rightParameter.Optional { return false }
			// Formal parameter names are non-semantic. Optional parameters
			// compare their effective argument domains, as in the fingerprint.
			leftParameterType := effectiveFunctionParameterType(leftParameter)
			rightParameterType := effectiveFunctionParameterType(rightParameter)
			stack = append(stack, comparison{left: &leftParameterType, right: &rightParameterType})
		}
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
