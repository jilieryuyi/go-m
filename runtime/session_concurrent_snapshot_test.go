package runtime

import (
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
