package runtime

import (
	"fmt"
	"sort"
)

// ValidateTableLineageGraphRevisionExecutionPlan checks that an execution plan
// is a complete, unambiguous partition of the supplied final graph. Removed
// identities must not be present in that graph.
func ValidateTableLineageGraphRevisionExecutionPlan(graph TableLineageGraph, plan TableLineageGraphRevisionExecutionPlan) error {
	if err := graph.Validate(); err != nil {
		return fmt.Errorf("validate lineage graph: %w", err)
	}

	nodeIDs := make(map[string]struct{}, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodeIDs[node.ID] = struct{}{}
	}

	covered := make(map[string]string, len(nodeIDs))
	for _, decision := range plan.Recompute {
		if _, exists := nodeIDs[decision.NodeID]; !exists {
			return fmt.Errorf("execution plan references unknown recompute node %q", decision.NodeID)
		}
		if previous, duplicate := covered[decision.NodeID]; duplicate {
			return fmt.Errorf("execution plan node %q appears in both %s and recompute", decision.NodeID, previous)
		}
		covered[decision.NodeID] = "recompute"
	}
	for _, lookup := range plan.Reusable {
		if _, exists := nodeIDs[lookup.AfterNodeID]; !exists {
			return fmt.Errorf("execution plan references unknown reusable node %q", lookup.AfterNodeID)
		}
		if !lookup.Hit {
			return fmt.Errorf("reusable node %q has no cache hit", lookup.AfterNodeID)
		}
		if previous, duplicate := covered[lookup.AfterNodeID]; duplicate {
			return fmt.Errorf("execution plan node %q appears in both %s and reusable", lookup.AfterNodeID, previous)
		}
		covered[lookup.AfterNodeID] = "reusable"
	}
	if len(covered) != len(nodeIDs) {
		missing := make([]string, 0, len(nodeIDs)-len(covered))
		for id := range nodeIDs {
			if _, ok := covered[id]; !ok {
				missing = append(missing, id)
			}
		}
		sort.Strings(missing)
		return fmt.Errorf("execution plan covers %d of %d graph nodes; missing %v", len(covered), len(nodeIDs), missing)
	}

	removed := make(map[string]struct{}, len(plan.RemovedNodeIDs))
	for _, id := range plan.RemovedNodeIDs {
		if id == "" {
			return fmt.Errorf("execution plan contains an empty removed node ID")
		}
		if _, duplicate := removed[id]; duplicate {
			return fmt.Errorf("execution plan contains duplicate removed node %q", id)
		}
		if _, stillPresent := nodeIDs[id]; stillPresent {
			return fmt.Errorf("removed node %q is still present in the final graph", id)
		}
		removed[id] = struct{}{}
	}
	return nil
}
