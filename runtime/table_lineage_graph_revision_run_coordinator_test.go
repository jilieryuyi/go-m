package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRevisionRunCoordinatorAvoidsDuplicateSameContextExecution(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	cache := NewMemoryTableLineageResultCache()
	coordinator := &TableLineageGraphRevisionRunCoordinator{}
	var calls atomic.Int32
	evaluate := func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return "value:" + node.ID, nil
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := coordinator.Run(context.Background(), graph, graph, "same-snapshot", cache, 2, evaluate)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := calls.Load(); got != int32(len(graph.Nodes)) {
		t.Fatalf("evaluator calls = %d, want %d (one complete revision)", got, len(graph.Nodes))
	}
	if stats := cache.Stats(); stats.Entries != uint64(len(graph.Nodes)) || stats.Writes != uint64(len(graph.Nodes)) {
		t.Fatalf("cache stats = %#v, want one publication", stats)
	}
}

func TestRevisionRunCoordinatorAllowsDifferentContextsConcurrently(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	coordinator := &TableLineageGraphRevisionRunCoordinator{}
	cache := NewMemoryTableLineageResultCache()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	evaluate := func(ctx context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
		if node.ID == "leaf" {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return node.ID, nil
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, executionContext := range []string{"snapshot-a", "snapshot-b"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			_, err := coordinator.Run(context.Background(), graph, graph, key, cache, 1, evaluate)
			errs <- err
		}(executionContext)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("different execution contexts were unexpectedly serialized")
		}
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRevisionRunCoordinatorRejectsNilAndEmptyInputs(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	var coordinator *TableLineageGraphRevisionRunCoordinator
	if _, err := coordinator.Run(context.Background(), graph, graph, "ctx", NewMemoryTableLineageResultCache(), 1, func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) { return nil, nil }); err == nil {
		t.Fatal("expected nil coordinator error")
	}
	coordinator = &TableLineageGraphRevisionRunCoordinator{}
	if _, err := coordinator.Run(context.Background(), graph, graph, "", NewMemoryTableLineageResultCache(), 1, func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) { return nil, nil }); err == nil {
		t.Fatal("expected empty execution context error")
	}
}


func TestRevisionRunCoordinatorWaitCanBeCancelled(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	coordinator := &TableLineageGraphRevisionRunCoordinator{}
	cache := NewMemoryTableLineageResultCache()
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		_, err := coordinator.Run(context.Background(), graph, graph, "same-context", cache, 1,
			func(ctx context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
				if node.ID == "leaf" {
					close(entered)
					<-release
				}
				return node.ID, nil
			})
		firstDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first revision did not enter evaluator")
	}

	waitCtx, cancel := context.WithCancel(context.Background())
	waitDone := make(chan error, 1)
	go func() {
		_, err := coordinator.Run(waitCtx, graph, graph, "same-context", cache, 1,
			func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
				t.Fatal("cancelled waiter must not evaluate")
				return nil, nil
			})
		waitDone <- err
	}()
	cancel()
	select {
	case err := <-waitDone:
		if err != context.Canceled {
			t.Fatalf("waiting run error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled waiter remained blocked")
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
}

func TestRevisionRunCoordinatorRejectsAlreadyCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	graph := lineageRevisionRunnerFixture()
	coordinator := &TableLineageGraphRevisionRunCoordinator{}
	_, err := coordinator.Run(ctx, graph, graph, "ctx", NewMemoryTableLineageResultCache(), 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) { return nil, nil })
	if err != context.Canceled {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
