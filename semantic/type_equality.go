package semantic

// TypesEqual reports structural type identity. Record field order and function
// parameter names are ignored, matching M's structural conformance rules.
// Unlike assignability, equality does not apply Any/Unknown widening rules.
func TypesEqual(left, right Type) bool {
	return typesEqualGraph(&left, &right, make(map[typePair]bool))
}

func typesEqualGraph(left, right *Type, active map[typePair]bool) bool {
	if left == nil || right == nil { return left == right }
	pair := typePair{source:left, target:right}
	if active[pair] { return true }
	active[pair] = true
	defer delete(active, pair)

	l, r := *left, *right
	if l.Kind != r.Kind || l.Name != r.Name || l.Open != r.Open { return false }
	if !typesEqualGraph(l.Item, r.Item, active) ||
		!typesEqualGraph(l.Row, r.Row, active) ||
		!typesEqualGraph(l.Return, r.Return, active) { return false }

	if len(l.Fields) != len(r.Fields) { return false }
	rightFields := make(map[string]TypeField, len(r.Fields))
	for _, field := range r.Fields {
		if _, exists := rightFields[field.Name]; exists { return false }
		rightFields[field.Name] = field
	}
	for _, field := range l.Fields {
		other, exists := rightFields[field.Name]
		if !exists || field.Optional != other.Optional || !typesEqualGraph(&field.Type, &other.Type, active) { return false }
	}

	if len(l.Parameters) != len(r.Parameters) { return false }
	for index := range l.Parameters {
		lp, rp := l.Parameters[index], r.Parameters[index]
		if lp.Optional != rp.Optional { return false }
		leftType, rightType := effectiveFunctionParameterType(lp), effectiveFunctionParameterType(rp)
		if !typesEqualGraph(&leftType, &rightType, active) { return false }
	}
	return true
}
