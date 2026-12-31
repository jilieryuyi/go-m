package semantic

import (
	"container/heap"
	"fmt"
	"sort"
	"strconv"
	"sync/atomic"

	"github.com/jilieryuyi/go-m/ast"
)

var dependencySnapshotSequence atomic.Uint64

// DependencyGraph describes references between section members. An edge A -> B
// means evaluating A may require B. The graph records possible dependencies;
// it does not assert that every edge is eagerly evaluated.
//
// A built graph is a snapshot: callers must treat its AST declarations and
// dependency topology as read-only while using its derived reverse indexes,
// identity indexes, SCCs, and schedule. Nodes and Components remain exported
// for compatibility, so mutation is not prevented by the type system;
// Validate reports structural/index/cache inconsistencies but does not repair
// reverse or identity indexes. Rebuild the graph after AST or topology edits.
type DependencyGraph struct {
	// version uniquely identifies this built snapshot within the process. It is
	// preserved by CloneSnapshot and changes on every fresh graph build.
	version uint64

	Nodes      map[*ast.SectionMember]*DependencyNode
	Components [][]*ast.SectionMember

	// reverseDependencies maps each dependency to its direct consumers. The
	// slices are source-ordered and built once with the graph.
	reverseDependencies map[*ast.SectionMember][]*ast.SectionMember
	identityMembers     map[MemberIdentity][]*ast.SectionMember
	memberIdentities    map[*ast.SectionMember]MemberIdentity
	dependencyOrder     [][]*ast.SectionMember
}

// Validate checks the structural integrity of the dependency graph and any
// materialized indexes or schedules. A nil receiver is considered an empty
// graph. AST declarations and edge source nodes remain externally owned.
//
// Validation is diagnostic, not a repair operation. In particular, it does
// not rebuild stale reverse/identity indexes. Callers that edit graph topology
// must rebuild the graph (or construct a fresh graph snapshot) before relying
// on indexed invalidation queries.
func (g *DependencyGraph) Validate() error {
	if g == nil {
		return nil
	}
	valid := make(map[*ast.SectionMember]struct{}, len(g.Nodes))
	for member, node := range g.Nodes {
		if member == nil {
			return fmt.Errorf("dependency graph contains a nil node key")
		}
		if node == nil {
			return fmt.Errorf("dependency graph node %q has a nil record", memberIdentityLabel(g, member))
		}
		valid[member] = struct{}{}
	}
	for member, node := range g.Nodes {
		if node == nil {
			continue
		}
		seen := make(map[*ast.SectionMember]struct{}, len(node.Dependencies))
		for _, dependency := range node.Dependencies {
			if dependency == nil {
				return fmt.Errorf("dependency graph node %q has a nil dependency", memberIdentityLabel(g, member))
			}
			if _, exists := valid[dependency]; !exists {
				return fmt.Errorf("dependency graph node %q references a member outside the graph", memberIdentityLabel(g, member))
			}
			if _, exists := seen[dependency]; exists {
				return fmt.Errorf("dependency graph node %q repeats a dependency", memberIdentityLabel(g, member))
			}
			seen[dependency] = struct{}{}
		}
		edgeTargets := make(map[*ast.SectionMember]struct{}, len(node.Dependencies))
		for edgeIndex, edge := range node.Edges {
			if edge.To == nil {
				return fmt.Errorf("dependency graph node %q edge %d has a nil target", memberIdentityLabel(g, member), edgeIndex)
			}
			if _, exists := valid[edge.To]; !exists {
				return fmt.Errorf("dependency graph node %q edge %d targets a member outside the graph", memberIdentityLabel(g, member), edgeIndex)
			}
			if _, exists := seen[edge.To]; !exists {
				return fmt.Errorf("dependency graph node %q edge %d is missing from compact dependencies", memberIdentityLabel(g, member), edgeIndex)
			}
			if edge.From == nil {
				return fmt.Errorf("dependency graph node %q edge %d has a nil source", memberIdentityLabel(g, member), edgeIndex)
			}
			edgeTargets[edge.To] = struct{}{}
		}
		for dependency := range seen {
			if _, exists := edgeTargets[dependency]; !exists {
				return fmt.Errorf("dependency graph node %q compact dependency has no occurrence edge", memberIdentityLabel(g, member))
			}
		}
	}
	if g.reverseDependencies != nil {
		expected := buildReverseDependencyIndex(g)
		hasEdges := false
		for _, dependents := range expected {
			if len(dependents) != 0 {
				hasEdges = true
				break
			}
		}
		if !hasEdges {
			// Edge-free graphs may retain nil or empty reverse-index entries
			// for members that never participate in an edge.
			for dependency, got := range g.reverseDependencies {
				if dependency == nil {
					continue
				}
				if len(got) != 0 {
					return fmt.Errorf("reverse dependency index entry is missing or has incorrect length")
				}
			}
		} else {
			if len(expected) != len(g.reverseDependencies) {
				return fmt.Errorf("reverse dependency index has %d keys; expected %d", len(g.reverseDependencies), len(expected))
			}
			for dependency, want := range expected {
				got, exists := g.reverseDependencies[dependency]
				if !exists || len(got) != len(want) {
					return fmt.Errorf("reverse dependency index entry is missing or has incorrect length")
				}
				for index := range want {
					if got[index] != want[index] {
						return fmt.Errorf("reverse dependency index entry is inconsistent")
					}
				}
			}
		}
	}
	if g.identityMembers != nil {
		for identity, members := range g.identityMembers {
			seen := make(map[*ast.SectionMember]struct{}, len(members))
			for _, member := range members {
				if member == nil {
					return fmt.Errorf("identity index %s contains a nil member", identity)
				}
				if _, exists := valid[member]; !exists {
					return fmt.Errorf("identity index %s contains a member outside the graph", identity)
				}
				if _, exists := seen[member]; exists {
					return fmt.Errorf("identity index %s contains a duplicate member", identity)
				}
				seen[member] = struct{}{}
				if g.memberIdentities != nil {
					if actual, exists := g.memberIdentities[member]; !exists || actual != identity {
						return fmt.Errorf("identity indexes disagree for member in %s", identity)
					}
				}
			}
		}
	}
	if g.memberIdentities != nil {
		for member, identity := range g.memberIdentities {
			if _, exists := valid[member]; !exists {
				return fmt.Errorf("reverse identity index contains a member outside the graph")
			}
			if g.identityMembers != nil {
				found := false
				for _, candidate := range g.identityMembers[identity] {
					if candidate == member {
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("reverse identity index has no matching forward entry")
				}
			}
		}
	}
	expectedComponents := stronglyConnectedComponents(g)
	if g.Components != nil {
		if !dependencyComponentsCoverGraph(g, g.Components) {
			return fmt.Errorf("strongly connected component partition does not cover graph nodes exactly once")
		}
		if !dependencyPartitionsEqual(expectedComponents, g.Components) {
			return fmt.Errorf("stored strongly connected components do not match graph topology")
		}
	}
	if g.dependencyOrder != nil {
		if !dependencyScheduleCoversGraph(g, g.dependencyOrder) {
			return fmt.Errorf("dependency schedule does not cover graph nodes exactly once")
		}
		if !dependencyPartitionsEqual(expectedComponents, g.dependencyOrder) {
			return fmt.Errorf("dependency schedule splits or merges strongly connected components")
		}
		position := make(map[*ast.SectionMember]int, len(valid))
		for componentIndex, component := range g.dependencyOrder {
			for _, member := range component {
				position[member] = componentIndex
			}
		}
		for consumer, node := range g.Nodes {
			for _, dependency := range node.Dependencies {
				if position[dependency] > position[consumer] {
					return fmt.Errorf("dependency schedule places a consumer before its dependency")
				}
			}
		}
	}
	return nil
}

func memberIdentityLabel(graph *DependencyGraph, member *ast.SectionMember) string {
	if identity, ok := graph.memberIdentities[member]; ok {
		return identity.String()
	}
	return "<unknown>"
}

// CloneSnapshot returns an independent snapshot of the graph's topology and
// indexes. AST declarations and edge source nodes remain shared read-only
// references; all graph maps, nodes, adjacency slices, SCCs, and schedules are
// copied. The clone therefore owns its mutable graph containers independently.
// CloneSnapshot copies all graph-owned mutable containers and node records.
// AST declaration pointers, dependency targets, and edge-source AST pointers
// are intentionally shared with the source snapshot. They must therefore be
// treated as immutable and kept alive for the lifetime of either snapshot.
// Mutating the returned graph's own containers does not mutate the source
// graph; this method is not a deep clone of the AST or a topology-edit API.
func (g *DependencyGraph) CloneSnapshot() *DependencyGraph {
	if g == nil {
		return nil
	}
	clone := &DependencyGraph{version: g.version}
	if g.Nodes != nil {
		clone.Nodes = make(map[*ast.SectionMember]*DependencyNode, len(g.Nodes))
	}
	for member, node := range g.Nodes {
		if node == nil {
			clone.Nodes[member] = nil
			continue
		}
		clone.Nodes[member] = &DependencyNode{
			Member:       node.Member,
			Dependencies: cloneMemberSlice(node.Dependencies),
			Edges:        cloneDependencyEdges(node.Edges),
		}
	}
	if g.reverseDependencies != nil {
		clone.reverseDependencies = make(map[*ast.SectionMember][]*ast.SectionMember, len(g.reverseDependencies))
		for member, dependents := range g.reverseDependencies {
			clone.reverseDependencies[member] = cloneMemberSlice(dependents)
		}
	}
	if g.identityMembers != nil {
		clone.identityMembers = make(map[MemberIdentity][]*ast.SectionMember, len(g.identityMembers))
		for identity, members := range g.identityMembers {
			clone.identityMembers[identity] = cloneMemberSlice(members)
		}
	}
	if g.memberIdentities != nil {
		clone.memberIdentities = make(map[*ast.SectionMember]MemberIdentity, len(g.memberIdentities))
		for member, identity := range g.memberIdentities {
			clone.memberIdentities[member] = identity
		}
	}
	clone.Components = cloneDependencyOrder(g.Components)
	clone.dependencyOrder = cloneDependencyOrder(g.dependencyOrder)
	return clone
}

// MemberIdentity is the stable logical identity of a section member across
// reparses. Names are decoded, case-sensitive M identifiers.
type MemberIdentity struct {
	Section string
	Member  string
}

// String returns a human-readable representation of the identity.
func (identity MemberIdentity) String() string {
	return strconv.Quote(identity.Section) + "!" + strconv.Quote(identity.Member)
}

// DependencyNode is one member and its outgoing dependency edges.
type DependencyNode struct {
	Member       *ast.SectionMember
	Dependencies []*ast.SectionMember
	Edges        []DependencyEdge
}

// DependencyEdge preserves the source expression that introduced a dependency.
// Explicit is true for a Section!Member reference.
type DependencyEdge struct {
	From     ast.Node
	To       *ast.SectionMember
	Explicit bool
	// Kind identifies whether the occurrence is used as a value or a type.
	// A declaration may contain both kinds of edges to one target.
	Kind MemberDependencyKind
}

// CyclicComponents returns detached strongly connected components that contain
// a cycle. The outer and inner slices are owned by the caller; AST member
// pointers remain shared with the graph. A one-member component is cyclic only
// when the member depends on itself.
func (g *DependencyGraph) CyclicComponents() [][]*ast.SectionMember {
	if g == nil {
		return nil
	}
	if !dependencyComponentsMatchGraph(g, g.Components) {
		g.Components = stronglyConnectedComponents(g)
		g.dependencyOrder = nil
	}
	var cycles [][]*ast.SectionMember
	for _, component := range g.Components {
		if len(component) == 0 {
			continue
		}
		valid := true
		for _, member := range component {
			if member == nil || g.Nodes[member] == nil {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if len(component) > 1 {
			cycles = append(cycles, cloneMemberSlice(component))
			continue
		}
		member := component[0]
		for _, dependency := range g.Nodes[member].Dependencies {
			if dependency == member {
				cycles = append(cycles, cloneMemberSlice(component))
				break
			}
		}
	}
	return cycles
}

// BuildDependencyGraph creates a member dependency graph from name-resolution
// bindings. References that resolve to let bindings or parameters are not
// mistaken for section members; references inside their initializers/bodies
// still contribute edges when they resolve to section members.
func BuildDependencyGraph(program *ast.Program, resolution *Resolution) *DependencyGraph {
	if program == nil {
		return BuildDependencyGraphFromModel(nil, resolution)
	}
	model := (*SemanticModel)(nil)
	if resolution != nil {
		model = resolution.Model
	}
	if model == nil {
		model = BuildSemanticModel(program)
	}
	return BuildDependencyGraphFromModel(model, resolution)
}

// BuildDependencyGraphFromModel builds the dependency graph from the shared
// declaration model. Resolution supplies occurrence-level name bindings;
// the model supplies the authoritative set of member declarations.
func BuildDependencyGraphFromModel(model *SemanticModel, resolution *Resolution) *DependencyGraph {
	graph := &DependencyGraph{version: dependencySnapshotSequence.Add(1), Nodes: make(map[*ast.SectionMember]*DependencyNode)}
	if model == nil || model.Program == nil || resolution == nil {
		return graph
	}
	program := model.Program
	graph.identityMembers = make(map[MemberIdentity][]*ast.SectionMember)
	graph.memberIdentities = make(map[*ast.SectionMember]MemberIdentity)
	for _, section := range program.Sections {
		if section == nil {
			continue
		}
		sectionName := ""
		if section.Name != nil {
			sectionName = section.Name.Name
		}
		for _, member := range section.Members {
			if member != nil {
				graph.Nodes[member] = &DependencyNode{Member: member}
				if member.Name != nil && sectionName != "" {
					identity := MemberIdentity{Section: sectionName, Member: member.Name.Name}
					graph.identityMembers[identity] = append(graph.identityMembers[identity], member)
					graph.memberIdentities[member] = identity
				}
			}
		}
	}
	for source := range graph.Nodes {
		seen := make(map[*ast.SectionMember]struct{})
		collectBoundDependencies(source.Value, source, resolution, seen)
		graph.Nodes[source].Edges = collectDependencyEdges(source.Value, resolution)
		dependencies := make([]*ast.SectionMember, 0, len(seen))
		for dependency := range seen {
			dependencies = append(dependencies, dependency)
		}
		sort.Slice(dependencies, func(i, j int) bool {
			a, b := dependencies[i].GetSpan().Start.Offset, dependencies[j].GetSpan().Start.Offset
			return a < b
		})
		graph.Nodes[source].Dependencies = dependencies
	}
	graph.reverseDependencies = buildReverseDependencyIndex(graph)
	graph.Components = stronglyConnectedComponents(graph)
	graph.dependencyOrder = graph.computeDependencyOrder()
	return graph
}

func collectBoundDependencies(expr ast.Expr, source *ast.SectionMember, resolution *Resolution, found map[*ast.SectionMember]struct{}) {
	if expr == nil {
		return
	}
	if identifier, ok := expr.(*ast.Identifier); ok {
		if symbol := resolution.Bindings[identifier]; symbol != nil {
			if target, ok := symbol.Declaration.(*ast.SectionMember); ok && target != source {
				found[target] = struct{}{}
			} else if target == source {
				found[target] = struct{}{}
			}
		}
		return
	}
	switch node := expr.(type) {
	case *ast.ParenthesizedExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
	case *ast.LetExpr:
		for _, binding := range node.Bindings {
			if binding != nil {
				collectBoundDependencies(binding.Value, source, resolution, found)
			}
		}
		collectBoundDependencies(node.In, source, resolution, found)
	case *ast.IfExpr:
		collectBoundDependencies(node.Condition, source, resolution, found)
		collectBoundDependencies(node.Then, source, resolution, found)
		collectBoundDependencies(node.Else, source, resolution, found)
	case *ast.UnaryExpr:
		collectBoundDependencies(node.Operand, source, resolution, found)
	case *ast.BinaryExpr:
		collectBoundDependencies(node.Left, source, resolution, found)
		collectBoundDependencies(node.Right, source, resolution, found)
	case *ast.AsExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
		collectBoundTypeDependencies(node.Type, source, resolution, found)
	case *ast.IsExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
		collectBoundTypeDependencies(node.Type, source, resolution, found)
	case *ast.TypeValueExpr:
		collectBoundTypeDependencies(node.Type, source, resolution, found)
	case *ast.MetadataExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
		collectBoundDependencies(node.Metadata, source, resolution, found)
	case *ast.EachExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
	case *ast.FunctionExpr:
		collectBoundTypeDependencies(node.ReturnType, source, resolution, found)
		for _, parameter := range node.Parameters {
			if parameter != nil {
				collectBoundTypeDependencies(parameter.Type, source, resolution, found)
			}
		}
		collectBoundDependencies(node.Body, source, resolution, found)
	case *ast.InvokeExpr:
		collectBoundDependencies(node.Function, source, resolution, found)
		for _, argument := range node.Arguments {
			if argument != nil {
				collectBoundDependencies(argument.Value, source, resolution, found)
			}
		}
	case *ast.FieldAccessExpr:
		collectBoundDependencies(node.Target, source, resolution, found)
	case *ast.ProjectionExpr:
		collectBoundDependencies(node.Target, source, resolution, found)
	case *ast.ItemAccessExpr:
		collectBoundDependencies(node.Target, source, resolution, found)
		collectBoundDependencies(node.Item, source, resolution, found)
	case *ast.ListExpr:
		for _, item := range node.Items {
			collectBoundDependencies(item, source, resolution, found)
		}
	case *ast.ListRangeExpr:
		collectBoundDependencies(node.Start, source, resolution, found)
		collectBoundDependencies(node.End, source, resolution, found)
	case *ast.SectionAccessExpr:
		if symbol := resolution.Bindings[node.Member]; symbol != nil {
			if target, ok := symbol.Declaration.(*ast.SectionMember); ok {
				found[target] = struct{}{}
			}
		}
	case *ast.RecordExpr:
		for _, field := range node.Fields {
			if field != nil {
				collectBoundDependencies(field.Value, source, resolution, found)
			}
		}
	case *ast.ErrorExpr:
		collectBoundDependencies(node.Reason, source, resolution, found)
	case *ast.TryExpr:
		collectBoundDependencies(node.Expression, source, resolution, found)
		collectBoundDependencies(node.Otherwise, source, resolution, found)
		if node.Catch != nil {
			collectBoundDependencies(node.Catch, source, resolution, found)
		}
	}
}

func collectBoundTypeDependencies(typ ast.TypeExpr, source *ast.SectionMember, resolution *Resolution, found map[*ast.SectionMember]struct{}) {
	switch node := typ.(type) {
	case *ast.TypeFromExpression:
		collectBoundDependencies(node.Expression, source, resolution, found)
	case *ast.NullableType:
		collectBoundTypeDependencies(node.Inner, source, resolution, found)
	case *ast.ListType:
		collectBoundTypeDependencies(node.Item, source, resolution, found)
	case *ast.RecordType:
		for _, field := range node.Fields {
			if field != nil {
				collectBoundTypeDependencies(field.Type, source, resolution, found)
			}
		}
	case *ast.FunctionType:
		for _, parameter := range node.Parameters {
			if parameter != nil {
				collectBoundTypeDependencies(parameter.Type, source, resolution, found)
			}
		}
		collectBoundTypeDependencies(node.Return, source, resolution, found)
	case *ast.TableType:
		collectBoundTypeDependencies(node.Row, source, resolution, found)
	}
}

func stronglyConnectedComponents(graph *DependencyGraph) [][]*ast.SectionMember {
	if graph == nil || len(graph.Nodes) == 0 {
		return nil
	}
	index := 0
	indices := make(map[*ast.SectionMember]int)
	lowlink := make(map[*ast.SectionMember]int)
	onStack := make(map[*ast.SectionMember]bool)
	var stack []*ast.SectionMember
	var components [][]*ast.SectionMember
	var visit func(*ast.SectionMember)
	visit = func(member *ast.SectionMember) {
		index++
		indices[member], lowlink[member] = index, index
		stack = append(stack, member)
		onStack[member] = true
		node := graph.Nodes[member]
		if node != nil {
			for _, dependency := range node.Dependencies {
				// Only traverse edges whose target is a valid node in this
				// snapshot. Dangling and nil targets are ignored.
				if dependency == nil || graph.Nodes[dependency] == nil {
					continue
				}
				if _, visited := indices[dependency]; !visited {
					visit(dependency)
					if lowlink[dependency] < lowlink[member] {
						lowlink[member] = lowlink[dependency]
					}
				} else if onStack[dependency] && indices[dependency] < lowlink[member] {
					lowlink[member] = indices[dependency]
				}
			}
		}
		if lowlink[member] == indices[member] {
			var component []*ast.SectionMember
			for {
				last := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[last] = false
				component = append(component, last)
				if last == member {
					break
				}
			}
			sort.Slice(component, func(i, j int) bool {
				return component[i].GetSpan().Start.Offset < component[j].GetSpan().Start.Offset
			})
			components = append(components, component)
		}
	}
	for member, node := range graph.Nodes {
		if member == nil || node == nil {
			continue
		}
		if _, visited := indices[member]; !visited {
			visit(member)
		}
	}
	sort.Slice(components, func(i, j int) bool {
		return components[i][0].GetSpan().Start.Offset < components[j][0].GetSpan().Start.Offset
	})
	return components
}

// collectDependencyEdges retains each reference occurrence, including repeated
// references to the same declaration. The compact Dependencies slice remains
// deduplicated for graph algorithms.
func collectDependencyEdges(expr ast.Expr, resolution *Resolution) []DependencyEdge {
	var edges []DependencyEdge
	var visit func(ast.Expr, MemberDependencyKind)
	visit = func(current ast.Expr, kind MemberDependencyKind) {
		if current == nil {
			return
		}
		if id, ok := current.(*ast.Identifier); ok {
			if symbol := resolution.Bindings[id]; symbol != nil {
				if target, ok := symbol.Declaration.(*ast.SectionMember); ok {
					edges = append(edges, DependencyEdge{From: id, To: target, Kind: kind})
				}
			}
			return
		}
		switch node := current.(type) {
		case *ast.ParenthesizedExpr:
			visit(node.Expression, kind)
		case *ast.LetExpr:
			for _, binding := range node.Bindings {
				if binding != nil {
					visit(binding.Value, kind)
				}
			}
			visit(node.In, kind)
		case *ast.IfExpr:
			visit(node.Condition, kind)
			visit(node.Then, kind)
			visit(node.Else, kind)
		case *ast.UnaryExpr:
			visit(node.Operand, kind)
		case *ast.BinaryExpr:
			visit(node.Left, kind)
			visit(node.Right, kind)
		case *ast.AsExpr:
			visit(node.Expression, kind)
			visitTypeEdges(node.Type, func(expression ast.Expr) { visit(expression, MemberDependencyType) })
		case *ast.IsExpr:
			visit(node.Expression, kind)
			visitTypeEdges(node.Type, func(expression ast.Expr) { visit(expression, MemberDependencyType) })
		case *ast.TypeValueExpr:
			visitTypeEdges(node.Type, func(expression ast.Expr) { visit(expression, MemberDependencyType) })
		case *ast.MetadataExpr:
			visit(node.Expression, kind)
			visit(node.Metadata, kind)
		case *ast.EachExpr:
			visit(node.Expression, kind)
		case *ast.FunctionExpr:
			visitTypeEdges(node.ReturnType, func(expression ast.Expr) { visit(expression, MemberDependencyType) })
			for _, parameter := range node.Parameters {
				if parameter != nil {
					visitTypeEdges(parameter.Type, func(expression ast.Expr) { visit(expression, MemberDependencyType) })
				}
			}
			visit(node.Body, kind)
		case *ast.InvokeExpr:
			visit(node.Function, kind)
			for _, argument := range node.Arguments {
				if argument != nil {
					visit(argument.Value, kind)
				}
			}
		case *ast.FieldAccessExpr:
			visit(node.Target, kind)
		case *ast.ProjectionExpr:
			visit(node.Target, kind)
		case *ast.ItemAccessExpr:
			visit(node.Target, kind)
			visit(node.Item, kind)
		case *ast.ListExpr:
			for _, item := range node.Items {
				visit(item, kind)
			}
		case *ast.ListRangeExpr:
			visit(node.Start, kind)
			visit(node.End, kind)
		case *ast.SectionAccessExpr:
			if symbol := resolution.Bindings[node.Member]; symbol != nil {
				if target, ok := symbol.Declaration.(*ast.SectionMember); ok {
					edges = append(edges, DependencyEdge{From: node, To: target, Explicit: true, Kind: kind})
				}
			}
		case *ast.RecordExpr:
			for _, field := range node.Fields {
				if field != nil {
					visit(field.Value, kind)
				}
			}
		case *ast.ErrorExpr:
			visit(node.Reason, kind)
		case *ast.TryExpr:
			visit(node.Expression, kind)
			visit(node.Otherwise, kind)
			if node.Catch != nil {
				visit(node.Catch, kind)
			}
		}
	}
	visit(expr, MemberDependencyValue)
	return edges
}

// visitTypeEdges dispatches type-expression leaves that may reference section
// members through first-class type values.
func visitTypeEdges(typ ast.TypeExpr, visit func(ast.Expr)) {
	switch node := typ.(type) {
	case *ast.TypeFromExpression:
		visit(node.Expression)
	case *ast.NullableType:
		visitTypeEdges(node.Inner, visit)
	case *ast.ListType:
		visitTypeEdges(node.Item, visit)
	case *ast.RecordType:
		for _, field := range node.Fields {
			if field != nil {
				visitTypeEdges(field.Type, visit)
			}
		}
	case *ast.FunctionType:
		for _, parameter := range node.Parameters {
			if parameter != nil {
				visitTypeEdges(parameter.Type, visit)
			}
		}
		visitTypeEdges(node.Return, visit)
	case *ast.TableType:
		visitTypeEdges(node.Row, visit)
	}
}

// buildReverseDependencyIndex constructs the reverse adjacency lists in one
// pass over the deduplicated forward edges.
func buildReverseDependencyIndex(graph *DependencyGraph) map[*ast.SectionMember][]*ast.SectionMember {
	reverse := make(map[*ast.SectionMember][]*ast.SectionMember, len(graph.Nodes))
	for consumer, node := range graph.Nodes {
		if consumer == nil || node == nil {
			continue
		}
		for _, dependency := range node.Dependencies {
			if dependency != nil {
				reverse[dependency] = append(reverse[dependency], consumer)
			}
		}
	}
	for dependency := range reverse {
		sort.Slice(reverse[dependency], func(i, j int) bool {
			return reverse[dependency][i].GetSpan().Start.Offset < reverse[dependency][j].GetSpan().Start.Offset
		})
	}
	return reverse
}

// DependentsOf returns the members whose evaluation directly depends on the
// supplied member. The returned slice is detached from the graph's index.
func (g *DependencyGraph) DependentsOf(member *ast.SectionMember) []*ast.SectionMember {
	if g == nil || member == nil {
		return nil
	}
	if g.reverseDependencies != nil {
		var dependents []*ast.SectionMember
		seen := make(map[*ast.SectionMember]struct{}, len(g.reverseDependencies[member]))
		for _, candidate := range g.reverseDependencies[member] {
			if candidate == nil || g.Nodes[candidate] == nil {
				continue
			}
			if _, exists := seen[candidate]; exists {
				continue
			}
			seen[candidate] = struct{}{}
			dependents = append(dependents, candidate)
		}
		sort.Slice(dependents, func(i, j int) bool {
			return dependents[i].GetSpan().Start.Offset < dependents[j].GetSpan().Start.Offset
		})
		return dependents
	}

	// Preserve behavior for manually assembled DependencyGraph values that
	// predate or intentionally omit the reverse index.
	var dependents []*ast.SectionMember
	for candidate, node := range g.Nodes {
		if candidate == nil || node == nil {
			continue
		}
		for _, dependency := range node.Dependencies {
			if dependency == member {
				dependents = append(dependents, candidate)
				break
			}
		}
	}
	sort.Slice(dependents, func(i, j int) bool {
		return dependents[i].GetSpan().Start.Offset < dependents[j].GetSpan().Start.Offset
	})
	return dependents
}

// AffectedByChanges returns the transitive invalidation closure for changed
// section members. A changed dependency invalidates its direct consumers and
// all consumers further upstream. Changed members are included when they
// belong to this graph; unknown and nil members are ignored. The result is
// deterministic and each member appears at most once.
func (g *DependencyGraph) AffectedByChanges(changed ...*ast.SectionMember) []*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 || len(changed) == 0 {
		return nil
	}
	seen := make(map[*ast.SectionMember]struct{}, len(changed))
	queue := make([]*ast.SectionMember, 0, len(changed))
	for _, member := range changed {
		if member == nil || g.Nodes[member] == nil {
			continue
		}
		if _, exists := seen[member]; exists {
			continue
		}
		seen[member] = struct{}{}
		queue = append(queue, member)
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		dependents := g.reverseDependencies[queue[cursor]]
		if g.reverseDependencies == nil {
			dependents = g.DependentsOf(queue[cursor])
		}
		for _, dependent := range dependents {
			// Reverse indexes on manually assembled graphs may be stale or
			// malformed. Only enqueue members that still exist as valid nodes.
			if dependent == nil || g.Nodes[dependent] == nil {
				continue
			}
			if _, exists := seen[dependent]; exists {
				continue
			}
			seen[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}
	sort.Slice(queue, func(i, j int) bool {
		return queue[i].GetSpan().Start.Offset < queue[j].GetSpan().Start.Offset
	})
	return queue
}

// DependentsOfByKind returns direct consumers that reference member through
// at least one edge whose kind intersects kinds. Repeated occurrences are
// deduplicated and results retain source order.
func (g *DependencyGraph) DependentsOfByKind(member *ast.SectionMember, kinds MemberDependencyKind) []*ast.SectionMember {
	if g == nil || member == nil || kinds == 0 {
		return nil
	}
	var dependents []*ast.SectionMember
	seen := make(map[*ast.SectionMember]struct{})
	for consumer, node := range g.Nodes {
		if consumer == nil || node == nil {
			continue
		}
		for _, edge := range node.Edges {
			if edge.To == member && edge.Kind&kinds != 0 {
				if _, exists := seen[consumer]; !exists {
					seen[consumer] = struct{}{}
					dependents = append(dependents, consumer)
				}
				break
			}
		}
	}
	sort.Slice(dependents, func(i, j int) bool {
		return dependents[i].GetSpan().Start.Offset < dependents[j].GetSpan().Start.Offset
	})
	return dependents
}

// AffectedByChangesByKind returns the transitive invalidation closure using
// only dependency edges that intersect kinds. Changed members themselves are
// included when present; nil and unknown members are ignored.
func (g *DependencyGraph) AffectedByChangesByKind(kinds MemberDependencyKind, changed ...*ast.SectionMember) []*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 || kinds == 0 || len(changed) == 0 {
		return nil
	}
	seen := make(map[*ast.SectionMember]struct{}, len(changed))
	queue := make([]*ast.SectionMember, 0, len(changed))
	for _, member := range changed {
		if member == nil || g.Nodes[member] == nil {
			continue
		}
		if _, exists := seen[member]; exists {
			continue
		}
		seen[member] = struct{}{}
		queue = append(queue, member)
	}
	// Build the filtered reverse index once. Calling DependentsOfByKind for
	// every visited node would rescan the complete graph at each BFS step.
	reverse := make(map[*ast.SectionMember]map[*ast.SectionMember]MemberDependencyKind)
	for consumer, node := range g.Nodes {
		if consumer == nil || node == nil {
			continue
		}
		for _, edge := range node.Edges {
			if edge.To == nil || edge.Kind&kinds == 0 {
				continue
			}
			if reverse[edge.To] == nil {
				reverse[edge.To] = make(map[*ast.SectionMember]MemberDependencyKind)
			}
			reverse[edge.To][consumer] |= edge.Kind
		}
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		for dependent := range reverse[queue[cursor]] {
			if _, exists := seen[dependent]; exists {
				continue
			}
			seen[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}
	sort.Slice(queue, func(i, j int) bool {
		return queue[i].GetSpan().Start.Offset < queue[j].GetSpan().Start.Offset
	})
	return queue
}

// MembersWithIdentity returns all declarations matching identity. Multiple
// results are possible for invalid programs containing duplicate declarations.
// The returned slice is detached from the graph's internal index.
func (g *DependencyGraph) MembersWithIdentity(identity MemberIdentity) []*ast.SectionMember {
	if g == nil || g.identityMembers == nil {
		return nil
	}
	members := g.identityMembers[identity]
	if len(members) == 0 {
		return nil
	}
	valid := make([]*ast.SectionMember, 0, len(members))
	seen := make(map[*ast.SectionMember]struct{}, len(members))
	for _, member := range members {
		if member == nil || g.Nodes[member] == nil {
			continue
		}
		if _, exists := seen[member]; exists {
			continue
		}
		seen[member] = struct{}{}
		valid = append(valid, member)
	}
	return valid
}

// IdentityCount returns the number of declarations matching identity without
// allocating a detached member slice. Callers that only need uniqueness or
// existence should prefer this over MembersWithIdentity.
func (g *DependencyGraph) IdentityCount(identity MemberIdentity) int {
	if g == nil || g.identityMembers == nil {
		return 0
	}
	count := 0
	seen := make(map[*ast.SectionMember]struct{}, len(g.identityMembers[identity]))
	for _, member := range g.identityMembers[identity] {
		if member == nil || g.Nodes[member] == nil {
			continue
		}
		if _, exists := seen[member]; exists {
			continue
		}
		seen[member] = struct{}{}
		count++
	}
	return count
}

// AffectedByIdentities resolves stable member identities in this graph and
// returns their transitive reverse-dependency closure. This lets an editor
// carry changed-member identities from an older parse into a newly built graph.
func (g *DependencyGraph) AffectedByIdentities(changed ...MemberIdentity) []*ast.SectionMember {
	if g == nil || len(changed) == 0 {
		return nil
	}
	members := make([]*ast.SectionMember, 0, len(changed))
	seen := make(map[*ast.SectionMember]struct{}, len(changed))
	for _, identity := range changed {
		for _, member := range g.MembersWithIdentity(identity) {
			if _, exists := seen[member]; exists {
				continue
			}
			seen[member] = struct{}{}
			members = append(members, member)
		}
	}
	return g.AffectedByChanges(members...)
}

// IdentityOf returns the stable identity assigned to member while building
// this graph. It is useful for carrying an edit from an old AST into a new parse.
func (g *DependencyGraph) IdentityOf(member *ast.SectionMember) (MemberIdentity, bool) {
	if g == nil || member == nil || g.Nodes[member] == nil {
		return MemberIdentity{}, false
	}
	identity, exists := g.memberIdentities[member]
	return identity, exists
}

// DependencyOrder returns strongly connected components in dependency-first
// topological order. Members inside one component are mutually reachable and
// must remain a unit for scheduling; a cyclic component is not itself an error.
// Among components that are simultaneously ready, source order is preserved.
func (g *DependencyGraph) DependencyOrder() [][]*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 {
		return nil
	}
	expectedComponents := stronglyConnectedComponents(g)
	order := g.dependencyOrder
	if !dependencyScheduleMatchesGraph(g, order, expectedComponents) {
		g.Components = expectedComponents
		order = g.computeDependencyOrder()
		g.dependencyOrder = cloneDependencyOrder(order)
	}
	// A cached schedule that was still topologically valid may have diverged
	// from the canonical source-ordered schedule after a same-membership
	// topology change (for example, when a dependency edge is removed).
	canonical := g.computeDependencyOrder()
	if !dependencySchedulesEqual(order, canonical) {
		g.Components = expectedComponents
		order = canonical
		g.dependencyOrder = cloneDependencyOrder(order)
	}
	return cloneDependencyOrder(order)
}

// dependencyScheduleMatchesGraph verifies both the SCC partition and the
// dependency-before-consumer ordering against the graph's current topology.
func dependencyScheduleMatchesGraph(graph *DependencyGraph, order, expectedComponents [][]*ast.SectionMember) bool {
	if !dependencyScheduleCoversGraph(graph, order) || !dependencyPartitionsEqual(expectedComponents, order) {
		return false
	}
	position := make(map[*ast.SectionMember]int)
	for componentIndex, component := range order {
		for _, member := range component {
			position[member] = componentIndex
		}
	}
	for consumer, node := range graph.Nodes {
		if consumer == nil || node == nil {
			continue
		}
		consumerPosition, exists := position[consumer]
		if !exists {
			return false
		}
		for _, dependency := range node.Dependencies {
			dependencyPosition, exists := position[dependency]
			if exists && dependencyPosition != consumerPosition && dependencyPosition >= consumerPosition {
				return false
			}
		}
	}
	return true
}

// dependencyComponentsMatchGraph checks whether a cached SCC partition still
// describes the current forward dependency topology.
func dependencyComponentsMatchGraph(graph *DependencyGraph, components [][]*ast.SectionMember) bool {
	if !dependencyComponentsCoverGraph(graph, components) {
		return false
	}
	return dependencyPartitionsEqual(stronglyConnectedComponents(graph), components)
}

func dependencySchedulesEqual(left, right [][]*ast.SectionMember) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if len(left[index]) != len(right[index]) {
			return false
		}
		for memberIndex := range left[index] {
			if left[index][memberIndex] != right[index][memberIndex] {
				return false
			}
		}
	}
	return true
}

// dependencyScheduleCoversGraph reports whether a cached schedule contains
// every valid graph member exactly once and contains no invalid member.
func dependencyScheduleCoversGraph(graph *DependencyGraph, order [][]*ast.SectionMember) bool {
	if graph == nil {
		return len(order) == 0
	}
	validCount := 0
	for member, node := range graph.Nodes {
		if member != nil && node != nil {
			validCount++
		}
	}
	if validCount == 0 {
		return len(order) == 0
	}
	seen := make(map[*ast.SectionMember]struct{}, validCount)
	for _, component := range order {
		if len(component) == 0 {
			return false
		}
		for _, member := range component {
			if member == nil || graph.Nodes[member] == nil {
				return false
			}
			if _, exists := seen[member]; exists {
				return false
			}
			seen[member] = struct{}{}
		}
	}
	return len(seen) == validCount
}

// dependencyPartitionsEqual compares SCC membership independently of the
// order in which components are listed or members are stored within them.
func dependencyPartitionsEqual(expected, actual [][]*ast.SectionMember) bool {
	if len(expected) != len(actual) {
		return false
	}
	expectedToActual := make(map[int]int)
	actualToExpected := make(map[int]int)
	expectedComponent := make(map[*ast.SectionMember]int)
	actualComponent := make(map[*ast.SectionMember]int)
	for index, component := range expected {
		for _, member := range component {
			expectedComponent[member] = index
		}
	}
	for index, component := range actual {
		for _, member := range component {
			actualComponent[member] = index
		}
	}
	if len(expectedComponent) != len(actualComponent) {
		return false
	}
	for member, expectedIndex := range expectedComponent {
		actualIndex, exists := actualComponent[member]
		if !exists {
			return false
		}
		if mapped, exists := expectedToActual[expectedIndex]; exists && mapped != actualIndex {
			return false
		}
		if mapped, exists := actualToExpected[actualIndex]; exists && mapped != expectedIndex {
			return false
		}
		expectedToActual[expectedIndex] = actualIndex
		actualToExpected[actualIndex] = expectedIndex
	}
	return true
}

// dependencyComponentsCoverGraph validates the cached SCC partition's
// membership. It does not attempt to prove that each component is strongly
// connected; graph topology is expected to remain immutable after construction.
func dependencyComponentsCoverGraph(graph *DependencyGraph, components [][]*ast.SectionMember) bool {
	if graph == nil {
		return len(components) == 0
	}
	validCount := 0
	for member, node := range graph.Nodes {
		if member != nil && node != nil {
			validCount++
		}
	}
	if validCount == 0 {
		return len(components) == 0
	}
	seen := make(map[*ast.SectionMember]struct{}, validCount)
	for _, component := range components {
		if len(component) == 0 {
			return false
		}
		for _, member := range component {
			if member == nil || graph.Nodes[member] == nil {
				return false
			}
			if _, exists := seen[member]; exists {
				return false
			}
			seen[member] = struct{}{}
		}
	}
	return len(seen) == validCount
}

// computeDependencyOrder builds the dependency-first SCC schedule. Graphs
// produced by BuildDependencyGraphFromModel compute this once during creation;
// manually assembled graphs retain the on-demand fallback.
func (g *DependencyGraph) computeDependencyOrder() [][]*ast.SectionMember {
	if g == nil || len(g.Nodes) == 0 {
		return nil
	}
	components := g.Components
	if !dependencyComponentsMatchGraph(g, components) {
		components = stronglyConnectedComponents(g)
	}
	componentOf := make(map[*ast.SectionMember]int, len(g.Nodes))
	for index, component := range components {
		for _, member := range component {
			componentOf[member] = index
		}
	}
	outgoing := make([][]int, len(components))
	indegree := make([]int, len(components))
	for consumer, node := range g.Nodes {
		consumerComponent, exists := componentOf[consumer]
		if !exists || node == nil {
			continue
		}
		for _, dependency := range node.Dependencies {
			dependencyComponent, exists := componentOf[dependency]
			if !exists || dependencyComponent == consumerComponent {
				continue
			}
			outgoing[dependencyComponent] = append(outgoing[dependencyComponent], consumerComponent)
			indegree[consumerComponent]++
		}
	}
	offsets := make([]int, len(components))
	for index, component := range components {
		offsets[index] = int(^uint(0) >> 1)
		if len(component) != 0 && component[0] != nil {
			offsets[index] = component[0].GetSpan().Start.Offset
		}
	}
	ready := &dependencyComponentQueue{offsets: offsets}
	for index, degree := range indegree {
		if degree == 0 {
			heap.Push(ready, index)
		}
	}
	order := make([][]*ast.SectionMember, 0, len(components))
	for ready.Len() != 0 {
		current := heap.Pop(ready).(int)
		order = append(order, append([]*ast.SectionMember(nil), components[current]...))
		for _, dependent := range outgoing[current] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				heap.Push(ready, dependent)
			}
		}
	}
	return order
}

func cloneMemberSlice(members []*ast.SectionMember) []*ast.SectionMember {
	if members == nil {
		return nil
	}
	return append(make([]*ast.SectionMember, 0, len(members)), members...)
}

func cloneDependencyEdges(edges []DependencyEdge) []DependencyEdge {
	if edges == nil {
		return nil
	}
	return append(make([]DependencyEdge, 0, len(edges)), edges...)
}

func cloneDependencyOrder(order [][]*ast.SectionMember) [][]*ast.SectionMember {
	if order == nil {
		return nil
	}
	cloned := make([][]*ast.SectionMember, len(order))
	for index, component := range order {
		cloned[index] = cloneMemberSlice(component)
	}
	return cloned
}

// dependencyComponentQueue is a min-heap ordered by each SCC's first source
// position, with component index as a deterministic tie-breaker.
type dependencyComponentQueue struct {
	indices []int
	offsets []int
}

func (q dependencyComponentQueue) Len() int { return len(q.indices) }
func (q dependencyComponentQueue) Less(i, j int) bool {
	left, right := q.indices[i], q.indices[j]
	if q.offsets[left] != q.offsets[right] {
		return q.offsets[left] < q.offsets[right]
	}
	return left < right
}
func (q dependencyComponentQueue) Swap(i, j int) {
	q.indices[i], q.indices[j] = q.indices[j], q.indices[i]
}
func (q *dependencyComponentQueue) Push(value any) { q.indices = append(q.indices, value.(int)) }
func (q *dependencyComponentQueue) Pop() any {
	last := len(q.indices) - 1
	value := q.indices[last]
	q.indices = q.indices[:last]
	return value
}

// SnapshotVersion returns the process-local identity of this graph snapshot.
// A freshly built graph receives a new non-zero version; CloneSnapshot
// preserves the version because it represents the same logical snapshot.
// A nil or manually assembled graph that was not created by the builder
// returns zero and cannot be used for version-based stale-plan detection.
func (g *DependencyGraph) SnapshotVersion() uint64 {
	if g == nil {
		return 0
	}
	return g.version
}
