package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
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
	Stats    TableLineageGraphExecutionStats
}

// TableLineageGraphExecutionStats reports deterministic execution counts and
// the maximum number of evaluator calls active at the same time.
type TableLineageGraphExecutionStats struct {
	PlannedRecomputeNodeCount int
	ReusedNodeCount           int
	EvaluatedNodeCount        int
	SuccessfulEvaluationCount int
	FailedEvaluationCount     int
	CommittedNodeCount        int
	CompletedStageCount       int
	MaxConcurrentEvaluations  int
}

// evaluateTableLineageNode contains panics from host-supplied evaluators so a
// faulty callback fails the current stage instead of crashing the process.
func evaluateTableLineageNode(
	ctx context.Context,
	node ColumnLineageGraphNode,
	inputs map[string]any,
	evaluate TableLineageNodeEvaluator,
) (value any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = nil
			err = fmt.Errorf("evaluator panic: %v", recovered)
		}
	}()
	return evaluate(ctx, node, inputs)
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

	var evaluated, successful, failed, committed, completedStages atomic.Int32
	var active, maximumActive atomic.Int32
	makeResult := func() TableLineageGraphExecutionResult {
		return TableLineageGraphExecutionResult{
			Values: values, Schedule: schedule,
			Stats: TableLineageGraphExecutionStats{
				PlannedRecomputeNodeCount: len(plan.Recompute),
				ReusedNodeCount: len(plan.Reusable),
				EvaluatedNodeCount: int(evaluated.Load()),
				SuccessfulEvaluationCount: int(successful.Load()),
				FailedEvaluationCount: int(failed.Load()),
				CommittedNodeCount: int(committed.Load()),
				CompletedStageCount: int(completedStages.Load()),
				MaxConcurrentEvaluations: int(maximumActive.Load()),
			},
		}
	}

	for _, stage := range schedule.Stages {
		if err := ctx.Err(); err != nil {
			return makeResult(), err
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
					current := active.Add(1)
					for {
						old := maximumActive.Load()
						if current <= old || maximumActive.CompareAndSwap(old, current) {
							break
						}
					}
					evaluated.Add(1)
					value, evalErr := evaluateTableLineageNode(stageCtx, nodeByID[scheduled.NodeID], inputs, evaluate)
					active.Add(-1)
					if evalErr != nil {
						failed.Add(1)
						results[i] = stageResult{id: scheduled.NodeID, err: fmt.Errorf("evaluate lineage node %q: %w", scheduled.NodeID, evalErr)}
						cancel()
						continue
					}
					successful.Add(1)
					results[i] = stageResult{id: scheduled.NodeID, value: value}
				}
			}()
		}
		wg.Wait()
		cancel()

		// External cancellation aborts the whole stage. Even if an evaluator
		// ignored its context and returned a value, no partial stage is committed.
		if err := ctx.Err(); err != nil {
			return makeResult(), err
		}

		// Results are inspected in the deterministic schedule order, not in
		// goroutine completion order, so concurrent failures are reproducible.
		// Prefer the originating evaluator/dependency error over cancellation
		// errors caused in sibling goroutines after that failure.
		for _, result := range results {
			if result.err != nil && !errors.Is(result.err, context.Canceled) && !errors.Is(result.err, context.DeadlineExceeded) {
				return makeResult(), result.err
			}
		}
		for _, result := range results {
			if result.err != nil {
				return makeResult(), result.err
			}
		}
		// Treat the final cancellation check as the stage commit boundary.
		// Cancellation observed while results are being inspected must still
		// prevent this stage from becoming visible to downstream stages.
		if err := ctx.Err(); err != nil {
			return makeResult(), err
		}
		for _, result := range results {
			values[result.id] = result.value
		}
		committed.Add(int32(len(results)))
		completedStages.Add(1)
	}

	if err := ctx.Err(); err != nil {
		return makeResult(), err
	}
	return makeResult(), nil
}
