package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestEvaluationSessionConcurrentSnapshotsDuringEvaluation(t *testing.T) {
	const members = 96
	program := benchmarkSessionProgramForTest(t, members)
	environment := NewEnvironment(nil)
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}

	var workers sync.WaitGroup
	start := make(chan struct{})
	workers.Add(4)
	for worker := 0; worker < 4; worker++ {
		go func() {
			defer workers.Done()
			<-start
			for i := 0; i < 40; i++ {
				_ = session.Stats()
				_ = session.MemberStatuses()
				_ = session.CacheHistory()
				_ = session.EvaluationStatus()
			}
		}()
	}
	close(start)
	if _, err := session.Evaluate(); err != nil {
		t.Fatal(err)
	}
	forceSessionMembers(t, session, members)
	workers.Wait()

	stats := session.Stats()
	if stats.TotalMembers != members {
		t.Fatalf("total members = %d; want %d", stats.TotalMembers, members)
	}
	if stats.CompletedMembers != members {
		t.Fatalf("completed members = %d; want %d", stats.CompletedMembers, members)
	}
}


// BenchmarkEvaluationSessionConcurrentSnapshots measures the read-only
// observability surface under concurrent callers after evaluation has settled.
// Each operation returns a defensive snapshot; callers must not share mutable
// snapshot values between goroutines.
func BenchmarkEvaluationSessionConcurrentSnapshots(b *testing.B) {
	const members = 96
	program := benchmarkSessionProgram(b, members)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := session.Evaluate(); err != nil {
		b.Fatal(err)
	}
	forceBenchmarkMembers(b, session, members)
	b.ResetTimer()

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = session.Stats()
			_ = session.MemberStatuses()
			_ = session.CacheHistory()
			_ = session.EvaluationStatus()
		}
	})
}

func TestIncrementalSessionCreationDuringParentMemberEvaluation(t *testing.T) {
	const members = 64
	program := benchmarkSessionProgramForTest(t, members)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	forceDone := make(chan error, 1)
	go func() {
		<-start
		context := NewEvaluationContext()
		for i := 0; i < members; i++ {
			if _, found, err := parentValue.FieldWithContext(fmt.Sprintf("Value%d", i), context); err != nil {
				forceDone <- err
				return
			} else if !found {
				forceDone <- fmt.Errorf("Value%d was not found", i)
				return
			}
		}
		forceDone <- nil
	}()

	close(start)
	child, _, report, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, 2)
	if err != nil {
		t.Fatalf("create child while parent members are being forced: %v", err)
	}
	if err := <-forceDone; err != nil {
		t.Fatalf("force parent members concurrently with child creation: %v", err)
	}

	if child.Revision() != 2 {
		t.Fatalf("child revision = %d; want 2", child.Revision())
	}
	if report.CandidatesExamined == 0 {
		t.Fatal("child cache inheritance examined no candidates")
	}
	if got := child.Stats().CacheHistoryVersions; got != 1 {
		t.Fatalf("child cache history versions = %d; want 1", got)
	}
	for i, status := range child.MemberStatuses() {
		if status.Identity.Member == "" {
			t.Fatalf("child member status %d has empty identity: %+v", i, status)
		}
	}

	// A child created during parent evaluation must remain independently
	// evaluable even if some values were or were not ready at the snapshot.
	forceSessionMembers(t, child, members)
	stats := child.Stats()
	if stats.TotalMembers != members || stats.CompletedMembers != members {
		t.Fatalf("child stats after forcing = %+v; want %d completed members", stats, members)
	}
}
