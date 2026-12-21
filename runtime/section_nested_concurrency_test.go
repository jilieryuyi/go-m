package runtime

import (
	"context"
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
	contexts := make([]*observedAfterFuncContext, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	for i := 0; i < callers; i++ {
		index := i % 2
		host := &observedAfterFuncContext{Context: context.Background()}
		contexts[i] = host
		go func() {
			ready.Done()
			<-start
			item, itemErr := rows.ListItem(NewEvaluationContextWithContext(host), int64(index))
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

	// Every wait path caller must register its cancellation wake-up. The single
	// caller that owns the shared Gate thunk runs the evaluator itself and is
	// parked inside the host dependency instead of a thunk wait loop, so it is
	// the only one that never registers.
	deadline := time.Now().Add(2 * time.Second)
	for {
		registered := 0
		for _, host := range contexts {
			if host.registrations.Load() > 0 {
				registered++
			}
		}
		if registered == callers-1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseGate)
			t.Fatalf("only %d/%d callers joined the nested lazy wait path, want %d waiters", registered, callers, callers-1)
		}
		time.Sleep(time.Millisecond)
	}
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
