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
// unifyTypeVariablesGraph evaluates structural unification with an explicit
// depth-first work stack. Exit frames preserve the former path-local active
// pair semantics, while variable binding remains atomic at the public API.
func unifyTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	return unifyTypeVariablesIterative(pattern, actual, variables, active, false)
}

func unifyTypeVariablesIterative(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool, rootCovariant bool) bool {
	type task struct {
		pattern, actual *Type
		covariant bool
		exit bool
	}
	stack := []task{{pattern: pattern, actual: actual, covariant: rootCovariant}}
	push := func(p, a *Type, covariant bool) {
		stack = append(stack, task{pattern: p, actual: a, covariant: covariant})
	}
	for len(stack) > 0 {
		index := len(stack)-1
		current := stack[index]
		stack = stack[:index]
		pattern, actual := current.pattern, current.actual
		if current.exit {
			delete(active, genericUnificationNodePair{pattern: pattern, actual: actual})
			continue
		}
		if pattern == nil || actual == nil {
			if pattern != actual { return false }
			continue
		}
		pair := genericUnificationNodePair{pattern: pattern, actual: actual}
		if active[pair] { continue }
		active[pair] = true
		stack = append(stack, task{pattern: pattern, actual: actual, exit: true})
		p, a := *pattern, *actual

		if p.Kind == TypeUnknown || a.Kind == TypeUnknown { continue }
		if p.Kind == TypeVariable {
			if p.Name == "" { return false }
			if a.Kind == TypeVariable {
				if a.Name == p.Name { continue }
				seenAliases := make(map[string]bool)
				for a.Kind == TypeVariable && a.Name != "" && !seenAliases[a.Name] {
					seenAliases[a.Name] = true
					bound, exists := variables[a.Name]
					if !exists { break }
					a = substituteKnownTypeVariables(bound, variables)
					if a.Kind == TypeUnknown { break }
				}
				if a.Kind == TypeUnknown { continue }
				if a.Kind == TypeVariable {
					if a.Name == p.Name { continue }
					if previous, alreadyBound := variables[p.Name]; alreadyBound {
						previous = substituteKnownTypeVariables(previous, variables)
						if previous.Kind == TypeUnknown { continue }
						if typeContainsVariableThroughBindings(previous, a.Name, variables, make(map[string]bool)) { return false }
						variables[a.Name] = cloneTypeGraph(previous)
						continue
					}
					variables[p.Name] = cloneTypeGraph(a)
					continue
				}
			}
			if typeContainsVariableThroughBindings(a, p.Name, variables, make(map[string]bool)) { return false }
			resolved := substituteKnownTypeVariables(a, variables)
			if previous, exists := variables[p.Name]; exists {
				previous = substituteKnownTypeVariables(previous, variables)
				if previous.Kind == TypeUnknown { variables[p.Name] = cloneTypeGraph(resolved); continue }
				if resolved.Kind == TypeUnknown { continue }
				merged, compatible := mergeGenericConstraintTypes(previous, resolved)
				if !compatible { return false }
				variables[p.Name] = cloneTypeGraph(merged)
				continue
			}
			variables[p.Name] = cloneTypeGraph(resolved)
			continue
		}

		if current.covariant {
			// Callback parameter domains are deliberately excluded from
			// evidence; only the callback result contributes constraints.
			if p.Kind == TypeFunction {
				if a.Kind != TypeFunction || len(p.Parameters) != len(a.Parameters) || (p.Return == nil) != (a.Return == nil) { return false }
				for i := range p.Parameters {
					if p.Parameters[i].Optional && !a.Parameters[i].Optional { return false }
				}
				if p.Return != nil { push(p.Return, a.Return, true) }
				continue
			}
			if p.Kind == TypeNullable && p.Kind != a.Kind {
				if a.Kind == TypeNull { continue }
				if p.Item != nil { push(p.Item, actual, true) }
				continue
			}
		}

		if p.Kind != a.Kind {
			if p.Kind == TypeNullable && p.Item != nil {
				if a.Kind == TypeNull { continue }
				push(p.Item, actual, current.covariant)
				continue
			}
			return false
		}
		switch p.Kind {
		case TypeNullable, TypeList:
			if p.Item != nil && a.Item != nil { push(p.Item, a.Item, current.covariant) }
		case TypeTable:
			if p.Row != nil && a.Row != nil { push(p.Row, a.Row, current.covariant) }
		case TypeRecord:
			actualFields := make(map[string]TypeField, len(a.Fields))
			actualIndexes := make(map[string]int, len(a.Fields))
			for i := range a.Fields {
				actualFields[a.Fields[i].Name] = a.Fields[i]
				actualIndexes[a.Fields[i].Name] = i
			}
			if !recordUnificationShapeCompatible(p, a, actualFields) { return false }
			for i := len(p.Fields)-1; i >= 0; i-- {
				field := &p.Fields[i]
				if otherIndex, exists := actualIndexes[field.Name]; exists {
					push(&field.Type, &a.Fields[otherIndex].Type, current.covariant)
				}
			}
		case TypeFunction:
			if len(p.Parameters) != len(a.Parameters) { return false }
			for i := range p.Parameters {
				if p.Parameters[i].Optional && !a.Parameters[i].Optional { return false }
			}
			if (p.Return == nil) != (a.Return == nil) { return false }
			if p.Return != nil { push(p.Return, a.Return, true) }
		case TypePrimitive:
			if p.Name != a.Name { return false }
		}
	}
	return true
}

// unifyCovariantTypeVariablesGraph shares the iterative unification engine,
// restricting evidence to covariant callback result positions.
func unifyCovariantTypeVariablesGraph(pattern, actual *Type, variables map[string]Type, active map[genericUnificationNodePair]bool) bool {
	return unifyTypeVariablesIterative(pattern, actual, variables, active, true)
}

// genericTypeVariableNames collects distinct generic variables in a type tree.
func genericTypeVariableNames(typ Type) []string {
	seenNames:=make(map[string]bool); seenPointers:=make(map[*Type]bool)
	values:=[]Type{typ}; var names []string
	push:=func(p *Type){if p!=nil&&!seenPointers[p]{seenPointers[p]=true;values=append(values,*p)}}
	for len(values)>0 {i:=len(values)-1;v:=values[i];values=values[:i]
		if v.Kind==TypeVariable {if v.Name!=""&&!seenNames[v.Name]{seenNames[v.Name]=true;names=append(names,v.Name)};continue}
		push(v.Item);push(v.Row);push(v.Return)
		for i:=len(v.Fields)-1;i>=0;i--{values=append(values,v.Fields[i].Type)}
		for i:=len(v.Parameters)-1;i>=0;i--{values=append(values,v.Parameters[i].Type)}
	}
	return names
}
func genericCallbackEvidenceVariableNames(callback Type) []string {
	if callback.Kind!=TypeFunction||callback.Return==nil{return nil}
	seenNames:=make(map[string]bool);seenPointers:=make(map[*Type]bool)
	values:=[]Type{*callback.Return};var names []string
	push:=func(p *Type){if p!=nil&&!seenPointers[p]{seenPointers[p]=true;values=append(values,*p)}}
	for len(values)>0{i:=len(values)-1;v:=values[i];values=values[:i]
		if v.Kind==TypeVariable{if v.Name!=""&&!seenNames[v.Name]{seenNames[v.Name]=true;names=append(names,v.Name)};continue}
		push(v.Item);push(v.Row);push(v.Return)
		for i:=len(v.Fields)-1;i>=0;i--{values=append(values,v.Fields[i].Type)}
		// Callback parameter domains are contravariant and provide no evidence.
	}
	return names
}
func genericConstraintMismatchPath(left, right Type) string {
	if typeGraphHasCycle(left) || typeGraphHasCycle(right) { return "recursive" }
	return genericConstraintMismatchPathAt(left, right, "")
}

func genericConstraintMismatchPathAt(left, right Type, path string) string {
	type pathNode struct { parent *pathNode; segment string }
	type task struct { left, right Type; path *pathNode }
	render := func(node *pathNode) string {
		parts:=make([]string,0,8)
		for current:=node;current!=nil;current=current.parent { parts=append(parts,current.segment) }
		result:=""
		for i:=len(parts)-1;i>=0;i-- { if result!="" { result+="." }; result+=parts[i] }
		return result
	}
	stack:=[]task{{left:left,right:right,path:&pathNode{segment:path}}}
	for len(stack)>0 {
		index:=len(stack)-1;current:=stack[index];stack=stack[:index]
		l,r:=current.left,current.right
		if l.Kind==TypeUnknown||r.Kind==TypeUnknown||l.Kind==TypeAny||r.Kind==TypeAny { continue }
		if l.Kind==TypeNullable&&l.Item!=nil { l=*l.Item }
		if r.Kind==TypeNullable&&r.Item!=nil { r=*r.Item }
		if l.Kind!=r.Kind { return render(current.path) }
		add:=func(a,b Type,segment string){stack=append(stack,task{left:a,right:b,path:&pathNode{parent:current.path,segment:segment}})}
		switch l.Kind {
		case TypeList:
			if l.Item!=nil&&r.Item!=nil { add(*l.Item,*r.Item,"item") }
		case TypeTable:
			if l.Row!=nil&&r.Row!=nil { add(*l.Row,*r.Row,"row") }
		case TypeRecord:
			rightFields:=make(map[string]TypeField,len(r.Fields))
			for _,field:=range r.Fields { rightFields[field.Name]=field }
			for i:=len(l.Fields)-1;i>=0;i-- {
				field:=l.Fields[i]
				if other,ok:=rightFields[field.Name];ok { add(field.Type,other.Type,field.Name) }
			}
		case TypeFunction:
			if (l.Return==nil)!=(r.Return==nil) {
				segment:="return";if current.path!=nil&&current.path.segment!="" { segment="return" }
				return render(&pathNode{parent:current.path,segment:segment})
			}
			if l.Return!=nil { add(*l.Return,*r.Return,"return") }
		case TypePrimitive,TypeVariable:
			if l.Name!=r.Name { return render(current.path) }
		}
	}
	return ""
}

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
	leftRoot, rightRoot := left, right
	type task struct { left, right Type; leftID, rightID *Type }
	stack := []task{{left:leftRoot,right:rightRoot,leftID:&leftRoot,rightID:&rightRoot}}
	type pair struct { left,right *Type }
	seen := make(map[pair]bool)
	for len(stack)>0 {
		index:=len(stack)-1;current:=stack[index];stack=stack[:index]
		l,r:=current.left,current.right
		if current.leftID!=nil&&current.rightID!=nil {
			key:=pair{current.leftID,current.rightID}
			if seen[key] { continue }
			seen[key]=true
		}
		if l.Kind==TypeUnknown||r.Kind==TypeUnknown||l.Kind==TypeAny||r.Kind==TypeAny||l.Kind==TypeNever||r.Kind==TypeNever { continue }
		for l.Kind==TypeNullable {
			if l.Item==nil { l=UnknownType(); current.leftID=nil; break }
			current.leftID=lPointer(current.leftID); l=*l.Item
		}
		for r.Kind==TypeNullable {
			if r.Item==nil { r=UnknownType(); current.rightID=nil; break }
			current.rightID=lPointer(current.rightID); r=*r.Item
		}
		if l.Kind==TypeUnknown||r.Kind==TypeUnknown||l.Kind==TypeAny||r.Kind==TypeAny||l.Kind==TypeNever||r.Kind==TypeNever||l.Kind==TypeNull||r.Kind==TypeNull { continue }
		if l.Kind!=r.Kind { return false }
		push := func(a,b Type,aid,bid *Type) { stack=append(stack,task{left:a,right:b,leftID:aid,rightID:bid}) }
		switch l.Kind {
		case TypePrimitive,TypeVariable:
			if l.Name!=r.Name { return false }
		case TypeList:
			li,ri:=typeOrUnknown(l.Item),typeOrUnknown(r.Item);push(li,ri,l.Item,r.Item)
		case TypeTable:
			lr,rr:=typeOrUnknown(l.Row),typeOrUnknown(r.Row);push(lr,rr,l.Row,r.Row)
		case TypeRecord:
			rightFields:=make(map[string]*TypeField,len(r.Fields))
			for i:=range r.Fields { rightFields[r.Fields[i].Name]=&r.Fields[i] }
			for i:=len(l.Fields)-1;i>=0;i-- {
				field:=&l.Fields[i]
				if other,ok:=rightFields[field.Name];ok { push(field.Type,other.Type,&field.Type,&other.Type) }
			}
		case TypeFunction:
			if len(l.Parameters)!=len(r.Parameters) { return false }
			for i:=range l.Parameters {
				_,ok:=intersectParameterDomains(effectiveFunctionParameterType(l.Parameters[i]),effectiveFunctionParameterType(r.Parameters[i]))
				if !ok { return false }
			}
			if (l.Return==nil)!=(r.Return==nil) { return false }
			if l.Return!=nil { push(*l.Return,*r.Return,l.Return,r.Return) }
		default:
			if l.Kind!=r.Kind { return false }
		}
	}
	return true
}

// lPointer retains the graph identity when nullable wrappers are peeled.
func lPointer(original *Type) *Type {
	if original==nil { return nil }
	for original.Kind==TypeNullable&&original.Item!=nil { original=original.Item }
	return original
}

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
func typeContainsVariableThroughBindings(typ Type, name string, variables map[string]Type, _ map[string]bool) bool {
	return typeContainsVariableThroughBindingsGraph(typ, name, variables, nil, nil)
}

func typeContainsVariableThroughBindingsPointer(typ *Type, name string, variables map[string]Type, _, seen map[*Type]bool) bool {
	if typ == nil { return false }
	return typeContainsVariableThroughBindingsGraph(*typ, name, variables, nil, seen)
}

// typeContainsVariableThroughBindingsGraph performs an iterative occurs
// check over both type pointers and variable aliases. Since this is an
// existential query, global visited sets preserve the result and terminate
// shared/cyclic graphs without recursive stack growth.
func typeContainsVariableThroughBindingsGraph(typ Type, name string, variables map[string]Type, _ map[string]bool, seen map[*Type]bool) bool {
	values := []Type{typ}
	pointers := make(map[*Type]bool)
	aliases := make(map[string]bool)
	if seen != nil {
		for pointer, visited := range seen { if visited { pointers[pointer] = true } }
	}
	pushPointer := func(pointer *Type) {
		if pointer == nil || pointers[pointer] { return }
		pointers[pointer] = true
		values = append(values, *pointer)
	}
	for len(values) > 0 {
		index := len(values)-1
		current := values[index]
		values = values[:index]
		if current.Kind == TypeVariable {
			if current.Name == name { return true }
			if current.Name != "" && !aliases[current.Name] {
				aliases[current.Name] = true
				if bound, ok := variables[current.Name]; ok { values = append(values, bound) }
			}
			continue
		}
		pushPointer(current.Item)
		pushPointer(current.Row)
		pushPointer(current.Return)
		for index := len(current.Fields)-1; index >= 0; index-- { values = append(values, current.Fields[index].Type) }
		for index := len(current.Parameters)-1; index >= 0; index-- { values = append(values, current.Parameters[index].Type) }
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
	type task struct {
		value Type
		pointer *Type
		destination *Type
		exitAlias string
		exit bool
	}
	var result Type
	stack := []task{{value: source, destination: &result}}
	pushPointer := func(pointer *Type, destination **Type) {
		if pointer == nil { *destination = nil; return }
		if existing, ok := pointers[pointer]; ok { *destination = existing; return }
		clone := new(Type)
		pointers[pointer] = clone
		*destination = clone
		stack = append(stack, task{pointer: pointer, destination: clone})
	}
	for len(stack) > 0 {
		index := len(stack)-1
		current := stack[index]
		stack = stack[:index]
		if current.exit {
			delete(active, current.exitAlias)
			continue
		}
		value := current.value
		if current.pointer != nil { value = *current.pointer }
		if value.Kind == TypeVariable {
			bound, exists := variables[value.Name]
			if !exists || active[value.Name] {
				*current.destination = cloneTypeGraph(value)
				continue
			}
			active[value.Name] = true
			stack = append(stack, task{exitAlias: value.Name, exit: true})
			stack = append(stack, task{value: bound, destination: current.destination})
			continue
		}
		*current.destination = value
		destination := current.destination
		destination.Item, destination.Row, destination.Return = nil, nil, nil
		pushPointer(value.Item, &destination.Item)
		pushPointer(value.Row, &destination.Row)
		pushPointer(value.Return, &destination.Return)
		if value.Fields == nil {
			destination.Fields = nil
		} else {
			destination.Fields = make([]TypeField, len(value.Fields))
			for i := range value.Fields {
				destination.Fields[i].Name = value.Fields[i].Name
				destination.Fields[i].Optional = value.Fields[i].Optional
				stack = append(stack, task{value: value.Fields[i].Type, destination: &destination.Fields[i].Type})
			}
		}
		if value.Parameters == nil {
			destination.Parameters = nil
		} else {
			destination.Parameters = make([]FunctionTypeParameter, len(value.Parameters))
			for i := range value.Parameters {
				destination.Parameters[i].Name = value.Parameters[i].Name
				destination.Parameters[i].Optional = value.Parameters[i].Optional
				stack = append(stack, task{value: value.Parameters[i].Type, destination: &destination.Parameters[i].Type})
			}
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
func genericUnificationMismatchPath(pattern,actual Type) string {
	if typeGraphHasCycle(pattern)||typeGraphHasCycle(actual){return "recursive"}
	if pattern.Kind==TypeFunction&&actual.Kind==TypeFunction{
		if len(pattern.Parameters)!=len(actual.Parameters){return "parameters"}
		for i:=range pattern.Parameters{p,a:=pattern.Parameters[i],actual.Parameters[i];path:="parameter."+p.Name
			if p.Optional&&!a.Optional{return path+".optional"}
			if mismatch:=genericUnificationTypeMismatchPath(effectiveFunctionParameterType(p),effectiveFunctionParameterType(a),path);mismatch!=""{return mismatch}
		}
		if (pattern.Return==nil)!=(actual.Return==nil){return "return"}
		if pattern.Return!=nil{return genericUnificationTypeMismatchPath(*pattern.Return,*actual.Return,"return")}
		return ""
	}
	if mismatch:=genericUnificationTypeMismatchPath(pattern,actual,"type");mismatch!=""{return mismatch}
	return "type"
}
func genericUnificationTypeMismatchPath(pattern,actual Type,path string) string {
	type pathNode struct{parent *pathNode;segment string}
	type task struct{left,right Type;path *pathNode}
	render:=func(n *pathNode)string{parts:=[]string{};for ;n!=nil;n=n.parent{parts=append(parts,n.segment)};out:="";for i:=len(parts)-1;i>=0;i--{if out!=""{out+="."};out+=parts[i]};return out}
	root:=&pathNode{segment:path};stack:=[]task{{pattern,actual,root}}
	for len(stack)>0{i:=len(stack)-1;cur:=stack[i];stack=stack[:i];l,r:=cur.left,cur.right
		if l.Kind==TypeUnknown||r.Kind==TypeUnknown||l.Kind==TypeAny||r.Kind==TypeAny{continue}
		if l.Kind!=r.Kind{if l.Kind==TypeNullable&&l.Item!=nil&&r.Kind!=TypeNull{stack=append(stack,task{*l.Item,r,&pathNode{cur.path,"item"}});continue};return render(cur.path)}
		add:=func(a,b Type,s string){stack=append(stack,task{a,b,&pathNode{cur.path,s}})}
		switch l.Kind{
		case TypeNullable,TypeList:if l.Item!=nil&&r.Item!=nil{add(*l.Item,*r.Item,"item")}
		case TypeTable:if l.Row!=nil&&r.Row!=nil{add(*l.Row,*r.Row,"row")}
		case TypeRecord:
			fields:=make(map[string]TypeField,len(r.Fields));for _,f:=range r.Fields{fields[f.Name]=f}
			if r.Open&&!l.Open{return render(&pathNode{cur.path,"open"})}
			names:=make(map[string]bool,len(l.Fields))
			for j:=len(l.Fields)-1;j>=0;j--{f:=l.Fields[j];names[f.Name]=true;o,ok:=fields[f.Name];if !ok{if !f.Optional{return render(&pathNode{cur.path,"field."+f.Name})};continue};if !f.Optional&&o.Optional{return render(&pathNode{cur.path,"field."+f.Name+".optional"})};add(f.Type,o.Type,"field."+f.Name)}
			if !l.Open{for _,f:=range r.Fields{if !names[f.Name]{return render(&pathNode{cur.path,"field."+f.Name+".extra"})}}}
		case TypeFunction:
			if len(l.Parameters)!=len(r.Parameters){return render(&pathNode{cur.path,"parameters"})}
			if (l.Return==nil)!=(r.Return==nil){return render(&pathNode{cur.path,"callback.return"})}
			if l.Return!=nil{add(*l.Return,*r.Return,"callback.return")}
			for j:=len(l.Parameters)-1;j>=0;j--{p,a:=l.Parameters[j],r.Parameters[j];if p.Optional&&!a.Optional{return render(&pathNode{cur.path,"callback.parameter."+p.Name+".optional"})};add(effectiveFunctionParameterType(p),effectiveFunctionParameterType(a),"callback.parameter."+p.Name)}
		case TypePrimitive,TypeVariable:if l.Name!=r.Name{return render(cur.path)}
		}
	}
	return ""
}
