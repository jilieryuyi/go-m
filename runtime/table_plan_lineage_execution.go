package runtime

import (
	"context"
	"fmt"
	"sort"
)

// TablePlanLineageExecutionIndex binds column-level lineage vertices to the
// exact table-plan operator that produces them.
type TablePlanLineageExecutionIndex struct {
	PlanNodesByID       map[string]TablePlanNode
	LineageNodesByID    map[string]ColumnLineageGraphNode
	NodeIDsByPlanNodeID map[string][]string
}

// BuildTablePlanLineageExecutionIndex validates and joins a table plan with
// its traced column-lineage graph. Returned plan nodes and graph records are
// detached snapshots; callers must rebuild the index after either input changes.
func BuildTablePlanLineageExecutionIndex(root TablePlanNode, graph TableLineageGraph) (TablePlanLineageExecutionIndex, error) {
	if root.ID == "" {
		return TablePlanLineageExecutionIndex{}, fmt.Errorf("table plan root has an empty ID")
	}
	if err := graph.Validate(); err != nil {
		return TablePlanLineageExecutionIndex{}, fmt.Errorf("validate lineage graph: %w", err)
	}

	index := TablePlanLineageExecutionIndex{
		PlanNodesByID:       make(map[string]TablePlanNode),
		LineageNodesByID:    make(map[string]ColumnLineageGraphNode, len(graph.Nodes)),
		NodeIDsByPlanNodeID: make(map[string][]string),
	}
	snapshot := cloneTablePlanNode(root)
	var visit func(TablePlanNode) error
	visit = func(node TablePlanNode) error {
		if node.ID == "" {
			return fmt.Errorf("table plan contains a node with an empty ID")
		}
		if _, exists := index.PlanNodesByID[node.ID]; exists {
			return fmt.Errorf("table plan contains duplicate node ID %q", node.ID)
		}
		if node.Operation == "" {
			return fmt.Errorf("table plan node %q has an empty operation", node.ID)
		}
		// All nodes point into the one detached tree snapshot. Copying each
		// complete subtree here would make indexing a deep plan quadratic.
		index.PlanNodesByID[node.ID] = node
		for _, child := range node.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(snapshot); err != nil {
		return TablePlanLineageExecutionIndex{}, err
	}

	for _, node := range graph.Nodes {
		planNode, ok := index.PlanNodesByID[node.PlanNodeID]
		if !ok {
			return TablePlanLineageExecutionIndex{}, fmt.Errorf("lineage node %q references unknown plan node %q", node.ID, node.PlanNodeID)
		}
		if node.Operation != planNode.Operation {
			return TablePlanLineageExecutionIndex{}, fmt.Errorf("lineage node %q operation %q does not match plan node %q operation %q", node.ID, node.Operation, node.PlanNodeID, planNode.Operation)
		}
		if !containsPlanColumn(planNode.OutputColumns, node.Column) {
			return TablePlanLineageExecutionIndex{}, fmt.Errorf("lineage node %q column %q is absent from plan node %q", node.ID, node.Column, node.PlanNodeID)
		}
		index.LineageNodesByID[node.ID] = cloneColumnLineageGraphNode(node)
		index.NodeIDsByPlanNodeID[node.PlanNodeID] = append(index.NodeIDsByPlanNodeID[node.PlanNodeID], node.ID)
	}
	for planNodeID := range index.NodeIDsByPlanNodeID {
		sort.Strings(index.NodeIDsByPlanNodeID[planNodeID])
	}
	return index, nil
}

func cloneTablePlanNode(node TablePlanNode) TablePlanNode {
	result := node
	result.OutputColumns = append([]string(nil), node.OutputColumns...)
	result.ColumnLineage = cloneColumnLineage(node.ColumnLineage)
	result.Children = make([]TablePlanNode, len(node.Children))
	for i := range node.Children {
		result.Children[i] = cloneTablePlanNode(node.Children[i])
	}
	return result
}

func cloneColumnLineageGraphNode(node ColumnLineageGraphNode) ColumnLineageGraphNode {
	node.SourcePath = append([]string(nil), node.SourcePath...)
	return node
}

// TablePlanLineageNodeEvaluator evaluates one output column using its owning
// plan operator and the already evaluated direct lineage dependencies.
type TablePlanLineageNodeEvaluator func(
	context.Context,
	TablePlanNode,
	ColumnLineageGraphNode,
	map[string]any,
) (any, error)

// ExecuteTablePlanLineageRevision executes a revision through the table-plan
// mapping. The callback owns operator semantics; this adapter guarantees that
// every callback receives the matching operator snapshot and output column.
func ExecuteTablePlanLineageRevision(
	ctx context.Context,
	root TablePlanNode,
	graph TableLineageGraph,
	plan TableLineageGraphRevisionExecutionPlan,
	maxConcurrency int,
	evaluate TablePlanLineageNodeEvaluator,
) (TableLineageGraphExecutionResult, error) {
	if evaluate == nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("table-plan lineage evaluator must not be nil")
	}
	index, err := BuildTablePlanLineageExecutionIndex(root, graph)
	if err != nil {
		return TableLineageGraphExecutionResult{}, err
	}
	return ExecuteTableLineageGraphRevision(ctx, graph, plan, maxConcurrency,
		func(ctx context.Context, lineageNode ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			planNode, ok := index.PlanNodesByID[lineageNode.PlanNodeID]
			if !ok {
				return nil, fmt.Errorf("lineage node %q has no indexed plan node %q", lineageNode.ID, lineageNode.PlanNodeID)
			}
			return evaluate(ctx, planNode, cloneColumnLineageGraphNode(lineageNode), inputs)
		})
}

// ExecuteTablePlanLineageRevisionWithCache combines table-plan mapping,
// revision execution, and successful-result cache publication.
func ExecuteTablePlanLineageRevisionWithCache(
	ctx context.Context,
	root TablePlanNode,
	graph TableLineageGraph,
	plan TableLineageGraphRevisionExecutionPlan,
	executionContext string,
	cache TableLineageResultCache,
	maxConcurrency int,
	evaluate TablePlanLineageNodeEvaluator,
) (TableLineageGraphExecutionResult, error) {
	if evaluate == nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("table-plan lineage evaluator must not be nil")
	}
	index, err := BuildTablePlanLineageExecutionIndex(root, graph)
	if err != nil {
		return TableLineageGraphExecutionResult{}, err
	}
	return ExecuteTableLineageGraphRevisionWithCache(ctx, graph, plan, executionContext, cache, maxConcurrency,
		func(ctx context.Context, lineageNode ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			planNode, ok := index.PlanNodesByID[lineageNode.PlanNodeID]
			if !ok {
				return nil, fmt.Errorf("lineage node %q has no indexed plan node %q", lineageNode.ID, lineageNode.PlanNodeID)
			}
			return evaluate(ctx, planNode, cloneColumnLineageGraphNode(lineageNode), inputs)
		})
}
