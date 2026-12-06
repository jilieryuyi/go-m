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


// typeGraphHasCycle detects pointer cycles across every graph edge.
func typeGraphHasCycle(root Type) bool {
	active := make(map[*Type]bool)
	visited := make(map[*Type]bool)
	var visitValue func(Type) bool
	var visitPointer func(*Type) bool
	visitPointer = func(node *Type) bool {
		if node == nil { return false }
		if active[node] { return true }
		if visited[node] { return false }
		active[node] = true
		if visitValue(*node) { return true }
		delete(active, node)
		visited[node] = true
		return false
	}
	visitValue = func(node Type) bool {
		if visitPointer(node.Item) || visitPointer(node.Row) || visitPointer(node.Return) { return true }
		for index := range node.Fields { if visitValue(node.Fields[index].Type) { return true } }
		for index := range node.Parameters { if visitValue(node.Parameters[index].Type) { return true } }
		return false
	}
	return visitValue(root)
}
