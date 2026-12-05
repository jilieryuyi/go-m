package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestEvaluationSessionConcurrentIncrementalSnapshots(t *testing.T) {
	const members = 80
	program := benchmarkSessionProgramForTest(t, members)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	forceSessionMembers(t, parent, members)

	const workers = 12
	var wait sync.WaitGroup
	errors := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for iteration := 0; iteration < 8; iteration++ {
				revision := uint64(worker*8 + iteration + 2)
				child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
					parent, program, environment, revision,
					EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
				)
				if err != nil {
					errors <- fmt.Errorf("worker %d create session: %w", worker, err)
					return
				}
				stats := child.Stats()
				if stats.CacheReusedValues != members {
					errors <- fmt.Errorf("worker %d reused %d members; want %d", worker, stats.CacheReusedValues, members)
					return
				}
				if stats.CacheHistoryVersions > 2 {
					errors <- fmt.Errorf("worker %d retained %d history versions; limit is 2", worker, stats.CacheHistoryVersions)
					return
				}
			}
		}(worker)
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
}
