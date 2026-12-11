package semantic

import "sort"

// RelationComponents returns the strongly connected components of the
// generic-variable subtype graph. Components and their members are sorted by
// variable name, and the returned slices do not alias constraint-set storage.
// A component with multiple members represents mutually recursive bounds.
//
// Vertices come from two sources: variables that carry evidence, including
// isolated ones with only bounds, and every relation endpoint. A variable that
// appears only as a supertype is a sink in the directed graph and must still be
// reported, which is why endpoints are registered from both sides.
func (s *GenericConstraintSet) RelationComponents() [][]string {
	if s == nil {
		return nil
	}
	adjacency := make(map[string][]string, len(s.variables))
	reverse := make(map[string][]string, len(s.variables))
	adjacencySets := make(map[string]map[string]struct{}, len(s.variables))
	reverseSets := make(map[string]map[string]struct{}, len(s.variables))
	for name := range s.variables {
		adjacency[name] = nil
		reverse[name] = nil
		adjacencySets[name] = make(map[string]struct{})
		reverseSets[name] = make(map[string]struct{})
	}
	for _, relation := range s.relations {
		// A relation-only variable must be a vertex too; registering both
		// endpoints keeps supertype-only variables from being dropped.
		if _, exists := adjacency[relation.Sub]; !exists {
			adjacency[relation.Sub] = nil
			adjacencySets[relation.Sub] = make(map[string]struct{})
		}
		if _, exists := adjacency[relation.Super]; !exists {
			adjacency[relation.Super] = nil
			adjacencySets[relation.Super] = make(map[string]struct{})
		}
		if _, exists := reverse[relation.Sub]; !exists {
			reverse[relation.Sub] = nil
			reverseSets[relation.Sub] = make(map[string]struct{})
		}
		if _, exists := reverse[relation.Super]; !exists {
			reverse[relation.Super] = nil
			reverseSets[relation.Super] = make(map[string]struct{})
		}
		if _, exists := adjacencySets[relation.Sub][relation.Super]; !exists {
			adjacencySets[relation.Sub][relation.Super] = struct{}{}
			adjacency[relation.Sub] = append(adjacency[relation.Sub], relation.Super)
		}
		if _, exists := reverseSets[relation.Super][relation.Sub]; !exists {
			reverseSets[relation.Super][relation.Sub] = struct{}{}
			reverse[relation.Super] = append(reverse[relation.Super], relation.Sub)
		}
	}
	names := make([]string, 0, len(adjacency))
	for name := range adjacency {
		names = append(names, name)
	}
	sort.Strings(names)
	for name := range adjacency {
		sort.Strings(adjacency[name])
		sort.Strings(reverse[name])
	}

	// Iterative Kosaraju traversal avoids recursion depth depending on user
	// supplied generic graph size.
	visited := make(map[string]bool, len(names))
	finishOrder := make([]string, 0, len(names))
	type frame struct {
		name string
		next int
	}
	for _, root := range names {
		if visited[root] {
			continue
		}
		visited[root] = true
		stack := []frame{{name: root}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			neighbors := adjacency[top.name]
			if top.next < len(neighbors) {
				next := neighbors[top.next]
				top.next++
				if !visited[next] {
					visited[next] = true
					stack = append(stack, frame{name: next})
				}
				continue
			}
			finishOrder = append(finishOrder, top.name)
			stack = stack[:len(stack)-1]
		}
	}

	clear(visited)
	components := make([][]string, 0, len(names))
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
		components = append(components, component)
	}
	sort.Slice(components, func(i, j int) bool {
		return components[i][0] < components[j][0]
	})
	return components
}

// CyclicRelationComponents returns only components containing mutually
// reachable variables. Self-relations are discarded by AddSubtypeRelation,
// so every returned component has at least two members.
func (s *GenericConstraintSet) CyclicRelationComponents() [][]string {
	components := s.RelationComponents()
	cycles := make([][]string, 0, len(components))
	for _, component := range components {
		if len(component) > 1 {
			cycles = append(cycles, component)
		}
	}
	return cycles
}

// relationTouchesVariable reports whether the variable is still an endpoint of
// at least one declared relation, i.e. whether it remains a graph vertex.
func (s *GenericConstraintSet) relationTouchesVariable(name string) bool {
	if s == nil {
		return false
	}
	for _, relation := range s.relations {
		if relation.Sub == name || relation.Super == name {
			return true
		}
	}
	return false
}

func appendUniqueString(values []string, candidate string) []string {
	for _, value := range values {
		if value == candidate {
			return values
		}
	}
	return append(values, candidate)
}
