package semantic

import "sort"

// GenericConstraintGraphNode is a detached view of one generic variable and
// the concrete evidence currently attached to it.
type GenericConstraintGraphNode struct {
	Name string
	LowerBounds []Type
	UpperBounds []Type
	// LowerBoundSources and UpperBoundSources align with their respective
	// evidence slices. Empty entries mean the caller supplied no source path.
	LowerBoundSources []string
	UpperBoundSources []string
	Component int
}

// GenericConstraintGraphEdge is a directed subtype relation Sub <: Super.
type GenericConstraintGraphEdge struct {
	Sub string
	Super string
	ID string
	Location *SourceSpan
	// Locations contains every distinct declaration span for this logical edge.
	Locations []SourceSpan
	Origins []GenericRelationOrigin
}

// GenericConstraintGraphSnapshot is a deterministic, detached view of the
// generic relation graph. TopologicalOrder orders SCC component indexes in
// subtype-edge direction; members inside each component are name-sorted.
type GenericConstraintGraphSnapshot struct {
	Nodes []GenericConstraintGraphNode
	Edges []GenericConstraintGraphEdge
	Components [][]string
	CyclicComponents [][]string
	TopologicalOrder []int
}

// GraphSnapshot returns a stable snapshot of variables, subtype edges, SCCs,
// cyclic SCCs, and the topological order of the SCC condensation graph.
// The returned slices and type graphs do not alias the constraint set.
func (s *GenericConstraintSet) GraphSnapshot() GenericConstraintGraphSnapshot {
	if s == nil {
		return GenericConstraintGraphSnapshot{}
	}
	snapshot := GenericConstraintGraphSnapshot{
		Components: s.RelationComponents(),
	}
	for _, component := range snapshot.Components {
		if len(component) > 1 {
			snapshot.CyclicComponents = append(snapshot.CyclicComponents, append([]string(nil), component...))
		}
	}
	componentOf := make(map[string]int)
	for index, component := range snapshot.Components {
		for _, name := range component { componentOf[name] = index }
	}
	names := make([]string, 0, len(s.variables)+len(componentOf))
	for name := range s.variables { names = append(names, name) }
	for name := range componentOf {
		if _, exists := s.variables[name]; !exists { names = append(names, name) }
	}
	sort.Strings(names)
	snapshot.Nodes = make([]GenericConstraintGraphNode, 0, len(names))
	for _, name := range names {
		bounds := s.variables[name]
		lowerBounds, lowerSources := snapshotGenericBoundEvidence(bounds.lower, s.lowerSources[name])
		upperBounds, upperSources := snapshotGenericBoundEvidence(bounds.upper, s.upperSources[name])
		snapshot.Nodes = append(snapshot.Nodes, GenericConstraintGraphNode{
			Name: name, LowerBounds: lowerBounds,
			UpperBounds: upperBounds,
			LowerBoundSources: lowerSources, UpperBoundSources: upperSources,
			Component: componentOf[name],
		})
	}
	snapshot.Edges = make([]GenericConstraintGraphEdge, 0, len(s.relations))
	for _, relation := range s.relations {
		snapshot.Edges = append(snapshot.Edges, GenericConstraintGraphEdge{
			Sub: relation.Sub, Super: relation.Super, ID: relation.ID,
			Location: cloneSourceSpan(relation.Location),
			Locations: canonicalGenericRelationLocations(relation),
			Origins: canonicalGenericRelationOrigins(relation),
		})
	}
	sort.Slice(snapshot.Edges, func(i,j int) bool {
		if snapshot.Edges[i].Sub != snapshot.Edges[j].Sub { return snapshot.Edges[i].Sub < snapshot.Edges[j].Sub }
		return snapshot.Edges[i].Super < snapshot.Edges[j].Super
	})

	// Build the SCC condensation graph. Multiple variable-level relations
	// between the same pair of components contribute only one DAG edge.
	adjacency := make([]map[int]struct{}, len(snapshot.Components))
	indegree := make([]int, len(snapshot.Components))
	for index := range adjacency { adjacency[index] = make(map[int]struct{}) }
	for _, edge := range snapshot.Edges {
		from, to := componentOf[edge.Sub], componentOf[edge.Super]
		if from == to { continue }
		if _, exists := adjacency[from][to]; exists { continue }
		adjacency[from][to] = struct{}{}
		indegree[to]++
	}
	lessComponent := func(left,right int) bool {
		return snapshot.Components[left][0] < snapshot.Components[right][0]
	}
	ready := make([]int,0,len(indegree))
	for index, degree := range indegree { if degree==0 { ready=append(ready,index) } }
	sort.Slice(ready,func(i,j int) bool { return lessComponent(ready[i],ready[j]) })
	for len(ready)>0 {
		current := ready[0]
		ready = ready[1:]
		snapshot.TopologicalOrder = append(snapshot.TopologicalOrder,current)
		next := make([]int,0,len(adjacency[current]))
		for target := range adjacency[current] { next=append(next,target) }
		sort.Slice(next,func(i,j int) bool { return lessComponent(next[i],next[j]) })
		for _, target := range next {
			indegree[target]--
			if indegree[target]==0 {
				position := sort.Search(len(ready),func(i int) bool { return !lessComponent(ready[i],target) })
				ready=append(ready,0)
				copy(ready[position+1:],ready[position:])
				ready[position]=target
			}
		}
	}
	return snapshot
}


// snapshotGenericBoundEvidence returns structurally sorted, detached evidence
// and provenance slices. Sorting the pair together keeps their indexes aligned
// and makes snapshots independent of evidence insertion order.
func snapshotGenericBoundEvidence(bounds []Type, sources map[string]string) ([]Type, []string) {
	type evidence struct {
		typ Type
		source string
	}
	entries := make([]evidence, len(bounds))
	for index, bound := range bounds {
		entries[index] = evidence{typ: cloneType(bound), source: sources[bound.String()]}
	}
	sort.Slice(entries, func(i, j int) bool {
		return genericConstraintTypeLess(entries[i].typ, entries[j].typ)
	})
	types := make([]Type, len(entries))
	paths := make([]string, len(entries))
	for index, entry := range entries {
		types[index], paths[index] = entry.typ, entry.source
	}
	return types, paths
}
