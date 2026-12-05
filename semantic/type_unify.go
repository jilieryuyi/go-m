package semantic

import (
	"fmt"
	"sort"
)

// GenericUnificationError classifies a structural generic-unification failure.
// Constraint solver errors are preserved directly for errors.As inspection.
type GenericUnificationError struct {
	Stage string
	Path string
	Cause error
}

func (e *GenericUnificationError) Error() string {
	if e == nil { return "generic unification failed" }
	if e.Path == "" { return fmt.Sprintf("generic unification %s failed: %v", e.Stage, e.Cause) }
	return fmt.Sprintf("generic unification %s failed at %s: %v", e.Stage, e.Path, e.Cause)
}

func (e *GenericUnificationError) Unwrap() error {
	if e == nil { return nil }
	return e.Cause
}

// unifyTypeVariables preserves the historical bool API.
func unifyTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	return unifyTypeVariablesDetailed(pattern, actual, variables) == nil
}

// unifyTypeVariablesDetailed applies generic constraints atomically and
// returns inspectable diagnostics without publishing partial substitutions.
func unifyTypeVariablesDetailed(pattern, actual Type, variables map[string]Type) error {
	// Work on a detached candidate so structural or constraint failures
	// never publish partial generic bindings. Graph-aware cloning preserves
	// recursive and shared type nodes.
	candidate := make(map[string]Type, len(variables))
	for name, typ := range variables { candidate[name] = cloneTypeGraph(typ) }
	constraints := NewGenericConstraintSet()
	if pattern.Kind == TypeFunction && actual.Kind == TypeFunction {
		if !collectFunctionSignatureGenericConstraints(pattern, actual, constraints) {
			return &GenericUnificationError{Stage: "constraint collection", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("function signature shape or optionality mismatch")}
		}
		if !unifyFunctionSignatureTypeVariables(pattern, actual, candidate) {
			return &GenericUnificationError{Stage: "structural unification", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("function signature types are incompatible")}
		}
	} else if !unifyTypeVariablesInto(pattern, actual, candidate) {
		return &GenericUnificationError{Stage: "structural unification", Path: genericUnificationMismatchPath(pattern, actual), Cause: fmt.Errorf("pattern and actual types are structurally incompatible")}
	}
	if err := solveGenericSubstitutionConstraints(candidate, constraints); err != nil {
		return err
	}
	for name := range variables { delete(variables, name) }
	for name, typ := range candidate { variables[name] = typ }
	return nil
}

// solveGenericSubstitutionConstraints routes concrete generic evidence through
// the bound solver before publishing a unification result. Alias bindings are
// represented as equality (two subtype edges), allowing evidence discovered
// for either variable to resolve the other without choosing an arbitrary type.
func solveGenericSubstitutionConstraints(candidate map[string]Type, constraints *GenericConstraintSet) error {
	if constraints == nil { constraints = NewGenericConstraintSet() }
	names := make([]string, 0, len(candidate))
	for name := range candidate { names = append(names, name) }
	sort.Strings(names)
	for _, name := range names {
		typ := candidate[name]
		resolved := substituteKnownTypeVariables(typ, candidate)
		// Cyclic structural bounds are not representable in the current
		// finite-tree constraint store. Keep the graph-preserving binding;
		// structural unification and occurs checks have already validated it.
		if typeGraphHasCycle(resolved) { continue }
		switch resolved.Kind {
		case TypeUnknown:
			// Preserve unresolved/cyclic aliases as-is; the occurs check and
			// alias resolver own their diagnostics and safety.
			continue
		case TypeVariable:
			if resolved.Name == "" { return fmt.Errorf("generic %s resolves to an unnamed type variable", name) }
			if err := constraints.AddSubtypeRelation(name, resolved.Name); err != nil { return err }
			if err := constraints.AddSubtypeRelation(resolved.Name, name); err != nil { return err }
		default:
			if err := constraints.AddLowerBound(name, resolved); err != nil { return err }
		}
	}
	solved, err := constraints.Solve()
	if err != nil { return err }
	for name, typ := range solved { candidate[name] = cloneType(typ) }
	return nil
}

// unifyFunctionSignatureTypeVariables unifies a function signature at the
// root of a generic function-type constraint. Its declared parameter types
// provide ordinary argument evidence; callback types nested within those
// parameters use callback variance rules in unifyTypeVariablesInto.
func unifyFunctionSignatureTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if len(pattern.Parameters) != len(actual.Parameters) { return false }
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional { return false }
		if !unifyTypeVariablesInto(effectiveFunctionParameterType(pattern.Parameters[index]), effectiveFunctionParameterType(actual.Parameters[index]), variables) { return false }
	}
	if (pattern.Return == nil) != (actual.Return == nil) { return false }
	if pattern.Return != nil { return unifyTypeVariablesInto(*pattern.Return, *actual.Return, variables) }
	return true
}

// unifyNestedCallbackTypeVariables treats a function encountered inside
// another type as a callback: parameter domains are checked for shape only,
// while covariant return positions can contribute generic evidence.
func unifyNestedCallbackTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	if len(pattern.Parameters) != len(actual.Parameters) { return false }
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional { return false }
	}
	if (pattern.Return == nil) != (actual.Return == nil) { return false }
	if pattern.Return != nil { return unifyCovariantTypeVariables(*pattern.Return, *actual.Return, variables) }
	return true
}

func unifyTypeVariablesInto(pattern, actual Type, variables map[string]Type) bool {
	return unifyTypeVariablesGraph(&pattern, &actual, variables, make(map[genericUnificationNodePair]bool))
}

type genericUnificationNodePair struct {
	pattern *Type
	actual *Type
}

// unifyTypeVariablesGraph performs coinductive structural unification. The
// active node-pair set closes recursive edges while preserving ordinary
// variable occurs checks and the existing callback variance policy.
func unifyTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	if pattern == nil || actual == nil { return pattern == actual }
	pair := genericUnificationNodePair{pattern: pattern, actual: actual}
	if active[pair] { return true }
	active[pair] = true
	defer delete(active, pair)

	p, a := *pattern, *actual
	if p.Kind == TypeVariable {
		if p.Name == "" { return false }
		if a.Kind == TypeUnknown { return true }
		if a.Kind == TypeVariable {
			if a.Name == p.Name { return true }
			// Resolve known aliases iteratively. A cyclic alias chain is kept
			// symbolic instead of recursing through freshly allocated copies.
			seenAliases := make(map[string]bool)
			for a.Kind == TypeVariable && a.Name != "" && !seenAliases[a.Name] {
				seenAliases[a.Name] = true
				bound, exists := variables[a.Name]
				if !exists { break }
				a = substituteKnownTypeVariables(bound, variables)
				if a.Kind == TypeUnknown { return true }
			}
			if a.Kind == TypeVariable {
				if a.Name == p.Name { return true }
				if previous, alreadyBound := variables[p.Name]; alreadyBound {
					previous = substituteKnownTypeVariables(previous, variables)
					if previous.Kind == TypeUnknown { return true }
					if typeContainsVariableThroughBindings(previous, a.Name, variables, make(map[string]bool)) { return false }
					variables[a.Name] = cloneTypeGraph(previous)
					return true
				}
				variables[p.Name] = cloneTypeGraph(a)
				return true
			}
		}
		if typeContainsVariableThroughBindings(a, p.Name, variables, make(map[string]bool)) { return false }
		resolved := substituteKnownTypeVariables(a, variables)
		if previous, exists := variables[p.Name]; exists {
			previous = substituteKnownTypeVariables(previous, variables)
			if previous.Kind == TypeUnknown { variables[p.Name] = cloneTypeGraph(resolved); return true }
			if resolved.Kind == TypeUnknown { return true }
			merged, compatible := mergeGenericConstraintTypes(previous, resolved)
			if !compatible { return false }
			variables[p.Name] = cloneTypeGraph(merged)
			return true
		}
		variables[p.Name] = cloneTypeGraph(resolved)
		return true
	}
	if p.Kind == TypeUnknown || a.Kind == TypeUnknown { return true }
	if p.Kind != a.Kind {
		if p.Kind == TypeNullable && p.Item != nil {
			if a.Kind == TypeNull { return true }
			return unifyTypeVariablesGraph(p.Item, actual, variables, active)
		}
		return false
	}
	switch p.Kind {
	case TypeNullable, TypeList:
		if p.Item == nil || a.Item == nil { return true }
		return unifyTypeVariablesGraph(p.Item, a.Item, variables, active)
	case TypeTable:
		if p.Row == nil || a.Row == nil { return true }
		return unifyTypeVariablesGraph(p.Row, a.Row, variables, active)
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(a.Fields))
		actualIndexes := make(map[string]int, len(a.Fields))
		for index := range a.Fields {
			actualFields[a.Fields[index].Name] = a.Fields[index]
			actualIndexes[a.Fields[index].Name] = index
		}
		if !recordUnificationShapeCompatible(p, a, actualFields) { return false }
		for index := range p.Fields {
			field := &p.Fields[index]
			otherIndex, exists := actualIndexes[field.Name]
			if !exists { continue }
			if !unifyTypeVariablesGraph(&field.Type, &a.Fields[otherIndex].Type, variables, active) { return false }
		}
		return true
	case TypeFunction:
		if len(p.Parameters) != len(a.Parameters) { return false }
		for index := range p.Parameters {
			if p.Parameters[index].Optional && !a.Parameters[index].Optional { return false }
		}
		if (p.Return == nil) != (a.Return == nil) { return false }
		// Nested functions are callbacks: their parameter domains are checked
		// for shape only; only covariant result positions provide evidence.
		if p.Return != nil { return unifyCovariantTypeVariablesGraph(p.Return, a.Return, variables, active) }
		return true
	case TypePrimitive:
		return p.Name == a.Name
	default:
		return p.Kind == a.Kind
	}
}

// genericTypeVariableNames collects distinct generic variables in a type tree.
func genericTypeVariableNames(typ Type) []string {
	seenNames := make(map[string]bool)
	seenPointers := make(map[*Type]bool)
	var names []string
	var visitValue func(Type)
	var visitPointer func(*Type)
	visitPointer = func(current *Type) {
		if current == nil || seenPointers[current] { return }
		seenPointers[current] = true
		visitValue(*current)
	}
	visitValue = func(current Type) {
		if current.Kind == TypeVariable {
			if current.Name != "" && !seenNames[current.Name] {
				seenNames[current.Name] = true
				names = append(names, current.Name)
			}
			return
		}
		visitPointer(current.Item)
		visitPointer(current.Row)
		visitPointer(current.Return)
		for index := range current.Fields { visitValue(current.Fields[index].Type) }
		for index := range current.Parameters { visitValue(current.Parameters[index].Type) }
	}
	visitValue(typ)
	return names
}
// genericCallbackEvidenceVariableNames returns variables that can be
// constrained by a callback's covariant result positions. Callback parameter
// domains are contravariant and must not be treated as evidence.
func genericCallbackEvidenceVariableNames(callback Type) []string {
	if callback.Kind != TypeFunction || callback.Return == nil { return nil }
	seenNames := make(map[string]bool)
	seenPointers := make(map[*Type]bool)
	var names []string
	var visitValue func(Type)
	var visitPointer func(*Type)
	visitPointer = func(current *Type) {
		if current == nil || seenPointers[current] { return }
		seenPointers[current] = true
		visitValue(*current)
	}
	visitValue = func(current Type) {
		if current.Kind == TypeVariable {
			if current.Name != "" && !seenNames[current.Name] {
				seenNames[current.Name] = true
				names = append(names, current.Name)
			}
			return
		}
		visitPointer(current.Item)
		visitPointer(current.Row)
		visitPointer(current.Return)
		for index := range current.Fields { visitValue(current.Fields[index].Type) }
		// Nested function parameter positions reverse variance and do not
		// contribute callback result evidence.
	}
	visitValue(*callback.Return)
	return names
}

// genericConstraintMismatchPath reports the first structural location at which
// two concrete pieces of generic evidence disagree. An empty result means
// the conflict is not attributable to a record field.
func genericConstraintMismatchPath(left, right Type) string {
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) { return "recursive" }
	return genericConstraintMismatchPathAt(left, right, "")
}

func genericConstraintMismatchPathAt(left, right Type, path string) string {
 if left.Kind == TypeUnknown || right.Kind == TypeUnknown || left.Kind == TypeAny || right.Kind == TypeAny { return "" }
 if left.Kind == TypeNullable && left.Item != nil { left = *left.Item }
 if right.Kind == TypeNullable && right.Item != nil { right = *right.Item }
 if left.Kind != right.Kind { return path }
 switch left.Kind {
 case TypeList:
  if left.Item != nil && right.Item != nil {
   next := "item"
   if path != "" { next = path + ".item" }
   return genericConstraintMismatchPathAt(*left.Item, *right.Item, next)
  }
 case TypeTable:
  if left.Row != nil && right.Row != nil {
   next := "row"
   if path != "" { next = path + ".row" }
   return genericConstraintMismatchPathAt(*left.Row, *right.Row, next)
  }
 case TypeRecord:
  rightFields := make(map[string]TypeField, len(right.Fields))
  for _, field := range right.Fields { rightFields[field.Name] = field }
  for _, field := range left.Fields {
   other, ok := rightFields[field.Name]
   if !ok { continue }
   next := field.Name
   if path != "" { next = path + "." + field.Name }
   if mismatch := genericConstraintMismatchPathAt(field.Type, other.Type, next); mismatch != "" { return mismatch }
  }
 case TypeFunction:
  // Function parameter domains are contravariant and are not part of the
  // callback-result evidence path. Only the return position is covariant.
  if (left.Return == nil) != (right.Return == nil) {
   if path == "" { return "return" }
   return path + ".return"
  }
  if left.Return != nil {
   next := "return"
   if path != "" { next = path + ".return" }
   return genericConstraintMismatchPathAt(*left.Return, *right.Return, next)
  }
 case TypePrimitive, TypeVariable:
  if left.Name != right.Name { return path }
 }
 return ""
}
// mergeGenericConstraintTypes combines independent pieces of evidence for
// one generic variable. Nullable evidence widens a non-nullable type, and
// compatible structural evidence is merged recursively. A fallback to any
// caused by an actual conflict is rejected; explicit any remains valid.
func mergeGenericConstraintTypes(left, right Type) (Type, bool) {
	left = normalizeGenericConstraintEvidence(left)
	right = normalizeGenericConstraintEvidence(right)
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) {
		if TypesEqual(left, right) { return cloneTypeGraph(left), true }
		return UnknownType(), false
	}
	if left.Kind == TypeUnknown { return cloneType(right), true }
	if right.Kind == TypeUnknown { return cloneType(left), true }
	if !genericConstraintEvidenceCompatible(left, right) {
		return UnknownType(), false
	}
	return mergeCompatibleGenericConstraintEvidence(left, right), true
}

// normalizeGenericConstraintEvidence removes nullable wrappers that carry no
// payload information. A nil nullable payload is treated like an unknown
// annotation, not as a conflicting concrete type.
func normalizeGenericConstraintEvidence(typ Type) Type {
	if typ.Kind != TypeNullable { return typ }
	if typ.Item == nil { return UnknownType() }
	// Reuse NullableType's canonicalization instead of rebuilding the wrapper
	// directly. Raw Type values can bypass the constructor and otherwise retain
	// semantically redundant forms such as nullable<unknown> or nullable<never>.
	return NullableType(normalizeGenericConstraintEvidence(*typ.Item))
}

// mergeCompatibleGenericConstraintEvidence preserves the generic solver's
// neutral-evidence rules recursively. MergeTypes is a general common-supertype
// operation where unknown widens to any; generic evidence instead treats
// unknown and never as neutral, including inside containers.
func mergeCompatibleGenericConstraintEvidence(left, right Type) Type {
	left = normalizeGenericConstraintEvidence(left)
	right = normalizeGenericConstraintEvidence(right)
	if left.Kind == TypeUnknown { return cloneType(right) }
	if right.Kind == TypeUnknown { return cloneType(left) }
	if left.Kind == TypeNever { return cloneType(right) }
	if right.Kind == TypeNever { return cloneType(left) }
	if left.Kind == TypeAny || right.Kind == TypeAny { return AnyType() }

	if left.Kind == TypeNullable || right.Kind == TypeNullable || left.Kind == TypeNull || right.Kind == TypeNull {
		leftNullable, rightNullable := left.Kind == TypeNullable, right.Kind == TypeNullable
		if leftNullable { left = typeOrUnknown(left.Item) }
		if rightNullable { right = typeOrUnknown(right.Item) }
		if left.Kind == TypeNull && right.Kind == TypeNull { return Type{Kind: TypeNull} }
		if left.Kind == TypeNull { return NullableType(right) }
		if right.Kind == TypeNull { return NullableType(left) }
		merged := mergeCompatibleGenericConstraintEvidence(left, right)
		if leftNullable || rightNullable { return NullableType(merged) }
		return merged
	}

	switch left.Kind {
	case TypeList:
		item := mergeCompatibleGenericConstraintEvidence(typeOrUnknown(left.Item), typeOrUnknown(right.Item))
		return Type{Kind: TypeList, Item: typePointer(item)}
	case TypeTable:
		row := mergeCompatibleGenericConstraintEvidence(typeOrUnknown(left.Row), typeOrUnknown(right.Row))
		return Type{Kind: TypeTable, Row: typePointer(row)}
	case TypeRecord:
		fields := make([]TypeField, 0, len(left.Fields)+len(right.Fields))
		rightFields := make(map[string]TypeField, len(right.Fields))
		leftNames := make(map[string]struct{}, len(left.Fields))
		for _, field := range right.Fields { rightFields[field.Name] = field }
		for _, field := range left.Fields {
			leftNames[field.Name] = struct{}{}
			if other, ok := rightFields[field.Name]; ok {
				fields = append(fields, TypeField{Name:field.Name, Type:mergeCompatibleGenericConstraintEvidence(field.Type, other.Type), Optional:field.Optional || other.Optional})
			} else {
				fields = append(fields, TypeField{Name:field.Name, Type:cloneType(field.Type), Optional:true})
			}
		}
		for _, field := range right.Fields {
			if _, exists := leftNames[field.Name]; !exists {
				fields = append(fields, TypeField{Name:field.Name, Type:cloneType(field.Type), Optional:true})
			}
		}
		// Record field order is not semantically significant. Canonicalize it
		// so evidence merging is commutative and produces stable cache keys,
		// diagnostics, and inferred signatures regardless of input order.
		sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
		return Type{Kind:TypeRecord, Fields:fields, Open:left.Open || right.Open}
	case TypeFunction:
		merged := Type{Kind:TypeFunction}
		for index := range left.Parameters {
			lp, rp := left.Parameters[index], right.Parameters[index]
			parameter, _ := intersectParameterDomains(effectiveFunctionParameterType(lp), effectiveFunctionParameterType(rp))
			name := lp.Name
			if name != rp.Name { name = "" }
			merged.Parameters = append(merged.Parameters, FunctionTypeParameter{Name:name, Type:parameter, Optional:lp.Optional && rp.Optional})
		}
		result := mergeCompatibleGenericConstraintEvidence(typeOrUnknown(left.Return), typeOrUnknown(right.Return))
		merged.Return = typePointer(result)
		return merged
	default:
		return MergeTypes(left, right)
	}
}

// genericConstraintEvidenceCompatible checks compatibility recursively before
// widening incompatible nested positions. Explicit any and unknown evidence
// remain permissive; concrete conflicts do not.
func genericConstraintEvidenceCompatible(left, right Type) bool {
	left = normalizeGenericConstraintEvidence(left)
	right = normalizeGenericConstraintEvidence(right)
	if left.Kind == TypeUnknown || right.Kind == TypeUnknown || left.Kind == TypeAny || right.Kind == TypeAny {
		return true
	}
	if left.Kind == TypeNever || right.Kind == TypeNever { return true }
	if left.Kind == TypeNullable && left.Item != nil {
		if right.Kind == TypeNull { return true }
		if right.Kind == TypeNullable && right.Item != nil { right = *right.Item }
		left = *left.Item
	}
	if right.Kind == TypeNullable && right.Item != nil {
		if left.Kind == TypeNull { return true }
		right = *right.Item
	}
	if left.Kind == TypeNull || right.Kind == TypeNull { return true }
	if left.Kind != right.Kind { return false }
	switch left.Kind {
	case TypePrimitive, TypeVariable:
		return left.Name == right.Name
	case TypeList:
		return genericConstraintEvidenceCompatible(typeOrUnknown(left.Item), typeOrUnknown(right.Item))
	case TypeTable:
		return genericConstraintEvidenceCompatible(typeOrUnknown(left.Row), typeOrUnknown(right.Row))
	case TypeRecord:
		rightFields := make(map[string]TypeField, len(right.Fields))
		for _, field := range right.Fields { rightFields[field.Name] = field }
		for _, field := range left.Fields {
			if other, ok := rightFields[field.Name]; ok && !genericConstraintEvidenceCompatible(field.Type, other.Type) { return false }
		}
		return true
	case TypeFunction:
		if len(left.Parameters) != len(right.Parameters) { return false }
		for index := range left.Parameters {
			if _, ok := intersectParameterDomains(effectiveFunctionParameterType(left.Parameters[index]), effectiveFunctionParameterType(right.Parameters[index])); !ok { return false }
		}
		return genericConstraintEvidenceCompatible(typeOrUnknown(left.Return), typeOrUnknown(right.Return))
	default:
		return left.Kind == right.Kind
	}
}

// recordUnificationShapeCompatible applies record width, openness, and
// optional-field rules before recursively unifying field types.
func recordUnificationShapeCompatible(pattern, actual Type, actualFields map[string]TypeField) bool {
	if actual.Open && !pattern.Open { return false }
	patternNames := make(map[string]struct{}, len(pattern.Fields))
	for _, field := range pattern.Fields {
		patternNames[field.Name] = struct{}{}
		other, exists := actualFields[field.Name]
		if !exists {
			if field.Optional { continue }
			return false
		}
		if !field.Optional && other.Optional { return false }
	}
	if !pattern.Open {
		for _, field := range actual.Fields {
			if _, exists := patternNames[field.Name]; !exists { return false }
		}
	}
	return true
}

// typeContainsVariable reports whether a type tree refers to the named
// generic variable. Binding T to a structure containing T would create an
// infinite recursive type and make substitution/formatting non-terminating.
func typeContainsVariable(typ Type, name string) bool {
	if typ.Kind == TypeVariable {
		return typ.Name == name
	}
	if typ.Item != nil && typeContainsVariable(*typ.Item, name) { return true }
	if typ.Row != nil && typeContainsVariable(*typ.Row, name) { return true }
	if typ.Return != nil && typeContainsVariable(*typ.Return, name) { return true }
	for _, field := range typ.Fields {
		if typeContainsVariable(field.Type, name) { return true }
	}
	for _, parameter := range typ.Parameters {
		if typeContainsVariable(parameter.Type, name) { return true }
	}
	return false
}

// typeContainsVariableThroughBindings follows existing aliases while
// checking for an occurs condition. Unlike substitution, it must preserve
// unresolved variable identity: replacing an unbound T with unknown here
// would hide an indirect recursive binding.
func typeContainsVariableThroughBindings(typ Type, name string, variables map[string]Type, active map[string]bool) bool {
	return typeContainsVariableThroughBindingsGraph(typ, name, variables, active, make(map[*Type]bool))
}

func typeContainsVariableThroughBindingsPointer(typ *Type, name string, variables map[string]Type, active, seen map[*Type]bool) bool {
	if typ == nil || seen[typ] { return false }
	seen[typ] = true
	return typeContainsVariableThroughBindingsGraph(*typ, name, variables, active, seen)
}

func typeContainsVariableThroughBindingsGraph(typ Type, name string, variables map[string]Type, active map[string]bool, seen map[*Type]bool) bool {
	if typ.Kind == TypeVariable {
		if typ.Name == name { return true }
		if active[typ.Name] { return false }
		bound, ok := variables[typ.Name]
		if !ok { return false }
		active[typ.Name] = true
		found := typeContainsVariableThroughBindingsGraph(bound, name, variables, active, seen)
		delete(active, typ.Name)
		return found
	}
	if typeContainsVariableThroughBindingsPointer(typ.Item, name, variables, active, seen) { return true }
	if typeContainsVariableThroughBindingsPointer(typ.Row, name, variables, active, seen) { return true }
	if typeContainsVariableThroughBindingsPointer(typ.Return, name, variables, active, seen) { return true }
	for index := range typ.Fields {
		if typeContainsVariableThroughBindingsGraph(typ.Fields[index].Type, name, variables, active, seen) { return true }
	}
	for index := range typ.Parameters {
		if typeContainsVariableThroughBindingsGraph(typ.Parameters[index].Type, name, variables, active, seen) { return true }
	}
	return false
}

// unifyCallbackTypeVariables learns generic variables from a callback's return
// type only. Callback parameter domains are checked separately by
// callbackAssignable after ordinary arguments have established the generic
// substitutions. Treating callback parameters as invariant unification inputs
// incorrectly rejects safe contravariant callbacks and can infer T from a
// lambda-local annotation instead of the data argument.
func unifyCallbackTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	return unifyCallbackTypeVariablesDetailed(pattern, actual, variables) == nil
}

// unifyCallbackTypeVariablesDetailed preserves callback-specific variance:
// only covariant result positions contribute evidence; parameter domains are
// deferred to callbackAssignable after ordinary argument inference.
func unifyCallbackTypeVariablesDetailed(pattern, actual Type, variables map[string]Type) error {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown { return nil }
	if pattern.Kind != TypeFunction || actual.Kind != TypeFunction {
		return &GenericUnificationError{Stage: "callback shape", Path: "callback", Cause: fmt.Errorf("expected function types, got %s and %s", pattern.String(), actual.String())}
	}
	if len(pattern.Parameters) != len(actual.Parameters) {
		return &GenericUnificationError{Stage: "callback shape", Path: "callback.parameters", Cause: fmt.Errorf("parameter count mismatch: %d and %d", len(pattern.Parameters), len(actual.Parameters))}
	}
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional {
			return &GenericUnificationError{Stage: "callback shape", Path: "callback.parameter."+pattern.Parameters[index].Name+".optional", Cause: fmt.Errorf("optional parameter shape mismatch")}
		}
	}
	if (pattern.Return == nil) != (actual.Return == nil) {
		return &GenericUnificationError{Stage: "callback shape", Path: "callback.return", Cause: fmt.Errorf("return presence mismatch")}
	}
	candidate := make(map[string]Type, len(variables))
	for name, typ := range variables { candidate[name] = cloneType(typ) }
	if pattern.Return != nil && !unifyCovariantTypeVariables(*pattern.Return, *actual.Return, candidate) {
		return &GenericUnificationError{Stage: "callback result unification", Path: genericUnificationTypeMismatchPath(*pattern.Return, *actual.Return, "callback.return"), Cause: fmt.Errorf("callback result types are incompatible")}
	}
	for name := range variables { delete(variables, name) }
	for name, typ := range candidate { variables[name] = typ }
	return nil
}
// unifyCovariantTypeVariables collects generic evidence only through
// covariant result positions. Nested callbacks reverse variance again: their
// parameter domains are checked later by callbackAssignable and must not bind
// variables, while their return positions can contribute evidence.
func unifyCovariantTypeVariables(pattern, actual Type, variables map[string]Type) bool {
	return unifyCovariantTypeVariablesGraph(&pattern, &actual, variables, make(map[genericUnificationNodePair]bool))
}

// unifyCovariantTypeVariablesGraph follows only covariant result evidence.
// Callback parameter domains are shape-checked but never used to infer types.
func unifyCovariantTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	if pattern == nil || actual == nil { return pattern == actual }
	pair := genericUnificationNodePair{pattern: pattern, actual: actual}
	if active[pair] { return true }
	active[pair] = true
	defer delete(active, pair)
	p, a := *pattern, *actual
	if p.Kind == TypeUnknown || a.Kind == TypeUnknown { return true }
	if p.Kind == TypeVariable {
		// Delegate the binding case without re-entering on a pair that this
		// covariant frame has already marked active.
		delete(active, pair)
		return unifyTypeVariablesGraph(pattern, actual, variables, active)
	}
	if p.Kind != a.Kind {
		if p.Kind == TypeNullable && p.Item != nil {
			if a.Kind == TypeNull { return true }
			return unifyCovariantTypeVariablesGraph(p.Item, actual, variables, active)
		}
		return false
	}
	switch p.Kind {
	case TypeNullable, TypeList:
		if p.Item == nil || a.Item == nil { return true }
		return unifyCovariantTypeVariablesGraph(p.Item, a.Item, variables, active)
	case TypeTable:
		if p.Row == nil || a.Row == nil { return true }
		return unifyCovariantTypeVariablesGraph(p.Row, a.Row, variables, active)
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(a.Fields))
		actualIndexes := make(map[string]int, len(a.Fields))
		for index := range a.Fields {
			actualFields[a.Fields[index].Name] = a.Fields[index]
			actualIndexes[a.Fields[index].Name] = index
		}
		if !recordUnificationShapeCompatible(p, a, actualFields) { return false }
		for index := range p.Fields {
			field := &p.Fields[index]
			otherIndex, exists := actualIndexes[field.Name]
			if exists && !unifyCovariantTypeVariablesGraph(&field.Type, &a.Fields[otherIndex].Type, variables, active) { return false }
		}
		return true
	case TypeFunction:
		if len(p.Parameters) != len(a.Parameters) || (p.Return == nil) != (a.Return == nil) { return false }
		for index := range p.Parameters {
			if p.Parameters[index].Optional && !a.Parameters[index].Optional { return false }
		}
		if p.Return != nil { return unifyCovariantTypeVariablesGraph(p.Return, a.Return, variables, active) }
		return true
	case TypePrimitive:
		return p.Name == a.Name
	default:
		return p.Kind == a.Kind
	}
}

// substituteKnownTypeVariables resolves aliases that have bindings while
// preserving unbound generic variables. Constraint solving must not turn a
// partially known structure such as list<U> into list<unknown>, because U may
// receive evidence later or remain a meaningful unresolved type parameter.
func substituteKnownTypeVariables(source Type, variables map[string]Type) Type {
	return substituteKnownTypeVariablesGraph(source, variables, make(map[string]bool), make(map[*Type]*Type))
}

// substituteKnownTypeVariablesGraph preserves recursive/shared pointer nodes
// while resolving variable aliases. An alias cycle remains a variable node;
// it is not expanded into an invalid infinite tree.
func substituteKnownTypeVariablesGraph(source Type, variables map[string]Type, active map[string]bool, pointers map[*Type]*Type) Type {
	if source.Kind == TypeVariable {
		value, ok := variables[source.Name]
		if !ok || active[source.Name] { return cloneTypeGraph(source) }
		active[source.Name] = true
		resolved := substituteKnownTypeVariablesGraph(value, variables, active, pointers)
		delete(active, source.Name)
		return resolved
	}
	result := source
	result.Item = substituteKnownTypeVariablesPointer(source.Item, variables, active, pointers)
	result.Row = substituteKnownTypeVariablesPointer(source.Row, variables, active, pointers)
	result.Return = substituteKnownTypeVariablesPointer(source.Return, variables, active, pointers)
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields {
			result.Fields[index] = TypeField{Name:field.Name, Type:substituteKnownTypeVariablesGraph(field.Type, variables, active, pointers), Optional:field.Optional}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			result.Parameters[index] = FunctionTypeParameter{Name:parameter.Name, Type:substituteKnownTypeVariablesGraph(parameter.Type, variables, active, pointers), Optional:parameter.Optional}
		}
	}
	return result
}

func substituteKnownTypeVariablesPointer(source *Type, variables map[string]Type, active map[string]bool, pointers map[*Type]*Type) *Type {
	if source == nil { return nil }
	if existing, ok := pointers[source]; ok { return existing }
	clone := new(Type)
	pointers[source] = clone
	*clone = substituteKnownTypeVariablesGraph(*source, variables, active, pointers)
	return clone
}

// substituteTypeVariables returns a detached type tree with all known generic
// variables replaced. Alias chains are resolved transitively; unresolved or
// cyclic aliases become unknown rather than recursing indefinitely.
func substituteTypeVariables(source Type, variables map[string]Type) Type {
	return substituteTypeVariablesSeen(source, variables, make(map[string]bool))
}

func substituteTypeVariablesSeen(source Type, variables map[string]Type, active map[string]bool) Type {
	if source.Kind == TypeVariable {
		if active[source.Name] { return UnknownType() }
		value, ok := variables[source.Name]
		if !ok { return UnknownType() }
		active[source.Name] = true
		resolved := substituteTypeVariablesSeen(value, variables, active)
		delete(active, source.Name)
		return resolved
	}
	result := cloneType(source)
	if result.Item != nil { item := substituteTypeVariablesSeen(*result.Item, variables, active); result.Item = &item }
	if result.Row != nil { row := substituteTypeVariablesSeen(*result.Row, variables, active); result.Row = &row }
	if result.Return != nil { returned := substituteTypeVariablesSeen(*result.Return, variables, active); result.Return = &returned }
	for index := range result.Fields { result.Fields[index].Type = substituteTypeVariablesSeen(result.Fields[index].Type, variables, active) }
	for index := range result.Parameters { result.Parameters[index].Type = substituteTypeVariablesSeen(result.Parameters[index].Type, variables, active) }
	return result
}

// callbackAssignable checks a function value supplied as a callback. Unlike
// ordinary M function-value assignment, the callback's local parameter names
// are irrelevant because the host invokes it positionally.
func callbackAssignable(actual, expected Type) bool {
	// Callback values obey the same structural variance and optional-parameter
	// rules as ordinary function values. Parameter names are ignored by
	// functionAssignable; callback invocation is positional as well.
	return IsAssignable(actual, expected)
}


// genericUnificationMismatchPath locates the first structural mismatch while
// respecting the inference rule that nested callback parameter domains are
// shape-checked but are not generic evidence.
func genericUnificationMismatchPath(pattern, actual Type) string {
	if typeGraphHasCycle(pattern) || typeGraphHasCycle(actual) { return "recursive" }
	if pattern.Kind == TypeFunction && actual.Kind == TypeFunction {
		if len(pattern.Parameters) != len(actual.Parameters) { return "parameters" }
		for index := range pattern.Parameters {
			p, a := pattern.Parameters[index], actual.Parameters[index]
			path := "parameter." + p.Name
			if p.Optional && !a.Optional { return path + ".optional" }
			if mismatch := genericUnificationTypeMismatchPath(effectiveFunctionParameterType(p), effectiveFunctionParameterType(a), path); mismatch != "" { return mismatch }
		}
		if (pattern.Return == nil) != (actual.Return == nil) { return "return" }
		if pattern.Return != nil { return genericUnificationTypeMismatchPath(*pattern.Return, *actual.Return, "return") }
		return ""
	}
	if mismatch := genericUnificationTypeMismatchPath(pattern, actual, "type"); mismatch != "" { return mismatch }
	return "type"
}

func genericUnificationTypeMismatchPath(pattern, actual Type, path string) string {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown || pattern.Kind == TypeAny || actual.Kind == TypeAny { return "" }
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil && actual.Kind != TypeNull {
			return genericUnificationTypeMismatchPath(*pattern.Item, actual, path+".item")
		}
		return path
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		if pattern.Item == nil || actual.Item == nil { return "" }
		return genericUnificationTypeMismatchPath(*pattern.Item, *actual.Item, path+".item")
	case TypeTable:
		if pattern.Row == nil || actual.Row == nil { return "" }
		return genericUnificationTypeMismatchPath(*pattern.Row, *actual.Row, path+".row")
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields { actualFields[field.Name] = field }
		if actual.Open && !pattern.Open { return path+".open" }
		patternNames := make(map[string]struct{}, len(pattern.Fields))
		for _, field := range pattern.Fields {
			patternNames[field.Name] = struct{}{}
			other, ok := actualFields[field.Name]
			if !ok {
				if !field.Optional { return path+".field."+field.Name }
				continue
			}
			if !field.Optional && other.Optional { return path+".field."+field.Name+".optional" }
			if mismatch := genericUnificationTypeMismatchPath(field.Type, other.Type, path+".field."+field.Name); mismatch != "" { return mismatch }
		}
		if !pattern.Open {
			for _, field := range actual.Fields {
				if _, ok := patternNames[field.Name]; !ok { return path+".field."+field.Name+".extra" }
			}
		}
		return ""
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) { return path+".parameters" }
		for index := range pattern.Parameters {
			p, a := pattern.Parameters[index], actual.Parameters[index]
			parameterPath := path+".callback.parameter."+p.Name
			if p.Optional && !a.Optional { return parameterPath+".optional" }
			if mismatch := genericUnificationTypeMismatchPath(effectiveFunctionParameterType(p), effectiveFunctionParameterType(a), parameterPath); mismatch != "" { return mismatch }
		}
		if (pattern.Return == nil) != (actual.Return == nil) { return path+".callback.return" }
		if pattern.Return != nil {
			return genericUnificationTypeMismatchPath(*pattern.Return, *actual.Return, path+".callback.return")
		}
	case TypePrimitive:
		if pattern.Name != actual.Name { return path }
	}
	return ""
}
