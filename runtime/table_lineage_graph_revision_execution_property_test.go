package runtime

import (
	"context"
	"fmt"
	"math/rand"
	"sync/atomic"
	"testing"
)

func generatedLineageDAG(seed int64, nodeCount int) TableLineageGraph {
	rng := rand.New(rand.NewSource(seed))
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "value", NodeID: fmt.Sprintf("n%03d", nodeCount-1)}},
		Nodes: make([]ColumnLineageGraphNode, 0, nodeCount),
	}
	for i := 0; i < nodeCount; i++ {
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: fmt.Sprintf("n%03d", i), PlanNodeID: fmt.Sprintf("plan-%03d", i),
			Operation: "Map", Column: "value", Terminal: i == 0,
		})
	}
	for i := 1; i < nodeCount; i++ {
		// The predecessor edge guarantees reachability; additional edges
		// produce varied fan-in and shared dependency shapes.
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
			From: fmt.Sprintf("n%03d", i), To: fmt.Sprintf("n%03d", i-1),
			SourceInputIndex: 0,
		})
		nextInputIndex := 1
		for j := 0; j < i-1; j++ {
			if rng.Intn(7) == 0 {
				graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
					From: fmt.Sprintf("n%03d", i), To: fmt.Sprintf("n%03d", j),
					SourceInputIndex: nextInputIndex,
				})
				nextInputIndex++
			}
		}
	}
	return graph
}

func TestLineageRevisionRandomDAGExecutionAndCacheProperties(t *testing.T) {
	for _, seed := range []int64{1, 7, 42, 2026, 8675309} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			graph := generatedLineageDAG(seed, 28)
			if err := graph.Validate(); err != nil {
				t.Fatalf("generated graph is invalid: %v", err)
			}
			cache := NewMemoryTableLineageResultCache()
			var calls atomic.Int32
			evaluator := func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
				calls.Add(1)
				var value int
				if _, err := fmt.Sscanf(node.ID, "n%03d", &value); err != nil {
					return nil, err
				}
				for _, input := range inputs {
					dependencyValue, ok := input.(int)
					if !ok {
						return nil, fmt.Errorf("node %s received non-integer dependency %T", node.ID, input)
					}
					value += dependencyValue
				}
				return value, nil
			}
			first, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "random-dag-v1", cache, 4, evaluator)
			if err != nil {
				t.Fatalf("initial execution: %v", err)
			}
			if calls.Load() != int32(len(graph.Nodes)) {
				t.Fatalf("initial evaluator calls = %d, want %d", calls.Load(), len(graph.Nodes))
			}
			if len(first.Execution.Values) != len(graph.Nodes) {
				t.Fatalf("initial result values = %d, want %d", len(first.Execution.Values), len(graph.Nodes))
			}
			stageByNode := make(map[string]int, len(graph.Nodes))
			for _, stage := range first.Execution.Schedule.Stages {
				for _, scheduled := range stage.Nodes {
					stageByNode[scheduled.NodeID] = stage.Index
				}
			}
			for _, edge := range graph.Edges {
				if stageByNode[edge.To] >= stageByNode[edge.From] {
					t.Fatalf("dependency %s is not scheduled before consumer %s", edge.To, edge.From)
				}
			}
			firstRoot := first.Execution.Values[graph.Roots[0].NodeID]

			calls.Store(0)
			second, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "random-dag-v1", cache, 4, evaluator)
			if err != nil {
				t.Fatalf("cached execution: %v", err)
			}
			if calls.Load() != 0 || len(second.Plan.Reusable) != len(graph.Nodes) || len(second.Plan.Recompute) != 0 {
				t.Fatalf("cache round trip: calls=%d reusable=%d recompute=%d", calls.Load(), len(second.Plan.Reusable), len(second.Plan.Recompute))
			}
			if second.Execution.Values[graph.Roots[0].NodeID] != firstRoot {
				t.Fatalf("cached root value = %v, want %v", second.Execution.Values[graph.Roots[0].NodeID], firstRoot)
			}
		})
	}
}

func TestLineageRevisionRandomDAGChangesInvalidateDependentFingerprints(t *testing.T) {
	graph := generatedLineageDAG(20261205, 20)
	cache := NewMemoryTableLineageResultCache()
	_, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "source-v1", cache, 4,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			return node.ID, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	changed := graph
	changed.Nodes = append([]ColumnLineageGraphNode(nil), graph.Nodes...)
	changed.Nodes[0].PlanNodeID += "-changed"
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(graph, changed, "source-v1", cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Recompute) != len(graph.Nodes) || len(plan.Reusable) != 0 {
		t.Fatalf("terminal semantic change did not invalidate all dependent nodes: recompute=%d reusable=%d", len(plan.Recompute), len(plan.Reusable))
	}
	contextPlan, err := BuildTableLineageGraphRevisionExecutionPlan(graph, graph, "source-v2", cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(contextPlan.Recompute) != len(graph.Nodes) || len(contextPlan.Reusable) != 0 {
		t.Fatalf("execution-context change reused stale values: recompute=%d reusable=%d", len(contextPlan.Recompute), len(contextPlan.Reusable))
	}
}
func wideLineageDAG(width int) (TableLineageGraph, TableLineageGraphRevisionExecutionPlan) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: make([]ColumnLineageGraphNode, 0, width+1),
	}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
		ID: "root", PlanNodeID: "plan-root", Operation: "Aggregate", Column: "out",
	})
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: make([]TableLineageNodeExecutionDecision, 0, width+1),
	}
	plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: "root"})
	for i := 0; i < width; i++ {
		id := fmt.Sprintf("leaf-%04d", i)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: "plan-" + id, Operation: "Source", Column: "value", Terminal: true,
		})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: "root", To: id, SourceInputIndex: i})
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: id})
	}
	return graph, plan
}

func BenchmarkBuildTableLineageGraphRevisionExecutionScheduleWideDAG(b *testing.B) {
	graph, plan := wideLineageDAG(512)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExecuteTableLineageGraphRevisionWideDAG(b *testing.B) {
	graph, plan := wideLineageDAG(512)
	evaluator := func(_ context.Context, _ ColumnLineageGraphNode, inputs map[string]any) (any, error) {
		return len(inputs) + 1, nil
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 8, evaluator); err != nil {
			b.Fatal(err)
		}
	}
}


func BenchmarkBuildTableLineageGraphRevisionExecutionScheduleManyOutputs(b *testing.B) {
	const outputCount = 32
	const width = 256
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, 0, outputCount),
		Nodes: make([]ColumnLineageGraphNode, 0, outputCount+width),
		Edges: make([]ColumnLineageGraphEdge, 0, outputCount*width),
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: make([]TableLineageNodeExecutionDecision, 0, outputCount+width),
	}
	for i := 0; i < width; i++ {
		id := fmt.Sprintf("leaf-%04d", i)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: "plan-" + id, Operation: "Source", Column: "value", Terminal: true,
		})
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: id})
	}
	for output := 0; output < outputCount; output++ {
		id := fmt.Sprintf("root-%02d", output)
		graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: fmt.Sprintf("out-%02d", output), NodeID: id})
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: "plan-" + id, Operation: "Aggregate", Column: "out",
		})
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: id})
		for input := 0; input < width; input++ {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: id, To: fmt.Sprintf("leaf-%04d", input), SourceInputIndex: input,
			})
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan); err != nil {
			b.Fatal(err)
		}
	}
}
