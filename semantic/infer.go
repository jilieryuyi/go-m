package semantic

import (
	"reflect"
	"sort"
	"strings"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

// CapturedVariable describes one lexical value retained by a closure.
type CapturedVariable struct {
	Symbol *Symbol
	Type   Type
}

// TypeInference contains expression types and diagnostics from the conservative
// expression inference pass. Missing or unsupported information is TypeUnknown.
type TypeInference struct {
	Types map[ast.Expr]Type
	// Bindings exposes the inferred value type for each let declaration. It is
	// keyed by canonical AST nodes so runtime lowering can build lexical frames
	// without rerunning semantic inference.
	Bindings map[*ast.LetBinding]Type
	// Captures associates each function with the resolved outer symbols and
	// their inferred types, forming the static environment for closure lowering.
	Captures    map[*ast.FunctionExpr][]CapturedVariable
	Diagnostics []Diagnostic
	// GenericDiagnostics preserves structured constraint evidence for tooling
	// without forcing consumers to parse the human-readable diagnostic message.
	GenericDiagnostics []GenericDiagnostic
}

// TypeFor returns a detached semantic type for an expression. The AST
// expression key retains pointer identity; the returned type graph is owned by
// the caller and may be mutated independently.
func (i *TypeInference) TypeFor(expression ast.Expr) (Type, bool) {
	if i == nil {
		return Type{}, false
	}
	typeValue, ok := i.Types[expression]
	if !ok {
		return Type{}, false
	}
	return CloneType(typeValue), true
}

// TypesSnapshot returns a detached map and detached type graph for every
// expression. AST expression pointers remain canonical map keys.
// BindingTypeFor returns a detached type for a let-bound declaration.
func (i *TypeInference) BindingTypeFor(binding *ast.LetBinding) (Type, bool) {
	if i == nil {
		return Type{}, false
	}
	typ, ok := i.Bindings[binding]
	if !ok {
		return Type{}, false
	}
	return CloneType(typ), true
}

// BindingsSnapshot returns detached types keyed by canonical let-binding nodes.
func (i *TypeInference) BindingsSnapshot() map[*ast.LetBinding]Type {
	if i == nil {
		return nil
	}
	result := make(map[*ast.LetBinding]Type, len(i.Bindings))
	for binding, typ := range i.Bindings {
		result[binding] = CloneType(typ)
	}
	return result
}

func (i *TypeInference) TypesSnapshot() map[ast.Expr]Type {
	if i == nil {
		return nil
	}
	result := make(map[ast.Expr]Type, len(i.Types))
	for expression, typeValue := range i.Types {
		result[expression] = CloneType(typeValue)
	}
	return result
}

// CapturedVariables returns a detached closure environment description.
func (i *TypeInference) CapturedVariables(function *ast.FunctionExpr) []CapturedVariable {
	if i == nil || function == nil {
		return nil
	}
	variables := i.Captures[function]
	result := make([]CapturedVariable, len(variables))
	for index, variable := range variables {
		result[index] = CapturedVariable{Symbol: variable.Symbol, Type: CloneType(variable.Type)}
	}
	return result
}

// Snapshot returns an independently mutable inference result container.
func (i *TypeInference) Snapshot() *TypeInference {
	if i == nil {
		return nil
	}
	captures := make(map[*ast.FunctionExpr][]CapturedVariable, len(i.Captures))
	for function, variables := range i.Captures {
		copyVariables := make([]CapturedVariable, len(variables))
		for index, variable := range variables {
			copyVariables[index] = CapturedVariable{Symbol: variable.Symbol, Type: CloneType(variable.Type)}
		}
		captures[function] = copyVariables
	}
	return &TypeInference{
		Types:              i.TypesSnapshot(),
		Bindings:           i.BindingsSnapshot(),
		Captures:           captures,
		Diagnostics:        cloneDiagnostics(i.Diagnostics),
		GenericDiagnostics: cloneGenericDiagnostics(i.GenericDiagnostics),
	}
}

// InferTypes infers types for expressions whose meaning is established by the
// current AST and resolver. It does not execute M code or assume builtin
// signatures that have not been supplied as declarations.
func InferTypes(program *ast.Program, resolution *Resolution) *TypeInference {
	result := &TypeInference{Types: make(map[ast.Expr]Type)}
	if program != nil && resolution == nil {
		resolution = Resolve(program)
	}
	inferencer := typeInferencer{
		result: result, resolution: resolution,
		active: make(map[ast.Node]bool), declarations: make(map[ast.Node]Type),
		genericInferenceCache:     NewGenericInferenceCache(),
		genericInstantiationCache: NewGenericInstantiationCache(),
	}
	if program == nil {
		return result
	}
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		for _, member := range section.Members {
			if member != nil {
				inferencer.infer(member.Value)
			}
		}
	}
	inferencer.infer(program.Expression)
	result.Bindings = make(map[*ast.LetBinding]Type)
	for declaration, typ := range inferencer.declarations {
		if binding, ok := declaration.(*ast.LetBinding); ok && binding != nil {
			result.Bindings[binding] = CloneType(typ)
		}
	}
	if resolution != nil {
		result.Captures = make(map[*ast.FunctionExpr][]CapturedVariable, len(resolution.Captures))
		for function, symbols := range resolution.Captures {
			variables := make([]CapturedVariable, 0, len(symbols))
			for _, symbol := range symbols {
				if symbol == nil {
					continue
				}
				typ := inferencer.typeOfCapturedDeclaration(symbol.Declaration, symbol.Kind)
				variables = append(variables, CapturedVariable{Symbol: symbol, Type: typ})
			}
			result.Captures[function] = variables
		}
	}
	return result
}

// AllDiagnostics returns resolver/model findings followed by inference findings,
// deduplicated by code and primary source range.
func (i *TypeInference) AllDiagnostics(resolution *Resolution) []Diagnostic {
	var all []Diagnostic
	if resolution != nil {
		all = append(all, resolution.AllDiagnostics()...)
	}
	if i != nil {
		all = append(all, cloneDiagnostics(i.Diagnostics)...)
	}
	seen := make(map[diagnosticKey]struct{}, len(all))
	out := make([]Diagnostic, 0, len(all))
	for _, d := range all {
		key := diagnosticKey{code: d.Code, start: d.Span.Start.Offset, end: d.Span.End.Offset}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, d)
	}
	return out
}

func appendEvidenceSource(sources []string, source string) []string {
	if source == "" {
		return sources
	}
	for _, existing := range sources {
		if existing == source {
			return sources
		}
	}
	return append(sources, source)
}

type typeInferencer struct {
	result                    *TypeInference
	resolution                *Resolution
	active                    map[ast.Node]bool
	declarations              map[ast.Node]Type
	genericInferenceCache     *GenericInferenceCache
	genericInstantiationCache *GenericInstantiationCache
	staticTypeValueCache      map[ast.Expr]StaticTypeValueResult
	eachParameterTypes        map[ast.Node]Type
	parameterTypes            map[ast.Node]Type
	narrowedTypes             map[ast.Node]Type
	implicitTypes             []Type
}

func (in *typeInferencer) currentImplicitType() Type {
	if len(in.implicitTypes) == 0 {
		return UnknownType()
	}
	return cloneType(in.implicitTypes[len(in.implicitTypes)-1])
}

// typeOfCapturedDeclaration resolves the type visible at the point where
// closure environments are materialized. Contextual callback parameter types
// are transient during inference, so they must be consulted before falling
// back to declaration annotations.
func (in *typeInferencer) typeOfCapturedDeclaration(declaration ast.Node, kind SymbolKind) Type {
	if declaration == nil {
		return UnknownType()
	}
	if typ, ok := in.declarations[declaration]; ok {
		return CloneType(typ)
	}
	if typ, ok := in.narrowedTypes[declaration]; ok {
		return CloneType(typ)
	}
	if kind == SymbolParameter {
		if typ, ok := in.parameterTypes[declaration]; ok {
			return CloneType(typ)
		}
		if parameter, ok := declaration.(*ast.Parameter); ok && parameter != nil {
			return in.inferTypeExpression(parameter.Type)
		}
	}
	if kind == SymbolEach {
		if typ, ok := in.eachParameterTypes[declaration]; ok {
			return CloneType(typ)
		}
	}
	return UnknownType()
}

func unwrapFunctionExpression(expression ast.Expr) (*ast.FunctionExpr, bool) {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	function, ok := expression.(*ast.FunctionExpr)
	return function, ok && function != nil
}

// invalidateInferenceTree removes cached expression/declaration facts below
// a let binding before another fixed-point pass. Reflection is deliberately
// limited to AST-owned pointer graphs; scalar token/span data is ignored.
func (in *typeInferencer) invalidateInferenceTree(root ast.Node) {
	if root == nil {
		return
	}
	visited := make(map[uintptr]bool)
	var visit func(reflect.Value)
	visit = func(value reflect.Value) {
		if !value.IsValid() {
			return
		}
		switch value.Kind() {
		case reflect.Interface:
			if !value.IsNil() {
				visit(value.Elem())
			}
		case reflect.Ptr:
			if value.IsNil() {
				return
			}
			pointer := value.Pointer()
			if visited[pointer] {
				return
			}
			visited[pointer] = true
			if value.CanInterface() {
				if node, ok := value.Interface().(ast.Expr); ok {
					delete(in.result.Types, node)
				}
				if node, ok := value.Interface().(ast.Node); ok {
					delete(in.declarations, node)
					delete(in.narrowedTypes, node)
					delete(in.eachParameterTypes, node)
					delete(in.parameterTypes, node)
				}
			}
			visit(value.Elem())
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				field := value.Field(index)
				if field.CanInterface() {
					visit(field)
				}
			}
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				visit(value.Index(index))
			}
		}
	}
	visit(reflect.ValueOf(root))
}

// inferStaticTypeValue follows statically transparent aliases to a
// first-class type value. It deliberately does not execute arbitrary M code.
// Identifier and section-qualified references are followed through Resolver
// bindings, so lexical shadowing and section identity remain authoritative.
func (in *typeInferencer) inferStaticTypeValue(expression ast.Expr, active map[ast.Expr]bool) Type {
	result := in.resolveStaticTypeValue(expression, active)
	if result.Status == StaticTypeValueCycle {
		in.addStaticTypeValueCycleDiagnostic(result.Path)
	}
	if result.Status != StaticTypeValueResolved {
		return UnknownType()
	}
	return result.Type
}

func (in *typeInferencer) addStaticTypeValueCycleDiagnostic(path []ast.Expr) {
	if in == nil || in.result == nil || len(path) == 0 {
		return
	}

	// path[0] is the consumer expression. The remaining expressions form
	// the alias chain; anchor diagnostics to that chain, not to each consumer.
	cycle := path
	if len(path) > 1 {
		cycle = path[1:]
	}
	anchorIndex := 0
	for index := 1; index < len(cycle); index++ {
		if cycle[index] == nil {
			continue
		}
		if cycle[anchorIndex] == nil ||
			cycle[index].GetSpan().Start.Offset < cycle[anchorIndex].GetSpan().Start.Offset {
			anchorIndex = index
		}
	}
	if cycle[anchorIndex] == nil {
		return
	}
	span := cycle[anchorIndex].GetSpan()

	for _, existing := range in.result.Diagnostics {
		if existing.Code == DiagnosticStaticTypeValueCycle &&
			existing.Span.Start.Offset == span.Start.Offset &&
			existing.Span.End.Offset == span.End.Offset {
			return
		}
	}

	diagnostic := Diagnostic{
		Code:     DiagnosticStaticTypeValueCycle,
		Severity: SeverityError,
		Message:  "cyclic static type value alias",
		Span:     span,
	}
	seen := make(map[ast.Expr]bool, len(cycle))
	for _, expression := range cycle {
		if expression == nil || seen[expression] {
			continue
		}
		seen[expression] = true
		expressionSpan := expression.GetSpan()
		if expressionSpan.Start.Offset == span.Start.Offset &&
			expressionSpan.End.Offset == span.End.Offset {
			continue
		}
		diagnostic.Related = append(diagnostic.Related, RelatedInformation{
			Message: "type value alias participates in this cycle",
			Span:    expressionSpan,
		})
	}
	in.result.Diagnostics = append(in.result.Diagnostics, diagnostic)
}

func (in *typeInferencer) inferTypeExpression(source ast.TypeExpr) Type {
	switch node := source.(type) {
	case *ast.TypeFromExpression:
		if node == nil {
			return UnknownType()
		}
		return in.inferStaticTypeValue(node.Expression, make(map[ast.Expr]bool))
	case *ast.NullableType:
		if node == nil {
			return UnknownType()
		}
		return NullableType(in.inferTypeExpression(node.Inner))
	case *ast.ListType:
		if node == nil {
			return UnknownType()
		}
		item := in.inferTypeExpression(node.Item)
		return Type{Kind: TypeList, Item: typePointer(item)}
	case *ast.RecordType:
		if node == nil {
			return UnknownType()
		}
		fields := make([]TypeField, 0, len(node.Fields))
		for _, field := range node.Fields {
			if field == nil || field.Name == nil {
				continue
			}
			fields = append(fields, TypeField{Name: field.Name.Name, Type: in.inferTypeExpression(field.Type), Optional: field.Optional})
		}
		return Type{Kind: TypeRecord, Fields: fields, Open: node.Open}
	case *ast.FunctionType:
		if node == nil {
			return UnknownType()
		}
		parameters := make([]FunctionTypeParameter, 0, len(node.Parameters))
		for _, parameter := range node.Parameters {
			if parameter == nil {
				continue
			}
			name := ""
			if parameter.Name != nil {
				name = parameter.Name.Name
			}
			parameterType := in.inferTypeExpression(parameter.Type)
			if parameter.Optional {
				parameterType = NullableType(parameterType)
			}
			parameters = append(parameters, FunctionTypeParameter{Name: name, Type: parameterType, Optional: parameter.Optional})
		}
		result := in.inferTypeExpression(node.Return)
		return Type{Kind: TypeFunction, Parameters: parameters, Return: typePointer(result)}
	case *ast.TableType:
		if node == nil {
			return UnknownType()
		}
		row := in.inferTypeExpression(node.Row)
		return Type{Kind: TypeTable, Row: typePointer(row)}
	default:
		return TypeFromAST(source)
	}
}

func (in *typeInferencer) infer(expr ast.Expr) Type {
	if expr == nil || isNilExpression(expr) {
		return UnknownType()
	}
	if typ, ok := in.result.Types[expr]; ok {
		return typ
	}
	if in.active[expr] {
		return UnknownType()
	}
	in.active[expr] = true
	defer delete(in.active, expr)
	var typ Type
	switch n := expr.(type) {
	case *ast.Literal:
		switch n.Kind {
		case token.Number:
			typ = primitive("number")
		case token.Text, token.Verbatim:
			typ = primitive("text")
		case token.True, token.False:
			typ = primitive("logical")
		case token.Null:
			typ = Type{Kind: TypeNull}
		default:
			typ = UnknownType()
		}
	case *ast.Identifier:
		typ = in.typeOfBinding(n)
	case *ast.ParenthesizedExpr:
		typ = in.infer(n.Expression)
	case *ast.LetExpr:
		functionCount := 0
		for _, binding := range n.Bindings {
			if binding == nil {
				continue
			}
			if function, ok := unwrapFunctionExpression(binding.Value); ok {
				in.declarations[binding] = in.provisionalFunctionExpressionType(function)
				functionCount++
			}
		}
		if functionCount == 0 {
			for _, binding := range n.Bindings {
				if binding == nil {
					continue
				}
				in.declarations[binding] = in.infer(binding.Value)
			}
		} else {
			// Function signatures in a recursive let form a small type
			// fixed-point problem. Revisit every binding after publishing the
			// previous pass so forward references and mutually recursive
			// functions can acquire return information from their peers.
			baseDiagnostics := len(in.result.Diagnostics)
			baseGenericDiagnostics := len(in.result.GenericDiagnostics)
			limit := len(n.Bindings)*2 + 2
			for pass := 0; pass < limit; pass++ {
				previous := make(map[*ast.LetBinding]Type, functionCount)
				for _, binding := range n.Bindings {
					if binding == nil {
						continue
					}
					if _, ok := unwrapFunctionExpression(binding.Value); ok {
						previous[binding] = CloneType(in.declarations[binding])
					}
					in.invalidateInferenceTree(binding.Value)
					if _, ok := previous[binding]; !ok {
						delete(in.declarations, binding)
					}
				}
				in.result.Diagnostics = in.result.Diagnostics[:baseDiagnostics]
				in.result.GenericDiagnostics = in.result.GenericDiagnostics[:baseGenericDiagnostics]
				for _, binding := range n.Bindings {
					if binding == nil {
						continue
					}
					in.declarations[binding] = CloneType(in.infer(binding.Value))
				}
				stable := true
				for binding, before := range previous {
					if after, ok := in.declarations[binding]; !ok || !TypesEqual(before, after) {
						stable = false
						break
					}
				}
				if stable {
					break
				}
			}
		}
		typ = in.infer(n.In)
	case *ast.IfExpr:
		condition := in.infer(n.Condition)
		if condition.Kind != TypeUnknown && !isPrimitiveType(condition, "logical") {
			in.addDiagnostic("if condition must have type logical, got "+condition.String(), n.Condition.GetSpan())
		}
		thenType := in.inferThenBranch(n.Condition, n.Then)
		elseType := in.inferElseBranch(n.Condition, n.Else)
		if isTypeTestCondition(n.Condition) {
			typ = in.commonTypeNoDiagnostic(thenType, elseType)
		} else {
			typ = in.commonType(thenType, elseType, n.GetSpan())
		}
	case *ast.ListExpr:
		item := UnknownType()
		for index, child := range n.Items {
			childType := in.infer(child)
			if index == 0 {
				item = childType
			} else {
				item = in.commonTypeNoDiagnostic(item, childType)
			}
		}
		typ = Type{Kind: TypeList, Item: typePointer(item)}
	case *ast.ListRangeExpr:
		start, end := in.infer(n.Start), in.infer(n.End)
		if start.Kind != TypeUnknown && !isPrimitiveType(start, "number") {
			in.addDiagnostic("list range endpoints must be numeric", n.Start.GetSpan())
		}
		if end.Kind != TypeUnknown && !isPrimitiveType(end, "number") {
			in.addDiagnostic("list range endpoints must be numeric", n.End.GetSpan())
		}
		typ = Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	case *ast.RecordExpr:
		fields := make([]TypeField, 0, len(n.Fields))
		seen := make(map[string]struct{}, len(n.Fields))
		for _, field := range n.Fields {
			if field == nil || field.Name == nil {
				continue
			}
			fieldType := in.infer(field.Value)
			if _, duplicate := seen[field.Name.Name]; duplicate {
				in.addDiagnostic("duplicate record field: "+field.Name.Name, field.Name.GetSpan())
				continue
			}
			seen[field.Name.Name] = struct{}{}
			fields = append(fields, TypeField{Name: field.Name.Name, Type: fieldType, Optional: field.Optional})
		}
		typ = Type{Kind: TypeRecord, Fields: fields}
	case *ast.FunctionExpr:
		parameters := make([]FunctionTypeParameter, 0, len(n.Parameters))
		seenParameters := make(map[string]struct{}, len(n.Parameters))
		for _, p := range n.Parameters {
			if p == nil {
				continue
			}
			name := ""
			if p.Name != nil {
				name = p.Name.Name
				if _, exists := seenParameters[name]; exists {
					in.result.Diagnostics = append(in.result.Diagnostics, Diagnostic{
						Code:     DiagnosticInvalidFunctionSignature,
						Severity: SeverityError,
						Message:  "duplicate function parameter name: " + name,
						Span:     p.Name.GetSpan(),
					})
				} else {
					seenParameters[name] = struct{}{}
				}
			}
			parameterType := in.inferTypeExpression(p.Type)
			if contextual, ok := in.parameterTypes[p]; ok && parameterType.Kind == TypeUnknown {
				parameterType = contextual
			}
			parameters = append(parameters, FunctionTypeParameter{Name: name, Type: parameterType, Optional: p.Optional})
		}
		body := in.infer(n.Body)
		if n.ReturnType != nil {
			declared := in.inferTypeExpression(n.ReturnType)
			if body.Kind != TypeUnknown && !IsAssignable(body, declared) {
				in.addDiagnostic("function body type "+body.String()+" is not assignable to declared return type "+declared.String(), n.Body.GetSpan())
			}
			body = declared
		}
		typ = Type{Kind: TypeFunction, Parameters: parameters, Return: typePointer(body)}
	case *ast.InvokeExpr:
		if tableType, ok := in.inferTableConstructor(n); ok {
			typ = tableType
			break
		}
		fn := in.infer(n.Function)
		if fn.Kind == TypeFunction {
			bindings, supplied, argumentDiagnostics := bindInvocationArguments(n.Arguments, fn.Parameters)
			in.result.Diagnostics = append(in.result.Diagnostics, argumentDiagnostics...)
			seenParameterNames := make(map[string]struct{}, len(fn.Parameters))
			for index, parameter := range fn.Parameters {
				if _, duplicate := seenParameterNames[parameter.Name]; duplicate {
					continue // The duplicate declaration is reported on the function signature.
				}
				seenParameterNames[parameter.Name] = struct{}{}
				if !parameter.Optional && !supplied[index] {
					in.addDiagnostic("required parameter "+parameter.Name+" was not supplied", n.GetSpan())
				}
			}
			variables := make(map[string]Type)
			genericEvidenceSources := make(map[string][]string)
			actualTypes := make(map[*ast.Argument]Type, len(bindings))
			conflictingArguments := make(map[*ast.Argument]bool, len(bindings))
			boundArguments := make(map[*ast.Argument]struct{}, len(bindings))
			// Infer ordinary arguments first. They establish generic variables
			// used to type callback parameters in the second pass.
			for _, binding := range bindings {
				if binding.argument == nil || binding.parameter < 0 || binding.parameter >= len(fn.Parameters) {
					continue
				}
				boundArguments[binding.argument] = struct{}{}
				expected := fn.Parameters[binding.parameter].Type
				if expected.Kind == TypeFunction {
					continue
				}
				actual := in.infer(binding.argument.Value)
				actualTypes[binding.argument] = actual
				unifyErr := unifyTypeVariablesDetailed(expected, actual, variables)
				if unifyErr != nil && actual.Kind != TypeUnknown {
					message := "argument type " + actual.String() + " does not satisfy generic parameter type " + expected.String()
					switch diagnostic := unifyErr.(type) {
					case *GenericUnificationError:
						if diagnostic.Path != "" {
							message += "; mismatch at parameter." + fn.Parameters[binding.parameter].Name + "." + diagnostic.Path
						}
					case *GenericConstraintError:
						message += "; generic " + diagnostic.Variable + " " + diagnostic.Constraint
						if diagnostic.FirstPath != "" && diagnostic.SecondPath != "" {
							message += " between " + diagnostic.FirstPath + " and " + diagnostic.SecondPath
						}
					}
					if previous := substituteTypeVariables(expected, variables); previous.Kind != TypeUnknown {
						if path := genericConstraintMismatchPath(previous, actual); path != "" {
							message += "; conflicting record field: " + path
						}
					}
					for _, name := range genericTypeVariableNames(expected) {
						if sources := genericEvidenceSources[name]; len(sources) != 0 {
							message += "; conflicts with earlier evidence from parameters " + strings.Join(sources, ", ")
							break
						}
					}
					in.addDiagnostic(message, binding.argument.GetSpan())
					conflictingArguments[binding.argument] = true
				} else if actual.Kind != TypeUnknown {
					for _, name := range genericTypeVariableNames(expected) {
						genericEvidenceSources[name] = appendEvidenceSource(genericEvidenceSources[name], fn.Parameters[binding.parameter].Name)
					}
				}
			}
			// Callback arguments are inferred after substituting variables
			// learned from data arguments (for example list<T> -> T=number).
			for _, binding := range bindings {
				if binding.argument == nil || binding.parameter < 0 || binding.parameter >= len(fn.Parameters) {
					continue
				}
				expected := substituteTypeVariables(fn.Parameters[binding.parameter].Type, variables)
				if expected.Kind != TypeFunction {
					continue
				}
				actual := in.inferArgument(binding.argument.Value, expected)
				actualTypes[binding.argument] = actual
				callbackUnifyErr := unifyCallbackTypeVariablesDetailed(fn.Parameters[binding.parameter].Type, actual, variables)
				if callbackUnifyErr != nil && actual.Kind != TypeUnknown {
					message := "callback type " + actual.String() + " does not satisfy generic parameter type " + fn.Parameters[binding.parameter].Type.String()
					switch diagnostic := callbackUnifyErr.(type) {
					case *GenericUnificationError:
						if diagnostic.Path != "" {
							message += "; mismatch at parameter." + fn.Parameters[binding.parameter].Name + "." + diagnostic.Path
						}
					case *GenericConstraintError:
						message += "; generic " + diagnostic.Variable + " " + diagnostic.Constraint
						if diagnostic.FirstPath != "" && diagnostic.SecondPath != "" {
							message += " (conflicting evidence at " + diagnostic.FirstPath + " and " + diagnostic.SecondPath + ")"
						}
					}
					expectedCallback := substituteTypeVariables(fn.Parameters[binding.parameter].Type, variables)
					if expectedCallback.Return != nil && actual.Return != nil {
						if path := genericConstraintMismatchPath(*expectedCallback.Return, *actual.Return); path != "" {
							message += "; conflicting callback result field: " + path
						}
					}
					for _, name := range genericCallbackEvidenceVariableNames(fn.Parameters[binding.parameter].Type) {
						if sources := genericEvidenceSources[name]; len(sources) != 0 {
							message += "; conflicts with earlier evidence from parameters " + strings.Join(sources, ", ")
							break
						}
					}
					in.addDiagnostic(message, binding.argument.GetSpan())
					conflictingArguments[binding.argument] = true
				} else if actual.Kind != TypeUnknown {
					for _, name := range genericCallbackEvidenceVariableNames(fn.Parameters[binding.parameter].Type) {
						genericEvidenceSources[name] = appendEvidenceSource(genericEvidenceSources[name], fn.Parameters[binding.parameter].Name)
					}
				}
			}
			// Validate every bound argument against the fully substituted
			// parameter contract, after all callback return constraints exist.
			for _, binding := range bindings {
				if binding.argument == nil || binding.parameter < 0 || binding.parameter >= len(fn.Parameters) {
					continue
				}
				if conflictingArguments[binding.argument] {
					continue
				}
				actual, ok := actualTypes[binding.argument]
				if !ok {
					actual = in.infer(binding.argument.Value)
				}
				expected := substituteTypeVariables(fn.Parameters[binding.parameter].Type, variables)
				compatible := IsAssignable(actual, expected)
				if expected.Kind == TypeFunction {
					compatible = callbackAssignable(actual, expected)
				}
				if actual.Kind != TypeUnknown && expected.Kind != TypeUnknown && !compatible {
					in.addDiagnostic("argument type "+actual.String()+" is not assignable to parameter type "+expected.String(), binding.argument.GetSpan())
				}
			}
			for _, argument := range n.Arguments {
				if argument == nil {
					continue
				}
				if _, checked := boundArguments[argument]; !checked {
					in.infer(argument.Value)
				}
			}
			if fn.Return != nil {
				typ = substituteTypeVariables(*fn.Return, variables)
			}
			if generic := in.genericBuiltinSignature(n.Function); generic != nil {
				actualFunction := CloneType(fn)
				for index := range actualFunction.Parameters {
					if actualFunction.Parameters[index].Type.Kind == TypeUnknown {
						continue
					}
					for _, binding := range bindings {
						if binding.parameter != index || binding.argument == nil {
							continue
						}
						if actual, exists := actualTypes[binding.argument]; exists && actual.Kind != TypeUnknown {
							actualFunction.Parameters[index].Type = CloneType(actual)
						}
						break
					}
					actualFunction.Parameters[index].Type = substituteTypeVariables(actualFunction.Parameters[index].Type, variables)
				}
				if actualFunction.Return != nil {
					actualFunction.Return = typePointer(CloneType(typ))
				}
				instantiated, _, genericErr := generic.InstantiateFromASTWithCaches(actualFunction, n, "", in.genericInferenceCache, in.genericInstantiationCache)
				if genericErr != nil {
					span := n.GetSpan()
					if argumentSpan, ok := genericBuiltinErrorSpan(genericErr, bindings, fn.Parameters, argumentDiagnostics); ok {
						span = argumentSpan
					}
					in.addDiagnostic("generic builtin invocation: "+genericErr.Error(), span)
					if structured, ok := genericErr.(interface{ Diagnostic() GenericDiagnostic }); ok {
						diagnostic := structured.Diagnostic()
						in.result.GenericDiagnostics = append(in.result.GenericDiagnostics, diagnostic)
					}
					typ = UnknownType()
				} else if instantiated.Return != nil {
					typ = CloneType(*instantiated.Return)
				}
			}
			typ = in.specializeTableBuiltinInvocation(n, fn.Parameters, actualTypes, typ)
			typ = in.specializeListBuiltinInvocation(n, fn.Parameters, actualTypes, typ)
		} else {
			for _, arg := range n.Arguments {
				if arg != nil {
					in.infer(arg.Value)
				}
			}
		}
	case *ast.UnaryExpr:
		operand := in.infer(n.Operand)
		switch n.Operator {
		case token.Not:
			if operand.Kind != TypeUnknown && !isPrimitiveType(operand, "logical") {
				in.addDiagnostic("operator not requires logical operand", n.Operand.GetSpan())
			}
			typ = primitive("logical")
		case token.Plus, token.Minus:
			if operand.Kind != TypeUnknown && !isPrimitiveType(operand, "number") {
				in.addDiagnostic("numeric unary operator requires number operand", n.Operand.GetSpan())
			}
			typ = primitive("number")
		default:
			typ = operand
		}
	case *ast.BinaryExpr:
		left, right := in.infer(n.Left), in.infer(n.Right)
		switch n.Operator {
		case token.Plus, token.Minus, token.Star, token.Slash:
			in.requireOperand(left, "number", n.Left.GetSpan())
			in.requireOperand(right, "number", n.Right.GetSpan())
			typ = primitive("number")
		case token.Ampersand:
			// '&' concatenates text and lists. A list result keeps the joined
			// item type so downstream inference still sees a list, not text.
			if left.Kind == TypeList && right.Kind == TypeList {
				item := UnknownType()
				if left.Item != nil && right.Item != nil {
					item = in.commonTypeNoDiagnostic(*left.Item, *right.Item)
				} else if left.Item != nil {
					item = cloneType(*left.Item)
				} else if right.Item != nil {
					item = cloneType(*right.Item)
				}
				typ = Type{Kind: TypeList, Item: typePointer(item)}
				break
			}
			typ = primitive("text")
		case token.And, token.Or:
			in.requireOperand(left, "logical", n.Left.GetSpan())
			in.requireOperand(right, "logical", n.Right.GetSpan())
			typ = primitive("logical")
		case token.Assign, token.NotEqual, token.Less, token.LessEq, token.Greater, token.GreaterEq:
			typ = primitive("logical")
		case token.Coalesce:
			if left.Kind == TypeNull {
				typ = right
			} else if left.Kind == TypeNullable && left.Item != nil {
				typ = in.commonType(*left.Item, right, n.GetSpan())
			} else {
				typ = in.commonType(left, right, n.GetSpan())
			}
		default:
			typ = UnknownType()
		}
	case *ast.AsExpr:
		source := in.infer(n.Expression)
		target := in.inferTypeExpression(n.Type)
		if source.Kind != TypeUnknown && target.Kind != TypeUnknown && !IsAssignable(source, target) {
			in.addDiagnostic("value of type "+source.String()+" is not assignable to asserted type "+target.String(), n.GetSpan())
		}
		typ = target
	case *ast.IsExpr:
		in.infer(n.Expression)
		typ = primitive("logical")
	case *ast.TypeValueExpr:
		typ = primitive("type")
	case *ast.MetadataExpr:
		typ = in.infer(n.Expression)
		in.infer(n.Metadata)
	case *ast.EachExpr:
		parameterType := UnknownType()
		if contextual, ok := in.eachParameterTypes[n]; ok {
			parameterType = contextual
		}
		body := in.infer(n.Expression)
		typ = Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "_", Type: parameterType}}, Return: typePointer(body)}
	case *ast.FieldAccessExpr:
		target := in.infer(n.Target)
		if n.Implicit && n.Target == nil {
			target = in.currentImplicitType()
		}
		wasNullable := target.Kind == TypeNullable
		if wasNullable && target.Item != nil {
			target = *target.Item
		}
		if target.Kind == TypeRecord && n.Field != nil {
			field, exists := findTypeField(target.Fields, n.Field.Name)
			switch {
			case exists:
				typ = field.Type
				if field.Optional || n.Optional || wasNullable {
					typ = NullableType(typ)
				}
			case target.Open:
				typ = AnyType()
			case n.Optional:
				typ = AnyType()
			default:
				in.addDiagnostic("record has no field named "+n.Field.Name, n.Field.GetSpan())
				typ = UnknownType()
			}
		} else if target.Kind == TypeAny || target.Kind == TypeUnknown {
			typ = UnknownType()
		} else {
			in.addDiagnostic("field selection requires a record, got "+target.String(), n.Target.GetSpan())
			typ = UnknownType()
		}
	case *ast.ProjectionExpr:
		target := in.infer(n.Target)
		if n.Implicit && n.Target == nil {
			target = in.currentImplicitType()
		}
		wasNullable := target.Kind == TypeNullable
		if wasNullable && target.Item != nil {
			target = *target.Item
		}
		if target.Kind == TypeRecord && len(n.Fields) > 0 {
			fields := make([]TypeField, 0, len(n.Fields))
			seen := make(map[string]struct{}, len(n.Fields))
			for _, name := range n.Fields {
				if name == nil {
					continue
				}
				if _, duplicate := seen[name.Name]; duplicate {
					in.addDiagnostic("record projection contains duplicate field "+name.Name, name.GetSpan())
					continue
				}
				seen[name.Name] = struct{}{}
				field, exists := findTypeField(target.Fields, name.Name)
				if exists {
					if n.Optional || wasNullable {
						field.Optional = true
					}
					fields = append(fields, field)
				} else if target.Open || n.Optional {
					fields = append(fields, TypeField{Name: name.Name, Type: AnyType(), Optional: true})
				} else {
					in.addDiagnostic("record has no field named "+name.Name, name.GetSpan())
				}
			}
			typ = Type{Kind: TypeRecord, Fields: fields}
		} else if target.Kind == TypeAny || target.Kind == TypeUnknown {
			typ = UnknownType()
		} else {
			in.addDiagnostic("record projection requires a record, got "+target.String(), n.Target.GetSpan())
			typ = UnknownType()
		}
	case *ast.ItemAccessExpr:
		target := in.infer(n.Target)
		index := in.infer(n.Item)
		wasNullable := target.Kind == TypeNullable
		if wasNullable && target.Item != nil {
			target = *target.Item
		}
		if index.Kind != TypeUnknown && !isPrimitiveType(index, "number") {
			in.addDiagnostic("list item index must have type number, got "+index.String(), n.Item.GetSpan())
		}
		switch target.Kind {
		case TypeList:
			if target.Item != nil {
				typ = *target.Item
			}
		case TypeTable:
			if target.Row != nil {
				typ = *target.Row
			}
		case TypeAny, TypeUnknown:
			typ = UnknownType()
		default:
			in.addDiagnostic("item selection requires a list or table, got "+target.String(), n.Target.GetSpan())
			typ = UnknownType()
		}
		if n.Optional || wasNullable {
			typ = NullableType(typ)
		}
	case *ast.SectionAccessExpr:
		typ = in.typeOfBinding(n)
	case *ast.TryExpr:
		body := in.infer(n.Expression)
		if n.Otherwise != nil {
			typ = in.commonType(body, in.infer(n.Otherwise), n.GetSpan())
		} else if n.Catch != nil {
			in.infer(n.Catch)
			typ = body
		} else {
			typ = body
		}
	case *ast.ErrorExpr:
		in.infer(n.Reason)
		typ = UnknownType()
	case *ast.InvalidExpr:
		typ = UnknownType()
	case *ast.NotImplementedExpr:
		typ = UnknownType()
	default:
		typ = UnknownType()
	}
	in.result.Types[expr] = typ
	return typ
}

// inferThenBranch applies the positive type fact from a simple "value is T"
// condition while inferring the then-branch. M has no general union type in
// this model, so only safe refinements from any/unknown or nullable values are
// applied; unrelated concrete types are left unchanged.
func isTypeTestCondition(condition ast.Expr) bool {
	for {
		parenthesized, ok := condition.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		condition = parenthesized.Expression
	}
	if unary, ok := condition.(*ast.UnaryExpr); ok && unary != nil && unary.Operator == token.Not {
		return isTypeTestCondition(unary.Operand)
	}
	_, ok := condition.(*ast.IsExpr)
	return ok
}

func (in *typeInferencer) inferThenBranch(condition ast.Expr, branch ast.Expr) Type {
	return in.inferBranchWithTypeTest(condition, branch, true)
}

func (in *typeInferencer) inferElseBranch(condition ast.Expr, branch ast.Expr) Type {
	return in.inferBranchWithTypeTest(condition, branch, false)
}

// inferBranchWithTypeTest propagates a direct type-test fact into the selected
// branch. Negation reverses the branch polarity; unsupported complements stay
// unknown rather than being guessed.
func (in *typeInferencer) inferBranchWithTypeTest(condition ast.Expr, branch ast.Expr, truth bool) Type {
	for {
		parenthesized, ok := condition.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		condition = parenthesized.Expression
	}
	if unary, ok := condition.(*ast.UnaryExpr); ok && unary != nil && unary.Operator == token.Not {
		return in.inferBranchWithTypeTest(unary.Operand, branch, !truth)
	}
	test, ok := condition.(*ast.IsExpr)
	if !ok || test == nil {
		return in.infer(branch)
	}
	identifierExpr := test.Expression
	for {
		parenthesized, ok := identifierExpr.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		identifierExpr = parenthesized.Expression
	}
	identifier, ok := identifierExpr.(*ast.Identifier)
	if !ok || identifier == nil || in.resolution == nil {
		return in.infer(branch)
	}
	binding := in.resolution.NodeBindings[identifier]
	if binding == nil || binding.Symbol == nil || binding.Symbol.Declaration == nil {
		return in.infer(branch)
	}
	source, target := in.typeOfBinding(identifier), TypeFromAST(test.Type)
	if target.Kind == TypeUnknown {
		return in.infer(branch)
	}
	var narrowed Type
	if truth {
		switch {
		case source.Kind == TypeAny || source.Kind == TypeUnknown:
			narrowed = target
		case source.Kind == TypeNullable && source.Item != nil && IsAssignable(*source.Item, target):
			narrowed = *source.Item
		case IsAssignable(source, target):
			narrowed = source
		default:
			return in.infer(branch)
		}
	} else {
		// The only currently representable exact complement is null for
		// nullable T tested against a compatible T.
		if source.Kind != TypeNullable || source.Item == nil || !IsAssignable(*source.Item, target) {
			return in.infer(branch)
		}
		narrowed = Type{Kind: TypeNull}
	}
	if in.narrowedTypes == nil {
		in.narrowedTypes = make(map[ast.Node]Type)
	}
	declaration := binding.Symbol.Declaration
	previous, existed := in.narrowedTypes[declaration]
	in.narrowedTypes[declaration] = narrowed
	defer func() {
		if existed {
			in.narrowedTypes[declaration] = previous
		} else {
			delete(in.narrowedTypes, declaration)
		}
	}()
	return in.infer(branch)
}

// findTypeField performs an exact, case-sensitive lookup, matching M identifier
// semantics. Record field names are not normalized or case-folded.
func findTypeField(fields []TypeField, name string) (TypeField, bool) {
	for _, field := range fields {
		if field.Name == name {
			return field, true
		}
	}
	return TypeField{}, false
}

type invocationArgumentBinding struct {
	argument  *ast.Argument
	parameter int
}

// bindInvocationArguments maps named arguments by parameter name and assigns
// positional arguments to the next unbound parameter. The parser owns syntax
// validation; this helper only establishes the parameter used for type checks.
func bindInvocationArguments(arguments []*ast.Argument, parameters []FunctionTypeParameter) ([]invocationArgumentBinding, []bool, []Diagnostic) {
	bindings := make([]invocationArgumentBinding, 0, len(arguments))
	used := make([]bool, len(parameters))
	parameterIndexes := make(map[string]int, len(parameters))
	for index, parameter := range parameters {
		// Keep the first declaration deterministic. Duplicate parameter names
		// are diagnosed by function-signature validation, not by each call.
		if _, exists := parameterIndexes[parameter.Name]; !exists {
			parameterIndexes[parameter.Name] = index
		}
	}
	var diagnostics []Diagnostic
	nextPositional := 0
	namedStarted := false
	for _, argument := range arguments {
		if argument == nil {
			diagnostics = append(diagnostics, Diagnostic{
				Code: DiagnosticInvalidInvocation, Severity: SeverityError,
				Message: "invocation contains a missing argument node",
			})
			continue
		}
		if argument.Value == nil {
			diagnostics = append(diagnostics, Diagnostic{
				Code: DiagnosticInvalidInvocation, Severity: SeverityError,
				Message: "invocation argument has no expression value",
				Span:    argument.GetSpan(),
			})
			continue
		}
		parameterIndex := -1
		if argument.Name != nil {
			namedStarted = true
			if index, exists := parameterIndexes[argument.Name.Name]; exists {
				parameterIndex = index
			}
			if parameterIndex < 0 {
				diagnostics = append(diagnostics, Diagnostic{Code: DiagnosticInvalidInvocation, Severity: SeverityError, Message: "unknown named argument: " + argument.Name.Name, Span: argument.Name.GetSpan()})
				continue
			}
		} else {
			if namedStarted {
				diagnostics = append(diagnostics, Diagnostic{
					Code: DiagnosticInvalidInvocation, Severity: SeverityError,
					Message: "positional argument cannot follow a named argument",
					Span:    argument.GetSpan(),
				})
				continue
			}
			for nextPositional < len(parameters) && used[nextPositional] {
				nextPositional++
			}
			if nextPositional < len(parameters) {
				parameterIndex = nextPositional
				nextPositional++
			} else {
				diagnostics = append(diagnostics, Diagnostic{
					Code: DiagnosticInvalidInvocation, Severity: SeverityError,
					Message: "no unbound parameter remains for positional argument",
					Span:    argument.GetSpan(),
				})
				continue
			}
		}
		if used[parameterIndex] {
			diagnostics = append(diagnostics, Diagnostic{Code: DiagnosticInvalidInvocation, Severity: SeverityError, Message: "parameter supplied more than once: " + parameters[parameterIndex].Name, Span: argument.GetSpan()})
			continue
		}
		used[parameterIndex] = true
		bindings = append(bindings, invocationArgumentBinding{argument: argument, parameter: parameterIndex})
	}
	return bindings, used, diagnostics
}

func (in *typeInferencer) typeOfBinding(node ast.Node) Type {
	if in.resolution == nil {
		return UnknownType()
	}
	binding := in.resolution.NodeBindings[node]
	if binding == nil || binding.Symbol == nil {
		return UnknownType()
	}
	if binding.Symbol.Kind == SymbolBuiltin {
		if binding.Symbol.Builtin != nil {
			if binding.Symbol.Builtin.GenericSignature != nil {
				return CloneType(binding.Symbol.Builtin.GenericSignature.Function)
			}
			if binding.Symbol.Builtin.Signature != nil {
				return cloneType(*binding.Symbol.Builtin.Signature)
			}
		}
		return UnknownType()
	}
	declaration := binding.Symbol.Declaration
	if binding.Symbol.Kind == SymbolEach {
		if contextual, ok := in.eachParameterTypes[declaration]; ok {
			in.declarations[declaration] = CloneType(contextual)
			return CloneType(contextual)
		}
		return UnknownType()
	}
	if binding.Symbol.Kind == SymbolParameter {
		if contextual, ok := in.parameterTypes[declaration]; ok {
			in.declarations[declaration] = CloneType(contextual)
			return CloneType(contextual)
		}
	}
	if narrowed, ok := in.narrowedTypes[declaration]; ok {
		return narrowed
	}
	if typ, ok := in.declarations[declaration]; ok {
		return CloneType(typ)
	}
	// While a let-bound function is being inferred, a recursive reference
	// needs its declared parameter/return contract. Returning Unknown here
	// would erase useful information from recursive calls and their callers.
	if binding, ok := declaration.(*ast.LetBinding); ok && binding != nil {
		if function, ok := binding.Value.(*ast.FunctionExpr); ok && function != nil && in.active[function] {
			return in.provisionalFunctionExpressionType(function)
		}
	}
	if in.active[declaration] {
		return UnknownType()
	}
	in.active[declaration] = true
	defer delete(in.active, declaration)
	var typ Type
	switch d := declaration.(type) {
	case *ast.LetBinding:
		typ = in.infer(d.Value)
	case *ast.Parameter:
		typ = in.inferTypeExpression(d.Type)
	case *ast.EachExpr:
		if contextual, ok := in.eachParameterTypes[d]; ok {
			typ = contextual
		} else {
			typ = UnknownType()
		}
	case *ast.SectionMember:
		typ = in.infer(d.Value)
	}
	in.declarations[declaration] = typ
	return typ
}

// provisionalFunctionExpressionType exposes the declared callable contract
// while a let-bound function body is being inferred recursively. An omitted
// return annotation remains unknown; the completed body inference replaces
// this provisional type in the enclosing let binding.
func (in *typeInferencer) provisionalFunctionExpressionType(function *ast.FunctionExpr) Type {
	if function == nil {
		return UnknownType()
	}
	parameters := make([]FunctionTypeParameter, 0, len(function.Parameters))
	for _, parameter := range function.Parameters {
		if parameter == nil {
			continue
		}
		name := ""
		if parameter.Name != nil {
			name = parameter.Name.Name
		}
		parameters = append(parameters, FunctionTypeParameter{
			Name: name, Type: in.inferTypeExpression(parameter.Type), Optional: parameter.Optional,
		})
	}
	returnType := in.inferTypeExpression(function.ReturnType)
	return Type{Kind: TypeFunction, Parameters: parameters, Return: typePointer(returnType)}
}

func (in *typeInferencer) inferArgument(expression ast.Expr, expected Type) Type {
	candidate := expression
	for {
		parenthesized, ok := candidate.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		candidate = parenthesized.Expression
	}
	if expected.Kind == TypeFunction {
		switch callback := candidate.(type) {
		case *ast.EachExpr:
			if len(expected.Parameters) > 0 {
				if in.eachParameterTypes == nil {
					in.eachParameterTypes = make(map[ast.Node]Type)
				}
				in.eachParameterTypes[callback] = expected.Parameters[0].Type
				defer delete(in.eachParameterTypes, callback)
				in.implicitTypes = append(in.implicitTypes, expected.Parameters[0].Type)
				defer func() { in.implicitTypes = in.implicitTypes[:len(in.implicitTypes)-1] }()
			}
		case *ast.FunctionExpr:
			if len(callback.Parameters) == len(expected.Parameters) {
				if in.parameterTypes == nil {
					in.parameterTypes = make(map[ast.Node]Type)
				}
				var contextual []ast.Node
				for index, parameter := range callback.Parameters {
					if parameter != nil && in.inferTypeExpression(parameter.Type).Kind == TypeUnknown {
						in.parameterTypes[parameter] = expected.Parameters[index].Type
						contextual = append(contextual, parameter)
					}
				}
				defer func() {
					for _, parameter := range contextual {
						delete(in.parameterTypes, parameter)
					}
				}()
			}
		}
	}
	return in.infer(expression)
}

func (in *typeInferencer) commonType(a, b Type, span ast.Span) Type {
	if a.Kind == TypeUnknown {
		return b
	}
	if b.Kind == TypeUnknown {
		return a
	}
	joined, ok := joinTypes(a, b)
	if !ok {
		in.addDiagnostic("incompatible expression branch types: "+a.String()+" and "+b.String(), span)
		return UnknownType()
	}
	return joined
}

func (in *typeInferencer) commonTypeNoDiagnostic(a, b Type) Type {
	if a.Kind == TypeUnknown {
		return b
	}
	if b.Kind == TypeUnknown {
		return a
	}
	joined, ok := joinTypes(a, b)
	if !ok {
		return UnknownType()
	}
	return joined
}

func joinTypes(a, b Type) (Type, bool) {
	// Never contributes no values to a branch join and is therefore the
	// identity element of the common-type (join) operation.
	if a.Kind == TypeNever {
		return cloneType(b), true
	}
	if b.Kind == TypeNever {
		return cloneType(a), true
	}

	// Any is the top type for branch joins. IsAssignable intentionally treats
	// Any permissively, so check it before directional assignment.
	if a.Kind == TypeAny || b.Kind == TypeAny {
		return Type{Kind: TypeAny}, true
	}

	if a.Kind == TypeNull {
		if b.Kind == TypeNull {
			return Type{Kind: TypeNull}, true
		}
		if b.Kind == TypeNullable {
			return b, true
		}
		return Type{Kind: TypeNullable, Item: typePointer(b)}, true
	}
	if b.Kind == TypeNull {
		if a.Kind == TypeNullable {
			return a, true
		}
		return Type{Kind: TypeNullable, Item: typePointer(a)}, true
	}

	// Prefer an explicit structural join when both branches have the same
	// record/table/list shape. Directional assignability alone would select
	// one branch and lose useful field-level type information.
	if joined, ok := joinStructuralBranchTypes(a, b); ok {
		return joined, true
	}
	if IsAssignable(a, b) {
		return b, true
	}
	if IsAssignable(b, a) {
		return a, true
	}
	return Type{}, false
}

// joinStructuralBranchTypes computes a common structural shape for
// lists, tables, functions, and records. Record joins preserve shared field
// contracts, widen one-sided fields to optional, and open the result when
// required to keep both source record shapes assignable.
func joinStructuralBranchTypes(a, b Type) (Type, bool) {
	// Nullable wrappers are part of the structural contract: unwrap them,
	// join their payloads recursively, then restore nullability.
	if a.Kind == TypeNullable || b.Kind == TypeNullable {
		return joinNestedBranchTypes(a, b)
	}
	if a.Kind != b.Kind {
		return Type{}, false
	}
	switch a.Kind {
	case TypeList:
		left, right := typeOrUnknown(a.Item), typeOrUnknown(b.Item)
		joined, ok := joinNestedBranchTypes(left, right)
		if !ok {
			return Type{}, false
		}
		return Type{Kind: TypeList, Item: typePointer(joined)}, true
	case TypeTable:
		left, right := typeOrUnknown(a.Row), typeOrUnknown(b.Row)
		joined, ok := joinNestedBranchTypes(left, right)
		if !ok {
			return Type{}, false
		}
		return Type{Kind: TypeTable, Row: typePointer(joined)}, true
	case TypeFunction:
		return joinFunctionBranchTypes(a, b)
	case TypeRecord:
		// A branch result must describe fields guaranteed by neither branch
		// alone. Keep the stable left-hand field order, append right-only fields,
		// and mark fields absent from either branch optional. Different field
		// sets require an open result so both closed inputs remain assignable.
		joined := Type{Kind: TypeRecord, Open: a.Open || b.Open}
		rightFields := make(map[string]TypeField, len(b.Fields))
		for _, field := range b.Fields {
			if _, exists := rightFields[field.Name]; !exists {
				rightFields[field.Name] = field
			}
		}
		leftNames := make(map[string]struct{}, len(a.Fields))
		for _, left := range a.Fields {
			leftNames[left.Name] = struct{}{}
			right, exists := rightFields[left.Name]
			if !exists {
				joined.Open = true
				joined.Fields = append(joined.Fields, TypeField{Name: left.Name, Type: cloneType(left.Type), Optional: true})
				continue
			}
			fieldType, ok := joinNestedBranchTypes(left.Type, right.Type)
			if !ok {
				return Type{}, false
			}
			joined.Fields = append(joined.Fields, TypeField{
				Name: left.Name, Type: fieldType, Optional: left.Optional || right.Optional,
			})
		}
		for _, right := range b.Fields {
			if _, exists := leftNames[right.Name]; exists {
				continue
			}
			joined.Open = true
			joined.Fields = append(joined.Fields, TypeField{Name: right.Name, Type: cloneType(right.Type), Optional: true})
		}
		return joined, true
	default:
		return Type{}, false
	}
}

// joinFunctionBranchTypes computes a safe common function contract.
// Parameter domains are contravariant: the resulting callable contract may
// accept only values accepted by both branch functions. Return types are
// covariant and therefore use the ordinary recursive common-type join.
// It also enforces named-argument compatibility and rejects unrelated
// primitive parameter domains that cannot form a common callable contract.
func joinFunctionBranchTypes(a, b Type) (Type, bool) {
	got, ok := combineNestedTypesInternal(a, b, false, true)
	if !ok {
		return Type{}, false
	}
	if !strictCallableResult(a, b, got, false) {
		return Type{}, false
	}
	return got, true
}

type typeCombineTask struct {
	left, right       Type
	destination       *Type
	meet              bool
	strict            bool
	root              bool
	validateRecord    bool
	normalizeNullable bool
	preserveNullable  bool
}

func combineNestedTypes(a, b Type, meet bool) (Type, bool) {
	return combineNestedTypesInternal(a, b, meet, false)
}

func combineNestedTypesInternal(a, b Type, meet, strict bool) (Type, bool) {
	if ValidateAcyclicType(a) != nil || ValidateAcyclicType(b) != nil {
		return Type{}, false
	}
	var result Type
	stack := []typeCombineTask{{left: a, right: b, destination: &result, meet: meet, strict: strict, root: true}}
	for len(stack) > 0 {
		index := len(stack) - 1
		current := stack[index]
		stack = stack[:index]
		left, right, d, intersect := current.left, current.right, current.destination, current.meet
		if current.validateRecord {
			if !d.Open {
				for _, field := range d.Fields {
					if !field.Optional && field.Type.Kind == TypeNever {
						*d = NeverType()
						break
					}
				}
			}
			continue
		}
		if current.normalizeNullable {
			if current.preserveNullable && d.Kind == TypeNullable {
				continue
			}
			if d.Item != nil {
				*d = NullableType(*d.Item)
			}
			continue
		}
		if intersect {
			if left.Kind == TypeUnknown {
				*d = cloneTypeGraph(right)
				continue
			}
			if right.Kind == TypeUnknown {
				*d = cloneTypeGraph(left)
				continue
			}
			if left.Kind == TypeNever || right.Kind == TypeNever {
				*d = NeverType()
				continue
			}
			if left.Kind == TypeNull {
				if right.Kind == TypeNull || right.Kind == TypeAny || right.Kind == TypeNullable {
					*d = Type{Kind: TypeNull}
				} else {
					*d = NeverType()
				}
				continue
			}
			if right.Kind == TypeNull {
				if left.Kind == TypeAny || left.Kind == TypeNullable {
					*d = Type{Kind: TypeNull}
				} else {
					*d = NeverType()
				}
				continue
			}
			if left.Kind == TypeAny {
				*d = cloneTypeGraph(right)
				continue
			}
			if right.Kind == TypeAny {
				*d = cloneTypeGraph(left)
				continue
			}
			if left.Kind == TypeNullable && left.Item != nil {
				if right.Kind == TypeNullable && right.Item != nil {
					child := new(Type)
					*d = Type{Kind: TypeNullable, Item: child}
					stack = append(stack, typeCombineTask{destination: d, normalizeNullable: true, preserveNullable: false})
					stack = append(stack, typeCombineTask{left: *left.Item, right: *right.Item, destination: child, meet: true, strict: current.strict})
				} else {
					stack = append(stack, typeCombineTask{left: *left.Item, right: right, destination: d, meet: true, strict: current.strict})
				}
				continue
			}
			if right.Kind == TypeNullable && right.Item != nil {
				stack = append(stack, typeCombineTask{left: left, right: *right.Item, destination: d, meet: true, strict: current.strict})
				continue
			}
			if left.Kind == TypeVariable || right.Kind == TypeVariable {
				if left.Kind == TypeVariable && right.Kind == TypeVariable && left.Name == right.Name {
					*d = cloneTypeGraph(left)
					continue
				}
				return Type{}, false
			}
		} else {
			if left.Kind == TypeUnknown {
				*d = cloneTypeGraph(right)
				continue
			}
			if right.Kind == TypeUnknown {
				*d = cloneTypeGraph(left)
				continue
			}
			if left.Kind == TypeNever {
				*d = cloneTypeGraph(right)
				continue
			}
			if right.Kind == TypeNever {
				*d = cloneTypeGraph(left)
				continue
			}
			if left.Kind == TypeAny || right.Kind == TypeAny {
				*d = AnyType()
				continue
			}
			if left.Kind == TypeNull {
				if right.Kind == TypeNull {
					*d = Type{Kind: TypeNull}
				} else if right.Kind == TypeNullable {
					*d = cloneTypeGraph(right)
				} else {
					*d = NullableType(cloneTypeGraph(right))
				}
				continue
			}
			if right.Kind == TypeNull {
				if left.Kind == TypeNullable {
					*d = cloneTypeGraph(left)
				} else {
					*d = NullableType(cloneTypeGraph(left))
				}
				continue
			}
			if left.Kind == TypeVariable || right.Kind == TypeVariable {
				if left.Kind == TypeVariable && right.Kind == TypeVariable && left.Name == right.Name {
					*d = cloneTypeGraph(left)
					continue
				}
			}
			if current.root && (left.Kind == TypeVariable || right.Kind == TypeVariable) {
				if left.Kind == TypeVariable && right.Kind == TypeVariable && left.Name == right.Name {
					*d = cloneTypeGraph(left)
					continue
				}
				if (left.Kind == TypeNullable && left.Item != nil && left.Item.Kind == TypeVariable && right.Kind == TypeVariable && left.Item.Name == right.Name) ||
					(right.Kind == TypeNullable && right.Item != nil && right.Item.Kind == TypeVariable && left.Kind == TypeVariable && right.Item.Name == left.Name) {
					*d = cloneTypeGraph(func() Type {
						if left.Kind == TypeNullable {
							return left
						}
						return right
					}())
					continue
				}
			}
		}
		if !intersect && (left.Kind == TypeNullable || right.Kind == TypeNullable) {
			if left.Kind == TypeNullable && right.Kind == TypeNullable {
				leftInner := typeOrUnknown(left.Item)
				rightInner := typeOrUnknown(right.Item)
				// Preserve raw nullable chains when both branches are nullable;
				// canonicalize only when the composed payload widens to top or null.
				if leftInner.Kind == TypeNullable || rightInner.Kind == TypeNullable {
					child := new(Type)
					*d = Type{Kind: TypeNullable, Item: child}
					stack = append(stack, typeCombineTask{left: leftInner, right: rightInner, destination: child, meet: false, strict: current.strict})
					continue
				}
				child := new(Type)
				*d = Type{Kind: TypeNullable, Item: child}
				stack = append(stack, typeCombineTask{destination: d, normalizeNullable: true})
				stack = append(stack, typeCombineTask{left: leftInner, right: rightInner, destination: child, meet: false, strict: current.strict || true})
				continue
			}
			leftInner, rightInner := left, right
			if left.Kind == TypeNullable {
				leftInner = typeOrUnknown(left.Item)
			}
			if right.Kind == TypeNullable {
				rightInner = typeOrUnknown(right.Item)
			}
			child := new(Type)
			*d = Type{Kind: TypeNullable, Item: child}
			stack = append(stack, typeCombineTask{destination: d, normalizeNullable: true})
			stack = append(stack, typeCombineTask{left: leftInner, right: rightInner, destination: child, meet: false, strict: current.strict})
			continue
		}
		if left.Kind == right.Kind {
			switch left.Kind {
			case TypePrimitive:
				if left.Name == right.Name {
					*d = cloneTypeGraph(left)
				} else if !intersect {
					if current.strict && current.root {
						return Type{}, false
					}
					*d = AnyType()
				} else {
					*d = NeverType()
				}
				continue
			case TypeList, TypeTable:
				child := new(Type)
				if left.Kind == TypeList {
					*d = Type{Kind: TypeList, Item: child}
					stack = append(stack, typeCombineTask{left: typeOrUnknown(left.Item), right: typeOrUnknown(right.Item), destination: child, meet: intersect, strict: current.strict})
				} else {
					*d = Type{Kind: TypeTable, Row: child}
					stack = append(stack, typeCombineTask{left: typeOrUnknown(left.Row), right: typeOrUnknown(right.Row), destination: child, meet: intersect, strict: current.strict})
				}
				continue
			case TypeRecord:
				leftFields := make(map[string]TypeField, len(left.Fields))
				rightFields := make(map[string]TypeField, len(right.Fields))
				for _, field := range left.Fields {
					if _, ok := leftFields[field.Name]; !ok {
						leftFields[field.Name] = field
					}
				}
				for _, field := range right.Fields {
					if _, ok := rightFields[field.Name]; !ok {
						rightFields[field.Name] = field
					}
				}
				merged := Type{Kind: TypeRecord}
				if intersect {
					merged.Open = left.Open && right.Open
				} else {
					merged.Open = left.Open || right.Open
				}
				seen := make(map[string]struct{}, len(left.Fields)+len(right.Fields))
				for _, field := range left.Fields {
					other, exists := rightFields[field.Name]
					if !exists {
						if intersect {
							if !right.Open {
								if field.Optional {
									continue
								}
								*d = NeverType()
								goto nextCombineTask
							}
							merged.Fields = append(merged.Fields, TypeField{Name: field.Name, Type: cloneTypeGraph(field.Type), Optional: field.Optional})
						} else {
							merged.Open = true
							merged.Fields = append(merged.Fields, TypeField{Name: field.Name, Type: cloneTypeGraph(field.Type), Optional: true})
						}
						seen[field.Name] = struct{}{}
						continue
					}
					optional := field.Optional || other.Optional
					if intersect {
						optional = field.Optional && other.Optional
					}
					merged.Fields = append(merged.Fields, TypeField{Name: field.Name, Optional: optional})
					seen[field.Name] = struct{}{}
				}
				for _, field := range right.Fields {
					if _, exists := seen[field.Name]; exists {
						continue
					}
					if intersect {
						if !left.Open {
							if field.Optional {
								continue
							}
							*d = NeverType()
							goto nextCombineTask
						}
						merged.Fields = append(merged.Fields, TypeField{Name: field.Name, Type: cloneTypeGraph(field.Type), Optional: field.Optional})
					} else {
						merged.Open = true
						merged.Fields = append(merged.Fields, TypeField{Name: field.Name, Type: cloneTypeGraph(field.Type), Optional: true})
					}
				}
				if intersect {
					sort.Slice(merged.Fields, func(i, j int) bool { return merged.Fields[i].Name < merged.Fields[j].Name })
				}
				*d = merged
				if intersect {
					stack = append(stack, typeCombineTask{destination: d, meet: true, validateRecord: true})
				}
				for i := range d.Fields {
					leftField, leftOK := leftFields[d.Fields[i].Name]
					rightField, rightOK := rightFields[d.Fields[i].Name]
					if leftOK && rightOK {
						stack = append(stack, typeCombineTask{left: leftField.Type, right: rightField.Type, destination: &d.Fields[i].Type, meet: intersect, strict: current.strict})
					}
				}
				continue
			case TypeFunction:
				if len(left.Parameters) != len(right.Parameters) {
					return Type{}, false
				}
				fn := Type{Kind: TypeFunction, Parameters: make([]FunctionTypeParameter, len(left.Parameters))}
				for i, lp := range left.Parameters {
					rp := right.Parameters[i]
					name := lp.Name
					optional := lp.Optional && rp.Optional
					childMeet := true
					ltype, rtype := lp.Type, rp.Type
					if intersect {
						name = lp.Name
						if name != rp.Name {
							name = ""
						}
						optional = lp.Optional || rp.Optional
						childMeet = false
					} else if current.strict && lp.Name != rp.Name {
						return Type{}, false
					}
					fn.Parameters[i] = FunctionTypeParameter{Name: name, Optional: optional}
					stack = append(stack, typeCombineTask{left: ltype, right: rtype, destination: &fn.Parameters[i].Type, meet: childMeet, strict: current.strict})
				}
				fn.Return = new(Type)
				stack = append(stack, typeCombineTask{left: typeOrUnknown(left.Return), right: typeOrUnknown(right.Return), destination: fn.Return, meet: intersect, strict: current.strict})
				*d = fn
				continue
			}
		}
		if intersect {
			if IsAssignable(left, right) {
				*d = cloneTypeGraph(left)
				continue
			}
			if IsAssignable(right, left) {
				*d = cloneTypeGraph(right)
				continue
			}
			*d = NeverType()
		} else {
			if IsAssignable(left, right) {
				*d = cloneTypeGraph(right)
				continue
			}
			if IsAssignable(right, left) {
				*d = cloneTypeGraph(left)
				continue
			}
			return Type{}, false
		}
	nextCombineTask:
	}
	return result, true
}

func joinNestedBranchTypes(a, b Type) (Type, bool) {
	if a.Kind == TypePrimitive && b.Kind == TypePrimitive && a.Name != b.Name {
		return Type{}, false
	}
	return combineNestedTypesInternal(a, b, false, false)
}

func narrowerFunctionParameterType(a, b Type) (Type, bool) {
	got, ok := combineNestedTypesInternal(a, b, true, false)
	if !ok {
		return Type{}, false
	}
	if !strictCallableResult(a, b, got, true) {
		return Type{}, false
	}
	return got, true
}

func strictCallableResult(left, right, result Type, meet bool) bool {
	if left.Kind != TypeFunction || right.Kind != TypeFunction || result.Kind != TypeFunction {
		return true
	}
	if len(result.Parameters) != len(left.Parameters) || len(result.Parameters) != len(right.Parameters) {
		return false
	}
	for i := range result.Parameters {
		lp := left.Parameters[i]
		rp := right.Parameters[i]
		if !meet && lp.Name != rp.Name {
			return false
		}
		lt := typeOrUnknownPointer(&lp.Type)
		rt := typeOrUnknownPointer(&rp.Type)
		at := typeOrUnknownPointer(&result.Parameters[i].Type)
		if meet {
			if failsCallableMeetDomain(lt, rt, at, 0) {
				return false
			}
		} else if failsCallableJoinDomain(lt, rt, at, 0) {
			return false
		}
	}
	return true
}

func typeOrUnknownPointer(t *Type) Type {
	if t == nil {
		return UnknownType()
	}
	return *t
}

func failsCallableMeetDomain(left, right, result Type, depth int) bool {
	if depth > 64 {
		return false
	}
	if left.Kind == TypeFunction && right.Kind == TypeFunction && result.Kind == TypeFunction {
		return !strictCallableResult(left, right, result, true)
	}
	if left.Kind == TypeNullable {
		if right.Kind == TypeNullable {
			if result.Kind != TypeNullable || result.Item == nil {
				return true
			}
			return failsCallableMeetDomain(typeOrUnknownPointer(left.Item), typeOrUnknownPointer(right.Item), *result.Item, depth+1)
		}
		if result.Item == nil {
			return failsCallableMeetDomain(typeOrUnknownPointer(left.Item), right, result, depth+1)
		}
		return failsCallableMeetDomain(typeOrUnknownPointer(left.Item), right, *result.Item, depth+1)
	}
	if right.Kind == TypeNullable {
		if result.Item == nil {
			return failsCallableMeetDomain(left, typeOrUnknownPointer(right.Item), result, depth+1)
		}
		return failsCallableMeetDomain(left, typeOrUnknownPointer(right.Item), *result.Item, depth+1)
	}
	if left.Kind == TypePrimitive && right.Kind == TypePrimitive && left.Name != right.Name {
		return result.Kind == TypeAny || result.Kind == TypeNever
	}
	return false
}

func failsCallableJoinDomain(left, right, result Type, depth int) bool {
	if depth > 64 {
		return false
	}
	if left.Kind == TypeFunction && right.Kind == TypeFunction && result.Kind == TypeFunction {
		return !strictCallableResult(left, right, result, false)
	}
	if left.Kind == TypePrimitive && right.Kind == TypePrimitive && left.Name != right.Name {
		return true
	}
	return false
}

func (in *typeInferencer) requireOperand(actual Type, expected string, span ast.Span) {
	if actual.Kind != TypeUnknown && !isPrimitiveType(actual, expected) {
		in.addDiagnostic("operator requires "+expected+" operand, got "+actual.String(), span)
	}
}

func isPrimitiveType(typ Type, name string) bool {
	return typ.Kind == TypePrimitive && typ.Name == name
}

func (in *typeInferencer) addDiagnostic(message string, span ast.Span) {
	in.result.Diagnostics = append(in.result.Diagnostics, Diagnostic{
		Code: DiagnosticTypeMismatch, Severity: SeverityError, Message: message, Span: span,
	})
}

// isNilExpression detects typed-nil AST pointers stored in the Expr interface.
// Such interfaces compare unequal to nil and must be rejected before map
// access or type-switch dereferences.
func isNilExpression(expr ast.Expr) bool {
	value := reflect.ValueOf(expr)
	return value.IsValid() && value.Kind() == reflect.Ptr && value.IsNil()
}

// narrowerRecordParameterType computes the intersection of two structural
// record domains. Closed records exclude undeclared fields; open records
// permit additional fields. Shared field domains are intersected recursively,
// and a field is required when either input contract requires it.
func narrowerRecordParameterType(a, b Type) (Type, bool) {
	leftFields := make(map[string]TypeField, len(a.Fields))
	rightFields := make(map[string]TypeField, len(b.Fields))
	for _, field := range a.Fields {
		leftFields[field.Name] = field
	}
	for _, field := range b.Fields {
		rightFields[field.Name] = field
	}

	result := Type{Kind: TypeRecord, Open: a.Open && b.Open}
	seen := make(map[string]struct{}, len(a.Fields)+len(b.Fields))
	for _, left := range a.Fields {
		right, exists := rightFields[left.Name]
		if !exists {
			if !b.Open {
				// A closed record forbids this field. An optional field can
				// simply be absent; a required one makes the meet empty.
				if left.Optional {
					continue
				}
				return NeverType(), true
			}
			result.Fields = append(result.Fields, TypeField{
				Name: left.Name, Type: cloneType(left.Type), Optional: left.Optional,
			})
			seen[left.Name] = struct{}{}
			continue
		}

		fieldType, ok := narrowerFunctionParameterType(left.Type, right.Type)
		if !ok {
			return Type{}, false
		}
		optional := left.Optional && right.Optional
		if fieldType.Kind == TypeNever && !optional {
			return NeverType(), true
		}
		result.Fields = append(result.Fields, TypeField{
			Name: left.Name, Type: fieldType, Optional: optional,
		})
		seen[left.Name] = struct{}{}
	}
	for _, right := range b.Fields {
		if _, exists := seen[right.Name]; exists {
			continue
		}
		if !a.Open {
			if right.Optional {
				continue
			}
			return NeverType(), true
		}
		result.Fields = append(result.Fields, TypeField{
			Name: right.Name, Type: cloneType(right.Type), Optional: right.Optional,
		})
	}
	// Record field order is not semantically significant. Sort the meet so
	// reversing operands cannot perturb diagnostics, fingerprints, or caches.
	sort.Slice(result.Fields, func(i, j int) bool {
		return result.Fields[i].Name < result.Fields[j].Name
	})
	return result, true
}

// narrowerFunctionValueType computes a representable intersection of two
// callable-value types. A value satisfying both contracts must accept the
// union of their argument domains (parameter types are contravariant), while
// its result must satisfy both return contracts (covariant intersection).
func narrowerFunctionValueType(a, b Type) (Type, bool) {
	return combineNestedTypes(a, b, true)
}

// genericBuiltinErrorSpan narrows a generic builtin diagnostic to the
// argument whose parameter path introduced the failing constraint. If the
// solver cannot identify an owning parameter, the caller retains the whole
// invocation span as a conservative fallback.
func genericBuiltinErrorSpan(err error, bindings []invocationArgumentBinding, parameters []FunctionTypeParameter, bindingDiagnostics []Diagnostic) (ast.Span, bool) {
	// Partial bindings from a malformed invocation are not a trustworthy
	// source map. Keep the outer inference diagnostic on the call expression.
	if len(bindingDiagnostics) != 0 {
		return ast.Span{}, false
	}
	var paths []string
	switch diagnostic := err.(type) {
	case *GenericConstraintError:
		paths = append(paths, diagnostic.FirstPath, diagnostic.SecondPath, diagnostic.MismatchPath)
	case *GenericSignatureError:
		paths = append(paths, diagnostic.Path)
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		matchedParameter := -1
		matches := 0
		for parameterIndex, parameter := range parameters {
			prefix := "parameter." + parameter.Name
			if path != prefix && !strings.HasPrefix(path, prefix+".") {
				continue
			}
			matchedParameter = parameterIndex
			matches++
		}
		// Dotted parameter names overlap with nested evidence paths. Only
		// map a path when exactly one formal parameter can own it.
		if matches != 1 {
			continue
		}
		for _, binding := range bindings {
			if binding.argument != nil && binding.parameter == matchedParameter {
				return binding.argument.GetSpan(), true
			}
		}
	}
	return ast.Span{}, false
}

// genericBuiltinSignature resolves generic metadata for a builtin callee.
// Parentheses are transparent, matching ordinary callable inference.
func (in *typeInferencer) genericBuiltinSignature(expression ast.Expr) *GenericSignature {
	for {
		parenthesized, ok := expression.(*ast.ParenthesizedExpr)
		if !ok || parenthesized == nil {
			break
		}
		expression = parenthesized.Expression
	}
	identifier, ok := expression.(*ast.Identifier)
	if !ok || identifier == nil || in.resolution == nil {
		return nil
	}
	binding := in.resolution.NodeBindings[identifier]
	if binding == nil || binding.Symbol == nil || binding.Symbol.Builtin == nil {
		return nil
	}
	return binding.Symbol.Builtin.GenericSignature
}
