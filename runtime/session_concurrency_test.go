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

func TestEvaluationSessionConcurrentParentForcingAndChildSnapshots(t *testing.T) {
	const members = 96
	source := "section Main; shared N0 = 1; "
	for i := 1; i < members; i++ {
		source += fmt.Sprintf("shared N%d = N%d + 1; ", i, i-1)
	}
	source += "shared Tail = 1000;"
	parentProgram := parseSessionProgram(t, source)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}

	// Force only a small prefix before concurrent snapshots begin. The rest
	// of the parent's member thunks remain lazy and are completed concurrently
	// with children exporting the parent's completed-value cache.
	if _, found, err := parentValue.FieldWithContext("N0", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force initial parent member: found=%v err=%v", found, err)
	}

	const workers = 12
	const parentWorkers = 8
	start := make(chan struct{})
	var wait sync.WaitGroup
	errors := make(chan error, workers+parentWorkers+1)

	// Several independent contexts demand overlapping members concurrently.
	// All callers must observe the same memoized values without sharing an
	// EvaluationContext between goroutines.
	for worker := 0; worker < parentWorkers; worker++ {
		worker := worker
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			for _, index := range []int{members - 1, 63, 31, 0} {
				name := fmt.Sprintf("N%d", index)
				got, found, err := parentValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found || got.String() != fmt.Sprint(index+1) {
					errors <- fmt.Errorf("parent worker %d %s=%v found=%v err=%v; want %d",
						worker, name, got, found, err, index+1)
					return
				}
			}
		}()
	}

	for worker := 0; worker < workers; worker++ {
		worker := worker
		childSource := source[:len(source)-len("shared Tail = 1000;")] +
			fmt.Sprintf("shared Tail = %d;", 2000+worker)
		childProgram := parseSessionProgram(t, childSource)
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
				parent, childProgram, environment, uint64(worker+2),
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
			for _, member := range []string{"N0", "N31", "N63", "N95"} {
				index := 0
				_, _ = fmt.Sscanf(member, "N%d", &index)
				got, found, err := value.FieldWithContext(member, NewEvaluationContext())
				if err != nil || !found || got.String() != fmt.Sprint(index+1) {
					errors <- fmt.Errorf("worker %d %s=%v found=%v err=%v; want %d",
						worker, member, got, found, err, index+1)
					return
				}
			}
			tail, found, err := value.FieldWithContext("Tail", NewEvaluationContext())
			if err != nil || !found || tail.String() != fmt.Sprint(2000+worker) {
				errors <- fmt.Errorf("worker %d Tail=%v found=%v err=%v; want %d",
					worker, tail, found, err, 2000+worker)
			}
		}()
	}

	close(start)
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}

	parentTail, found, err := parentValue.FieldWithContext("Tail", NewEvaluationContext())
	if err != nil || !found || parentTail.String() != "1000" {
		t.Fatalf("parent Tail=%v found=%v err=%v after child snapshots; want 1000", parentTail, found, err)
	}
	if stats := parent.Stats(); stats.CompletedMembers != members+1 {
		t.Fatalf("parent completed members=%d; want %d", stats.CompletedMembers, members+1)
	}
}

func TestEvaluationSessionFailedSiblingDoesNotPoisonOtherBranches(t *testing.T) {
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

	failedProgram := parseSessionProgram(t, `section Main; shared A = B; shared B = A; shared C = 9;`)
	failed, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		parent, failedProgram, environment, 2,
		EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatalf("create failing branch: %v", err)
	}
	failedValue, err := failed.Evaluate()
	if err != nil {
		t.Fatalf("initialize failing branch record: %v", err)
	}
	if _, _, err := failedValue.FieldWithContext("A", NewEvaluationContext()); err == nil {
		t.Fatal("expected cyclic member evaluation to fail")
	}

	validProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 2; shared C = B + 3;`)
	valid, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		parent, validProgram, environment, 3,
		EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatalf("create valid sibling branch: %v", err)
	}
	validValue, err := valid.Evaluate()
	if err != nil {
		t.Fatalf("evaluate valid sibling branch: %v", err)
	}
	for name, expected := range map[string]string{"A": "10", "B": "12", "C": "15"} {
		got, found, err := validValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || got.String() != expected {
			t.Fatalf("valid sibling %s=%v found=%v err=%v; want %s", name, got, found, err, expected)
		}
	}
	for name, expected := range map[string]string{"A": "1", "B": "3", "C": "6"} {
		got, found, err := parentValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || got.String() != expected {
			t.Fatalf("parent %s=%v found=%v err=%v after failed sibling; want %s", name, got, found, err, expected)
		}
	}
}
