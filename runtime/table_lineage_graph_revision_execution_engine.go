package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// TableLineageNodeEvaluator evaluates one lineage node using values produced by
// its direct dependencies. The dependency map is detached and read-only by
// convention; evaluators must not mutate values shared by other nodes.
type TableLineageNodeEvaluator func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error)

// TableLineageGraphExecutionResult contains computed and reused node values.
// Values are opaque and retain the ownership/immutability contract of the cache.
type TableLineageGraphExecutionResult struct {
	Values   map[string]any
	Schedule TableLineageGraphRevisionExecutionSchedule
}

// ExecuteTableLineageGraphRevision evaluates a cache-aware revision plan in
// topological stages. Nodes within a stage execute with bounded concurrency;
// stages are barriers, so consumers never observe incomplete dependencies.
// A non-positive maxConcurrency selects serial execution.
func ExecuteTableLineageGraphRevision(
	ctx context.Context,
	graph TableLineageGraph,
	plan TableLineageGraphRevisionExecutionPlan,
	maxConcurrency int,
	evaluate TableLineageNodeEvaluator,
) (TableLineageGraphExecutionResult, error) {
	if ctx == nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("execution context must not be nil")
	}
	if evaluate == nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("lineage node evaluator must not be nil")
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	schedule, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan)
	if err != nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("build lineage execution schedule: %w", err)
	}

	nodeByID := make(map[string]ColumnLineageGraphNode, len(graph.Nodes))
	dependencies := make(map[string][]string, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodeByID[node.ID] = node
	}
	for _, edge := range graph.Edges {
		dependencies[edge.From] = append(dependencies[edge.From], edge.To)
	}
	for id := range dependencies {
		sort.Strings(dependencies[id])
	}

	values := make(map[string]any, len(graph.Nodes))
	for _, reusable := range plan.Reusable {
		values[reusable.AfterNodeID] = reusable.Value
	}

	for _, stage := range schedule.Stages {
		if err := ctx.Err(); err != nil {
			return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, err
		}

		type stageResult struct {
			id    string
			value any
			err   error
		}
		results := make([]stageResult, len(stage.Nodes))
		stageCtx, cancel := context.WithCancel(ctx)
		var wg sync.WaitGroup
		workers := maxConcurrency
		if workers > len(stage.Nodes) {
			workers = len(stage.Nodes)
		}
		jobs := make(chan int, len(stage.Nodes))
		for i := range stage.Nodes {
			jobs <- i
		}
		close(jobs)

		for worker := 0; worker < workers; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					scheduled := stage.Nodes[i]
					if err := stageCtx.Err(); err != nil {
						results[i] = stageResult{id: scheduled.NodeID, err: err}
						continue
					}

					inputs := make(map[string]any, len(dependencies[scheduled.NodeID]))
					for _, dependencyID := range dependencies[scheduled.NodeID] {
						value, ok := values[dependencyID]
						if !ok {
							results[i] = stageResult{id: scheduled.NodeID, err: fmt.Errorf("node %q dependency %q has no execution result", scheduled.NodeID, dependencyID)}
							cancel()
							break
						}
						inputs[dependencyID] = value
					}
					if results[i].err != nil {
						continue
					}
					value, evalErr := evaluate(stageCtx, nodeByID[scheduled.NodeID], inputs)
					if evalErr != nil {
						results[i] = stageResult{id: scheduled.NodeID, err: fmt.Errorf("evaluate lineage node %q: %w", scheduled.NodeID, evalErr)}
						cancel()
						continue
					}
					results[i] = stageResult{id: scheduled.NodeID, value: value}
				}
			}()
		}
		wg.Wait()
		cancel()

		// External cancellation aborts the whole stage. Even if an evaluator
		// ignored its context and returned a value, no partial stage is committed.
		if err := ctx.Err(); err != nil {
			return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, err
		}

		// Results are inspected in the deterministic schedule order, not in
		// goroutine completion order, so concurrent failures are reproducible.
		// Prefer the originating evaluator/dependency error over cancellation
		// errors caused in sibling goroutines after that failure.
		for _, result := range results {
			if result.err != nil && !errors.Is(result.err, context.Canceled) && !errors.Is(result.err, context.DeadlineExceeded) {
				return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, result.err
			}
		}
		for _, result := range results {
			if result.err != nil {
				return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, result.err
			}
		}
		for _, result := range results {
			values[result.id] = result.value
		}
	}

	if err := ctx.Err(); err != nil {
		return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, err
	}
	return TableLineageGraphExecutionResult{Values: values, Schedule: schedule}, nil
}
