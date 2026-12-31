package semantic

import (
	"container/heap"
	"fmt"
	"sort"
	"strings"

	"github.com/jilieryuyi/go-m/ast"
)

// GenericParameter declares one quantified type variable and its optional
// lower/upper bounds. Bounds are semantic types and may refer to other
// parameters in the same signature.
type GenericParameter struct {
	Name       string
	LowerBound *Type
	UpperBound *Type
	// Location identifies the binder declaration. Bound locations identify
	// the source expressions that introduced each constraint.
	Location           *SourceSpan
	LowerBoundLocation *SourceSpan
	UpperBoundLocation *SourceSpan
}

// GenericSignature couples an ordered binder list with the callable type
// whose variables are bound by that list.
type GenericSignature struct {
	Parameters []GenericParameter
	Function   Type
}

// SourceSpan identifies a half-open source range. Offsets are zero-based byte
// offsets; line and column values are one-based. End marks the first byte after
// the range. A zero value means that source information is unavailable.
type SourceSpan struct {
	File        string
	Start       int
	End         int
	StartLine   int
	StartColumn int
	EndLine     int
	EndColumn   int
}

// GenericRelatedInformation points to another source location that explains a
// diagnostic, such as the declaration that introduced a conflicting bound.
type GenericRelatedInformation struct {
	Message  string
	Location SourceSpan
}

// GenericDiagnostic is the common structured view shared by generic signature
// validation and constraint solving.
type GenericDiagnostic struct {
	Code     GenericDiagnosticCode
	Path     string
	Message  string
	Location *SourceSpan
	Related  []GenericRelatedInformation
	Evidence []GenericConstraintEvidence
}

func cloneSourceSpan(span *SourceSpan) *SourceSpan {
	if span == nil {
		return nil
	}
	copy := *span
	return &copy
}

func cloneRelatedInformation(items []GenericRelatedInformation) []GenericRelatedInformation {
	if len(items) == 0 {
		return nil
	}
	return append([]GenericRelatedInformation(nil), items...)
}

func (e *GenericSignatureError) Diagnostic() GenericDiagnostic {
	if e == nil {
		return GenericDiagnostic{}
	}
	return GenericDiagnostic{
		Code: e.Code, Path: e.Path, Message: e.Error(),
		Location: cloneSourceSpan(e.Location),
		Related:  cloneRelatedInformation(e.Related),
	}
}

type GenericDiagnosticCode string

const (
	GenericDiagnosticInvalidSignature   GenericDiagnosticCode = "generic.invalid_signature"
	GenericDiagnosticInferenceFailure   GenericDiagnosticCode = "generic.inference_failure"
	GenericDiagnosticShapeMismatch      GenericDiagnosticCode = "generic.shape_mismatch"
	GenericDiagnosticBoundViolation     GenericDiagnosticCode = "generic.bound_violation"
	GenericDiagnosticPropagationFailure GenericDiagnosticCode = "generic.propagation_failure"
)

// GenericSignatureError describes an invalid binder declaration or failed
// instantiation. Code and Path allow callers to inspect failures without
// parsing the human-readable Reason string.
type GenericSignatureError struct {
	Variable string
	Reason   string
	Code     GenericDiagnosticCode
	Path     string
	Location *SourceSpan
	Related  []GenericRelatedInformation
}

func (e *GenericSignatureError) Error() string {
	if e == nil {
		return "invalid generic signature"
	}
	if e.Variable == "" {
		return e.Reason
	}
	return fmt.Sprintf("generic parameter %q: %s", e.Variable, e.Reason)
}

func genericParameterRelated(parameter GenericParameter, message string) []GenericRelatedInformation {
	if parameter.Location == nil {
		return nil
	}
	return []GenericRelatedInformation{{
		Message:  message,
		Location: *parameter.Location,
	}}
}

func genericSourceRelated(span *SourceSpan, message string) []GenericRelatedInformation {
	if span == nil {
		return nil
	}
	return []GenericRelatedInformation{{Message: message, Location: *span}}
}

// attachGenericConstraintDeclarationLocations enriches solver conflicts with
// declaration sites for the variable and its declared bounds. Existing
// primary/evidence locations are preserved.
func attachGenericConstraintDeclarationLocations(err error, parameters []GenericParameter) {
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok || constraintErr == nil {
		return
	}
	if constraintErr.Location == nil && len(constraintErr.Evidence) > 0 &&
		constraintErr.Evidence[0].Location != nil {
		constraintErr.Location = cloneSourceSpan(constraintErr.Evidence[0].Location)
	}

	// A conflict may be reported against a dependent variable (for example U)
	// even though its evidence was introduced by another binder's structural
	// bound (for example T's List<U>). Recover those declaration sites from
	// canonical evidence paths instead of reporting only the conflicting binder.
	for evidenceIndex := range constraintErr.Evidence {
		evidence := &constraintErr.Evidence[evidenceIndex]
		for _, source := range evidence.SourceSegments {
			for _, parameter := range parameters {
				prefix := "declared." + parameter.Name + "."
				if !strings.HasPrefix(source, prefix) {
					continue
				}
				boundKind := strings.TrimPrefix(source, prefix)
				var location *SourceSpan
				var message string
				switch {
				case boundKind == "lower" || strings.HasPrefix(boundKind, "lower."):
					location, message = parameter.LowerBoundLocation, "lower bound declared here"
				case boundKind == "upper" || strings.HasPrefix(boundKind, "upper."):
					location, message = parameter.UpperBoundLocation, "upper bound declared here"
				default:
					continue
				}
				if location != nil {
					if evidence.Location == nil {
						evidence.Location = cloneSourceSpan(location)
					}
					appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
						Message: message, Location: *location,
					})
				}
			}
		}
		for _, edge := range evidence.PropagationEdges {
			message := "generic relation " + edge.RelationSub + " <: " + edge.RelationSuper + " declared here"
			locations := cloneSourceSpans(edge.RelationLocations)
			if edge.RelationLocation != nil {
				locations = appendGenericSourceSpanUnique(locations, *edge.RelationLocation)
			}
			sortGenericSourceSpans(locations)
			for _, location := range locations {
				appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
					Message: message, Location: location,
				})
			}
		}
	}
	if constraintErr.Location == nil {
		for _, evidence := range constraintErr.Evidence {
			if evidence.Location != nil {
				constraintErr.Location = cloneSourceSpan(evidence.Location)
				break
			}
		}
	}

	for _, parameter := range parameters {
		if parameter.Name != constraintErr.Variable {
			continue
		}
		if parameter.Location != nil {
			appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
				Message: "generic parameter declared here", Location: *parameter.Location,
			})
		}
		if parameter.LowerBoundLocation != nil {
			appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
				Message: "lower bound declared here", Location: *parameter.LowerBoundLocation,
			})
		}
		if parameter.UpperBoundLocation != nil {
			appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
				Message: "upper bound declared here", Location: *parameter.UpperBoundLocation,
			})
		}
		break
	}
	// Related information is a set for diagnostics, not a trace of collector
	// traversal. Canonical ordering keeps IDE output and snapshots reproducible.
	sortGenericRelatedInformation(constraintErr.Related)
}

func sortGenericRelatedInformation(items []GenericRelatedInformation) {
	sort.Slice(items, func(i, j int) bool {
		left, right := items[i], items[j]
		if left.Location.File != right.Location.File {
			return left.Location.File < right.Location.File
		}
		if left.Location.Start != right.Location.Start {
			return left.Location.Start < right.Location.Start
		}
		if left.Location.End != right.Location.End {
			return left.Location.End < right.Location.End
		}
		if left.Location.StartLine != right.Location.StartLine {
			return left.Location.StartLine < right.Location.StartLine
		}
		if left.Location.StartColumn != right.Location.StartColumn {
			return left.Location.StartColumn < right.Location.StartColumn
		}
		return left.Message < right.Message
	})
}

// appendGenericRelatedUnique retains related diagnostic information without
// repeating the same message at the same source span. Distinct messages at one
// span remain useful (for example, a binder and its bound declaration).
func appendGenericRelatedUnique(target *GenericConstraintError, related GenericRelatedInformation) {
	if target == nil {
		return
	}
	for _, existing := range target.Related {
		if existing.Message == related.Message && existing.Location == related.Location {
			return
		}
	}
	target.Related = append(target.Related, related)
}

// Validate checks binder uniqueness, free-variable references, and
// lower/upper-bound consistency without mutating the signature.
func (s GenericSignature) Validate() error {
	declared := make(map[string]struct{}, len(s.Parameters))
	firstDeclaration := make(map[string]GenericParameter, len(s.Parameters))
	for index, parameter := range s.Parameters {
		if parameter.Name == "" {
			return &GenericSignatureError{
				Reason:   "empty binder name",
				Code:     GenericDiagnosticInvalidSignature,
				Path:     fmt.Sprintf("parameters[%d].name", index),
				Location: cloneSourceSpan(parameter.Location),
			}
		}
		if _, exists := declared[parameter.Name]; exists {
			first := firstDeclaration[parameter.Name]
			return &GenericSignatureError{
				Variable: parameter.Name,
				Reason:   "duplicate binder",
				Code:     GenericDiagnosticInvalidSignature,
				Path:     fmt.Sprintf("parameters[%d].name", index),
				Location: cloneSourceSpan(parameter.Location),
				Related:  genericParameterRelated(first, "first generic parameter declaration"),
			}
		}
		declared[parameter.Name] = struct{}{}
		firstDeclaration[parameter.Name] = parameter
	}
	allowed := make(map[string]struct{}, len(declared))
	for name := range declared {
		allowed[name] = struct{}{}
	}
	if err := ValidateAcyclicType(s.Function); err != nil {
		return &GenericSignatureError{
			Reason: "function type is recursive: " + err.Error(),
			Code:   GenericDiagnosticInvalidSignature,
			Path:   "function",
		}
	}
	if s.Function.Kind == TypeFunction {
		// Formal names participate in named-argument binding. Validate them at
		// the signature boundary so callers need not instantiate the signature
		// to detect an ambiguous callable declaration.
		parameterIndexes := make(map[string]struct{}, len(s.Function.Parameters))
		for index, parameter := range s.Function.Parameters {
			path := fmt.Sprintf("function.parameters[%d].name", index)
			if parameter.Name == "" {
				return &GenericSignatureError{
					Reason: "empty function parameter name",
					Code:   GenericDiagnosticInvalidSignature,
					Path:   path,
				}
			}
			if _, exists := parameterIndexes[parameter.Name]; exists {
				return &GenericSignatureError{
					Reason: fmt.Sprintf("duplicate function parameter %q", parameter.Name),
					Code:   GenericDiagnosticInvalidSignature,
					Path:   path,
				}
			}
			parameterIndexes[parameter.Name] = struct{}{}
		}
	}
	for _, parameter := range s.Parameters {
		for _, entry := range []struct {
			label    string
			path     string
			bound    *Type
			location *SourceSpan
		}{
			{label: "lower bound", path: "lowerBound", bound: parameter.LowerBound, location: parameter.LowerBoundLocation},
			{label: "upper bound", path: "upperBound", bound: parameter.UpperBound, location: parameter.UpperBoundLocation},
		} {
			if entry.bound == nil {
				continue
			}
			path := "parameters." + parameter.Name + "." + entry.path
			if err := ValidateAcyclicType(*entry.bound); err != nil {
				return &GenericSignatureError{
					Variable: parameter.Name,
					Reason:   entry.label + " is recursive: " + err.Error(),
					Code:     GenericDiagnosticInvalidSignature,
					Path:     path,
					Location: cloneSourceSpan(entry.location),
					Related:  genericParameterRelated(parameter, "generic parameter declared here"),
				}
			}
			for _, name := range freeTypeVariables(*entry.bound) {
				if _, exists := allowed[name]; !exists {
					return &GenericSignatureError{
						Variable: parameter.Name,
						Reason:   entry.label + " references unbound type variable " + name,
						Code:     GenericDiagnosticInvalidSignature,
						Path:     path,
						Location: cloneSourceSpan(entry.location),
						Related:  genericParameterRelated(parameter, "generic parameter declared here"),
					}
				}
			}
		}
		if parameter.LowerBound != nil && parameter.UpperBound != nil {
			// Bounds may refer to other binders. Their compatibility cannot be
			// decided until all variables have been inferred and substituted.
			dependent := len(freeTypeVariables(*parameter.LowerBound)) > 0 ||
				len(freeTypeVariables(*parameter.UpperBound)) > 0
			if !dependent && !IsAssignable(*parameter.LowerBound, *parameter.UpperBound) {
				return &GenericSignatureError{
					Variable: parameter.Name, Reason: "lower bound is not assignable to upper bound",
					Code:     GenericDiagnosticBoundViolation,
					Path:     "parameters." + parameter.Name + ".bounds",
					Location: cloneSourceSpan(parameter.LowerBoundLocation),
					Related: append(
						genericSourceRelated(parameter.UpperBoundLocation, "upper bound declared here"),
						genericParameterRelated(parameter, "generic parameter declared here")...,
					),
				}
			}
		}
	}
	for _, name := range freeTypeVariables(s.Function) {
		if _, exists := declared[name]; !exists {
			return &GenericSignatureError{
				Variable: name,
				Reason:   "function type references an unbound type variable",
				Code:     GenericDiagnosticInvalidSignature,
				Path:     "function",
			}
		}
	}
	return nil
}

// Instantiate checks an actual callable type against the generic function
// signature, collects variance-aware constraints, solves them, enforces
// declared bounds, and returns detached instantiated types.
func (s GenericSignature) Instantiate(actual Type) (Type, map[string]Type, error) {
	return s.InstantiateCached(actual, nil)
}

// InstantiateCached is the unified generic-instantiation entry point. It
// collects structural constraints using function variance, solves them through
// the shared constraint engine (optionally using its inference cache), and
// uses structural unification only to fill variables that have no lower-bound
// solution, such as variables occurring exclusively in contravariant positions.
func (s GenericSignature) InstantiateCached(actual Type, cache *GenericInferenceCache) (Type, map[string]Type, error) {
	return s.InstantiateWithCaches(actual, cache, nil)
}

// InstantiateWithCaches performs generic inference and final type instantiation
// with independently reusable caches. The inference cache stores solved
// constraint substitutions; the instantiation cache stores detached concrete
// function types keyed by the generic function type and solved substitution.
// Either cache may be nil.
func (s GenericSignature) InstantiateWithCaches(actual Type, inferenceCache *GenericInferenceCache, instantiationCache *GenericInstantiationCache) (Type, map[string]Type, error) {
	if err := s.Validate(); err != nil {
		return Type{}, nil, err
	}
	if s.Function.Kind != TypeFunction || actual.Kind != TypeFunction {
		return Type{}, nil, &GenericSignatureError{Reason: "generic and actual signatures must both be function types", Code: GenericDiagnosticInvalidSignature, Path: "function"}
	}

	if err := ValidateAcyclicType(actual); err != nil {
		return Type{}, nil, &GenericSignatureError{Reason: "actual function type is recursive: " + err.Error(), Code: GenericDiagnosticInvalidSignature, Path: "actual"}
	}

	constraints := NewGenericConstraintSet()
	if mismatchPath := genericCallbackShapeMismatchPath(s.Function, actual, "function"); mismatchPath != "" {
		return Type{}, nil, &GenericSignatureError{Reason: "actual callback shape is incompatible at " + mismatchPath, Code: GenericDiagnosticShapeMismatch, Path: mismatchPath}
	}
	if !collectFunctionSignatureGenericConstraints(s.Function, actual, constraints) {
		return Type{}, nil, &GenericSignatureError{Reason: "actual function shape is incompatible with generic signature", Code: GenericDiagnosticShapeMismatch, Path: "function"}
	}
	// Feed non-dependent declared bounds into the same constraint graph as
	// argument evidence. Direct variable bounds become subtype relations, so
	// evidence can flow across binders before any substitution is selected.
	// Dependent structural bounds remain checked after substitution below.
	for _, parameter := range s.Parameters {
		variable := Type{Kind: TypeVariable, Name: parameter.Name}
		if parameter.LowerBound != nil && len(freeTypeVariables(*parameter.LowerBound)) == 0 {
			if err := constraints.AddLowerBoundAt(parameter.Name, *parameter.LowerBound, "declared."+parameter.Name+".lower"); err != nil {
				return Type{}, nil, &GenericSignatureError{Variable: parameter.Name, Reason: "invalid lower bound: " + err.Error(), Code: GenericDiagnosticInvalidSignature, Path: "declared." + parameter.Name + ".lower", Location: cloneSourceSpan(parameter.LowerBoundLocation)}
			}
		} else if parameter.LowerBound != nil && parameter.LowerBound.Kind == TypeVariable {
			if err := constraints.AddSubtypeRelationAt(parameter.LowerBound.Name, variable.Name, parameter.LowerBoundLocation); err != nil {
				return Type{}, nil, &GenericSignatureError{Variable: parameter.Name, Reason: "invalid lower-bound relation: " + err.Error(), Code: GenericDiagnosticInvalidSignature, Path: "declared." + parameter.Name + ".lower", Location: cloneSourceSpan(parameter.LowerBoundLocation)}
			}
		}
		if parameter.UpperBound != nil && len(freeTypeVariables(*parameter.UpperBound)) == 0 {
			if err := constraints.AddUpperBoundAt(parameter.Name, *parameter.UpperBound, "declared."+parameter.Name+".upper"); err != nil {
				return Type{}, nil, &GenericSignatureError{Variable: parameter.Name, Reason: "invalid upper bound: " + err.Error(), Code: GenericDiagnosticInvalidSignature, Path: "declared." + parameter.Name + ".upper", Location: cloneSourceSpan(parameter.UpperBoundLocation)}
			}
		} else if parameter.UpperBound != nil && parameter.UpperBound.Kind == TypeVariable {
			if err := constraints.AddSubtypeRelationAt(variable.Name, parameter.UpperBound.Name, parameter.UpperBoundLocation); err != nil {
				return Type{}, nil, &GenericSignatureError{Variable: parameter.Name, Reason: "invalid upper-bound relation: " + err.Error(), Code: GenericDiagnosticInvalidSignature, Path: "declared." + parameter.Name + ".upper", Location: cloneSourceSpan(parameter.UpperBoundLocation)}
			}
		}
	}
	inferred, err := constraints.SolveCached(inferenceCache)
	if err != nil {
		attachGenericConstraintDeclarationLocations(err, s.Parameters)
		return Type{}, nil, err
	}

	// Resolve structural dependent bounds in stages. Once a binder has a
	// concrete candidate, match that candidate against the bound's structure
	// to extract evidence for variables nested inside the bound. Lower bounds
	// reverse the matching polarity (List<U> <: List<number> means U <: number);
	// upper bounds preserve it (List<number> <: List<U> means number <: U).
	// Re-solving after each pass allows evidence to travel through chains of
	// structural dependencies without teaching the finite-bound solver to
	// store unresolved composite types as ordinary concrete bounds.
	propagationComponents := genericStructuralBoundPropagationComponents(s.Parameters)
	for _, component := range propagationComponents {
		// A deterministic worklist avoids rescanning every binder after each
		// solver update. A binder is revisited only when its inferred candidate
		// changes, which is the only input to its structural-bound extraction.
		queue := make([]int, 0, len(component))
		queued := make([]bool, len(component))
		lastProcessed := make([]string, len(component))
		candidateKey := func(candidate Type, exists bool) string {
			if !exists {
				return "<missing>"
			}
			return string(encodeTypeFingerprint(candidate))
		}
		enqueue := func(index int) {
			if index < 0 || index >= len(component) || queued[index] {
				return
			}
			queue = append(queue, index)
			queued[index] = true
		}
		for index := range component {
			enqueue(index)
		}
		queueHead := 0
		maxWorkItems := len(component) * len(component) * 64
		if maxWorkItems < 256 {
			maxWorkItems = 256
		}
		processedWorkItems := 0
		for queueHead < len(queue) {
			processedWorkItems++
			if processedWorkItems > maxWorkItems {
				return Type{}, nil, &GenericSignatureError{
					Reason: fmt.Sprintf("structural dependent-bound worklist for component %s exceeded %d items", genericStructuralComponentName(component), maxWorkItems),
					Code:   GenericDiagnosticPropagationFailure, Path: "bounds",
				}
			}
			index := queue[queueHead]
			queueHead++
			// Bound retained queue storage during long fixed-point runs. The
			// work budget limits total processing, but without compaction a
			// queue that repeatedly refills can retain every historical item.
			if queueHead > 1024 && queueHead*2 >= len(queue) {
				remaining := copy(queue, queue[queueHead:])
				queue = queue[:remaining]
				queueHead = 0
			}
			queued[index] = false
			parameter := component[index]
			candidate, exists := inferred[parameter.Name]
			key := candidateKey(candidate, exists)
			if key == lastProcessed[index] {
				continue
			}
			lastProcessed[index] = key
			if !exists || candidate.Kind == TypeUnknown || candidate.Kind == TypeVariable || typeGraphHasCycle(candidate) {
				continue
			}

			before := constraints.Fingerprint()
			for _, bound := range []struct {
				label    string
				typ      *Type
				polarity genericConstraintPolarity
			}{
				{label: "lower", typ: parameter.LowerBound, polarity: genericContravariant},
				{label: "upper", typ: parameter.UpperBound, polarity: genericCovariant},
			} {
				if bound.typ == nil || len(freeTypeVariables(*bound.typ)) == 0 || bound.typ.Kind == TypeVariable {
					continue
				}
				staged := NewGenericConstraintSet()
				boundPath := "declared." + parameter.Name + "." + bound.label
				boundLocation := parameter.UpperBoundLocation
				if bound.label == "lower" {
					boundLocation = parameter.LowerBoundLocation
				}
				related := genericParameterRelated(parameter, "generic parameter declared here")
				if mismatchPath := genericCallbackShapeMismatchPath(*bound.typ, candidate, boundPath); mismatchPath != "" {
					return Type{}, nil, &GenericSignatureError{
						Variable: parameter.Name,
						Reason:   bound.label + " bound callback shape is incompatible at " + mismatchPath,
						Code:     GenericDiagnosticShapeMismatch, Path: mismatchPath,
						Location: cloneSourceSpan(boundLocation), Related: related,
					}
				}
				if !collectGenericBoundsAtPolarityWithRelationLocation(*bound.typ, candidate, bound.polarity, staged, boundPath, boundLocation) {
					return Type{}, nil, &GenericSignatureError{
						Variable: parameter.Name,
						Reason:   bound.label + " bound structure is incompatible with inferred type " + candidate.String(),
						Code:     GenericDiagnosticBoundViolation, Path: boundPath,
						Location: cloneSourceSpan(boundLocation), Related: related,
					}
				}
				if err := constraints.Merge(staged); err != nil {
					return Type{}, nil, &GenericSignatureError{
						Variable: parameter.Name, Reason: "could not propagate " + bound.label + " bound: " + err.Error(),
						Code: GenericDiagnosticPropagationFailure, Path: boundPath,
						Location: cloneSourceSpan(boundLocation), Related: related,
					}
				}
			}
			after := constraints.Fingerprint()
			if after == before {
				continue
			}
			updated, solveErr := constraints.SolveCached(inferenceCache)
			if solveErr != nil {
				attachGenericConstraintDeclarationLocations(solveErr, s.Parameters)
				return Type{}, nil, solveErr
			}
			inferred = updated
			for dependentIndex, dependent := range component {
				current, currentExists := inferred[dependent.Name]
				if candidateKey(current, currentExists) != lastProcessed[dependentIndex] {
					enqueue(dependentIndex)
				}
			}
		}
	}

	// Preserve the structural unifier as a completion step for upper-only
	// variables. Seed it with solved lower-bound substitutions so it cannot
	// silently replace the constraint engine's selected solution.
	substitution := cloneTypeSubstitution(inferred)
	if err := unifyTypeVariablesDetailed(s.Function, actual, substitution); err != nil {
		return Type{}, nil, &GenericSignatureError{Reason: "could not complete generic substitution: " + err.Error(), Code: GenericDiagnosticInferenceFailure, Path: "function"}
	}
	completeGenericSubstitution(substitution, constraints)

	parameters := append([]GenericParameter(nil), s.Parameters...)
	sort.Slice(parameters, func(i, j int) bool { return parameters[i].Name < parameters[j].Name })
	for _, parameter := range parameters {
		inferredType, exists := substitution[parameter.Name]
		if !exists || inferredType.Kind == TypeUnknown || inferredType.Kind == TypeVariable {
			return Type{}, nil, &GenericSignatureError{Variable: parameter.Name, Reason: "could not infer a concrete type", Code: GenericDiagnosticInferenceFailure, Path: "parameters." + parameter.Name}
		}
		if parameter.LowerBound != nil {
			lower := SubstituteType(*parameter.LowerBound, substitution)
			if !IsAssignable(lower, inferredType) {
				return Type{}, nil, &GenericSignatureError{
					Variable: parameter.Name, Reason: "inferred type " + inferredType.String() + " violates lower bound " + lower.String(),
					Code: GenericDiagnosticBoundViolation, Path: "declared." + parameter.Name + ".lower",
					Location: cloneSourceSpan(parameter.LowerBoundLocation),
					Related:  genericParameterRelated(parameter, "generic parameter declared here"),
				}
			}
		}
		if parameter.UpperBound != nil {
			upper := SubstituteType(*parameter.UpperBound, substitution)
			if !IsAssignable(inferredType, upper) {
				return Type{}, nil, &GenericSignatureError{
					Variable: parameter.Name, Reason: "inferred type " + inferredType.String() + " violates upper bound " + upper.String(),
					Code: GenericDiagnosticBoundViolation, Path: "declared." + parameter.Name + ".upper",
					Location: cloneSourceSpan(parameter.UpperBoundLocation),
					Related:  genericParameterRelated(parameter, "generic parameter declared here"),
				}
			}
		}
	}
	return InstantiateGenericTypeCached(s.Function, substitution, instantiationCache), cloneTypeSubstitution(substitution), nil
}

// completeGenericSubstitution fills binders the finite-bound solver left
// unresolved (upper-only variables and binders constrained only through
// subtype relations) once the remaining binders have concrete solutions.
// It never overwrites a solver-selected concrete binding.
func completeGenericSubstitution(substitution map[string]Type, constraints *GenericConstraintSet) {
	if substitution == nil || constraints == nil {
		return
	}
	names := make([]string, 0, len(constraints.variables))
	for name := range constraints.variables {
		names = append(names, name)
	}
	sort.Strings(names)
	maxPasses := len(names) + len(constraints.relations) + 1
	for pass := 0; pass < maxPasses; pass++ {
		changed := false
		for _, name := range names {
			if genericCompletionResolved(substitution, name) {
				continue
			}
			candidate, ok := genericCompletionBoundCandidate(constraints.variables[name].upper, substitution)
			if !ok {
				continue
			}
			substitution[name] = candidate
			changed = true
		}
		for _, relation := range constraints.relations {
			if genericCompletionResolved(substitution, relation.Sub) {
				continue
			}
			if !genericCompletionResolved(substitution, relation.Super) {
				continue
			}
			substitution[relation.Sub] = cloneTypeGraph(substituteKnownTypeVariables(substitution[relation.Super], substitution))
			changed = true
		}
		if !changed {
			return
		}
	}
}

func genericCompletionResolved(substitution map[string]Type, name string) bool {
	typ, exists := substitution[name]
	if !exists {
		return false
	}
	return genericCompletionConcrete(typ)
}

func genericCompletionConcrete(typ Type) bool {
	if typeGraphHasCycle(typ) {
		return false
	}
	switch typ.Kind {
	case TypeUnknown, TypeVariable, TypeAny:
		return false
	}
	return len(freeTypeVariables(typ)) == 0
}

func genericCompletionBoundCandidate(bounds []Type, substitution map[string]Type) (Type, bool) {
	var candidate Type
	seen := make(map[string]bool)
	for _, bound := range bounds {
		resolved := substituteKnownTypeVariables(bound, substitution)
		if !genericCompletionConcrete(resolved) {
			continue
		}
		key := string(encodeTypeFingerprint(resolved))
		if seen[key] {
			continue
		}
		if len(seen) > 0 {
			return Type{}, false
		}
		seen[key] = true
		candidate = cloneTypeGraph(resolved)
	}
	if len(seen) != 1 {
		return Type{}, false
	}
	return candidate, true
}

// genericStructuralComponentName returns a stable diagnostic label for an SCC.
func genericStructuralComponentName(component []GenericParameter) string {
	names := make([]string, len(component))
	for index, parameter := range component {
		names[index] = parameter.Name
	}
	sort.Strings(names)
	return "[" + strings.Join(names, ", ") + "]"
}

// genericStructuralBoundPropagationOrder flattens the SCC schedule for
// callers that need a deterministic binder sequence. The production solver
// consumes the component groups directly so cycles can reach local fixed points.
func genericStructuralBoundPropagationOrder(parameters []GenericParameter) []GenericParameter {
	components := genericStructuralBoundPropagationComponents(parameters)
	ordered := make([]GenericParameter, 0, len(parameters))
	for _, component := range components {
		ordered = append(ordered, component...)
	}
	return ordered
}

type genericStructuralComponentHeap struct {
	components []int
	keys       [][]string
}

func (h genericStructuralComponentHeap) Len() int { return len(h.components) }
func (h genericStructuralComponentHeap) Less(i, j int) bool {
	return h.keys[h.components[i]][0] < h.keys[h.components[j]][0]
}
func (h genericStructuralComponentHeap) Swap(i, j int) {
	h.components[i], h.components[j] = h.components[j], h.components[i]
}
func (h *genericStructuralComponentHeap) Push(value any) {
	h.components = append(h.components, value.(int))
}
func (h *genericStructuralComponentHeap) Pop() any {
	old := h.components
	last := len(old) - 1
	value := old[last]
	h.components = old[:last]
	return value
}

// genericStructuralBoundPropagationComponents computes SCCs for the directed
// relation "binder -> variables mentioned by its bounds". Tarjan's algorithm
// finds cyclic groups; Kahn's algorithm then orders the condensation DAG.
func genericStructuralBoundPropagationComponents(parameters []GenericParameter) [][]GenericParameter {
	byName := make(map[string]GenericParameter, len(parameters))
	adjacency := make(map[string][]string, len(parameters))
	names := make([]string, 0, len(parameters))
	for _, parameter := range parameters {
		byName[parameter.Name] = parameter
		names = append(names, parameter.Name)
	}
	sort.Strings(names)
	for _, parameter := range parameters {
		dependencies := make(map[string]struct{})
		for _, bound := range []*Type{parameter.LowerBound, parameter.UpperBound} {
			if bound == nil {
				continue
			}
			for _, dependency := range freeTypeVariables(*bound) {
				if _, declared := byName[dependency]; declared && dependency != parameter.Name {
					dependencies[dependency] = struct{}{}
				}
			}
		}
		for dependency := range dependencies {
			adjacency[parameter.Name] = append(adjacency[parameter.Name], dependency)
		}
		sort.Strings(adjacency[parameter.Name])
	}

	// Iterative Kosaraju traversal avoids recursion depth depending on
	// user-authored generic-bound graphs. Both adjacency directions are
	// canonicalized so component membership and scheduling are reproducible.
	reverse := make(map[string][]string, len(names))
	for _, name := range names {
		reverse[name] = nil
	}
	for source, targets := range adjacency {
		for _, target := range targets {
			reverse[target] = append(reverse[target], source)
		}
	}
	for name := range reverse {
		sort.Strings(reverse[name])
	}

	visited := make(map[string]bool, len(names))
	finishOrder := make([]string, 0, len(names))
	type dfsFrame struct {
		name string
		next int
	}
	for _, root := range names {
		if visited[root] {
			continue
		}
		visited[root] = true
		stack := []dfsFrame{{name: root}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			neighbors := adjacency[top.name]
			if top.next < len(neighbors) {
				next := neighbors[top.next]
				top.next++
				if !visited[next] {
					visited[next] = true
					stack = append(stack, dfsFrame{name: next})
				}
				continue
			}
			finishOrder = append(finishOrder, top.name)
			stack = stack[:len(stack)-1]
		}
	}

	clear(visited)
	sccs := make([][]string, 0, len(names))
	for index := len(finishOrder) - 1; index >= 0; index-- {
		root := finishOrder[index]
		if visited[root] {
			continue
		}
		visited[root] = true
		component := make([]string, 0, 1)
		stack := []string{root}
		for len(stack) > 0 {
			last := len(stack) - 1
			name := stack[last]
			stack = stack[:last]
			component = append(component, name)
			for _, next := range reverse[name] {
				if !visited[next] {
					visited[next] = true
					stack = append(stack, next)
				}
			}
		}
		sort.Strings(component)
		sccs = append(sccs, component)
	}

	componentOf := make(map[string]int, len(names))
	for componentIndex, component := range sccs {
		for _, name := range component {
			componentOf[name] = componentIndex
		}
	}
	componentEdges := make([][]int, len(sccs))
	indegree := make([]int, len(sccs))
	edgeSets := make([]map[int]struct{}, len(sccs))
	for _, name := range names {
		from := componentOf[name]
		for _, dependency := range adjacency[name] {
			to := componentOf[dependency]
			if from == to {
				continue
			}
			if edgeSets[from] == nil {
				edgeSets[from] = make(map[int]struct{})
			}
			if _, exists := edgeSets[from][to]; exists {
				continue
			}
			edgeSets[from][to] = struct{}{}
			componentEdges[from] = append(componentEdges[from], to)
			indegree[to]++
		}
	}
	for index := range componentEdges {
		sort.Slice(componentEdges[index], func(i, j int) bool {
			return sccs[componentEdges[index][i]][0] < sccs[componentEdges[index][j]][0]
		})
	}
	ready := &genericStructuralComponentHeap{components: make([]int, 0, len(sccs)), keys: sccs}
	heap.Init(ready)
	for index := range sccs {
		if indegree[index] == 0 {
			heap.Push(ready, index)
		}
	}
	orderedComponents := make([][]GenericParameter, 0, len(sccs))
	for ready.Len() > 0 {
		current := heap.Pop(ready).(int)
		component := make([]GenericParameter, 0, len(sccs[current]))
		for _, name := range sccs[current] {
			component = append(component, byName[name])
		}
		orderedComponents = append(orderedComponents, component)
		for _, next := range componentEdges[current] {
			indegree[next]--
			if indegree[next] == 0 {
				heap.Push(ready, next)
			}
		}
	}
	return orderedComponents
}

// InstantiateFromAST performs ordinary generic instantiation and enriches
// constraint evidence with the source ranges of the corresponding invocation
// arguments. The actual callable type is still supplied by semantic analysis;
// this adapter only connects AST call-site provenance to the existing solver.
func (s GenericSignature) InstantiateFromAST(actual Type, invocation *ast.InvokeExpr, file string) (Type, map[string]Type, error) {
	return s.InstantiateFromASTWithCaches(actual, invocation, file, nil, nil)
}

// InstantiateFromASTWithCaches combines cached generic solving/instantiation
// with AST call-site provenance. It preserves the same source mapping behavior
// as InstantiateFromAST while allowing inference sessions to reuse both caches.
func (s GenericSignature) InstantiateFromASTWithCaches(actual Type, invocation *ast.InvokeExpr, file string, inferenceCache *GenericInferenceCache, instantiationCache *GenericInstantiationCache) (Type, map[string]Type, error) {
	instantiated, substitution, err := s.InstantiateWithCaches(actual, inferenceCache, instantiationCache)
	if err == nil || invocation == nil {
		return instantiated, substitution, err
	}
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok || constraintErr == nil {
		return instantiated, substitution, err
	}

	bindings, _, bindingDiagnostics := bindInvocationArguments(invocation.Arguments, s.Function.Parameters)
	// A malformed invocation has no trustworthy argument-to-parameter map.
	// Do not attach generic constraint evidence to a guessed source argument;
	// the invocation binder already owns diagnostics for duplicates, unknown
	// names, excess positional arguments, and missing values.
	if len(bindingDiagnostics) != 0 {
		return instantiated, substitution, err
	}
	argumentLocations := make(map[string]*SourceSpan, len(bindings))
	for _, binding := range bindings {
		if binding.argument == nil || binding.parameter < 0 ||
			binding.parameter >= len(s.Function.Parameters) || binding.argument.Value == nil {
			continue
		}
		parameterName := s.Function.Parameters[binding.parameter].Name
		if parameterName == "" {
			continue
		}
		if _, exists := argumentLocations[parameterName]; exists {
			continue
		}
		argumentLocations[parameterName] = SourceSpanFromAST(binding.argument.Value, file)
	}
	parameterNames := make([]string, 0, len(s.Function.Parameters))
	for _, parameter := range s.Function.Parameters {
		if parameter.Name != "" {
			parameterNames = append(parameterNames, parameter.Name)
		}
	}
	for index := range constraintErr.Evidence {
		evidence := &constraintErr.Evidence[index]
		segments := evidence.SourceSegments
		if len(segments) == 0 {
			segments = splitGenericProvenance(evidence.SourcePath, "; ")
		}
		normalized := make([]string, 0, len(segments))
		seenSegments := make(map[string]struct{}, len(segments))
		for _, segment := range segments {
			if !strings.HasPrefix(segment, "parameter.") {
				continue
			}
			if _, exists := seenSegments[segment]; exists {
				continue
			}
			seenSegments[segment] = struct{}{}
			normalized = append(normalized, segment)
		}
		if len(normalized) == 0 {
			continue
		}
		evidence.SourcePath = strings.Join(normalized, "; ")
		evidence.SourceSegments = normalized
		for _, segment := range normalized {
			parameterName, ok := genericEvidenceParameterName(segment, parameterNames...)
			if !ok {
				continue
			}
			if location := argumentLocations[parameterName]; location != nil {
				evidence.Location = cloneSourceSpan(location)
				break
			}
		}
	}
	// Surface both sides of a call-site conflict to diagnostic consumers.
	// The primary location is the first evidence span; distinct remaining
	// spans become related information so editors can highlight both arguments.
	if constraintErr.Location == nil {
		for _, evidence := range constraintErr.Evidence {
			if evidence.Location != nil {
				constraintErr.Location = cloneSourceSpan(evidence.Location)
				break
			}
		}
	}
	if constraintErr.Location != nil {
		seen := map[SourceSpan]struct{}{*constraintErr.Location: {}}
		for _, evidence := range constraintErr.Evidence {
			if evidence.Location == nil {
				continue
			}
			location := *evidence.Location
			if _, exists := seen[location]; exists {
				continue
			}
			seen[location] = struct{}{}
			appendGenericRelatedUnique(constraintErr, GenericRelatedInformation{
				Message:  "conflicting generic constraint evidence from " + evidence.SourcePath,
				Location: location,
			})
		}
	}
	return instantiated, substitution, err
}

// genericEvidenceParameterName extracts the invocation parameter that owns a
// generic constraint evidence path. Structural suffixes are deliberately
// ignored: parameter.payload.field.Items still belongs to payload.
func genericEvidenceParameterName(sourcePath string, candidates ...string) (string, bool) {
	const prefix = "parameter."
	if !strings.HasPrefix(sourcePath, prefix) {
		return "", false
	}
	remainder := sourcePath[len(prefix):]
	if remainder == "" {
		return "", false
	}

	// M generalized identifiers may contain dots (for example, #"a.b").
	// Evidence paths concatenate the parameter name with structural suffixes,
	// so splitting at the first dot loses part of a valid identifier. Prefer
	// the longest known formal parameter name that matches a complete path
	// segment; this also handles names where one parameter prefixes another.
	matched := ""
	matches := 0
	for _, candidate := range candidates {
		if candidate == "" || !strings.HasPrefix(remainder, candidate) {
			continue
		}
		suffix := remainder[len(candidate):]
		if suffix != "" && !strings.HasPrefix(suffix, ".") {
			continue
		}
		matches++
		if len(candidate) > len(matched) {
			matched = candidate
		}
	}
	if matches == 1 {
		return matched, true
	}
	// A dotted parameter name can be indistinguishable from a nested field
	// path when another formal parameter is its prefix (for example, a.b
	// versus field b on parameter a). Do not attach a misleading source
	// location; an absent highlight is safer than pointing at the wrong arg.
	if matches > 1 {
		return "", false
	}

	// Preserve the helper's historical standalone behavior for callers that
	// do not have a signature available. Signature-aware call sites always
	// pass the formal parameter names above.
	if len(candidates) != 0 {
		return "", false
	}
	if separator := strings.IndexByte(remainder, '.'); separator >= 0 {
		remainder = remainder[:separator]
	}
	return remainder, remainder != ""
}

// genericCallbackShapeMismatchPath reports the first nested callback contract
// mismatch with its structural path. Constraint collection remains responsible
// for gathering bounds; this preflight only enriches shape diagnostics.
func genericCallbackShapeMismatchPath(pattern, actual Type, path string) string {
	// Variables and unknown/Any types are inference or compatibility
	// wildcards. Shape diagnostics must not pre-empt their normal solver path.
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown ||
		pattern.Kind == TypeVariable || actual.Kind == TypeVariable ||
		pattern.Kind == TypeAny || actual.Kind == TypeAny {
		return ""
	}
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil && actual.Kind != TypeNull {
			return genericCallbackShapeMismatchPointer(pattern.Item, &actual, path+".item")
		}
		return path + ".kind"
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		return genericCallbackShapeMismatchPointer(pattern.Item, actual.Item, path+".item")
	case TypeTable:
		return genericCallbackShapeMismatchPointer(pattern.Row, actual.Row, path+".row")
	case TypePrimitive:
		if pattern.Name != actual.Name {
			return path + ".kind"
		}
	case TypeRecord:
		actualFields := make(map[string]TypeField, len(actual.Fields))
		for _, field := range actual.Fields {
			actualFields[field.Name] = field
		}
		patternFields := make(map[string]struct{}, len(pattern.Fields))
		// Sort field names before selecting a diagnostic. The reported first
		// mismatch must not depend on source declaration or map iteration order.
		patternOrder := append([]TypeField(nil), pattern.Fields...)
		sort.Slice(patternOrder, func(i, j int) bool { return patternOrder[i].Name < patternOrder[j].Name })
		for _, field := range patternOrder {
			patternFields[field.Name] = struct{}{}
			other, exists := actualFields[field.Name]
			if !exists {
				if !field.Optional {
					return path + ".field." + field.Name
				}
				continue
			}
			if !field.Optional && other.Optional {
				return path + ".field." + field.Name + ".optional"
			}
			if mismatch := genericCallbackShapeMismatchPath(field.Type, other.Type, path+".field."+field.Name); mismatch != "" {
				return mismatch
			}
		}
		if !pattern.Open {
			actualOrder := append([]TypeField(nil), actual.Fields...)
			sort.Slice(actualOrder, func(i, j int) bool { return actualOrder[i].Name < actualOrder[j].Name })
			for _, field := range actualOrder {
				if _, exists := patternFields[field.Name]; !exists {
					return path + ".field." + field.Name + ".unexpected"
				}
			}
		}
	case TypeFunction:
		if len(pattern.Parameters) != len(actual.Parameters) {
			return path + ".callback.parameters"
		}
		if (pattern.Return == nil) != (actual.Return == nil) {
			return path + ".callback.return"
		}
		for index := range pattern.Parameters {
			parameterPath := path + ".callback." + pattern.Parameters[index].Name
			if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional {
				return parameterPath + ".optional"
			}
			left := effectiveFunctionParameterType(pattern.Parameters[index])
			right := effectiveFunctionParameterType(actual.Parameters[index])
			if mismatch := genericCallbackShapeMismatchPath(left, right, parameterPath); mismatch != "" {
				return mismatch
			}
		}
		if pattern.Return != nil {
			return genericCallbackShapeMismatchPointer(pattern.Return, actual.Return, path+".return")
		}
	}
	return ""
}

func genericCallbackShapeMismatchPointer(pattern, actual *Type, path string) string {
	if pattern == nil || actual == nil {
		return ""
	}
	return genericCallbackShapeMismatchPath(*pattern, *actual, path)
}

func cloneTypeSubstitution(source map[string]Type) map[string]Type {
	result := make(map[string]Type, len(source))
	for name, typ := range source {
		result[name] = cloneTypeGraph(typ)
	}
	return result
}

// freeTypeVariables returns sorted distinct variable names occurring anywhere
// in a possibly shared or recursive type graph.
func freeTypeVariables(root Type) []string {
	seen := make(map[*Type]bool)
	names := make(map[string]struct{})
	stack := []Type{root}
	for len(stack) > 0 {
		last := len(stack) - 1
		current := stack[last]
		stack = stack[:last]
		if current.Kind == TypeVariable && current.Name != "" {
			names[current.Name] = struct{}{}
		}
		for _, pointer := range []*Type{current.Item, current.Row, current.Return} {
			if pointer != nil && !seen[pointer] {
				seen[pointer] = true
				stack = append(stack, *pointer)
			}
		}
		for index := range current.Fields {
			stack = append(stack, current.Fields[index].Type)
		}
		for index := range current.Parameters {
			stack = append(stack, current.Parameters[index].Type)
		}
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	sort.Strings(result)
	return result
}
