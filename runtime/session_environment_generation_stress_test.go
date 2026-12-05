package runtime

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestIncrementalSessionCreationCapturesCoherentEnvironmentGeneration(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Declare("Host"); err != nil {
		t.Fatal(err)
	}
	parentProgram := parseSessionProgram(t, `section Main; shared A = 1;`)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parentValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	childProgram := parseSessionProgram(t, `section Main; shared A = Host + 1;`)

	const workers = 24
	start := make(chan struct{})
	results := make(chan *EvaluationSession, workers)
	errs := make(chan error, workers+1)
	var group sync.WaitGroup
	group.Add(workers + 1)

	go func() {
		defer group.Done()
		<-start
		if err := environment.Initialize("Host", NumberFromInt64(41)); err != nil {
			errs <- fmt.Errorf("initialize Host: %w", err)
		}
	}()
	for index := 0; index < workers; index++ {
		index := index
		go func() {
			defer group.Done()
			<-start
			child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
				parent, childProgram, environment, uint64(index+2),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
			)
			if err != nil {
				errs <- fmt.Errorf("create child %d: %w", index, err)
				return
			}
			results <- child
		}()
	}
	close(start)
	group.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	count := 0
	for child := range results {
		count++
		if child.hostEnvironmentFingerprint != child.environment.Fingerprint() {
			t.Fatalf("child %d fingerprint does not describe its captured environment snapshot", child.Revision())
		}
		host, err := child.environment.Get("Host")
		switch {
		case errors.Is(err, ErrUninitializedBinding):
			value, evalErr := child.Evaluate()
			if evalErr != nil {
				t.Fatalf("child %d top-level evaluation: %v", child.Revision(), evalErr)
			}
			if _, found, fieldErr := value.FieldWithContext("A", NewEvaluationContext()); !found || !errors.Is(fieldErr, ErrUninitializedBinding) {
				t.Fatalf("child %d A lookup: found=%v err=%v; want uninitialized binding", child.Revision(), found, fieldErr)
			}
		case err == nil:
			if host.String() != "41" {
				t.Fatalf("child %d captured Host=%s; want 41", child.Revision(), host.String())
			}
			value, evalErr := child.Evaluate()
			if evalErr != nil {
				t.Fatalf("child %d evaluate: %v", child.Revision(), evalErr)
			}
			got, found, fieldErr := value.FieldWithContext("A", NewEvaluationContext())
			if fieldErr != nil || !found || got.String() != "42" {
				t.Fatalf("child %d A=%v found=%v err=%v; want 42", child.Revision(), got, found, fieldErr)
			}
		default:
			t.Fatalf("child %d captured invalid Host state: %v", child.Revision(), err)
		}
	}
	if count != workers {
		t.Fatalf("created %d child sessions; want %d", count, workers)
	}
	if got, err := parent.environment.Get("Host"); !errors.Is(err, ErrUninitializedBinding) {
		t.Fatalf("parent environment changed after child construction: Host=%v err=%v", got, err)
	}
}
