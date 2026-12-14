package runtime

import (
	"math/rand"
	"reflect"
	"testing"
)

func revisionImpactTestGraph(revision, outputs int) TableLineageGraph {
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, outputs),
		Nodes: make([]ColumnLineageGraphNode, 0, outputs*2),
		Edges: make([]ColumnLineageGraphEdge, 0, outputs),
	}
	for n := 0; n < outputs; n++ {
		rootID := fmtLineageTestID(n*2)
		sourceID := fmtLineageTestID(n*2 + 1)
		graph.Roots[n] = TableLineageRoot{OutputName: "output_" + fmtLineageTestID(n), NodeID: rootID}
		graph.Nodes = append(graph.Nodes,
			ColumnLineageGraphNode{ID: rootID, PlanNodeID: rootID, Operation: "Project", Column: "output_" + fmtLineageTestID(n)},
			ColumnLineageGraphNode{ID: sourceID, PlanNodeID: sourceID, Operation: "Source", Column: "column_" + fmtLineageTestID(n) + "_r" + fmtLineageTestID(revision), Terminal: true},
		)
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: rootID, To: sourceID, SourceInputIndex: revision % 3})
	}
	return graph
}

func TestBuildTableLineageGraphRevisionImpactRandomizedDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(664))
	for scenario := 0; scenario < 40; scenario++ {
		revisionCount := 2 + rng.Intn(7)
		outputCount := 1 + rng.Intn(18)
		indexes := make([]*TableLineageGraphIndex, revisionCount)
		for revision := 0; revision < revisionCount; revision++ {
			graph := revisionImpactTestGraph(revision, outputCount)
			// Randomly keep some output dependencies stable across revisions.
			if revision > 0 {
				previous := indexes[revision-1].Graph()
				for output := 0; output < outputCount; output++ {
					if rng.Intn(3) == 0 {
						graph.Nodes[output*2+1] = previous.Nodes[output*2+1]
						graph.Edges[output] = previous.Edges[output]
					}
				}
			}
			index, err := NewTableLineageGraphIndex(graph)
			if err != nil { t.Fatalf("scenario %d revision %d: %v", scenario, revision, err) }
			indexes[revision] = index
		}
		got, err := BuildTableLineageGraphRevisionImpact(indexes)
		if err != nil { t.Fatalf("scenario %d: %v", scenario, err) }

		wantOutputs := make([]string, 0)
		seen := make(map[string]struct{})
		wantTransitions := make([]TableLineageGraphDiff, 0, revisionCount-1)
		for revision := 1; revision < revisionCount; revision++ {
			diff, err := DiffTableLineageGraphIndexes(indexes[revision-1], indexes[revision])
			if err != nil { t.Fatalf("scenario %d transition %d: %v", scenario, revision, err) }
			wantTransitions = append(wantTransitions, diff)
			for _, name := range diff.AffectedOutputs {
				if _, ok := seen[name]; !ok { seen[name] = struct{}{}; wantOutputs = append(wantOutputs, name) }
			}
			for _, change := range diff.OutputChanges {
				if _, ok := seen[change.OutputName]; !ok { seen[change.OutputName] = struct{}{}; wantOutputs = append(wantOutputs, change.OutputName) }
			}
		}
		if !reflect.DeepEqual(got.AffectedOutputs, wantOutputs) {
			t.Fatalf("scenario %d affected outputs mismatch: got %v want %v", scenario, got.AffectedOutputs, wantOutputs)
		}
		if !reflect.DeepEqual(got.Transitions, wantTransitions) {
			t.Fatalf("scenario %d transition diffs differ from independent calculation", scenario)
		}
		firstNames := existingLineageOutputNames(indexes[0].Graph(), wantOutputs)
		lastNames := existingLineageOutputNames(indexes[revisionCount-1].Graph(), wantOutputs)
		wantBefore, wantAfter := TableLineageGraph{}, TableLineageGraph{}
		if len(firstNames) > 0 {
			wantBefore, err = indexes[0].SubgraphForOutputs(firstNames)
			if err != nil { t.Fatal(err) }
		}
		if len(lastNames) > 0 {
			wantAfter, err = indexes[revisionCount-1].SubgraphForOutputs(lastNames)
			if err != nil { t.Fatal(err) }
		}
		if !reflect.DeepEqual(got.Before, wantBefore) || !reflect.DeepEqual(got.After, wantAfter) {
			t.Fatalf("scenario %d endpoint subgraphs differ from indexed reference", scenario)
		}
	}
}

func BenchmarkBuildTableLineageGraphRevisionImpact(b *testing.B) {
	const revisionCount, outputCount = 12, 500
	indexes := make([]*TableLineageGraphIndex, revisionCount)
	for revision := range indexes {
		index, err := NewTableLineageGraphIndex(revisionImpactTestGraph(revision, outputCount))
		if err != nil { b.Fatal(err) }
		indexes[revision] = index
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := BuildTableLineageGraphRevisionImpact(indexes); err != nil { b.Fatal(err) }
	}
}
