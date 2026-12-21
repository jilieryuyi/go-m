package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"strings"
	"testing"
	"time"
)

func executionEngineFixture() (TableLineageGraph, TableLineageGraphRevisionExecutionPlan) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out-a", NodeID: "root-a"}, {OutputName: "out-b", NodeID: "root-b"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root-a", PlanNodeID: "pa", Operation: "Project", Column: "out-a"},
			{ID: "root-b", PlanNodeID: "pb", Operation: "Project", Column: "out-b"},
			{ID: "shared", PlanNodeID: "s", Operation: "Transform", Column: "x"},
			{ID: "left", PlanNodeID: "l", Operation: "Source", Column: "l", Terminal: true},
			{ID: "right", PlanNodeID: "r", Operation: "Source", Column: "r", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root-a", To: "shared"}, {From: "root-b", To: "shared"},
			{From: "shared", To: "left"}, {From: "shared", To: "right"},
		},
	}
	plan := TableLineageGraphRevisionExecutionPlan{Recompute: []TableLineageNodeExecutionDecision{
		{NodeID: "root-a"}, {NodeID: "root-b"}, {NodeID: "shared"}, {NodeID: "left"}, {NodeID: "right"},
	}}
	return graph, plan
}

func TestExecuteTableLineageGraphRevisionExecutesDependenciesBeforeConsumers(t *testing.T) {
	graph, plan := executionEngineFixture()
	result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 2,
		func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			switch node.ID {
			case "left", "right":
				return node.ID, nil
			case "shared":
				if inputs["left"] != "left" || inputs["right"] != "right" {
					t.Fatalf("shared inputs = %#v", inputs)
				}
				return "shared-value", nil
			case "root-a", "root-b":
				if inputs["shared"] != "shared-value" {
					t.Fatalf("%s inputs = %#v", node.ID, inputs)
				}
				return node.ID + "-value", nil
			default:
				t.Fatalf("unexpected node %q", node.ID)
				return nil, nil
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if result.Values["root-a"] != "root-a-value" || result.Values["root-b"] != "root-b-value" {
		t.Fatalf("final values = %#v", result.Values)
	}
	if len(result.Schedule.Stages) != 3 {
		t.Fatalf("stages = %#v", result.Schedule.Stages)
	}
}

func TestExecuteTableLineageGraphRevisionReusesCachedValues(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p", Operation: "Project", Column: "out"},
			{ID: "cached", PlanNodeID: "c", Operation: "Source", Column: "x", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "cached"}},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Reusable: []TableLineageCachedNodeLookup{{AfterNodeID: "cached", Hit: true, Value: "cached-value"}},
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root"}},
	}
	called := false
	result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 1,
		func(_ context.Context, _ ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			called = true
			if inputs["cached"] != "cached-value" {
				t.Fatalf("cached dependency = %#v", inputs)
			}
			return "computed", nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if !called || result.Values["cached"] != "cached-value" || result.Values["root"] != "computed" {
		t.Fatalf("execution result = %#v, called=%v", result, called)
	}
	if result.Stats.ReusedNodeCount != 1 || result.Stats.PlannedRecomputeNodeCount != 1 ||
		result.Stats.EvaluatedNodeCount != 1 || result.Stats.CommittedNodeCount != 1 {
		t.Fatalf("execution stats = %#v", result.Stats)
	}
}

func TestExecuteTableLineageGraphRevisionBoundsConcurrency(t *testing.T) {
	graph, plan := executionEngineFixture()
	var active, maximum atomic.Int32
	started := make(chan struct{}, 5)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	done := make(chan struct {
		result TableLineageGraphExecutionResult
		err    error
	}, 1)
	go func() {
		result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 2,
			func(ctx context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
				current := active.Add(1)
				for {
					old := maximum.Load()
					if current <= old || maximum.CompareAndSwap(old, current) {
						break
					}
				}
				started <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					active.Add(-1)
					return nil, ctx.Err()
				}
				active.Add(-1)
				return node.ID, nil
			})
		done <- struct {
			result TableLineageGraphExecutionResult
			err    error
		}{result: result, err: err}
	}()

	// The first scheduled stage contains two independent nodes. Hold both
	// evaluators until both have entered, making the concurrency assertion
	// independent of goroutine scheduling speed.
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("two same-stage evaluators did not start")
		}
	}
	close(release)

	var outcome struct {
		result TableLineageGraphExecutionResult
		err    error
	}
	select {
	case outcome = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("lineage execution did not finish after releasing evaluators")
	}
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	if maximum.Load() != 2 {
		t.Fatalf("maximum concurrency = %d, want exactly 2", maximum.Load())
	}
	if outcome.result.Stats.PlannedRecomputeNodeCount != 5 || outcome.result.Stats.EvaluatedNodeCount != 5 ||
		outcome.result.Stats.SuccessfulEvaluationCount != 5 || outcome.result.Stats.CommittedNodeCount != 5 ||
		outcome.result.Stats.CompletedStageCount != 3 || outcome.result.Stats.MaxConcurrentEvaluations != 2 {
		t.Fatalf("execution stats = %#v", outcome.result.Stats)
	}
}

func TestExecuteTableLineageGraphRevisionStopsAfterEvaluatorError(t *testing.T) {
	graph, plan := executionEngineFixture()
	wantErr := errors.New("source failed")
	calls := atomic.Int32{}
	result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			calls.Add(1)
			if node.ID == "left" {
				return nil, wantErr
			}
			return node.ID, nil
		})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped source error", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("evaluator calls = %d, want 1", calls.Load())
	}
	if result.Stats.EvaluatedNodeCount != 1 || result.Stats.FailedEvaluationCount != 1 ||
		result.Stats.CommittedNodeCount != 0 || result.Stats.CompletedStageCount != 0 {
		t.Fatalf("failed-stage stats = %#v", result.Stats)
	}
}

func TestExecuteTableLineageGraphRevisionHonorsCancellation(t *testing.T) {
	graph, plan := executionEngineFixture()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, err := ExecuteTableLineageGraphRevision(ctx, graph, plan, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context canceled", err)
	}
	if called {
		t.Fatal("evaluator ran after cancellation")
	}
}


func TestExecuteTableLineageGraphRevisionCancelsSiblingAndDoesNotCommitFailedStage(t *testing.T) {
	graph, plan := executionEngineFixture()
	wantErr := errors.New("left source failed")
	rightStarted := make(chan struct{})
	rightCancelled := make(chan struct{})
	result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 2,
		func(ctx context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			switch node.ID {
			case "left":
				<-rightStarted
				return nil, wantErr
			case "right":
				close(rightStarted)
				<-ctx.Done()
				close(rightCancelled)
				return nil, ctx.Err()
			default:
				return nil, errors.New("later stage must not execute")
			}
		})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want originating evaluator error", err)
	}
	select {
	case <-rightCancelled:
	default:
		t.Fatal("sibling evaluator did not observe cancellation")
	}
	if _, ok := result.Values["left"]; ok {
		t.Fatal("successful values from a failed stage must not be committed")
	}
	if _, ok := result.Values["right"]; ok {
		t.Fatal("failed stage must not publish sibling values")
	}
}

func TestExecuteTableLineageGraphRevisionExternalCancellationDoesNotCommitStage(t *testing.T) {
	graph, plan := executionEngineFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct {
		result TableLineageGraphExecutionResult
		err error
	}, 1)
	go func() {
		result, err := ExecuteTableLineageGraphRevision(ctx, graph, plan, 1,
			func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
				close(started)
				<-release // Deliberately ignores cancellation and returns success.
				return "late-value", nil
			})
		done <- struct {
			result TableLineageGraphExecutionResult
			err error
		}{result: result, err: err}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("evaluator did not start")
	}
	cancel()
	close(release)
	select {
	case outcome := <-done:
		if !errors.Is(outcome.err, context.Canceled) {
			t.Fatalf("error = %v, want context canceled", outcome.err)
		}
		if len(outcome.result.Values) != 0 {
			t.Fatalf("externally cancelled stage committed values: %#v", outcome.result.Values)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("execution did not stop after evaluator returned")
	}
}


func TestExecuteTableLineageGraphRevisionCancellationAtSuccessfulStageReturnDoesNotCommit(t *testing.T) {
	graph, plan := executionEngineFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := atomic.Int32{}
	result, err := ExecuteTableLineageGraphRevision(ctx, graph, plan, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			calls.Add(1)
			// Simulate an evaluator whose external operation succeeds at the
			// same moment the caller abandons the revision.
			cancel()
			return "late-success", nil
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("evaluator calls = %d, want 1", calls.Load())
	}
	if len(result.Values) != 0 {
		t.Fatalf("cancelled stage leaked values: %#v", result.Values)
	}
	if result.Stats.SuccessfulEvaluationCount != 1 || result.Stats.CommittedNodeCount != 0 {
		t.Fatalf("cancellation boundary stats = %#v", result.Stats)
	}
}


func TestExecuteTableLineageGraphRevisionSelectsFailureInScheduleOrder(t *testing.T) {
	graph, plan := executionEngineFixture()
	leftErr := errors.New("left source failed")
	rightErr := errors.New("right source failed")
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	type outcome struct {
		result TableLineageGraphExecutionResult
		err    error
	}
	done := make(chan outcome, 1)

	go func() {
		result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 2,
			func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
				started <- struct{}{}
				<-release
				switch node.ID {
				case "left":
					return nil, leftErr
				case "right":
					return nil, rightErr
				default:
					return nil, errors.New("later stage must not execute")
				}
			})
		done <- outcome{result: result, err: err}
	}()

	// Both evaluators must be in flight before either error is released. This
	// tests deterministic schedule-order selection without relying on sleeps
	// or assuming which worker the scheduler happens to run first.
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("both concurrent evaluators did not start")
		}
	}
	close(release)

	var got outcome
	select {
	case got = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("lineage execution did not finish after releasing both evaluators")
	}

	if !errors.Is(got.err, leftErr) {
		t.Fatalf("error = %v, want schedule-first error %v", got.err, leftErr)
	}
	if errors.Is(got.err, rightErr) {
		t.Fatalf("error = %v unexpectedly selected the other concurrent failure", got.err)
	}
	if len(got.result.Values) != 0 {
		t.Fatalf("failed stage committed values: %#v", got.result.Values)
	}
	if got.result.Stats.EvaluatedNodeCount != 2 || got.result.Stats.FailedEvaluationCount != 2 ||
		got.result.Stats.CommittedNodeCount != 0 || got.result.Stats.CompletedStageCount != 0 {
		t.Fatalf("failed-stage stats = %#v", got.result.Stats)
	}
}


func TestExecuteTableLineageGraphRevisionContainsEvaluatorPanic(t *testing.T) {
	graph, plan := executionEngineFixture()
	result, err := ExecuteTableLineageGraphRevision(context.Background(), graph, plan, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			if node.ID == "left" {
				panic("broken host callback")
			}
			return node.ID, nil
		})
	if err == nil || !strings.Contains(err.Error(), "evaluator panic: broken host callback") {
		t.Fatalf("error = %v, want contained evaluator panic", err)
	}
	if result.Stats.EvaluatedNodeCount != 1 || result.Stats.FailedEvaluationCount != 1 ||
		result.Stats.SuccessfulEvaluationCount != 0 || result.Stats.CommittedNodeCount != 0 ||
		result.Stats.CompletedStageCount != 0 {
		t.Fatalf("panic-stage stats = %#v", result.Stats)
	}
	if len(result.Values) != 0 {
		t.Fatalf("panicking stage published values: %#v", result.Values)
	}
}
