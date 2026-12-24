package runtime

import (
	"context"
	"errors"
	"fmt"
)

// TableLineageOutputSourcesOptions bounds reverse output-to-source traversal.
// MaxStates limits distinct (graph node, accumulated source path) states per
// output. MaxPaths limits distinct terminal source descriptors per output.
// MaxPathSegments limits interned path-prefix nodes per output.
type TableLineageOutputSourcesOptions struct {
	MaxStates       int
	MaxPaths        int
	MaxPathSegments int
}

// DefaultTableLineageOutputSourcesOptions returns conservative limits for
// reverse lineage queries over externally supplied or unusually branching DAGs.
func DefaultTableLineageOutputSourcesOptions() TableLineageOutputSourcesOptions {
	return TableLineageOutputSourcesOptions{MaxStates: 250000, MaxPaths: 10000, MaxPathSegments: 1000000}
}

// SourcesDependingOnOutputsWithOptions resolves exact terminal source
// descriptors for selected output roots while bounding path expansion.
//
// Source paths are represented internally as interned immutable prefixes.
// Extending a path therefore allocates only newly introduced segments instead
// of copying every prefix at every edge. Materialized result slices are
// detached from the index.
func (i *TableLineageGraphIndex) SourcesDependingOnOutputsWithOptions(
	outputNames []string,
	options TableLineageOutputSourcesOptions,
) ([]TableLineageOutputSources, error) {
	return i.SourcesDependingOnOutputsWithContextAndOptions(context.Background(), outputNames, options)
}

// SourcesDependingOnOutputsWithContext resolves terminal sources while
// honoring cancellation and using the default traversal budgets.
func (i *TableLineageGraphIndex) SourcesDependingOnOutputsWithContext(
	ctx context.Context,
	outputNames []string,
) ([]TableLineageOutputSources, error) {
	return i.SourcesDependingOnOutputsWithContextAndOptions(
		ctx, outputNames, DefaultTableLineageOutputSourcesOptions(),
	)
}

// SourcesDependingOnOutputsWithContextAndOptions is the cancellable form of
// SourcesDependingOnOutputsWithOptions. Cancellation is checked between
// outputs, traversal states, and terminal source descriptors.
func (i *TableLineageGraphIndex) SourcesDependingOnOutputsWithContextAndOptions(
	ctx context.Context,
	outputNames []string,
	options TableLineageOutputSourcesOptions,
) ([]TableLineageOutputSources, error) {
	if ctx == nil {
		return nil, fmt.Errorf("reverse lineage query context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if i == nil {
		return nil, fmt.Errorf("cannot query outputs on a nil lineage graph index")
	}
	if options.MaxStates <= 0 || options.MaxPaths <= 0 || options.MaxPathSegments <= 0 {
		return nil, fmt.Errorf("reverse lineage query limits must be positive")
	}

	type pathNode struct {
		parent  int
		segment string
		depth   int
	}
	type pathSegmentKey struct {
		parent  int
		segment string
	}
	type visitKey struct {
		position int
		pathID   int
	}
	type sourceKey struct {
		planNodeID string
		columnName string
		path       string
	}

	result := make([]TableLineageOutputSources, 0, len(outputNames))
	selected := make(map[string]struct{}, len(outputNames))

	// Reuse query-local scratch storage across output roots. Result slices are
	// still newly allocated so one output cannot alias another output's data.
	pathNodes := make([]pathNode, 1)
	pathIDs := make(map[pathSegmentKey]int)
	pathsByPosition := make(map[int]map[int]struct{})
	pathOrderByPosition := make(map[int][]int)
	sourceSeen := make(map[sourceKey]struct{})
	workspace := lineageTraversalWorkspace[int, visitKey]{}

	for _, name := range outputNames {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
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

		// Path ID zero represents the empty path. Interning by (parent, segment)
		// gives each distinct segment sequence one stable, collision-free ID.
		pathNodes = pathNodes[:1]
		clear(pathIDs)
		internPath := func(parent int, segments []string) (int, error) {
			current := parent
			for _, segment := range segments {
				key := pathSegmentKey{parent: current, segment: segment}
				next, found := pathIDs[key]
				if !found {
					if len(pathNodes)-1 >= options.MaxPathSegments {
						return 0, fmt.Errorf("reverse lineage query for output %q exceeded maximum interned path segment count %d", name, options.MaxPathSegments)
					}
					next = len(pathNodes)
					depth := pathNodes[current].depth + 1
					pathNodes = append(pathNodes, pathNode{parent: current, segment: segment, depth: depth})
					pathIDs[key] = next
				}
				current = next
			}
			return current, nil
		}
		materializePath := func(pathID int) []string {
			if pathID == 0 {
				return nil
			}
			depth := pathNodes[pathID].depth
			path := make([]string, depth)
			for position := depth - 1; position >= 0; position-- {
				path[position] = pathNodes[pathID].segment
				pathID = pathNodes[pathID].parent
			}
			return path
		}

		for position, paths := range pathsByPosition {
			clear(paths)
			pathOrderByPosition[position] = pathOrderByPosition[position][:0]
		}
		err := walkLineageStates(ctx, rootPosition, 0, options.MaxStates,
			func(position int, pathID int) visitKey { return visitKey{position: position, pathID: pathID} },
			func(position int, pathID int) error {
				node := i.graph.Nodes[position]
				if !node.Terminal { return nil }
				paths := pathsByPosition[position]
				if paths == nil { paths = make(map[int]struct{}); pathsByPosition[position] = paths }
				if _, exists := paths[pathID]; !exists {
					paths[pathID] = struct{}{}
					pathOrderByPosition[position] = append(pathOrderByPosition[position], pathID)
				}
				return nil
			},
			func(position int, pathID int, enqueue *lineageStateEnqueuer[int, visitKey]) error {
				node := i.graph.Nodes[position]
				for _, edge := range i.forward[node.ID] {
					next, found := i.positions[edge.To]
					if !found { continue }
					nextPathID, err := internPath(pathID, edge.SourcePath)
					if err != nil { return err }
					if err := enqueue.enqueue(next, nextPathID); err != nil { return err }
				}
				return nil
			},
			&workspace,
		)
		if err != nil {
			// Cancellation is a control-flow result, not a lineage diagnostic.
			// Preserve its identity for callers that compare ctx.Err() directly;
			// retain output context for traversal limits and graph errors.
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			return nil, fmt.Errorf("reverse lineage query for output %q: %w", name, err)
		}

		sources := make([]TableColumnDependencySource, 0)
		clear(sourceSeen)
		for _, position := range i.terminalPositions {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			node := i.graph.Nodes[position]
			for _, pathID := range pathOrderByPosition[position] {
				path := materializePath(pathID)
				if len(path) == 0 && len(node.SourcePath) > 0 {
					path = append([]string(nil), node.SourcePath...)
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
