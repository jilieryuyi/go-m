package runtime

import "fmt"

// TableLineageOutputSourcesOptions bounds reverse output-to-source traversal.
// MaxStates limits distinct (graph node, accumulated source path) states per
// output. MaxPaths limits distinct terminal source descriptors per output.
type TableLineageOutputSourcesOptions struct {
	MaxStates int
	MaxPaths  int
}

// DefaultTableLineageOutputSourcesOptions returns conservative limits for
// reverse lineage queries over externally supplied or unusually branching DAGs.
func DefaultTableLineageOutputSourcesOptions() TableLineageOutputSourcesOptions {
	return TableLineageOutputSourcesOptions{MaxStates: 250000, MaxPaths: 10000}
}

// SourcesDependingOnOutputsWithOptions resolves exact terminal source
// descriptors for selected output roots while bounding path expansion.
//
// Edge SourcePath segments are concatenated in output-to-source order, matching
// DependencyMatrix. Distinct routes to a shared terminal remain distinct when
// their accumulated paths differ. Results preserve output selector order and
// graph-node order; returned path slices are detached from the index.
func (i *TableLineageGraphIndex) SourcesDependingOnOutputsWithOptions(
	outputNames []string,
	options TableLineageOutputSourcesOptions,
) ([]TableLineageOutputSources, error) {
	if i == nil {
		return nil, fmt.Errorf("cannot query outputs on a nil lineage graph index")
	}
	if options.MaxStates <= 0 || options.MaxPaths <= 0 {
		return nil, fmt.Errorf("reverse lineage query limits must be positive")
	}

	type traversalState struct {
		position int
		path     []string
		pathKey  string
	}
	type visitKey struct {
		position int
		path     string
	}
	type sourceKey struct {
		planNodeID string
		columnName string
		path       string
	}

	result := make([]TableLineageOutputSources, 0, len(outputNames))
	selected := make(map[string]struct{}, len(outputNames))
	queue := make([]traversalState, 0, len(i.graph.Nodes))
	for _, name := range outputNames {
		if name == "" {
			return nil, fmt.Errorf("output name must not be empty")
		}
		if _, exists := selected[name]; exists {
			continue
		}
		rootID, exists := i.roots[name]
		if !exists {
			return nil, fmt.Errorf("unknown lineage output %q", name)
		}
		rootPosition, exists := i.positions[rootID]
		if !exists {
			return nil, fmt.Errorf("lineage output %q references unknown root node %q", name, rootID)
		}
		selected[name] = struct{}{}

		queue = queue[:0]
		visited := make(map[visitKey]struct{})
		root := traversalState{position: rootPosition}
		queue = append(queue, root)
		visited[visitKey{position: rootPosition}] = struct{}{}
		if len(visited) > options.MaxStates {
			return nil, fmt.Errorf("reverse lineage query for output %q exceeded maximum state count %d", name, options.MaxStates)
		}

		pathsByPosition := make(map[int]map[string][]string)
		pathOrderByPosition := make(map[int][]string)
		for head := 0; head < len(queue); head++ {
			current := queue[head]
			node := i.graph.Nodes[current.position]
			if node.Terminal {
				paths := pathsByPosition[current.position]
				if paths == nil {
					paths = make(map[string][]string)
					pathsByPosition[current.position] = paths
				}
				if _, exists := paths[current.pathKey]; !exists {
					pathOrderByPosition[current.position] = append(pathOrderByPosition[current.position], current.pathKey)
				}
				paths[current.pathKey] = current.path
			}
			for _, edge := range i.forward[node.ID] {
				next, found := i.positions[edge.To]
				if !found {
					continue
				}
				nextPath := current.path
				nextPathKey := current.pathKey
				if len(edge.SourcePath) > 0 {
					nextPath = make([]string, 0, len(current.path)+len(edge.SourcePath))
					nextPath = append(nextPath, current.path...)
					nextPath = append(nextPath, edge.SourcePath...)
					nextPathKey = lineageSourcePathKey(nextPath)
				}
				key := visitKey{position: next, path: nextPathKey}
				if _, exists := visited[key]; exists {
					continue
				}
				if len(visited) >= options.MaxStates {
					return nil, fmt.Errorf("reverse lineage query for output %q exceeded maximum state count %d", name, options.MaxStates)
				}
				visited[key] = struct{}{}
				queue = append(queue, traversalState{
					position: next,
					path: nextPath,
					pathKey: nextPathKey,
				})
			}
		}

		sources := make([]TableColumnDependencySource, 0)
		sourceSeen := make(map[sourceKey]struct{})
		for _, position := range i.terminalPositions {
			node := i.graph.Nodes[position]
			for _, pathKey := range pathOrderByPosition[position] {
				routePath := pathsByPosition[position][pathKey]
				path := routePath
				if len(path) == 0 && len(node.SourcePath) > 0 {
					path = node.SourcePath
				}
				key := sourceKey{
					planNodeID: node.PlanNodeID,
					columnName: node.Column,
					path: lineageSourcePathKey(path),
				}
				if _, exists := sourceSeen[key]; exists {
					continue
				}
				if len(sources) >= options.MaxPaths {
					return nil, fmt.Errorf("reverse lineage query for output %q exceeded maximum source path count %d", name, options.MaxPaths)
				}
				sourceSeen[key] = struct{}{}
				sources = append(sources, TableColumnDependencySource{
					NodeID: node.ID,
					PlanNodeID: node.PlanNodeID,
					Operation: node.Operation,
					ColumnName: node.Column,
					Path: append([]string(nil), path...),
				})
			}
		}
		result = append(result, TableLineageOutputSources{OutputName: name, Sources: sources})
	}
	return result, nil
}
