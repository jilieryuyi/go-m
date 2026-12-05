package runtime

import (
	"fmt"
	"sort"
)

// TableLineageScheduledNode is one node in a dependency-safe execution stage.
// OutputNames lists every output that reaches this node in the supplied graph.
type TableLineageScheduledNode struct {
	NodeID string `json:"nodeId"`
	OutputNames []string `json:"outputNames,omitempty"`
}

// TableLineageExecutionStage contains nodes that can execute concurrently.
// Every recompute dependency of every node in a stage is either reusable or
// belongs to an earlier stage.
type TableLineageExecutionStage struct {
	Index int `json:"index"`
	Nodes []TableLineageScheduledNode `json:"nodes"`
}

// TableLineageOutputExecutionSchedule gives the recompute order for one output.
type TableLineageOutputExecutionSchedule struct {
	OutputName string `json:"outputName"`
	NodeIDs []string `json:"nodeIds,omitempty"`
}

// TableLineageGraphRevisionExecutionSchedule is a deterministic, node-deduped
// topological schedule derived from an execution plan.
type TableLineageGraphRevisionExecutionSchedule struct {
	Stages []TableLineageExecutionStage `json:"stages,omitempty"`
	Outputs []TableLineageOutputExecutionSchedule `json:"outputs,omitempty"`
	ReusedNodeIDs []string `json:"reusedNodeIds,omitempty"`
}

// BuildTableLineageGraphRevisionExecutionSchedule groups recompute nodes into
// parallelizable stages. Edges point from consumer to dependency, so a node
// becomes ready only after all of its recompute dependencies have completed.
// Cached reusable nodes are treated as already satisfied dependencies.
func BuildTableLineageGraphRevisionExecutionSchedule(graph TableLineageGraph, plan TableLineageGraphRevisionExecutionPlan) (TableLineageGraphRevisionExecutionSchedule, error) {
	if err := ValidateTableLineageGraphRevisionExecutionPlan(graph, plan); err != nil { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("validate execution plan: %w", err) }
	nodeByID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	for _, node := range graph.Nodes { nodeByID[node.ID] = node }
	recompute := make(map[string]struct{}, len(plan.Recompute))
	for _, decision := range plan.Recompute {
		if _, ok := nodeByID[decision.NodeID]; !ok { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("execution plan references unknown recompute node %q", decision.NodeID) }
		if _, duplicate := recompute[decision.NodeID]; duplicate { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("execution plan contains duplicate recompute node %q", decision.NodeID) }
		recompute[decision.NodeID] = struct{}{}
	}
	reused := make(map[string]struct{}, len(plan.Reusable))
	for _, lookup := range plan.Reusable {
		if _, ok := nodeByID[lookup.AfterNodeID]; !ok { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("execution plan references unknown reusable node %q", lookup.AfterNodeID) }
		if _, duplicate := reused[lookup.AfterNodeID]; duplicate { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("execution plan contains duplicate reusable node %q", lookup.AfterNodeID) }
		if !lookup.Hit { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("reusable node %q has no cache hit", lookup.AfterNodeID) }
		if _, conflict := recompute[lookup.AfterNodeID]; conflict { return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("node %q is both reusable and recompute", lookup.AfterNodeID) }
		reused[lookup.AfterNodeID] = struct{}{}
	}
	if len(recompute)+len(reused) != len(nodeByID) {
		return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("execution plan covers %d of %d graph nodes", len(recompute)+len(reused), len(nodeByID))
	}

	// Build consumer-to-dependency adjacency once. Reusing it for every output
	// avoids rescanning the complete edge list for each visited node.
	dependencies := make(map[string][]string, len(nodeByID))
	for _, edge := range graph.Edges {
		dependencies[edge.From] = append(dependencies[edge.From], edge.To)
	}

	outputsByNode := make(map[string][]string, len(nodeByID))
	recomputeByOutput := make(map[string]map[string]struct{}, len(graph.Roots))
	for _, root := range graph.Roots {
		seen := make(map[string]struct{})
		queue := []string{root.NodeID}
		for head := 0; head < len(queue); head++ {
			id := queue[head]
			if _, ok := seen[id]; ok { continue }
			seen[id] = struct{}{}
			if _, ok := recompute[id]; ok {
				outputsByNode[id] = append(outputsByNode[id], root.OutputName)
				if recomputeByOutput[root.OutputName] == nil {
					recomputeByOutput[root.OutputName] = make(map[string]struct{})
				}
				recomputeByOutput[root.OutputName][id] = struct{}{}
			}
			queue = append(queue, dependencies[id]...)
		}
	}
	for id := range outputsByNode { sort.Strings(outputsByNode[id]) }

	remainingDependencies := make(map[string]int, len(recompute))
	consumers := make(map[string][]string, len(recompute))
	for id := range recompute { remainingDependencies[id] = 0 }
	for _, edge := range graph.Edges {
		if _, consumer := recompute[edge.From]; !consumer { continue }
		if _, dependency := recompute[edge.To]; !dependency { continue }
		remainingDependencies[edge.From]++
		consumers[edge.To] = append(consumers[edge.To], edge.From)
	}
	ready := make([]string, 0)
	for id, count := range remainingDependencies { if count == 0 { ready = append(ready, id) } }
	sort.Strings(ready)
	result := TableLineageGraphRevisionExecutionSchedule{}
	scheduledNodeCount := 0
	for len(ready) > 0 {
		stageNodes := make([]TableLineageScheduledNode, 0, len(ready))
		current := ready
		ready = make([]string, 0)
		for _, id := range current {
			stageNodes = append(stageNodes, TableLineageScheduledNode{NodeID:id, OutputNames:append([]string(nil), outputsByNode[id]...)})
			for _, consumer := range consumers[id] {
				remainingDependencies[consumer]--
				if remainingDependencies[consumer] == 0 { ready = append(ready, consumer) }
			}
		}
		result.Stages = append(result.Stages, TableLineageExecutionStage{Index:len(result.Stages), Nodes:stageNodes})
		scheduledNodeCount += len(stageNodes)
		sort.Strings(ready)
	}
	if scheduledNodeCount != len(recompute) {
		return TableLineageGraphRevisionExecutionSchedule{}, fmt.Errorf("lineage graph contains a dependency cycle among recompute nodes")
	}
	for id := range reused { result.ReusedNodeIDs = append(result.ReusedNodeIDs, id) }
	sort.Strings(result.ReusedNodeIDs)
	for _, root := range graph.Roots {
		output := TableLineageOutputExecutionSchedule{OutputName:root.OutputName}
		reachable := recomputeByOutput[root.OutputName]
		for _, stage := range result.Stages {
			for _, node := range stage.Nodes {
				if _, ok := reachable[node.NodeID]; ok {
					output.NodeIDs = append(output.NodeIDs, node.NodeID)
				}
			}
		}
		result.Outputs = append(result.Outputs, output)
	}
	return result,nil
}

// StagesNodes returns the number of distinct scheduled nodes.
func (s TableLineageGraphRevisionExecutionSchedule) StagesNodes() []string {
	ids := make([]string, 0)
	for _, stage := range s.Stages { for _, node := range stage.Nodes { ids = append(ids, node.NodeID) } }
	return ids
}
