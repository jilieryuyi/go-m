package runtime

import (
	"fmt"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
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

func TestEvaluationSessionConcurrentSiblingEvaluationIsolation(t *testing.T) {
	const workers = 16
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = A + 2; shared C = B + 3;`)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A", "B", "C"} {
		if _, _, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil {
			t.Fatal(err)
		}
	}

	programs := make([]*ast.Program, workers)
	for worker := 0; worker < workers; worker++ {
		a := worker + 10
		bOffset := worker + 1
		source := fmt.Sprintf(
			"section Main; shared A = %d; shared B = A + %d; shared C = B + 3;",
			a, bOffset,
		)
		programs[worker] = parseSessionProgram(t, source)
	}

	var wait sync.WaitGroup
	errors := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		worker := worker
		wait.Add(1)
		go func() {
			defer wait.Done()
			a := worker + 10
			bOffset := worker + 1
			child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
				parent, programs[worker], environment, uint64(worker+2),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
			)
			if err != nil {
				errors <- fmt.Errorf("worker %d create child: %w", worker, err)
				return
			}
			value, err := child.Evaluate()
			if err != nil {
				errors <- fmt.Errorf("worker %d evaluate child: %w", worker, err)
				return
			}
			want := map[string]string{
				"A": fmt.Sprint(a),
				"B": fmt.Sprint(a + bOffset),
				"C": fmt.Sprint(a + bOffset + 3),
			}
			for name, expected := range want {
				got, found, err := value.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found || got.String() != expected {
					errors <- fmt.Errorf("worker %d %s=%v found=%v err=%v; want %s",
						worker, name, got, found, err, expected)
					return
				}
			}
		}()
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}

	for name, expected := range map[string]string{"A": "1", "B": "3", "C": "6"} {
		got, found, err := parentValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || got.String() != expected {
			t.Fatalf("parent %s=%v found=%v err=%v after concurrent branches; want %s",
				name, got, found, err, expected)
		}
	}
}
