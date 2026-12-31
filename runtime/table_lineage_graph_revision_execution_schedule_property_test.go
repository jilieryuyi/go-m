package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func generatedMultiOutputLineageDAG(seed int64, baseNodeCount, outputCount int) (TableLineageGraph, TableLineageGraphRevisionExecutionPlan) {
	rng := rand.New(rand.NewSource(seed))
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, 0, outputCount),
		Nodes: make([]ColumnLineageGraphNode, 0, baseNodeCount+outputCount),
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: make([]TableLineageNodeExecutionDecision, 0, baseNodeCount+outputCount),
	}
	for i := 0; i < baseNodeCount; i++ {
		id := fmt.Sprintf("shared-%03d", i)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: "plan-" + id, Operation: "Transform",
			Column: "value", Terminal: i == 0,
		})
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: id})
		if i == 0 {
			continue
		}
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
			From: id, To: fmt.Sprintf("shared-%03d", i-1), SourceInputIndex: 0,
		})
		nextInput := 1
		for dependency := 0; dependency < i-1; dependency++ {
			if rng.Intn(5) == 0 {
				graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
					From: id, To: fmt.Sprintf("shared-%03d", dependency), SourceInputIndex: nextInput,
				})
				nextInput++
			}
		}
	}
	for output := 0; output < outputCount; output++ {
		id := fmt.Sprintf("output-root-%02d", output)
		name := fmt.Sprintf("output-%02d", output)
		graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: name, NodeID: id})
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: "plan-" + id, Operation: "Project", Column: name,
		})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
			From: id, To: fmt.Sprintf("shared-%03d", baseNodeCount-1), SourceInputIndex: 0,
		})
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{NodeID: id})
	}
	return graph, plan
}

func TestLineageRevisionGeneratedMultiOutputSchedulesMatchReferenceTraversal(t *testing.T) {
	for _, seed := range []int64{3, 17, 42, 20261205, 8675309} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			graph, plan := generatedMultiOutputLineageDAG(seed, 24, 4)
			if err := graph.Validate(); err != nil {
				t.Fatalf("generated graph is invalid: %v", err)
			}
			got, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan)
			if err != nil {
				t.Fatalf("build schedule: %v", err)
			}

			stageByNode := make(map[string]int, len(graph.Nodes))
			for _, stage := range got.Stages {
				for _, node := range stage.Nodes {
					if _, duplicate := stageByNode[node.NodeID]; duplicate {
						t.Fatalf("node %q scheduled more than once", node.NodeID)
					}
					stageByNode[node.NodeID] = stage.Index
				}
			}
			if len(stageByNode) != len(graph.Nodes) {
				t.Fatalf("scheduled %d nodes, want %d", len(stageByNode), len(graph.Nodes))
			}
			for _, edge := range graph.Edges {
				if stageByNode[edge.To] >= stageByNode[edge.From] {
					t.Fatalf("dependency %s is not before consumer %s", edge.To, edge.From)
				}
			}

			dependencies := make(map[string][]string, len(graph.Nodes))
			for _, edge := range graph.Edges {
				dependencies[edge.From] = append(dependencies[edge.From], edge.To)
			}
			if len(got.Outputs) != len(graph.Roots) {
				t.Fatalf("output schedules = %d, want %d", len(got.Outputs), len(graph.Roots))
			}
			for outputIndex, root := range graph.Roots {
				seen := make(map[string]struct{})
				queue := []string{root.NodeID}
				for head := 0; head < len(queue); head++ {
					id := queue[head]
					if _, exists := seen[id]; exists {
						continue
					}
					seen[id] = struct{}{}
					queue = append(queue, dependencies[id]...)
				}

				want := make([]string, 0, len(seen))
				for _, stage := range got.Stages {
					for _, node := range stage.Nodes {
						if _, reachable := seen[node.NodeID]; reachable {
							want = append(want, node.NodeID)
						}
					}
				}
				if got.Outputs[outputIndex].OutputName != root.OutputName {
					t.Fatalf("output %d name = %q, want %q", outputIndex, got.Outputs[outputIndex].OutputName, root.OutputName)
				}
				if !reflect.DeepEqual(got.Outputs[outputIndex].NodeIDs, want) {
					t.Fatalf("output %q nodes = %v, reference traversal wants %v", root.OutputName, got.Outputs[outputIndex].NodeIDs, want)
				}
			}

			reversed := graph
			reversed.Nodes = append([]ColumnLineageGraphNode(nil), graph.Nodes...)
			for left, right := 0, len(reversed.Nodes)-1; left < right; left, right = left+1, right-1 {
				reversed.Nodes[left], reversed.Nodes[right] = reversed.Nodes[right], reversed.Nodes[left]
			}
			reversed.Edges = append([]ColumnLineageGraphEdge(nil), graph.Edges...)
			for left, right := 0, len(reversed.Edges)-1; left < right; left, right = left+1, right-1 {
				reversed.Edges[left], reversed.Edges[right] = reversed.Edges[right], reversed.Edges[left]
			}
			reordered, err := BuildTableLineageGraphRevisionExecutionSchedule(reversed, plan)
			if err != nil {
				t.Fatalf("build reordered schedule: %v", err)
			}
			if !reflect.DeepEqual(got, reordered) {
				t.Fatalf("generated schedule depends on graph storage order")
			}
		})
	}
}


func BenchmarkBuildTableLineageGraphRevisionExecutionScheduleGeneratedMultiOutput(b *testing.B) {
	for _, density := range []struct {
		name string
		dense bool
	}{
		{name: "sparse"},
		{name: "dense", dense: true},
	} {
		b.Run(density.name, func(b *testing.B) {
			graph, plan := generatedMultiOutputLineageDAG(20261205, 96, 16)
			if density.dense {
				// Add every remaining lower-index dependency. The chain already
				// exists, so these edges increase fan-in without introducing cycles.
				for i := 1; i < 96; i++ {
					nodeID := fmt.Sprintf("shared-%03d", i)
					nextInput := 0
					for _, edge := range graph.Edges {
						if edge.From == nodeID {
							nextInput++
						}
					}
					for dependency := 0; dependency < i-1; dependency++ {
						alreadyPresent := false
						for _, edge := range graph.Edges {
							if edge.From == fmt.Sprintf("shared-%03d", i) && edge.To == fmt.Sprintf("shared-%03d", dependency) {
								alreadyPresent = true
								break
							}
						}
						if !alreadyPresent {
							graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
								From: fmt.Sprintf("shared-%03d", i),
								To: fmt.Sprintf("shared-%03d", dependency),
								SourceInputIndex: nextInput,
							})
							nextInput++
						}
					}
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := BuildTableLineageGraphRevisionExecutionSchedule(graph, plan); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
