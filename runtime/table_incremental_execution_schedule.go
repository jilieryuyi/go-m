package runtime

import (
	"fmt"
	"sort"
)

// TableIncrementalExecutionTask is one deduplicated logical plan-node task.
// Outputs lists every recomputed output column that requires this task.
type TableIncrementalExecutionTask struct {
	PlanNodeID string   `json:"planNodeId"`
	Operation  string   `json:"operation"`
	Outputs    []string `json:"outputs"`
	DependsOn  []string `json:"dependsOn,omitempty"`
}

// TableIncrementalExecutionStage contains tasks that can run in parallel once
// all tasks in earlier stages have completed.
type TableIncrementalExecutionStage struct {
	Index int                            `json:"index"`
	Tasks []TableIncrementalExecutionTask `json:"tasks"`
}

// TableIncrementalExecutionSchedule is a deterministic, dependency-aware
// schedule. Review-required and reuse-candidate outputs are deliberately not
// scheduled for recomputation.
type TableIncrementalExecutionSchedule struct {
	BeforeVersionID       string                            `json:"beforeVersionId"`
	AfterVersionID        string                            `json:"afterVersionId"`
	Stages                []TableIncrementalExecutionStage   `json:"stages"`
	RecomputeOutputs      []string                          `json:"recomputeOutputs,omitempty"`
	ReviewRequiredOutputs []string                          `json:"reviewRequiredOutputs,omitempty"`
	ReuseCandidates       []string                          `json:"reuseCandidates,omitempty"`
	RemovedOutputs        []string                          `json:"removedOutputs,omitempty"`
	UniqueTaskCount       int                               `json:"uniqueTaskCount"`
}

// BuildTableIncrementalExecutionSchedule converts column decisions and their
// lineage graphs into a shared DAG. Edges in ColumnLineageGraph point from an
// output expression to its input; schedule dependencies are reversed so inputs
// execute before their consumers. A plan node shared by several outputs is
// represented by one task.
func BuildTableIncrementalExecutionSchedule(
	plan TableColumnIncrementalRecomputePlan,
	graphs []ColumnLineageGraph,
) (TableIncrementalExecutionSchedule, error) {
	result := TableIncrementalExecutionSchedule{
		BeforeVersionID: plan.BeforeVersionID,
		AfterVersionID: plan.AfterVersionID,
		RecomputeOutputs: append([]string(nil), plan.RecomputeOutputs...),
		ReviewRequiredOutputs: append([]string(nil), plan.ReviewRequiredOutputs...),
		ReuseCandidates: append([]string(nil), plan.ReuseCandidates...),
		RemovedOutputs: append([]string(nil), plan.RemovedOutputs...),
		Stages: make([]TableIncrementalExecutionStage, 0),
	}
	sort.Strings(result.RecomputeOutputs)
	sort.Strings(result.ReviewRequiredOutputs)
	sort.Strings(result.ReuseCandidates)
	sort.Strings(result.RemovedOutputs)

	selected := make(map[string]struct{}, len(result.RecomputeOutputs))
	for _, name := range result.RecomputeOutputs {
		if name == "" { return TableIncrementalExecutionSchedule{}, fmt.Errorf("recompute output name must not be empty") }
		if _, exists := selected[name]; exists { return TableIncrementalExecutionSchedule{}, fmt.Errorf("duplicate recompute output %q", name) }
		selected[name] = struct{}{}
	}
	graphByOutput := make(map[string]ColumnLineageGraph, len(graphs))
	for i, graph := range graphs {
		if graph.OutputName == "" { return TableIncrementalExecutionSchedule{}, fmt.Errorf("graph at position %d has empty output name", i) }
		if _, exists := graphByOutput[graph.OutputName]; exists { return TableIncrementalExecutionSchedule{}, fmt.Errorf("duplicate lineage output %q", graph.OutputName) }
		if err := graph.Validate(); err != nil { return TableIncrementalExecutionSchedule{}, fmt.Errorf("lineage output %q: %w", graph.OutputName, err) }
		graphByOutput[graph.OutputName] = graph
	}
	for name := range selected {
		if _, exists := graphByOutput[name]; !exists { return TableIncrementalExecutionSchedule{}, fmt.Errorf("missing lineage graph for recompute output %q", name) }
	}

	type taskState struct {
		operation string
		outputs map[string]struct{}
		dependencies map[string]struct{}
		dependents map[string]struct{}
	}
	tasks := make(map[string]*taskState)
	ensureTask := func(id, operation, output string) error {
		if id == "" { return fmt.Errorf("lineage node has empty plan node ID for output %q", output) }
		state := tasks[id]
		if state == nil {
			state = &taskState{operation: operation, outputs: make(map[string]struct{}), dependencies: make(map[string]struct{}), dependents: make(map[string]struct{})}
			tasks[id] = state
		} else if state.operation != operation {
			return fmt.Errorf("plan node %q has conflicting operations %q and %q", id, state.operation, operation)
		}
		state.outputs[output] = struct{}{}
		return nil
	}

	outputNames := append([]string(nil), result.RecomputeOutputs...)
	sort.Strings(outputNames)
	for _, output := range outputNames {
		graph := graphByOutput[output]
		nodeByID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
		for _, node := range graph.Nodes {
			if _, exists := nodeByID[node.ID]; exists { return TableIncrementalExecutionSchedule{}, fmt.Errorf("output %q has duplicate lineage node %q", output, node.ID) }
			nodeByID[node.ID] = node
			if err := ensureTask(node.PlanNodeID, node.Operation, output); err != nil { return TableIncrementalExecutionSchedule{}, err }
		}
		for _, edge := range graph.Edges {
			from, fromOK := nodeByID[edge.From]
			to, toOK := nodeByID[edge.To]
			if !fromOK || !toOK { return TableIncrementalExecutionSchedule{}, fmt.Errorf("output %q has edge referencing missing lineage node", output) }
			// The input node must finish before the output/consumer node.
			if from.PlanNodeID == to.PlanNodeID { continue }
			tasks[from.PlanNodeID].dependencies[to.PlanNodeID] = struct{}{}
			tasks[to.PlanNodeID].dependents[from.PlanNodeID] = struct{}{}
		}
	}

	remaining := make(map[string]int, len(tasks))
	ready := make([]string, 0)
	for id, task := range tasks {
		remaining[id] = len(task.dependencies)
		if len(task.dependencies) == 0 { ready = append(ready, id) }
	}
	stageIndex := 0
	scheduled := 0
	for len(ready) > 0 {
		sort.Strings(ready)
		current := ready
		ready = make([]string, 0)
		stage := TableIncrementalExecutionStage{Index: stageIndex, Tasks: make([]TableIncrementalExecutionTask, 0, len(current))}
		for _, id := range current {
			state := tasks[id]
			outputs := mapKeysSorted(state.outputs)
			dependencies := mapKeysSorted(state.dependencies)
			stage.Tasks = append(stage.Tasks, TableIncrementalExecutionTask{PlanNodeID:id, Operation:state.operation, Outputs:outputs, DependsOn:dependencies})
			scheduled++
			for dependent := range state.dependents {
				remaining[dependent]--
				if remaining[dependent] == 0 { ready = append(ready, dependent) }
			}
		}
		result.Stages = append(result.Stages, stage)
		stageIndex++
	}
	if scheduled != len(tasks) {
		cyclic := make([]string, 0)
		for id, count := range remaining { if count > 0 { cyclic = append(cyclic, id) } }
		sort.Strings(cyclic)
		return TableIncrementalExecutionSchedule{}, fmt.Errorf("incremental execution dependency cycle among plan nodes: %v", cyclic)
	}
	result.UniqueTaskCount = scheduled
	return result, nil
}
