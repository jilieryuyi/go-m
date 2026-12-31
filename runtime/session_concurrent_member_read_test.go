package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestEvaluationSessionConcurrentReadsShareMemberThunk(t *testing.T) {
	const readers = 32
	program := benchmarkSessionProgramForTest(t, 1)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		t.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	errs := make(chan error, readers)
	var workers sync.WaitGroup
	workers.Add(readers)
	for i := 0; i < readers; i++ {
		go func() {
			defer workers.Done()
			<-start
			member, found, err := value.FieldWithContext("Value0", NewEvaluationContext())
			if err != nil {
				errs <- err
				return
			}
			if !found {
				errs <- fmt.Errorf("Value0 not found")
				return
			}
			if got, want := member.String(), "1"; got != want {
				errs <- fmt.Errorf("Value0 = %s; want %s", got, want)
			}
		}()
	}
	close(start)
	workers.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	stats := session.Stats()
	if stats.CompletedMembers != 1 {
		t.Fatalf("completed members = %d; want 1", stats.CompletedMembers)
	}
}

func BenchmarkEvaluationSessionConcurrentMemberRead(b *testing.B) {
	program := benchmarkSessionProgram(b, 1)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 1)
	if err != nil {
		b.Fatal(err)
	}
	value, err := session.Evaluate()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			member, found, err := value.FieldWithContext("Value0", NewEvaluationContext())
			if err != nil || !found || member.String() != "1" {
				b.Errorf("read Value0: found=%v value=%v err=%v", found, member, err)
			}
		}
	})
}
