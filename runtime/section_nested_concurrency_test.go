package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/parser"
)

func TestSectionNestedRecordListConcurrentDemandAcrossContexts(t *testing.T) {
	const callers = 24
	var gateCalls atomic.Int32
	gateEntered := make(chan struct{})
	releaseGate := make(chan struct{})
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("Gate", NewThunk(func(*EvaluationContext) (Value, error) {
		if gateCalls.Add(1) == 1 {
			close(gateEntered)
		}
		<-releaseGate
		return NumberFromInt64(40), nil
	})); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`section Alpha;
		shared Payload = [Rows = {Gate, Gate + 2}];
	`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil {
		t.Fatalf("initialize section document: %v", err)
	}
	payload, found, err := value.FieldWithContext("Payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("Payload = %v, %v, %v", payload, found, err)
	}
	rows, found, err := payload.FieldWithContext("Rows", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("Rows = %v, %v, %v", rows, found, err)
	}

	type result struct {
		index int
		value Value
		err error
	}
	results := make(chan result, callers)
	start := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(callers)
	for i := 0; i < callers; i++ {
		index := i % 2
		go func() {
			ready.Done()
			<-start
			item, itemErr := rows.ListItem(NewEvaluationContext(), int64(index))
			results <- result{index: index, value: item, err: itemErr}
		}()
	}
	ready.Wait()
	close(start)
	select {
	case <-gateEntered:
	case <-time.After(time.Second):
		close(releaseGate)
		t.Fatal("nested section dependency did not start")
	}

	// Keep the shared dependency in flight while independent contexts join.
	time.Sleep(10 * time.Millisecond)
	close(releaseGate)

	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			want := "40"
			if got.index == 1 {
				want = "42"
			}
			if got.err != nil || got.value.String() != want {
				t.Fatalf("caller %d (index %d) = (%v, %v), want (%s, nil)", i, got.index, got.value, got.err, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("caller %d did not finish nested lazy demand", i)
		}
	}
	if got := gateCalls.Load(); got != 1 {
		t.Fatalf("host dependency evaluations = %d, want exactly one across %d independent contexts", got, callers)
	}
}
