package semantic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// GenericConstraintEvidence is one side of a failed generic constraint,
// including its original source and the variable route used during propagation.
type GenericRelationOrigin struct {
	ID       string
	Location SourceSpan
}

type GenericConstraintPropagationStep struct {
	From string
	To   string
	// RelationSub and RelationSuper identify the original Sub <: Super
	// relation independently of the evidence travel direction.
	RelationSub   string
	RelationSuper string
	// RelationID is stable for the lifetime of the logical Sub <: Super edge.
	RelationID string
	// RelationLocation is the primary declaration location retained for compatibility.
	RelationLocation *SourceSpan
	// RelationLocations contains every distinct declaration span for this logical edge.
	RelationLocations []SourceSpan
	RelationOrigins   []GenericRelationOrigin
	// BoundKind is "lower" or "upper", describing the direction in which
	// this evidence travelled across the subtype relation.
	BoundKind string
}

type GenericConstraintEvidence struct {
	Type Type
	// SourcePath and PropagationPath retain the stable human-readable forms.
	// The structured slices let tooling inspect origins without reparsing text.
	SourcePath       string
	SourceSegments   []string
	PropagationPath  string
	PropagationSteps []string
	PropagationEdges []GenericConstraintPropagationStep
	BoundKind        string
	Location         *SourceSpan
}

// genericConstraintEvidence builds a detached evidence record with both
// compatibility strings and structured provenance components.
type genericConstraintRelationKey struct {
	sub   string
	super string
}

// genericConstraintRelationIndexForPaths avoids building a relation map when
// diagnostic evidence has no propagation hops. Most direct-bound conflicts
// have a one-node route and need no relation metadata lookup.
func genericConstraintRelationIndexForPaths(relations []GenericTypeRelation, paths ...string) map[genericConstraintRelationKey]*GenericTypeRelation {
	for _, path := range paths {
		if strings.Contains(path, " -> ") {
			return indexGenericConstraintRelations(relations)
		}
	}
	return nil
}

func indexGenericConstraintRelations(relations []GenericTypeRelation) map[genericConstraintRelationKey]*GenericTypeRelation {
	// Keep pointers into the immutable relation slice instead of copying each
	// relation value and its provenance slice headers into the map. The slice
	// remains alive through the diagnostic materialization using this index.
	index := make(map[genericConstraintRelationKey]*GenericTypeRelation, len(relations))
	for relationIndex := range relations {
		relation := &relations[relationIndex]
		index[genericConstraintRelationKey{sub: relation.Sub, super: relation.Super}] = relation
	}
	return index
}

func genericConstraintEvidence(typ Type, sourcePath, propagationPath, boundKind string, relations ...GenericTypeRelation) GenericConstraintEvidence {
	return genericConstraintEvidenceWithIndex(typ, sourcePath, propagationPath, boundKind, genericConstraintRelationIndexForPaths(relations, propagationPath))
}

func genericConstraintEvidenceWithIndex(typ Type, sourcePath, propagationPath, boundKind string, relationIndex map[genericConstraintRelationKey]*GenericTypeRelation) GenericConstraintEvidence {
	steps := splitGenericProvenance(propagationPath, " -> ")
	edges := make([]GenericConstraintPropagationStep, 0, len(steps))
	for index := 1; index < len(steps); index++ {
		step := GenericConstraintPropagationStep{
			From: steps[index-1], To: steps[index], BoundKind: boundKind,
		}
		if boundKind == "upper" {
			step.RelationSub, step.RelationSuper = step.To, step.From
		} else {
			step.RelationSub, step.RelationSuper = step.From, step.To
		}
		if relation, ok := relationIndex[genericConstraintRelationKey{sub: step.RelationSub, super: step.RelationSuper}]; ok {
			step.RelationID = relation.ID
			step.RelationLocation = cloneSourceSpan(relation.Location)
			step.RelationLocations = cloneSourceSpans(relation.Locations)
			step.RelationOrigins = canonicalGenericRelationOrigins(*relation)
		}
		edges = append(edges, step)
	}
	return GenericConstraintEvidence{
		Type:             cloneType(typ),
		SourcePath:       sourcePath,
		SourceSegments:   splitGenericProvenance(sourcePath, "; "),
		PropagationPath:  propagationPath,
		PropagationSteps: steps,
		PropagationEdges: edges,
		BoundKind:        boundKind,
	}
}

// splitGenericProvenance parses only the canonical separators emitted by the
// constraint collector. Empty and unspecified provenance has no components.
func splitGenericProvenance(value, separator string) []string {
	if value == "" || value == "unspecified" {
		return nil
	}
	parts := strings.Split(value, separator)
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" && part != "unspecified" {
			result = append(result, part)
		}
	}
	return result
}

// genericConstraintProvenanceMismatchPath derives a structural mismatch path
// from bound provenance when the conflicting types expose no structural path
// themselves (for example two incompatible primitive lower bounds). It keeps
// only canonical structural segments shared by both provenance chains.
func genericConstraintProvenanceMismatchPath(firstSource, secondSource string) string {
	firstPaths := splitGenericProvenance(firstSource, "; ")
	secondPaths := splitGenericProvenance(secondSource, "; ")
	if len(firstPaths) == 0 || len(secondPaths) == 0 {
		return ""
	}
	bestPath := ""
	bestSegments := 0
	for _, first := range firstPaths {
		firstParts := strings.Split(first, ".")
		for _, second := range secondPaths {
			secondParts := strings.Split(second, ".")
			shared := 0
			for shared < len(firstParts) && shared < len(secondParts) {
				if firstParts[len(firstParts)-1-shared] != secondParts[len(secondParts)-1-shared] {
					break
				}
				shared++
			}
			if shared == 0 {
				continue
			}
			segments := firstParts[len(firstParts)-shared:]
			// Re-attach a field marker that fell just outside the shared suffix.
			firstStart := len(firstParts) - shared
			secondStart := len(secondParts) - shared
			if firstStart > 0 && secondStart > 0 && firstParts[firstStart-1] == "field" && secondParts[secondStart-1] == "field" {
				segments = append([]string{"field"}, segments...)
			}
			structural := genericConstraintStructuralSegments(segments)
			if len(structural) == 0 {
				continue
			}
			candidate := strings.Join(structural, ".")
			if len(structural) > bestSegments || (len(structural) == bestSegments && len(candidate) > len(bestPath)) {
				bestPath = candidate
				bestSegments = len(structural)
			}
		}
	}
	return bestPath
}

// genericConstraintStructuralSegments strips base provenance prefixes and
// field markers, returning the canonical nested mismatch path segments.
func genericConstraintStructuralSegments(parts []string) []string {
	result := make([]string, 0, len(parts))
	for index := 0; index < len(parts); index++ {
		switch parts[index] {
		case "field":
			if index+1 < len(parts) {
				index++
				result = append(result, parts[index])
			}
		case "row", "item", "return":
			result = append(result, parts[index])
		case "callback":
			if index+1 < len(parts) {
				index++
				result = append(result, "callback", parts[index])
			}
		}
	}
	return result
}

// cloneGenericDiagnostics returns fully detached structured generic diagnostics.
func cloneGenericDiagnostics(items []GenericDiagnostic) []GenericDiagnostic {
	if len(items) == 0 {
		return nil
	}
	result := make([]GenericDiagnostic, len(items))
	for index, item := range items {
		result[index] = item
		result[index].Location = cloneSourceSpan(item.Location)
		result[index].Related = cloneRelatedInformation(item.Related)
		result[index].Evidence = cloneGenericConstraintEvidence(item.Evidence)
	}
	return result
}

func cloneGenericConstraintEvidence(items []GenericConstraintEvidence) []GenericConstraintEvidence {
	if len(items) == 0 {
		return nil
	}
	result := make([]GenericConstraintEvidence, len(items))
	for index, item := range items {
		result[index] = item
		result[index].Type = cloneType(item.Type)
		result[index].SourceSegments = append([]string(nil), item.SourceSegments...)
		result[index].PropagationSteps = append([]string(nil), item.PropagationSteps...)
		result[index].PropagationEdges = append([]GenericConstraintPropagationStep(nil), item.PropagationEdges...)
		for edgeIndex := range result[index].PropagationEdges {
			edge := item.PropagationEdges[edgeIndex]
			result[index].PropagationEdges[edgeIndex].RelationLocation = cloneSourceSpan(edge.RelationLocation)
			result[index].PropagationEdges[edgeIndex].RelationLocations = cloneSourceSpans(edge.RelationLocations)
			result[index].PropagationEdges[edgeIndex].RelationOrigins = cloneGenericRelationOrigins(edge.RelationOrigins)
		}
		result[index].Location = cloneSourceSpan(item.Location)
	}
	return result
}

// GenericConstraintError describes a failed pair of generic type constraints.
// Paths identify the structural positions that contributed the two types.
type GenericConstraintError struct {
	Code       GenericDiagnosticCode
	Location   *SourceSpan
	Related    []GenericRelatedInformation
	Evidence   []GenericConstraintEvidence
	Variable   string
	First      Type
	Second     Type
	FirstPath  string
	SecondPath string
	Constraint string
	// MismatchPath identifies the nested structural position where two
	// concrete lower-bound evidence types disagree.
	MismatchPath string
	// FirstPropagation and SecondPropagation describe the variable-to-variable
	// route taken by the corresponding bounds during Solve.
	FirstPropagation  string
	SecondPropagation string
}

// Diagnostic returns the common diagnostic representation. Evidence types
// are cloned so the returned value does not alias solver-owned type graphs.
func (e *GenericConstraintError) Diagnostic() GenericDiagnostic {
	if e == nil {
		return GenericDiagnostic{}
	}
	evidence := cloneGenericConstraintEvidence(e.Evidence)
	return GenericDiagnostic{
		Code: e.Code, Path: e.MismatchPath, Message: e.Error(),
		Location: cloneSourceSpan(e.Location),
		Related:  cloneRelatedInformation(e.Related), Evidence: evidence,
	}
}

func (e *GenericConstraintError) Error() string {
	if e == nil {
		return "generic constraint conflict"
	}
	first := fmt.Sprintf("%s (%s)", e.First.String(), e.FirstPath)
	second := fmt.Sprintf("%s (%s)", e.Second.String(), e.SecondPath)
	if e.FirstPropagation != "" {
		first += " via " + e.FirstPropagation
	}
	if e.SecondPropagation != "" {
		second += " via " + e.SecondPropagation
	}
	message := fmt.Sprintf("generic %s %s: %s conflicts with %s",
		e.Variable, e.Constraint, first, second)
	if e.MismatchPath != "" {
		message += " at " + e.MismatchPath
	}
	return message
}

// GenericConstraintSet accumulates lower/upper type bounds and subtype
// relations for generic variables. It is independent of AST traversal so
// inference sites can collect evidence first and solve it atomically later.
type GenericConstraintSet struct {
	variables map[string]genericVariableBounds
	relations []GenericTypeRelation
	// relationIndex provides constant-time lookup for logical endpoint pairs.
	// It is rebuilt lazily for zero-value or legacy constraint sets.
	relationIndex map[genericConstraintRelationKey]int
	lowerSources  map[string]map[string]string
	upperSources  map[string]map[string]string

	// Relation graph cache is versioned independently from bound evidence.
	// GenericConstraintSet is not safe for concurrent mutation; callers that
	// share it across goroutines must synchronize access.
	relationVersion       uint64
	componentGraphVersion uint64
	componentGraphCached  bool
	componentGraphCache   GenericConstraintComponentGraph
	// componentGraphAdjacency mirrors the cached condensation edges for
	// allocation-free reachability checks during incremental insertions.
	componentGraphAdjacency [][]int
	// componentGraphPosition maps each cached component index to its topological
	// position, allowing constant-time forward-edge checks during incremental
	// relation insertion.
	componentGraphPosition []int
	// componentGraphComponentOf maps every relation variable to its cached SCC.
	// It is reused by incremental edge insertion/removal to avoid rescanning
	// all component members on each mutation.
	componentGraphComponentOf map[string]int
	// componentGraphEdgeSet provides constant-time condensation-edge membership.
	componentGraphEdgeSet map[[2]int]struct{}
	// componentGraphEdgeRefCount counts variable-level relations represented by
	// each condensation edge, allowing parallel-edge removal without rescanning
	// the complete relation list.
	componentGraphEdgeRefCount map[[2]int]int
}

type genericVariableBounds struct {
	lower []Type
	upper []Type
}

// GenericTypeRelation states that the subtype variable must be assignable to
// the supertype variable (Sub <: Super).
type GenericTypeRelation struct {
	Sub   string
	Super string
	// ID is deterministic for the logical directed relation, independent of
	// evidence travel direction and optional source metadata.
	ID       string
	Location *SourceSpan
	// Locations preserves every distinct source declaration of this edge.
	// Location remains the primary span for source compatibility.
	Locations []SourceSpan
	Origins   []GenericRelationOrigin
}

func cloneSourceSpans(spans []SourceSpan) []SourceSpan {
	if len(spans) == 0 {
		return nil
	}
	return append([]SourceSpan(nil), spans...)
}

func appendGenericSourceSpanUnique(spans []SourceSpan, location SourceSpan) []SourceSpan {
	for _, existing := range spans {
		if existing == location {
			return spans
		}
	}
	return append(spans, location)
}

func sortGenericSourceSpans(spans []SourceSpan) {
	sort.Slice(spans, func(i, j int) bool {
		left, right := spans[i], spans[j]
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Start != right.Start {
			return left.Start < right.Start
		}
		if left.End != right.End {
			return left.End < right.End
		}
		if left.StartLine != right.StartLine {
			return left.StartLine < right.StartLine
		}
		if left.StartColumn != right.StartColumn {
			return left.StartColumn < right.StartColumn
		}
		if left.EndLine != right.EndLine {
			return left.EndLine < right.EndLine
		}
		return left.EndColumn < right.EndColumn
	})
}

func genericRelationOriginID(relationID string, location SourceSpan) string {
	value := fmt.Sprintf("%s\x00%s\x00%d:%d:%d:%d:%d:%d", relationID, location.File, location.Start, location.End, location.StartLine, location.StartColumn, location.EndLine, location.EndColumn)
	digest := sha256.Sum256([]byte(value))
	return "gorig:" + hex.EncodeToString(digest[:])
}

func cloneGenericRelationOrigins(origins []GenericRelationOrigin) []GenericRelationOrigin {
	if len(origins) == 0 {
		return nil
	}
	return append([]GenericRelationOrigin(nil), origins...)
}

func appendGenericRelationOriginUnique(origins []GenericRelationOrigin, origin GenericRelationOrigin) []GenericRelationOrigin {
	for _, existing := range origins {
		if existing.ID == origin.ID {
			return origins
		}
	}
	return append(origins, origin)
}

func canonicalGenericRelationOrigins(relation GenericTypeRelation) []GenericRelationOrigin {
	if explicit := cloneGenericRelationOrigins(relation.Origins); len(explicit) > 0 {
		sort.Slice(explicit, func(i, j int) bool { return explicit[i].ID < explicit[j].ID })
		return explicit
	}
	var origins []GenericRelationOrigin
	for _, location := range canonicalGenericRelationLocations(relation) {
		origins = appendGenericRelationOriginUnique(origins, GenericRelationOrigin{ID: genericRelationOriginID(relation.ID, location), Location: location})
	}
	sort.Slice(origins, func(i, j int) bool { return origins[i].ID < origins[j].ID })
	return origins
}

func canonicalGenericRelationLocations(relation GenericTypeRelation) []SourceSpan {
	locations := cloneSourceSpans(relation.Locations)
	if relation.Location != nil {
		locations = appendGenericSourceSpanUnique(locations, *relation.Location)
	}
	sortGenericSourceSpans(locations)
	return locations
}

// NewGenericConstraintSet creates an empty constraint system.
func NewGenericConstraintSet() *GenericConstraintSet {
	return &GenericConstraintSet{variables: make(map[string]genericVariableBounds), relationIndex: make(map[genericConstraintRelationKey]int), lowerSources: make(map[string]map[string]string), upperSources: make(map[string]map[string]string)}
}

// AddLowerBound records evidence L <: T for the named generic variable T.
func (s *GenericConstraintSet) AddLowerBound(name string, lower Type) error {
	return s.AddLowerBoundAt(name, lower, "")
}

// AddLowerBoundAt records the structural origin of a lower-bound constraint.
func (s *GenericConstraintSet) AddLowerBoundAt(name string, lower Type, path string) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	lower = normalizeGenericConstraintType(lower)
	if err := validateGenericConstraintName(name); err != nil {
		return err
	}
	if err := ValidateAcyclicType(lower); err != nil {
		return fmt.Errorf("invalid lower bound for %s: %w", name, err)
	}
	if lower.Kind == TypeUnknown {
		return nil
	}
	if lower.Kind == TypeVariable {
		return fmt.Errorf("lower bound for %q must be concrete, got type variable %q", name, lower.Name)
	}
	if s.variables == nil {
		s.variables = make(map[string]genericVariableBounds)
	}
	bounds := s.variables[name]
	previousKey := genericBoundKey(bounds.lower, lower)
	bounds.lower = appendUniqueGenericTypes(bounds.lower, lower)
	s.variables[name] = bounds
	key := genericBoundKey(s.variables[name].lower, lower)
	if previousKey != key && s.lowerSources[name] != nil {
		s.lowerSources[name][key] = combineGenericBoundSources(s.lowerSources[name][key], s.lowerSources[name][previousKey])
		delete(s.lowerSources[name], previousKey)
	}
	if path != "" {
		if s.lowerSources == nil {
			s.lowerSources = make(map[string]map[string]string)
		}
		if s.lowerSources[name] == nil {
			s.lowerSources[name] = make(map[string]string)
		}
		s.lowerSources[name][key] = combineGenericBoundSources(s.lowerSources[name][key], path)
	}
	return nil
}

// AddUpperBound records evidence T <: U for the named generic variable T.
func (s *GenericConstraintSet) AddUpperBound(name string, upper Type) error {
	return s.AddUpperBoundAt(name, upper, "")
}

// AddUpperBoundAt records the structural origin of an upper-bound constraint.
func (s *GenericConstraintSet) AddUpperBoundAt(name string, upper Type, path string) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	upper = normalizeGenericConstraintType(upper)
	if err := validateGenericConstraintName(name); err != nil {
		return err
	}
	if err := ValidateAcyclicType(upper); err != nil {
		return fmt.Errorf("invalid upper bound for %s: %w", name, err)
	}
	if upper.Kind == TypeUnknown {
		return nil
	}
	if upper.Kind == TypeVariable {
		return fmt.Errorf("upper bound for %q must be concrete, got type variable %q", name, upper.Name)
	}
	if s.variables == nil {
		s.variables = make(map[string]genericVariableBounds)
	}
	bounds := s.variables[name]
	previousKey := genericBoundKey(bounds.upper, upper)
	bounds.upper = appendUniqueGenericTypes(bounds.upper, upper)
	s.variables[name] = bounds
	key := genericBoundKey(s.variables[name].upper, upper)
	if previousKey != key && s.upperSources[name] != nil {
		s.upperSources[name][key] = combineGenericBoundSources(s.upperSources[name][key], s.upperSources[name][previousKey])
		delete(s.upperSources[name], previousKey)
	}
	if path != "" {
		if s.upperSources == nil {
			s.upperSources = make(map[string]map[string]string)
		}
		if s.upperSources[name] == nil {
			s.upperSources[name] = make(map[string]string)
		}
		s.upperSources[name][key] = combineGenericBoundSources(s.upperSources[name][key], path)
	}
	return nil
}

// AddSubtypeRelation records Sub <: Super. Bounds flow from Sub to Super;
// upper bounds flow in the reverse direction.
func (s *GenericConstraintSet) AddSubtypeRelation(sub, super string) error {
	return s.AddSubtypeRelationAt(sub, super, nil)
}

// AddSubtypeRelationAt records Sub <: Super and its optional declaration span.
// Repeated endpoint pairs retain one logical edge; a later located declaration
// enriches an earlier unlocated edge without changing its stable identity.
func (s *GenericConstraintSet) AddSubtypeRelationAt(sub, super string, location *SourceSpan) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	if err := validateGenericConstraintName(sub); err != nil {
		return err
	}
	if err := validateGenericConstraintName(super); err != nil {
		return err
	}
	if sub == super {
		return nil
	}
	id := genericConstraintRelationID(sub, super)
	if s.relationIndex == nil {
		s.relationIndex = make(map[genericConstraintRelationKey]int, len(s.relations))
		for index, relation := range s.relations {
			s.relationIndex[genericConstraintRelationKey{sub: relation.Sub, super: relation.Super}] = index
		}
	}
	if index, exists := s.relationIndex[genericConstraintRelationKey{sub: sub, super: super}]; exists {
		relation := &s.relations[index]
		if location != nil {
			before := len(relation.Locations)
			relation.Locations = appendGenericSourceSpanUnique(relation.Locations, *location)
			relation.Origins = appendGenericRelationOriginUnique(relation.Origins, GenericRelationOrigin{ID: genericRelationOriginID(relation.ID, *location), Location: *location})
			if relation.Location == nil {
				relation.Location = cloneSourceSpan(location)
			}
			if len(relation.Locations) != before {
				sortGenericSourceSpans(relation.Locations)
				s.relationVersion++
				s.advanceCachedComponentGraphVersion()
			}
		}
		return nil
	}
	locations := []SourceSpan(nil)
	if location != nil {
		locations = []SourceSpan{*cloneSourceSpan(location)}
	}
	s.relations = append(s.relations, GenericTypeRelation{
		Sub: sub, Super: super, ID: id, Location: cloneSourceSpan(location), Locations: locations,
		Origins: func() []GenericRelationOrigin {
			if location == nil {
				return nil
			}
			return []GenericRelationOrigin{{ID: genericRelationOriginID(id, *location), Location: *location}}
		}(),
	})
	s.relationIndex[genericConstraintRelationKey{sub: sub, super: super}] = len(s.relations) - 1
	s.relationVersion++
	s.updateCachedComponentGraphForAddedRelation(sub, super)
	return nil
}

// GenericSubtypeRelationKey identifies one logical directed subtype edge.
type GenericSubtypeRelationKey struct {
	Sub   string
	Super string
}

// advanceCachedComponentGraphVersion preserves a warm topology cache across
// provenance-only mutations. The graph contains no source locations.
func (s *GenericConstraintSet) advanceCachedComponentGraphVersion() {
	if s == nil || !s.componentGraphCached || s.componentGraphVersion+1 != s.relationVersion {
		return
	}
	s.componentGraphVersion = s.relationVersion
}

// updateCachedComponentGraphForRemovedRelation removes a condensation edge
// only when no remaining variable-level relation represents it. Removing an
// edge internal to an SCC may split that SCC, so it always falls back to a
// complete SCC rebuild.
func (s *GenericConstraintSet) updateCachedComponentGraphForRemovedRelation(sub, super string) {
	if s == nil || !s.componentGraphCached || s.componentGraphVersion+1 != s.relationVersion {
		return
	}
	componentOf := s.componentGraphComponentOf
	if len(componentOf) == 0 {
		componentOf = genericComponentIndexByName(s.componentGraphCache.Components)
		s.componentGraphComponentOf = componentOf
	}
	from, fromOK := componentOf[sub]
	to, toOK := componentOf[super]
	if !fromOK || !toOK {
		s.invalidateComponentGraphCache()
		return
	}
	if from == to {
		// Removing an edge inside an SCC may split that component.
		s.invalidateComponentGraphCache()
		return
	}
	edge := [2]int{from, to}
	if s.componentGraphEdgeRefCount[edge] > 1 {
		s.componentGraphEdgeRefCount[edge]--
		s.componentGraphVersion = s.relationVersion
		return
	}
	delete(s.componentGraphEdgeRefCount, edge)
	delete(s.componentGraphEdgeSet, edge)

	if !s.relationTouchesVariable(sub) || !s.relationTouchesVariable(super) {
		// A vertex that no longer participates in any relation disappears from
		// the graph, which changes the component set.
		s.invalidateComponentGraphCache()
		return
	}

	graph := &s.componentGraphCache
	filtered := graph.Edges[:0]
	for _, existing := range graph.Edges {
		if existing != edge {
			filtered = append(filtered, existing)
		}
	}
	graph.Edges = filtered
	s.componentGraphAdjacency = genericComponentAdjacency(len(graph.Components), graph.Edges)

	// Removing a DAG edge cannot create a cycle, but the canonical min-index
	// order of the remaining graph may differ, so refresh it to keep the
	// incremental cache identical to a full rebuild.
	graph.TopologicalOrder = genericComponentTopologicalOrder(len(graph.Components), graph.Edges)
	s.componentGraphPosition = genericComponentTopologicalPositions(graph.TopologicalOrder, len(graph.Components))
	s.componentGraphVersion = s.relationVersion
}

// RemoveSubtypeRelation removes the complete logical Sub <: Super edge,
// including every declaration origin. It returns false when the edge is absent.
func (s *GenericConstraintSet) RemoveSubtypeRelation(sub, super string) bool {
	if s == nil {
		return false
	}
	key := genericConstraintRelationKey{sub: sub, super: super}
	if s.relationIndex == nil {
		s.relationIndex = make(map[genericConstraintRelationKey]int, len(s.relations))
		for index, relation := range s.relations {
			s.relationIndex[genericConstraintRelationKey{sub: relation.Sub, super: relation.Super}] = index
		}
	}
	index, exists := s.relationIndex[key]
	if !exists || index < 0 || index >= len(s.relations) {
		return false
	}
	relation := s.relations[index]
	if relation.Sub != sub || relation.Super != super {
		// Defend against a stale index rather than deleting an unrelated edge.
		s.relationIndex = nil
		return false
	}
	s.relations = append(s.relations[:index], s.relations[index+1:]...)
	delete(s.relationIndex, key)
	for shifted := index; shifted < len(s.relations); shifted++ {
		current := s.relations[shifted]
		s.relationIndex[genericConstraintRelationKey{sub: current.Sub, super: current.Super}] = shifted
	}
	s.relationVersion++
	s.updateCachedComponentGraphForRemovedRelation(relation.Sub, relation.Super)
	return true
}

// ReplaceSubtypeRelationOrigins atomically replaces all source declarations
// attached to an existing logical relation. An empty locations slice clears
// provenance but deliberately keeps the semantic edge.
func (s *GenericConstraintSet) ReplaceSubtypeRelationOrigins(sub, super string, locations []SourceSpan) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	if err := validateGenericConstraintName(sub); err != nil {
		return err
	}
	if err := validateGenericConstraintName(super); err != nil {
		return err
	}
	if sub == super {
		return nil
	}
	staged := s.Clone()
	found, changed := false, false
	requested := make([]SourceSpan, 0, len(locations))
	for _, location := range locations {
		requested = appendGenericSourceSpanUnique(requested, location)
	}
	sortGenericSourceSpans(requested)
	for index := range staged.relations {
		relation := &staged.relations[index]
		if relation.Sub != sub || relation.Super != super {
			continue
		}
		found = true
		current := canonicalGenericRelationLocations(*relation)
		if len(current) == len(requested) {
			equal := true
			for i := range current {
				if current[i] != requested[i] {
					equal = false
					break
				}
			}
			if equal {
				// The canonical provenance set is unchanged. Preserve the graph
				// version and any cached component graph.
				return nil
			}
		}
		changed = true
		relation.Location = nil
		relation.Locations = cloneSourceSpans(requested)
		relation.Origins = nil
		if len(relation.Locations) > 0 {
			primary := relation.Locations[0]
			relation.Location = &primary
			for _, location := range relation.Locations {
				relation.Origins = appendGenericRelationOriginUnique(relation.Origins, GenericRelationOrigin{
					ID: genericRelationOriginID(relation.ID, location), Location: location,
				})
			}
		}
		break
	}
	if !found {
		return fmt.Errorf("generic subtype relation %q <: %q does not exist", sub, super)
	}
	if changed {
		staged.relationVersion++
		staged.advanceCachedComponentGraphVersion()
	}
	*s = *staged
	return nil
}

// UpdateSubtypeRelations applies logical edge removals and additions as one
// transaction. If any addition is invalid, the receiver remains unchanged.
// Removals are applied first, so an edge may be removed and re-added with new
// provenance in the same update.
func (s *GenericConstraintSet) UpdateSubtypeRelations(remove []GenericSubtypeRelationKey, add []GenericTypeRelation) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	staged := s.Clone()
	for _, key := range remove {
		if err := validateGenericConstraintName(key.Sub); err != nil {
			return err
		}
		if err := validateGenericConstraintName(key.Super); err != nil {
			return err
		}
		staged.RemoveSubtypeRelation(key.Sub, key.Super)
	}
	for _, relation := range add {
		if err := staged.AddSubtypeRelation(relation.Sub, relation.Super); err != nil {
			return err
		}
		for _, location := range canonicalGenericRelationLocations(relation) {
			if err := staged.AddSubtypeRelationAt(relation.Sub, relation.Super, &location); err != nil {
				return err
			}
		}
	}
	// Like Merge, this transaction works on an isolated clone whose graph
	// cache is intentionally cold. A remove/re-add that reconstructs the
	// same logical edges and provenance is a semantic no-op: retain the
	// receiver's version and warm cache instead of committing the clone.
	if staged.Fingerprint() == s.Fingerprint() {
		return nil
	}
	*s = *staged
	return nil
}

// RemoveSubtypeRelationOrigin removes one declaration source while preserving
// the logical edge and its other declarations. It returns false when the edge
// or origin ID does not exist.
func (s *GenericConstraintSet) RemoveSubtypeRelationOrigin(originID string) bool {
	if s == nil || originID == "" {
		return false
	}
	for index := range s.relations {
		relation := &s.relations[index]
		origins := canonicalGenericRelationOrigins(*relation)
		for _, origin := range origins {
			if origin.ID != originID {
				continue
			}
			locations := make([]SourceSpan, 0, len(relation.Locations))
			for _, location := range canonicalGenericRelationLocations(*relation) {
				if genericRelationOriginID(relation.ID, location) != originID {
					locations = append(locations, location)
				}
			}
			relation.Locations = locations
			relation.Origins = nil
			for _, location := range locations {
				relation.Origins = appendGenericRelationOriginUnique(relation.Origins, GenericRelationOrigin{ID: genericRelationOriginID(relation.ID, location), Location: location})
			}
			if len(locations) == 0 {
				relation.Location = nil
			} else {
				primary := locations[0]
				relation.Location = &primary
			}
			s.relationVersion++
			s.advanceCachedComponentGraphVersion()
			return true
		}
	}
	return false
}

func genericConstraintRelationID(sub, super string) string {
	digest := sha256.Sum256([]byte(sub + "\x00" + super))
	return "grel:" + hex.EncodeToString(digest[:])
}

// Merge adds every constraint from other to the receiver atomically.
//
// Bounds, subtype relations, and provenance are copied into the receiver. If
// validation fails, the receiver is left unchanged. A nil source is a no-op;
// a nil receiver is an error.
func (s *GenericConstraintSet) Merge(other *GenericConstraintSet) error {
	if s == nil {
		return fmt.Errorf("nil generic constraint set")
	}
	if other == nil {
		return nil
	}
	staged := s.Clone()
	names := make([]string, 0, len(other.variables))
	for name := range other.variables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		current := other.variables[name]
		for _, bound := range current.lower {
			if err := staged.AddLowerBound(name, bound); err != nil {
				return err
			}
			if source := other.lowerSources[name][bound.String()]; source != "" && source != "unspecified" {
				if err := staged.AddLowerBoundAt(name, bound, source); err != nil {
					return err
				}
			}
		}
		for _, bound := range current.upper {
			if err := staged.AddUpperBound(name, bound); err != nil {
				return err
			}
			if source := other.upperSources[name][bound.String()]; source != "" && source != "unspecified" {
				if err := staged.AddUpperBoundAt(name, bound, source); err != nil {
					return err
				}
			}
		}
	}
	for _, relation := range other.relations {
		if err := staged.AddSubtypeRelationAt(relation.Sub, relation.Super, relation.Location); err != nil {
			return err
		}
		for _, location := range relation.Locations {
			if err := staged.AddSubtypeRelationAt(relation.Sub, relation.Super, &location); err != nil {
				return err
			}
		}
	}
	// Clone intentionally starts with an empty component-graph cache. Avoid
	// replacing the receiver when the merge contributes no semantic or
	// provenance change, otherwise an idempotent merge would discard a warm
	// cache despite leaving the fingerprint and relation version unchanged.
	if staged.Fingerprint() == s.Fingerprint() {
		return nil
	}
	*s = *staged
	return nil
}

// Fingerprint returns a deterministic SHA-256 identity for the complete
// constraint state, including diagnostic provenance. It is suitable for
// memoization keys: any bound, relation, or source-path change changes the
// fingerprint. The receiver is never mutated; a nil receiver fingerprints as
// an empty constraint set.
func (s *GenericConstraintSet) Fingerprint() string {
	hash := sha256.New()
	write := func(value string) { writeFingerprintString(hash, value) }
	if s == nil {
		// Nil and empty constraint sets represent the same state.
		s = &GenericConstraintSet{}
	}
	names := make([]string, 0, len(s.variables))
	for name := range s.variables {
		names = append(names, name)
	}
	sort.Strings(names)
	write("variables")
	writeFingerprintUint(hash, uint64(len(names)))
	for _, name := range names {
		write(name)
		bounds := s.variables[name]
		lower := canonicalGenericFingerprintBounds(bounds.lower, s.lowerSources[name])
		upper := canonicalGenericFingerprintBounds(bounds.upper, s.upperSources[name])
		write("lower")
		writeFingerprintUint(hash, uint64(len(lower)))
		for _, bound := range lower {
			_, _ = hash.Write(bound.encoding)
			write(bound.source)
		}
		write("upper")
		writeFingerprintUint(hash, uint64(len(upper)))
		for _, bound := range upper {
			_, _ = hash.Write(bound.encoding)
			write(bound.source)
		}
	}
	relations := s.relations
	if !genericConstraintRelationsSorted(relations) {
		relations = append([]GenericTypeRelation(nil), relations...)
		sort.Slice(relations, func(i, j int) bool {
			if relations[i].Sub != relations[j].Sub {
				return relations[i].Sub < relations[j].Sub
			}
			return relations[i].Super < relations[j].Super
		})
	}
	write("relations")
	writeFingerprintUint(hash, uint64(len(relations)))
	for _, relation := range relations {
		write(relation.Sub)
		write(relation.Super)
		write(relation.ID)
		origins := canonicalGenericRelationOrigins(relation)
		writeFingerprintUint(hash, uint64(len(origins)))
		for _, origin := range origins {
			write(origin.ID)
		}
		locations := canonicalGenericRelationLocations(relation)
		writeFingerprintUint(hash, uint64(len(locations)))
		for _, location := range locations {
			write(location.File)
			write(fmt.Sprintf("%d:%d:%d:%d:%d:%d", location.Start, location.End, location.StartLine, location.StartColumn, location.EndLine, location.EndColumn))
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func genericConstraintRelationsSorted(relations []GenericTypeRelation) bool {
	for index := 1; index < len(relations); index++ {
		previous, current := relations[index-1], relations[index]
		if previous.Sub > current.Sub || (previous.Sub == current.Sub && previous.Super > current.Super) {
			return false
		}
	}
	return true
}

type fingerprintedGenericBound struct {
	encoding []byte
	source   string
}

// canonicalGenericFingerprintBounds treats bounds as a set under structural
// type identity. Multiple diagnostic spellings of the same type are folded
// into one entry while their provenance paths are retained deterministically.
func canonicalGenericFingerprintBounds(bounds []Type, sources map[string]string) []fingerprintedGenericBound {
	if len(bounds) == 0 {
		return nil
	}
	// Use fixed-size digests as map keys instead of converting every encoded
	// type into a second, equally large string allocation. Keep full encodings
	// in collision buckets so structural identity never depends on hash
	// collision resistance.
	byDigest := make(map[[sha256.Size]byte][]int, len(bounds))
	result := make([]fingerprintedGenericBound, 0, len(bounds))
	for _, bound := range bounds {
		encoding := encodeTypeFingerprint(bound)
		digest := sha256.Sum256(encoding)
		position := -1
		for _, candidate := range byDigest[digest] {
			if bytes.Equal(result[candidate].encoding, encoding) {
				position = candidate
				break
			}
		}
		if position < 0 {
			position = len(result)
			result = append(result, fingerprintedGenericBound{encoding: encoding})
			byDigest[digest] = append(byDigest[digest], position)
		}
		if len(sources) != 0 {
			if source := sources[bound.String()]; source != "" {
				result[position].source = combineGenericBoundSources(result[position].source, source)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return bytes.Compare(result[i].encoding, result[j].encoding) < 0
	})
	return result
}

// GenericInferenceCacheStats is a consistent snapshot of inference-cache
// activity. Coalesced counts callers that joined an existing solve; SolveCalls
// counts leader callbacks, and SolveErrors counts callback errors and panics.
type GenericInferenceCacheStats struct {
	Hits        uint64
	Misses      uint64
	Evictions   uint64
	Coalesced   uint64
	SolveCalls  uint64
	SolveErrors uint64
	Entries     int
	Capacity    int
}

type genericInferenceFlight struct {
	done        chan struct{}
	waiters     int
	invalidated bool
	result      map[string]Type
	err         error
}

// GenericInferenceCache stores successful generic substitutions by constraint fingerprint.
// Its methods are safe for concurrent use; constraint sets should not be mutated
// concurrently with a cache operation. Entries use FIFO eviction.
type GenericInferenceCache struct {
	mu              sync.Mutex
	entries         map[string]map[string]Type
	flights         map[string]*genericInferenceFlight
	order           []string
	orderHead       int
	orderTombstones int
	orderIndex      map[string]int
	capacity        int
	hits            uint64
	misses          uint64
	evictions       uint64
	coalesced       uint64
	solveCalls      uint64
	solveErrors     uint64
}

// NewGenericInferenceCache creates an empty cache. The default capacity is 256;
// an optional positive argument overrides it. Non-positive values use the default.
func NewGenericInferenceCache(maxEntries ...int) *GenericInferenceCache {
	capacity := 256
	if len(maxEntries) > 0 && maxEntries[0] > 0 {
		capacity = maxEntries[0]
	}
	return &GenericInferenceCache{entries: make(map[string]map[string]Type), flights: make(map[string]*genericInferenceFlight), orderIndex: make(map[string]int), capacity: capacity}
}

// Get returns a detached cached substitution when the constraint fingerprint exists.
func (c *GenericInferenceCache) Get(constraints *GenericConstraintSet) (map[string]Type, bool) {
	if c == nil {
		return nil, false
	}
	return c.getFingerprint(constraints.Fingerprint())
}

func (c *GenericInferenceCache) getFingerprint(key string) (map[string]Type, bool) {
	c.mu.Lock()
	value, ok := c.entries[key]
	if !ok {
		c.misses++
		c.mu.Unlock()
		return nil, false
	}
	c.hits++
	c.mu.Unlock()
	// Cached substitutions are immutable after publication. Clone outside the
	// mutex so a large type graph does not serialize unrelated cache readers.
	return cloneGenericSubstitution(value), true
}

// Store records a detached substitution and evicts the oldest entry when full.
// It supersedes and invalidates any active solve for the same fingerprint.
func (c *GenericInferenceCache) Store(constraints *GenericConstraintSet, substitution map[string]Type) {
	if c == nil {
		return
	}
	key := constraints.Fingerprint()
	value := cloneGenericSubstitution(substitution)
	c.mu.Lock()
	// An explicit Store supersedes any older computation for this key.
	if flight := c.flights[key]; flight != nil {
		flight.invalidated = true
		delete(c.flights, key)
	}
	c.storeFingerprintLocked(key, value)
	c.mu.Unlock()
}

// Delete removes the entry associated with constraints and invalidates any
// active solve for the same fingerprint. Existing waiters still receive that
// solve's result, but it cannot repopulate the cache.
func (c *GenericInferenceCache) Delete(constraints *GenericConstraintSet) {
	if c == nil {
		return
	}
	key := constraints.Fingerprint()
	c.mu.Lock()
	delete(c.entries, key)
	deleteGenericCacheFIFO(&c.order, &c.orderHead, &c.orderTombstones, c.orderIndex, key)
	if flight := c.flights[key]; flight != nil {
		flight.invalidated = true
		delete(c.flights, key)
	}
	c.mu.Unlock()
}

// Clear removes all entries and invalidates active solves while retaining
// cumulative activity counters. Existing waiters still receive their result.
func (c *GenericInferenceCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]map[string]Type)
	c.order = nil
	c.orderHead = 0
	c.orderTombstones = 0
	c.orderIndex = make(map[string]int)
	for _, flight := range c.flights {
		flight.invalidated = true
	}
	c.flights = make(map[string]*genericInferenceFlight)
	c.mu.Unlock()
}

// Len returns the number of cached inference results.
func (c *GenericInferenceCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Stats returns a consistent snapshot of cache counters and current occupancy.
func (c *GenericInferenceCache) Stats() GenericInferenceCacheStats {
	if c == nil {
		return GenericInferenceCacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return GenericInferenceCacheStats{
		Hits: c.hits, Misses: c.misses, Evictions: c.evictions,
		Coalesced: c.coalesced, SolveCalls: c.solveCalls, SolveErrors: c.solveErrors,
		Entries: len(c.entries), Capacity: c.capacity,
	}
}

func cloneGenericSubstitution(source map[string]Type) map[string]Type {
	if source == nil {
		return nil
	}
	result := make(map[string]Type, len(source))
	for name, typ := range source {
		result[name] = cloneTypeGraph(typ)
	}
	return result
}

// Solve computes a detached substitution map. It propagates relational bounds
// to a fixed point, merges compatible lower evidence, and checks every upper
// bound. Variables with only upper bounds remain unresolved and are omitted.
func (s *GenericConstraintSet) Solve() (map[string]Type, error) {
	result := make(map[string]Type)
	if s == nil {
		return result, nil
	}

	bounds := make(map[string]genericVariableBounds, len(s.variables))
	for name, current := range s.variables {
		lower := cloneTypeSlice(current.lower)
		upper := cloneTypeSlice(current.upper)
		// Constraint evidence is a set: insertion order must not affect the
		// selected merge order or which conflicting pair is reported first.
		sort.Slice(lower, func(i, j int) bool { return genericConstraintTypeLess(lower[i], lower[j]) })
		sort.Slice(upper, func(i, j int) bool { return genericConstraintTypeLess(upper[i], upper[j]) })
		bounds[name] = genericVariableBounds{lower: lower, upper: upper}
	}
	for _, relation := range s.relations {
		if _, ok := bounds[relation.Sub]; !ok {
			bounds[relation.Sub] = genericVariableBounds{}
		}
		if _, ok := bounds[relation.Super]; !ok {
			bounds[relation.Super] = genericVariableBounds{}
		}
	}

	// Keep provenance alongside the detached working bounds. A bound can travel
	// across several subtype edges, so its original structural path must travel
	// with it as well; otherwise conflicts at downstream variables lose context.
	lowerSources := cloneGenericConstraintSources(s.lowerSources)
	upperSources := cloneGenericConstraintSources(s.upperSources)
	lowerIndexes := make(map[string]*genericBoundIndex, len(bounds))
	upperIndexes := make(map[string]*genericBoundIndex, len(bounds))
	for name, current := range bounds {
		lowerIndexes[name] = newGenericBoundIndex(current.lower)
		upperIndexes[name] = newGenericBoundIndex(current.upper)
	}
	lowerRoutes := initialGenericConstraintRoutes(bounds, false, lowerIndexes)
	upperRoutes := initialGenericConstraintRoutes(bounds, true, upperIndexes)
	ensureSource := func(sources map[string]map[string]string, name string) map[string]string {
		if sources[name] == nil {
			sources[name] = make(map[string]string)
		}
		return sources[name]
	}
	// Convert subtype relations into directed propagation arcs. Lower bounds
	// flow Sub -> Super; upper bounds flow Super -> Sub. The SCC condensation
	// graph is acyclic, so each polarity can process components in dependency
	// order and reach a fixed point using only arcs internal to the current SCC.
	type propagationArc struct {
		source string
		target string
		upper  bool
	}
	arcs := make([]propagationArc, 0, len(s.relations)*2)
	for _, relation := range s.relations {
		// Provenance is resolved from the canonical relation set when a
		// diagnostic is materialized. Keeping cloned spans on every solve arc
		// duplicates metadata and allocates without affecting propagation.
		arcs = append(arcs,
			propagationArc{source: relation.Sub, target: relation.Super},
			propagationArc{source: relation.Super, target: relation.Sub, upper: true},
		)
	}
	componentGraph := s.relationComponentGraph()
	componentOf := make(map[string]int, len(bounds))
	for componentIndex, component := range componentGraph.Components {
		for _, name := range component {
			componentOf[name] = componentIndex
		}
	}
	// Component members and graph edges are deterministic. Sort arcs once so
	// incoming cross-component edges and local queues have stable order.
	sort.Slice(arcs, func(i, j int) bool {
		if arcs[i].upper != arcs[j].upper {
			return !arcs[i].upper
		}
		leftSourceComponent, rightSourceComponent := componentOf[arcs[i].source], componentOf[arcs[j].source]
		if leftSourceComponent != rightSourceComponent {
			return leftSourceComponent < rightSourceComponent
		}
		if arcs[i].source != arcs[j].source {
			return arcs[i].source < arcs[j].source
		}
		return arcs[i].target < arcs[j].target
	})
	nodeIndex := make(map[string]int, len(bounds))
	nodeNames := make([]string, 0, len(bounds))
	for _, component := range componentGraph.Components {
		for _, name := range component {
			nodeIndex[name] = len(nodeNames)
			nodeNames = append(nodeNames, name)
		}
	}
	// Store per-node internal outgoing arcs as a compact CSR-style adjacency
	// table. A map of independently growing slices allocates once per node
	// with outgoing edges; offsets plus one flat arc array avoid those objects.
	internalOutgoingOffsets := make([]int, len(nodeNames)+1)
	incomingOffsets := make([]int, len(componentGraph.Components)+1)
	internalOffsets := make([]int, len(componentGraph.Components)+1)
	incomingUpperStart := make([]int, len(componentGraph.Components))
	internalUpperStart := make([]int, len(componentGraph.Components))
	incomingHasUpper := make([]bool, len(componentGraph.Components))
	internalHasUpper := make([]bool, len(componentGraph.Components))
	for _, arc := range arcs {
		sourceComponent, targetComponent := componentOf[arc.source], componentOf[arc.target]
		if sourceComponent == targetComponent {
			internalOutgoingOffsets[nodeIndex[arc.source]+1]++
			internalOffsets[sourceComponent+1]++
		} else {
			incomingOffsets[targetComponent+1]++
		}
	}
	for index := 1; index < len(internalOutgoingOffsets); index++ {
		internalOutgoingOffsets[index] += internalOutgoingOffsets[index-1]
	}
	for index := 1; index < len(internalOffsets); index++ {
		internalOffsets[index] += internalOffsets[index-1]
	}
	for index := 1; index < len(incomingOffsets); index++ {
		incomingOffsets[index] += incomingOffsets[index-1]
	}
	internalOutgoingArcs := make([]int, internalOutgoingOffsets[len(nodeNames)])
	internalArcs := make([]int, internalOffsets[len(componentGraph.Components)])
	incomingCross := make([]int, incomingOffsets[len(componentGraph.Components)])
	internalCursor := append([]int(nil), internalOffsets...)
	incomingCursor := append([]int(nil), incomingOffsets...)
	internalOutgoingCursor := append([]int(nil), internalOutgoingOffsets...)
	for index, arc := range arcs {
		sourceComponent, targetComponent := componentOf[arc.source], componentOf[arc.target]
		if sourceComponent == targetComponent {
			if arc.upper && !internalHasUpper[sourceComponent] {
				internalUpperStart[sourceComponent] = internalCursor[sourceComponent] - internalOffsets[sourceComponent]
				internalHasUpper[sourceComponent] = true
			}
			position := internalCursor[sourceComponent]
			internalArcs[position] = index
			internalCursor[sourceComponent]++
			position = internalOutgoingCursor[nodeIndex[arc.source]]
			internalOutgoingArcs[position] = index
			internalOutgoingCursor[nodeIndex[arc.source]]++
		} else {
			if arc.upper && !incomingHasUpper[targetComponent] {
				incomingUpperStart[targetComponent] = incomingCursor[targetComponent] - incomingOffsets[targetComponent]
				incomingHasUpper[targetComponent] = true
			}
			position := incomingCursor[targetComponent]
			incomingCross[position] = index
			incomingCursor[targetComponent]++
		}
	}
	for componentIndex := range componentGraph.Components {
		if !internalHasUpper[componentIndex] {
			internalUpperStart[componentIndex] = internalOffsets[componentIndex+1] - internalOffsets[componentIndex]
		}
		if !incomingHasUpper[componentIndex] {
			incomingUpperStart[componentIndex] = incomingOffsets[componentIndex+1] - incomingOffsets[componentIndex]
		}
	}
	// Arcs are sorted by polarity before component and endpoint. Record the
	// lower/upper boundary once so each solve pass can visit only its own range.
	for componentIndex := range componentGraph.Components {
		if !internalHasUpper[componentIndex] {
			internalUpperStart[componentIndex] = internalOffsets[componentIndex+1] - internalOffsets[componentIndex]
		}
		if !incomingHasUpper[componentIndex] {
			incomingUpperStart[componentIndex] = incomingOffsets[componentIndex+1] - incomingOffsets[componentIndex]
		}
	}

	// applyArc transfers all evidence and its provenance/route metadata over
	// one directed arc. It reports metadata-only improvements too: those can
	// change the best explanation downstream even when the bound already exists.
	applyArc := func(arcIndex int) bool {
		arc := arcs[arcIndex]
		source := bounds[arc.source]
		target := bounds[arc.target]
		sourceMap, targetMap := lowerSources, lowerSources
		if arc.upper {
			sourceMap, targetMap = upperSources, upperSources
		}
		sourceOrigins := sourceMap[arc.source]
		if sourceOrigins == nil {
			sourceOrigins = map[string]string{}
		}
		targetOrigins := ensureSource(targetMap, arc.target)
		sourceRoutes, targetRoutes := lowerRoutes, lowerRoutes
		if arc.upper {
			sourceRoutes, targetRoutes = upperRoutes, upperRoutes
		}
		if targetRoutes[arc.target] == nil {
			targetRoutes[arc.target] = make(map[string]string)
		}
		changed := false
		values := source.lower
		if arc.upper {
			values = source.upper
		}
		for _, bound := range values {
			targetIndex := lowerIndexes[arc.target]
			if arc.upper {
				targetIndex = upperIndexes[arc.target]
			}
			oldTargetKey := targetIndex.key(bound)
			var next []Type
			var added bool
			if arc.upper {
				next, added = appendUniqueGenericTypeIndexed(target.upper, bound, targetIndex)
				if added {
					target.upper = next
				}
			} else {
				next, added = appendUniqueGenericTypeIndexed(target.lower, bound, targetIndex)
				if added {
					target.lower = next
				}
			}
			targetKey := targetIndex.key(bound)
			if added {
				changed = true
			}
			if oldTargetKey != targetKey {
				targetOrigins[targetKey] = combineGenericBoundSources(targetOrigins[targetKey], targetOrigins[oldTargetKey])
				delete(targetOrigins, oldTargetKey)
				if oldRoute := targetRoutes[arc.target][oldTargetKey]; oldRoute != "" {
					if betterGenericConstraintRoute(oldRoute, targetRoutes[arc.target][targetKey]) {
						targetRoutes[arc.target][targetKey] = oldRoute
					}
					delete(targetRoutes[arc.target], oldTargetKey)
				}
				changed = true
			}
			// Preserve previous propagation provenance when a direct bound at
			// the target already explains the same propagated evidence.
			sourceIndex := lowerIndexes[arc.source]
			if arc.upper {
				sourceIndex = upperIndexes[arc.source]
			}
			sourceKey := sourceIndex.key(bound)
			if merged := combineGenericBoundSources(targetOrigins[targetKey], sourceOrigins[sourceKey]); merged != targetOrigins[targetKey] {
				targetOrigins[targetKey] = merged
				changed = true
			}
			route := sourceRoutes[arc.source][sourceKey]
			if route == "" {
				route = arc.source
			}
			route += " -> " + arc.target
			currentRoute := targetRoutes[arc.target][targetKey]
			if currentRoute == "" || betterGenericConstraintRoute(route, currentRoute) {
				if route != currentRoute {
					targetRoutes[arc.target][targetKey] = route
					changed = true
				}
			}
		}
		if changed {
			bounds[arc.target] = target
		}
		return changed
	}

	// Process lower and upper evidence independently because their dependency
	// directions are opposite. A component receives all cross-SCC evidence
	// only after its predecessor components have reached local fixed points.
	// Arc indexes are dense and stable for this solve. Reuse one bitmap
	// instead of allocating a hash map for every SCC and polarity.
	queued := make([]bool, len(arcs))
	// Reuse one work queue across SCCs. A condensation graph can contain
	// thousands of tiny components; allocating a fresh slice for each one
	// creates avoidable allocator pressure even when each local queue is small.
	queue := make([]int, 0)
	for _, upper := range []bool{false, true} {
		// Traverse the condensation order backwards for upper bounds without
		// allocating a copied and reversed component slice.
		for orderIndex := 0; orderIndex < len(componentGraph.TopologicalOrder); orderIndex++ {
			componentIndex := componentGraph.TopologicalOrder[orderIndex]
			if upper {
				componentIndex = componentGraph.TopologicalOrder[len(componentGraph.TopologicalOrder)-1-orderIndex]
			}
			// First consume incoming arcs from already-finalized components.
			// These arcs are visited exactly once for this polarity.
			crossArcs := incomingCross[incomingOffsets[componentIndex]:incomingOffsets[componentIndex+1]]
			crossStart, crossEnd := 0, incomingUpperStart[componentIndex]
			if upper {
				crossStart, crossEnd = crossEnd, len(crossArcs)
			}
			for _, arcIndex := range crossArcs[crossStart:crossEnd] {
				applyArc(arcIndex)
			}

			// Then solve this SCC locally. No outgoing cross-SCC arc is
			// scheduled here; its target component will consume it when reached.
			componentInternalArcs := internalArcs[internalOffsets[componentIndex]:internalOffsets[componentIndex+1]]
			internalStart, internalEnd := 0, internalUpperStart[componentIndex]
			if upper {
				internalStart, internalEnd = internalEnd, len(componentInternalArcs)
			}
			activeArcs := componentInternalArcs[internalStart:internalEnd]
			activeArcCount := len(activeArcs)
			if activeArcCount == 0 {
				continue
			}
			queue = queue[:0]
			if cap(queue) < activeArcCount {
				queue = make([]int, 0, activeArcCount)
			}
			enqueue := func(arcIndex int) {
				if queued[arcIndex] {
					return
				}
				arc := arcs[arcIndex]
				if arc.upper != upper || componentOf[arc.source] != componentIndex || componentOf[arc.target] != componentIndex {
					return
				}
				queued[arcIndex] = true
				queue = append(queue, arcIndex)
			}
			for _, arcIndex := range activeArcs {
				arc := arcs[arcIndex]
				source := bounds[arc.source]
				hasEvidence := len(source.lower) != 0
				if upper {
					hasEvidence = len(source.upper) != 0
				}
				if hasEvidence {
					enqueue(arcIndex)
				}
			}
			for cursor := 0; cursor < len(queue); cursor++ {
				arcIndex := queue[cursor]
				queued[arcIndex] = false
				if !applyArc(arcIndex) {
					continue
				}
				targetName := arcs[arcIndex].target
				node := nodeIndex[targetName]
				for _, nextArc := range internalOutgoingArcs[internalOutgoingOffsets[node]:internalOutgoingOffsets[node+1]] {
					enqueue(nextArc)
				}
				// Release consumed queue storage on very long local traversals.
				if cursor > 1024 && cursor*2 >= len(queue) {
					remaining := copy(queue, queue[cursor+1:])
					queue = queue[:remaining]
					cursor = -1
				}
			}
		}
	}

	names := make([]string, 0, len(bounds))
	for name := range bounds {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		current := bounds[name]
		if len(current.lower) == 0 {
			continue
		}
		candidate := cloneType(current.lower[0])
		candidateSource := genericBoundSource(lowerSources, name, candidate)
		candidateRoute := genericConstraintRoute(lowerRoutes, name, candidate)
		for _, evidence := range current.lower[1:] {
			evidenceSource := genericBoundSource(lowerSources, name, evidence)
			evidenceRoute := genericConstraintRoute(lowerRoutes, name, evidence)
			merged, compatible := mergeGenericConstraintTypes(candidate, evidence)
			if !compatible {
				relationIndex := genericConstraintRelationIndexForPaths(s.relations, candidateRoute, evidenceRoute)
				mismatchPath := genericConstraintMismatchPath(candidate, evidence)
				if mismatchPath == "" {
					mismatchPath = genericConstraintProvenanceMismatchPath(candidateSource, evidenceSource)
				}
				return nil, &GenericConstraintError{
					Variable: name, First: cloneType(candidate), Second: cloneType(evidence),
					FirstPath: candidateSource, SecondPath: evidenceSource,
					FirstPropagation: candidateRoute, SecondPropagation: evidenceRoute,
					Constraint:   "has incompatible lower bounds",
					MismatchPath: mismatchPath,
					Code:         GenericDiagnosticBoundViolation,
					Evidence: []GenericConstraintEvidence{
						genericConstraintEvidenceWithIndex(candidate, candidateSource, candidateRoute, "lower", relationIndex),
						genericConstraintEvidenceWithIndex(evidence, evidenceSource, evidenceRoute, "lower", relationIndex),
					},
				}
			}
			candidate = merged
			candidateSource = combineGenericBoundSources(candidateSource, evidenceSource)
			if betterGenericConstraintRoute(evidenceRoute, candidateRoute) {
				candidateRoute = evidenceRoute
			}
		}
		for _, upper := range current.upper {
			if !IsAssignable(candidate, upper) {
				relationIndex := genericConstraintRelationIndexForPaths(s.relations, candidateRoute, genericConstraintRoute(upperRoutes, name, upper))
				upperSource := genericBoundSource(upperSources, name, upper)
				mismatchPath := genericConstraintMismatchPath(candidate, upper)
				if mismatchPath == "" {
					mismatchPath = genericConstraintProvenanceMismatchPath(candidateSource, upperSource)
				}
				return nil, &GenericConstraintError{
					Variable: name, First: cloneType(candidate), Second: cloneType(upper),
					FirstPath: candidateSource, SecondPath: upperSource,
					FirstPropagation: candidateRoute, SecondPropagation: genericConstraintRoute(upperRoutes, name, upper),
					Constraint:   "lower bound is not assignable to upper bound",
					MismatchPath: mismatchPath,
					Code:         GenericDiagnosticBoundViolation,
					Evidence: []GenericConstraintEvidence{
						genericConstraintEvidenceWithIndex(candidate, candidateSource, candidateRoute, "lower", relationIndex),
						genericConstraintEvidenceWithIndex(upper, upperSource, genericConstraintRoute(upperRoutes, name, upper), "upper", relationIndex),
					},
				}
			}
		}
		result[name] = cloneType(candidate)
	}
	return result, nil
}

// initialGenericConstraintRoutes seeds each bound with its owning variable.
// Routes are extended only when a bound crosses a subtype relation.
func initialGenericConstraintRoutes(bounds map[string]genericVariableBounds, upper bool, indexes map[string]*genericBoundIndex) map[string]map[string]string {
	routes := make(map[string]map[string]string, len(bounds))
	for name, current := range bounds {
		values := current.lower
		if upper {
			values = current.upper
		}
		if len(values) == 0 {
			continue
		}
		routes[name] = make(map[string]string, len(values))
		index := indexes[name]
		for _, bound := range values {
			routes[name][index.key(bound)] = name
		}
	}
	return routes
}

func genericConstraintRoute(routes map[string]map[string]string, name string, typ Type) string {
	if routes == nil || routes[name] == nil || routes[name][typ.String()] == "" {
		return name
	}
	return routes[name][typ.String()]
}

// betterGenericConstraintRoute prefers fewer graph hops, then lexical order.
// This makes explanations stable and prevents cycles from growing routes.
func betterGenericConstraintRoute(candidate, current string) bool {
	if current == "" {
		return candidate != ""
	}
	candidateHops := strings.Count(candidate, " -> ")
	currentHops := strings.Count(current, " -> ")
	if candidateHops != currentHops {
		return candidateHops < currentHops
	}
	return candidate < current
}

func cloneGenericConstraintSources(source map[string]map[string]string) map[string]map[string]string {
	result := make(map[string]map[string]string, len(source))
	for name, entries := range source {
		copyEntries := make(map[string]string, len(entries))
		for key, path := range entries {
			copyEntries[key] = path
		}
		result[name] = copyEntries
	}
	return result
}

func genericBoundSource(sources map[string]map[string]string, name string, typ Type) string {
	if sources == nil || sources[name] == nil {
		return "unspecified"
	}
	if path := sources[name][typ.String()]; path != "" {
		return path
	}
	return "unspecified"
}

func genericBoundKey(bounds []Type, candidate Type) string {
	encoding := encodeTypeFingerprint(candidate)
	for _, existing := range bounds {
		if bytes.Equal(encodeTypeFingerprint(existing), encoding) {
			return existing.String()
		}
	}
	return candidate.String()
}

// genericBoundIndex memoizes structural fingerprints for the bounds owned by
// one variable during a single Solve call. It is deliberately solve-local:
// callers may mutate constraint sets between solves without invalidation logic.
type genericBoundIndex struct {
	keys      map[string]string
	positions map[string]int
}

func newGenericBoundIndex(bounds []Type) *genericBoundIndex {
	index := &genericBoundIndex{
		keys:      make(map[string]string, len(bounds)),
		positions: make(map[string]int, len(bounds)),
	}
	for position, bound := range bounds {
		encoding := string(encodeTypeFingerprint(bound))
		display := bound.String()
		if previous, exists := index.keys[encoding]; !exists || display < previous {
			index.keys[encoding] = display
			index.positions[encoding] = position
		}
	}
	return index
}

func (index *genericBoundIndex) key(candidate Type) string {
	encoding := string(encodeTypeFingerprint(candidate))
	if display, exists := index.keys[encoding]; exists {
		return display
	}
	return candidate.String()
}

func (index *genericBoundIndex) add(candidate Type) {
	encoding := string(encodeTypeFingerprint(candidate))
	display := candidate.String()
	if previous, exists := index.keys[encoding]; !exists || display < previous {
		index.keys[encoding] = display
	}
}

func (index *genericBoundIndex) addAt(candidate Type, position int) {
	encoding := string(encodeTypeFingerprint(candidate))
	display := candidate.String()
	if previous, exists := index.keys[encoding]; !exists || display < previous {
		index.keys[encoding] = display
		index.positions[encoding] = position
	}
}

func appendUniqueGenericTypeIndexed(source []Type, candidate Type, index *genericBoundIndex) ([]Type, bool) {
	encoding := string(encodeTypeFingerprint(candidate))
	if position, exists := index.positions[encoding]; exists && position < len(source) {
		existing := source[position]
		if candidate.String() < existing.String() {
			result := append([]Type(nil), source...)
			result[position] = cloneType(candidate)
			index.addAt(candidate, position)
			return result, true
		}
		return source, false
	}
	result := append(source, cloneType(candidate))
	index.addAt(candidate, len(source))
	return result, true
}

func validateGenericConstraintName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("generic variable name cannot be empty")
	}
	return nil
}

func cloneTypeSlice(source []Type) []Type {
	if source == nil {
		return nil
	}
	result := make([]Type, len(source))
	for index, typ := range source {
		result[index] = cloneType(typ)
	}
	return result
}

// genericConstraintTypeLess orders constraint evidence by canonical structural
// encoding. String is only a deterministic tie-breaker for distinct diagnostic
// representations that intentionally share the same semantic fingerprint.
func genericConstraintTypeLess(left, right Type) bool {
	leftEncoding := encodeTypeFingerprint(left)
	rightEncoding := encodeTypeFingerprint(right)
	if comparison := bytes.Compare(leftEncoding, rightEncoding); comparison != 0 {
		if left.Kind == TypePrimitive && right.Kind == TypePrimitive && left.Name != right.Name {
			return left.Name < right.Name
		}
		return comparison < 0
	}
	return left.String() < right.String()
}

func appendUniqueGenericTypes(source []Type, candidate Type) []Type {
	result, _ := appendUniqueGenericType(source, candidate)
	return result
}

func appendUniqueGenericType(source []Type, candidate Type) ([]Type, bool) {
	encoding := encodeTypeFingerprint(candidate)
	for index, existing := range source {
		if !bytes.Equal(encodeTypeFingerprint(existing), encoding) {
			continue
		}
		// Keep one deterministic display representative for structurally
		// equivalent types, independent of which spelling arrived first.
		if candidate.String() < existing.String() {
			result := append([]Type(nil), source...)
			result[index] = cloneType(candidate)
			return result, true
		}
		return source, false
	}
	return append(source, cloneType(candidate)), true
}

// genericConstraintPolarity describes which side of a subtype relation a
// concrete type occupies when it is compared with a generic variable.
type genericConstraintPolarity int

const (
	genericCovariant     genericConstraintPolarity = 1
	genericContravariant genericConstraintPolarity = -1
)

// collectFunctionSignatureGenericConstraints walks a generic function
// signature. Root declared parameters are argument evidence (lower bounds);
// nested function parameters reverse polarity and therefore contribute upper
// bounds. Function results preserve the current polarity.
func collectFunctionSignatureGenericConstraints(pattern, actual Type, constraints *GenericConstraintSet) bool {
	if constraints == nil || pattern.Kind != TypeFunction || actual.Kind != TypeFunction {
		return false
	}
	if len(pattern.Parameters) != len(actual.Parameters) || (pattern.Return == nil) != (actual.Return == nil) {
		return false
	}
	// Collection is atomic: nested shape failures must not leak bounds or
	// subtype relations into a constraint set that the caller may reuse.
	staged := cloneGenericConstraintSet(constraints)
	for index := range pattern.Parameters {
		if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional {
			return false
		}
		if !collectGenericBoundsAtPolarity(effectiveFunctionParameterType(pattern.Parameters[index]), effectiveFunctionParameterType(actual.Parameters[index]), genericCovariant, staged, "parameter."+pattern.Parameters[index].Name) {
			return false
		}
	}
	if pattern.Return != nil && !collectGenericBoundsAtPolarity(*pattern.Return, *actual.Return, genericCovariant, staged, "return") {
		return false
	}
	*constraints = *staged
	return true
}

// Clone returns a fully detached copy of the constraint set.
//
// The clone can be extended independently and solved without changing the
// original constraints, including their structural provenance and relations.
// A nil receiver produces a new empty constraint set.
func (s *GenericConstraintSet) Clone() *GenericConstraintSet {
	return cloneGenericConstraintSet(s)
}

func cloneGenericConstraintSet(source *GenericConstraintSet) *GenericConstraintSet {
	clone := NewGenericConstraintSet()
	if source == nil {
		return clone
	}
	for name, bounds := range source.variables {
		clone.variables[name] = genericVariableBounds{
			lower: cloneTypeSlice(bounds.lower),
			upper: cloneTypeSlice(bounds.upper),
		}
	}
	clone.relations = make([]GenericTypeRelation, len(source.relations))
	clone.relationIndex = make(map[genericConstraintRelationKey]int, len(source.relations))
	for index, relation := range source.relations {
		clone.relationIndex[genericConstraintRelationKey{sub: relation.Sub, super: relation.Super}] = index
		clone.relations[index] = relation
		clone.relations[index].Location = cloneSourceSpan(relation.Location)
		clone.relations[index].Locations = cloneSourceSpans(relation.Locations)
		clone.relations[index].Origins = cloneGenericRelationOrigins(relation.Origins)
	}
	clone.relationVersion = source.relationVersion
	// Do not share the source's cached graph slices. The clone lazily builds
	// its own snapshot on first graph access.
	cloneSources := func(input map[string]map[string]string) map[string]map[string]string {
		output := make(map[string]map[string]string, len(input))
		for name, entries := range input {
			copyEntries := make(map[string]string, len(entries))
			for key, value := range entries {
				copyEntries[key] = value
			}
			output[name] = copyEntries
		}
		return output
	}
	clone.lowerSources = cloneSources(source.lowerSources)
	clone.upperSources = cloneSources(source.upperSources)
	return clone
}

// SolveCached returns the inferred substitution, reusing a successful result
// from cache when available. Failed solves are never cached. A nil cache falls
// back to the ordinary Solve path.
func (s *GenericConstraintSet) SolveCached(cache *GenericInferenceCache) (map[string]Type, error) {
	if cache == nil {
		return s.Solve()
	}
	key := s.Fingerprint()
	return cache.solveCoalesced(key, func() (map[string]Type, error) {
		result, err := s.Solve()
		if err != nil {
			return nil, err
		}
		return result, nil
	})
}

// solveCoalesced ensures that concurrent misses for one fingerprint share a
// single solve. The callback runs without holding the cache mutex.
func (c *GenericInferenceCache) solveCoalesced(key string, solve func() (map[string]Type, error)) (map[string]Type, error) {
	c.mu.Lock()
	// Keep the entry check and flight registration under one lock so a
	// concurrent Store cannot be missed between lookup and flight creation.
	if value, ok := c.entries[key]; ok {
		c.hits++
		c.mu.Unlock()
		// Entries are replaced, never mutated in place; the captured map remains
		// safe to clone after releasing the cache lock.
		return cloneGenericSubstitution(value), nil
	}
	// Count the miss under the same lock as the flight lookup. SolveCached
	// deliberately comes here directly, avoiding a separate miss lookup and
	// the second lock acquisition that used to close the lookup-to-flight race.
	c.misses++
	if c.flights == nil {
		c.flights = make(map[string]*genericInferenceFlight)
	}
	if flight, ok := c.flights[key]; ok {
		flight.waiters++
		c.coalesced++
		c.mu.Unlock()
		<-flight.done
		return cloneGenericSubstitution(flight.result), flight.err
	}
	flight := &genericInferenceFlight{done: make(chan struct{})}
	c.flights[key] = flight
	c.solveCalls++
	c.mu.Unlock()

	// A panic must not strand waiters forever. Publish a diagnostic to current
	// waiters, clean up the flight, then preserve the leader's panic semantics.
	panicking := true
	defer func() {
		if !panicking {
			return
		}
		recovered := recover()
		c.mu.Lock()
		flight.err = fmt.Errorf("generic inference solve panicked: %v", recovered)
		c.solveErrors++
		if c.flights[key] == flight {
			delete(c.flights, key)
		}
		close(flight.done)
		c.mu.Unlock()
		if recovered != nil {
			panic(recovered)
		}
	}()

	result, err := solve()
	c.mu.Lock()
	if err != nil {
		c.solveErrors++
	}
	if err == nil && !flight.invalidated && c.flights[key] == flight {
		// Publish only if Delete/Clear did not invalidate this computation.
		c.storeFingerprintLocked(key, result)
	}
	flight.result = cloneGenericSubstitution(result)
	flight.err = err
	if c.flights[key] == flight {
		delete(c.flights, key)
	}
	close(flight.done)
	c.mu.Unlock()
	panicking = false
	return cloneGenericSubstitution(result), err
}

// storeFingerprint stores a result for a fingerprint already computed by the
// caller, avoiding a second full constraint fingerprint traversal.
func (c *GenericInferenceCache) storeFingerprint(key string, substitution map[string]Type) {
	value := cloneGenericSubstitution(substitution)
	c.mu.Lock()
	c.storeFingerprintLocked(key, value)
	c.mu.Unlock()
}

// storeFingerprintLocked takes ownership of an already detached value.
func (c *GenericInferenceCache) storeFingerprintLocked(key string, value map[string]Type) {
	if c.entries == nil {
		c.entries = make(map[string]map[string]Type)
	}
	if c.orderIndex == nil {
		c.orderIndex = make(map[string]int)
	}
	if _, exists := c.entries[key]; exists {
		c.entries[key] = value
		return
	}
	if c.capacity <= 0 {
		c.capacity = 256
	}
	for len(c.entries) >= c.capacity {
		oldest, ok := popGenericCacheFIFO(&c.order, &c.orderHead, &c.orderTombstones, c.orderIndex)
		if !ok {
			break
		}
		if _, exists := c.entries[oldest]; exists {
			delete(c.entries, oldest)
			c.evictions++
		}
	}
	c.entries[key] = value
	c.orderIndex[key] = len(c.order)
	c.order = append(c.order, key)
}

// collectGenericBoundsAtPolarity records concrete evidence without selecting a
// substitution. Nested function parameter domains flip polarity; their return
// positions retain it. Structural mismatches are left to the normal unifier,
// which owns record shape and type compatibility diagnostics.
func collectGenericBoundsAtPolarity(pattern, actual Type, polarity genericConstraintPolarity, constraints *GenericConstraintSet, path string) bool {
	return collectGenericBoundsAtPolarityWithRelationLocation(pattern, actual, polarity, constraints, path, nil)
}

// collectGenericBoundsAtPolarityWithRelationLocation attributes every
// variable-to-variable relation discovered while matching this structural
// bound to the declaration that introduced the bound.
func collectGenericBoundsAtPolarityWithRelationLocation(pattern, actual Type, polarity genericConstraintPolarity, constraints *GenericConstraintSet, path string, relationLocation *SourceSpan) bool {
	return collectGenericBoundsAtPolarityGraph(pattern, actual, polarity, constraints, path, make(map[genericConstraintNodePair]bool), relationLocation)
}

type genericConstraintNodePair struct {
	pattern  *Type
	actual   *Type
	polarity genericConstraintPolarity
}

// collectGenericBoundsAtPolarityPointer memoizes a pair only while it is on
// the active traversal path. This is a coinductive graph walk: revisiting the
// same pair closes a recursive edge, while shared acyclic subgraphs may still
// contribute evidence at each distinct structural path.
func collectGenericBoundsAtPolarityPointer(pattern, actual *Type, polarity genericConstraintPolarity, constraints *GenericConstraintSet, path string, active map[genericConstraintNodePair]bool, relationLocation *SourceSpan) bool {
	if pattern == nil || actual == nil {
		return true
	}
	pair := genericConstraintNodePair{pattern: pattern, actual: actual, polarity: polarity}
	if active[pair] {
		return true
	}
	active[pair] = true
	defer delete(active, pair)
	return collectGenericBoundsAtPolarityGraph(*pattern, *actual, polarity, constraints, path, active, relationLocation)
}

func collectGenericBoundsAtPolarityGraph(pattern, actual Type, polarity genericConstraintPolarity, constraints *GenericConstraintSet, path string, active map[genericConstraintNodePair]bool, relationLocation *SourceSpan) bool {
	if pattern.Kind == TypeUnknown || actual.Kind == TypeUnknown {
		return true
	}
	if pattern.Kind == TypeVariable {
		if pattern.Name == "" {
			return false
		}
		if actual.Kind == TypeVariable {
			if actual.Name == "" {
				return false
			}
			if polarity == genericCovariant {
				return constraints.AddSubtypeRelationAt(actual.Name, pattern.Name, relationLocation) == nil
			}
			return constraints.AddSubtypeRelationAt(pattern.Name, actual.Name, relationLocation) == nil
		}
		// Recursive evidence remains attached to the graph unifier; the
		// constraint store's current bound encoding is finite-tree based.
		if typeGraphHasCycle(actual) {
			return true
		}
		if polarity == genericCovariant {
			return constraints.AddLowerBoundAt(pattern.Name, actual, path) == nil
		}
		return constraints.AddUpperBoundAt(pattern.Name, actual, path) == nil
	}
	if pattern.Kind != actual.Kind {
		if pattern.Kind == TypeNullable && pattern.Item != nil {
			if actual.Kind == TypeNull {
				return true
			}
			return collectGenericBoundsAtPolarityPointer(pattern.Item, &actual, polarity, constraints, path+".item", active, relationLocation)
		}
		return true
	}
	switch pattern.Kind {
	case TypeNullable, TypeList:
		return collectGenericBoundsAtPolarityPointer(pattern.Item, actual.Item, polarity, constraints, path+".item", active, relationLocation)
	case TypeTable:
		return collectGenericBoundsAtPolarityPointer(pattern.Row, actual.Row, polarity, constraints, path+".row", active, relationLocation)
	case TypeRecord:
		actualFields := make(map[string]int, len(actual.Fields))
		for index := range actual.Fields {
			actualFields[actual.Fields[index].Name] = index
		}
		if !recordUnificationShapeCompatible(pattern, actual, func() map[string]TypeField {
			fields := make(map[string]TypeField, len(actual.Fields))
			for index := range actual.Fields {
				fields[actual.Fields[index].Name] = actual.Fields[index]
			}
			return fields
		}()) {
			return false
		}
		for index := range pattern.Fields {
			field := &pattern.Fields[index]
			otherIndex, exists := actualFields[field.Name]
			if !exists {
				continue
			}
			other := &actual.Fields[otherIndex]
			if !collectGenericBoundsAtPolarityPointer(&field.Type, &other.Type, polarity, constraints, path+".field."+field.Name, active, relationLocation) {
				return false
			}
		}
		return true
	case TypeFunction:
		// A callback is part of the enclosing structural contract. Treat an
		// arity or result-shape mismatch as incompatible instead of silently
		// dropping all evidence from this subtree.
		if len(pattern.Parameters) != len(actual.Parameters) || (pattern.Return == nil) != (actual.Return == nil) {
			return false
		}
		for index := range pattern.Parameters {
			if pattern.Parameters[index].Optional && !actual.Parameters[index].Optional {
				return false
			}
		}
		next := -polarity
		for index := range pattern.Parameters {
			left := effectiveFunctionParameterType(pattern.Parameters[index])
			right := effectiveFunctionParameterType(actual.Parameters[index])
			if !collectGenericBoundsAtPolarityGraph(left, right, next, constraints, path+".callback."+pattern.Parameters[index].Name, active, relationLocation) {
				return false
			}
		}
		if pattern.Return != nil {
			return collectGenericBoundsAtPolarityPointer(pattern.Return, actual.Return, polarity, constraints, path+".return", active, relationLocation)
		}
		return true
	default:
		return true
	}
}

// combineGenericBoundSources merges provenance paths into a stable,
// duplicate-free representation. It is used during graph propagation as well
// as after lower-bound merging, so cycles cannot grow the provenance forever.
func mergeGenericConstraintEvidenceSources(first, second string) string {
	leftParts := splitGenericProvenance(first, "; ")
	rightParts := splitGenericProvenance(second, "; ")
	seen := make(map[string]struct{}, len(leftParts)+len(rightParts))
	result := make([]string, 0, len(leftParts)+len(rightParts))
	appendPart := func(part string) {
		if _, exists := seen[part]; exists {
			return
		}
		seen[part] = struct{}{}
		result = append(result, part)
	}
	for _, part := range leftParts {
		appendPart(part)
	}
	for _, part := range rightParts {
		appendPart(part)
	}
	if len(result) == 0 {
		return "unspecified"
	}
	return strings.Join(result, "; ")
}

func combineGenericBoundSources(first, second string) string {
	// The propagation hot path commonly combines one structural origin with
	// itself or with an as-yet unspecified origin. Keep those cases allocation
	// free and avoid building a temporary set and sorting a one/two-item slice.
	if first == second {
		if first == "" || first == "unspecified" {
			return "unspecified"
		}
		if !strings.Contains(first, ";") && strings.TrimSpace(first) == first {
			return first
		}
	}
	firstSingle, firstOK := genericSingleBoundSource(first)
	secondSingle, secondOK := genericSingleBoundSource(second)
	if firstOK && secondOK {
		switch {
		case firstSingle == "":
			if secondSingle == "" {
				return "unspecified"
			}
			return secondSingle
		case secondSingle == "":
			return firstSingle
		case firstSingle == secondSingle:
			return firstSingle
		case firstSingle < secondSingle:
			return firstSingle + "; " + secondSingle
		default:
			return secondSingle + "; " + firstSingle
		}
	}
	if merged, ok := mergeCanonicalGenericBoundSources(first, second); ok {
		return merged
	}

	paths := make(map[string]struct{})
	for _, source := range []string{first, second} {
		for _, path := range strings.Split(source, ";") {
			path = strings.TrimSpace(path)
			if path == "" || path == "unspecified" {
				continue
			}
			paths[path] = struct{}{}
		}
	}
	if len(paths) == 0 {
		return "unspecified"
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	return strings.Join(ordered, "; ")
}

// genericSingleBoundSource recognizes a canonical single provenance path.
// Empty and "unspecified" both represent the absence of a concrete origin.
func genericSingleBoundSource(source string) (string, bool) {
	if source == "" || source == "unspecified" {
		return "", true
	}
	if strings.Contains(source, ";") || strings.TrimSpace(source) != source {
		return "", false
	}
	return source, true
}

// mergeCanonicalGenericBoundSources merges already-canonical sorted source lists
// without allocating a map or split slices. Non-canonical inputs are left to the
// normalization fallback above.
func mergeCanonicalGenericBoundSources(first, second string) (string, bool) {
	left, leftOK := newCanonicalBoundSourceIterator(first)
	right, rightOK := newCanonicalBoundSourceIterator(second)
	if !leftOK || !rightOK {
		return "", false
	}

	var builder strings.Builder
	var previous string
	write := func(path string) {
		if previous != "" {
			builder.WriteString("; ")
		}
		builder.WriteString(path)
		previous = path
	}
	for left.valid || right.valid {
		switch {
		case !right.valid:
			write(left.value)
			left.advance()
		case !left.valid:
			write(right.value)
			right.advance()
		case left.value < right.value:
			write(left.value)
			left.advance()
		case right.value < left.value:
			write(right.value)
			right.advance()
		default:
			write(left.value)
			left.advance()
			right.advance()
		}
	}
	if !left.ok || !right.ok {
		return "", false
	}
	if previous == "" {
		return "unspecified", true
	}
	return builder.String(), true
}

type canonicalBoundSourceIterator struct {
	source   string
	offset   int
	value    string
	valid    bool
	previous string
	ok       bool
}

func newCanonicalBoundSourceIterator(source string) (*canonicalBoundSourceIterator, bool) {
	iterator := &canonicalBoundSourceIterator{source: source, ok: true}
	if source == "" || source == "unspecified" {
		return iterator, true
	}
	if !iterator.advance() {
		return nil, false
	}
	return iterator, true
}

func (i *canonicalBoundSourceIterator) advance() bool {
	if i == nil || i.offset >= len(i.source) {
		if i != nil {
			i.valid = false
		}
		return false
	}
	end := strings.Index(i.source[i.offset:], "; ")
	if end < 0 {
		end = len(i.source)
	} else {
		end += i.offset
	}
	value := i.source[i.offset:end]
	if value == "" || value == "unspecified" || strings.Contains(value, ";") || strings.TrimSpace(value) != value || (i.previous != "" && value <= i.previous) {
		i.valid = false
		i.ok = false
		return false
	}
	i.previous = value
	i.value = value
	i.valid = true
	i.offset = end
	if i.offset < len(i.source) {
		i.offset += 2
		if i.offset >= len(i.source) {
			i.valid = false
			i.ok = false
			return false
		}
	}
	return true
}
