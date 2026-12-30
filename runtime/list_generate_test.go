package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListGenerateStateMachineAndSelector(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `List.Generate(()=>1, each _ <= 5, each _ + 1)`, want: `{1, 2, 3, 4, 5}`},
		{source: `List.Generate(()=>1, each _ <= 5, each _ + 1, each _ * 10)`, want: `{10, 20, 30, 40, 50}`},
		{source: `List.Generate(()=>1, each false, each _ + 1)`, want: `{}`},
		{source: `List.Generate(()=>1, each _ <= 3, each _ + 1, null)`, want: `{1, 2, 3}`},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("result = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestListGenerateDoesNotEvaluateNextUntilAnotherItemIsDemanded(t *testing.T) {
	nextCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(7), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		return NumberFromInt64(8), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	first, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "7" {
		t.Fatalf("first item = %s, err=%v; want 7", first.String(), err)
	}
	if nextCalls != 0 {
		t.Fatalf("next callback calls after first item = %d, want 0", nextCalls)
	}
	second, err := generated.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "8" {
		t.Fatalf("second item = %s, err=%v; want 8", second.String(), err)
	}
	if nextCalls != 1 {
		t.Fatalf("next callback calls after second item = %d, want 1", nextCalls)
	}
}

func TestListGenerateRejectsInvalidCallbacksAndConditionResults(t *testing.T) {
	for _, source := range []string{
		`List.Generate(1, each true, each _ + 1)`,
		`List.Generate(()=>1, each true, each _ + 1, 9)`,
		`List.Generate(()=>1, each true)`,
		`List.First(List.Generate(()=>1, each 1, each _ + 1))`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			_, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err == nil {
				t.Fatalf("expected evaluation error for %s", source)
			}
		})
	}
}

func TestListGeneratePreservesCallbackErrors(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Generate(()=>1, each true, each error "next failed")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatal(err)
	}
	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first item = %s, err=%v; next callback must remain deferred", first.String(), err)
	}
	_, err = value.ListItem(NewEvaluationContext(), 1)
	if err == nil || !strings.Contains(err.Error(), "next failed") {
		t.Fatalf("second item error = %v, want the next callback error", err)
	}
}

func TestListGenerateRetriesTransientNextFailureWithoutAdvancingState(t *testing.T) {
	nextCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(a[0].String() != "3"), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		if nextCalls == 1 {
			return Value{}, ErrEvaluationRowLimit
		}
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	first, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", first.String(), err)
	}
	if _, err := generated.ListItem(NewEvaluationContext(), 1); err == nil || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first next attempt error = %v, want ErrEvaluationRowLimit", err)
	}
	second, err := generated.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("retried second item = %s, err=%v; want 2", second.String(), err)
	}
	if nextCalls != 2 {
		t.Fatalf("next callback calls = %d, want 2", nextCalls)
	}
}


func TestListGenerateRetriesTransientInitialFailure(t *testing.T) {
	initialCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		initialCalls++
		if initialCalls == 1 {
			return Value{}, ErrEvaluationRowLimit
		}
		return NumberFromInt64(11), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(12), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generated.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first initial attempt error = %v, want ErrEvaluationRowLimit", err)
	}
	got, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "11" {
		t.Fatalf("retried initial item = %s, err=%v; want 11", got.String(), err)
	}
	if initialCalls != 2 {
		t.Fatalf("initial calls = %d, want 2", initialCalls)
	}
}

func TestListGenerateRetriesConditionWithoutRepeatingNext(t *testing.T) {
	conditionCalls := 0
	nextCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		if conditionCalls == 2 {
			return Value{}, ErrEvaluationRowLimit
		}
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := generated.ListItem(NewEvaluationContext(), 0); err != nil || got.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", got.String(), err)
	}
	if _, err := generated.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first condition attempt error = %v, want ErrEvaluationRowLimit", err)
	}
	if got, err := generated.ListItem(NewEvaluationContext(), 1); err != nil || got.String() != "2" {
		t.Fatalf("retried second item = %s, err=%v; want 2", got.String(), err)
	}
	if nextCalls != 1 {
		t.Fatalf("next calls = %d, want 1", nextCalls)
	}
	if conditionCalls != 3 {
		t.Fatalf("condition calls = %d, want 3", conditionCalls)
	}
}

func TestListGenerateRetriesSelectorWithoutRepeatingCondition(t *testing.T) {
	conditionCalls := 0
	selectorCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(5), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(6), nil
	}))
	selector := FunctionValue(stdlibFunction("test.selector", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		selectorCalls++
		if selectorCalls == 1 {
			return Value{}, ErrEvaluationRowLimit
		}
		return NumberFromInt64(50), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next, selector}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generated.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first selector attempt error = %v, want ErrEvaluationRowLimit", err)
	}
	got, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "50" {
		t.Fatalf("retried selected item = %s, err=%v; want 50", got.String(), err)
	}
	if conditionCalls != 1 {
		t.Fatalf("condition calls = %d, want 1", conditionCalls)
	}
	if selectorCalls != 2 {
		t.Fatalf("selector calls = %d, want 2", selectorCalls)
	}
}


func TestListGenerateCommitsInitialCallbackBeforeOwnerCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	initialCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		initialCalls++
		if initialCalls == 1 {
			cancel()
		}
		return NumberFromInt64(21), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(22), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	canceled := NewEvaluationContextWithLimits(hostContext, 10, 64)
	if _, err := generated.ListItem(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled initial attempt error = %v, want context.Canceled", err)
	}
	got, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "21" {
		t.Fatalf("retried initial item = %s, err=%v; want 21", got.String(), err)
	}
	if initialCalls != 1 {
		t.Fatalf("initial calls = %d, want 1; successful initial result must be committed", initialCalls)
	}
}


func TestListGenerateConcurrentConsumersPublishOrderedItemsOnce(t *testing.T) {
	var mu sync.Mutex
	initialCalls, conditionCalls, nextCalls := 0, 0, 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		mu.Lock()
		initialCalls++
		mu.Unlock()
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		mu.Lock()
		conditionCalls++
		mu.Unlock()
		return LogicalValue(a[0].String() != "3"), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		mu.Lock()
		nextCalls++
		mu.Unlock()
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	values := make([]Value, 2)
	errs := make([]error, 2)
	for index := range values {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			values[index], errs[index] = generated.ListItem(NewEvaluationContext(), int64(index))
		}(index)
	}
	wg.Wait()
	for index := range values {
		if errs[index] != nil {
			t.Fatalf("consumer %d: %v", index, errs[index])
		}
	}
	if values[0].String() != "1" || values[1].String() != "2" {
		t.Fatalf("concurrent results = (%s, %s), want (1, 2)", values[0].String(), values[1].String())
	}
	mu.Lock()
	defer mu.Unlock()
	if initialCalls != 1 || conditionCalls != 2 || nextCalls != 1 {
		t.Fatalf("callback counts initial/condition/next = %d/%d/%d, want 1/2/1", initialCalls, conditionCalls, nextCalls)
	}
}


func TestListGenerateTerminalPathsReleaseProducer(t *testing.T) {
	for _, test := range []struct {
		name      string
		condition func([]Value, *EvaluationContext) (Value, error)
		wantErr   error
	}{
		{
			name: "false condition",
			condition: func(_ []Value, _ *EvaluationContext) (Value, error) {
				return LogicalValue(false), nil
			},
			wantErr: ErrListIndexOutOfRange,
		},
		{
			name: "permanent callback error",
			condition: func(_ []Value, _ *EvaluationContext) (Value, error) {
				return Value{}, ErrTypeMismatch
			},
			wantErr: ErrTypeMismatch,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				return NumberFromInt64(1), nil
			}))
			condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, test.condition))
			next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				return NumberFromInt64(2), nil
			}))
			generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			_, err = generated.ListItem(NewEvaluationContext(), 0)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("terminal item error = %v, want %v", err, test.wantErr)
			}
			generator := generated.listGenerator
			generator.mu.Lock()
			defer generator.mu.Unlock()
			if generator.next != nil {
				t.Fatal("terminal generator retained its producer callback")
			}
			if generator.pipeline != nil {
				t.Fatal("terminal generator retained transform pipeline metadata")
			}
			if test.name == "false condition" && !generator.done {
				t.Fatal("false condition did not mark generator done")
			}
			if test.name == "permanent callback error" && !errors.Is(generator.err, ErrTypeMismatch) {
				t.Fatalf("terminal generator error = %v, want ErrTypeMismatch", generator.err)
			}
		})
	}
}

func TestListGenerateCanceledWaiterDoesNotAbortSharedProducer(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	initial := FunctionValue(stdlibFunction("test.blockingInitial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		close(started)
		<-release
		return NumberFromInt64(41), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(42), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	producerResult := make(chan error, 1)
	go func() {
		value, itemErr := generated.ListItem(NewEvaluationContext(), 0)
		if itemErr == nil && value.String() != "41" {
			itemErr = errors.New("producer returned an unexpected value")
		}
		producerResult <- itemErr
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("producer callback did not start")
	}

	waiterHost, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, itemErr := generated.ListItem(NewEvaluationContextWithContext(waiterHost), 0)
		waiterResult <- itemErr
	}()

	generator := generated.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancelWaiter()
			close(release)
			t.Fatal("second consumer did not enter the producer wait")
		}
		time.Sleep(time.Millisecond)
	}

	cancelWaiter()
	select {
	case waiterErr := <-waiterResult:
		if !errors.Is(waiterErr, context.Canceled) {
			close(release)
			t.Fatalf("canceled waiter error = %v, want context.Canceled", waiterErr)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("canceled waiter did not wake promptly")
	}

	close(release)
	select {
	case producerErr := <-producerResult:
		if producerErr != nil {
			t.Fatalf("shared producer failed after waiter cancellation: %v", producerErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shared producer did not complete")
	}

	// The successfully published item remains available to a fresh consumer.
	got, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "41" {
		t.Fatalf("fresh consumer item = %s, err=%v; want 41", got.String(), err)
	}
}

func TestListGenerateCanceledProducerHandsOffToIndependentWaiter(t *testing.T) {
	started := make(chan struct{})
	allowCancel := make(chan struct{})
	producerHost, cancelProducer := context.WithCancel(context.Background())
	initialCalls := 0
	conditionCalls := 0

	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		initialCalls++
		if initialCalls == 1 {
			close(started)
			<-allowCancel
			cancelProducer()
		}
		return NumberFromInt64(73), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(74), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	producerResult := make(chan error, 1)
	go func() {
		_, itemErr := generated.ListItem(NewEvaluationContextWithContext(producerHost), 0)
		producerResult <- itemErr
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("producer callback did not start")
	}

	waiterHost, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	waiterResult := make(chan error, 1)
	go func() {
		value, itemErr := generated.ListItem(NewEvaluationContextWithContext(waiterHost), 0)
		if itemErr == nil && value.String() != "73" {
			itemErr = errors.New("waiter received an unexpected generated value")
		}
		waiterResult <- itemErr
	}()

	generator := generated.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters > 0 {
			break
		}
		if time.Now().After(deadline) {
			close(allowCancel)
			t.Fatal("independent consumer did not enter the producer wait")
		}
		time.Sleep(time.Millisecond)
	}

	close(allowCancel)
	select {
	case producerErr := <-producerResult:
		if !errors.Is(producerErr, context.Canceled) {
			t.Fatalf("producer error = %v, want context.Canceled", producerErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled producer did not return")
	}
	select {
	case waiterErr := <-waiterResult:
		if waiterErr != nil {
			t.Fatalf("independent waiter failed to take over production: %v", waiterErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("independent waiter did not resume production")
	}

	if initialCalls != 1 {
		t.Fatalf("initial callback calls = %d, want 1; committed initial state must not repeat", initialCalls)
	}
	if conditionCalls != 1 {
		t.Fatalf("condition callback calls = %d, want 1", conditionCalls)
	}
}

func TestListGenerateMultipleCanceledWaitersLeaveLiveWaiterUnaffected(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		close(started)
		<-release
		return NumberFromInt64(91), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(92), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	producerResult := make(chan error, 1)
	go func() {
		value, itemErr := generated.ListItem(NewEvaluationContext(), 0)
		if itemErr == nil && value.String() != "91" {
			itemErr = errors.New("producer returned an unexpected item")
		}
		producerResult <- itemErr
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("producer did not start")
	}

	const waiterCount = 3
	cancels := make([]context.CancelFunc, waiterCount)
	results := make([]chan error, waiterCount)
	for i := 0; i < waiterCount; i++ {
		host, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		results[i] = make(chan error, 1)
		go func(result chan error, ctx context.Context) {
			_, itemErr := generated.ListItem(NewEvaluationContextWithContext(ctx), 0)
			result <- itemErr
		}(results[i], host)
	}
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()

	generator := generated.listGenerator
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiters := generator.waiters
		generator.mu.Unlock()
		if waiters == waiterCount {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("registered waiters = %d, want %d", waiters, waiterCount)
		}
		time.Sleep(time.Millisecond)
	}

	cancels[0]()
	cancels[1]()
	for i := 0; i < 2; i++ {
		select {
		case waiterErr := <-results[i]:
			if !errors.Is(waiterErr, context.Canceled) {
				close(release)
				t.Fatalf("canceled waiter %d error = %v, want context.Canceled", i, waiterErr)
			}
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatalf("canceled waiter %d did not wake", i)
		}
	}

	close(release)
	select {
	case producerErr := <-producerResult:
		if producerErr != nil {
			t.Fatalf("producer failed after waiter cancellations: %v", producerErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("producer did not finish")
	}
	select {
	case liveErr := <-results[2]:
		if liveErr != nil {
			t.Fatalf("live waiter was affected by other cancellations: %v", liveErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("live waiter did not receive the published item")
	}
}



func TestListGenerateBudgetsConditionCallbackBeforeInvocation(t *testing.T) {
	conditionCalls := 0
	initial := FunctionValue(stdlibFunction("budget.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("budget.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("budget.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, int64(unsafe.Sizeof(Value{}))-1)
	_, err = generated.ListItem(ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("condition callback error = %v, want byte-limit error", err)
	}
	if conditionCalls != 0 {
		t.Fatalf("condition calls = %d, want 0", conditionCalls)
	}
}

func TestListGenerateBudgetsNextCallbackBeforeInvocation(t *testing.T) {
	nextCalls := 0
	initial := FunctionValue(stdlibFunction("budget.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("budget.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("budget.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := generated.ListItem(NewEvaluationContext(), 0); err != nil || got.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", got.String(), err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, int64(unsafe.Sizeof(Value{}))-1)
	_, err = generated.ListItem(ctx, 1)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("next callback error = %v, want byte-limit error", err)
	}
	if nextCalls != 0 {
		t.Fatalf("next calls = %d, want 0", nextCalls)
	}
}

func TestListGenerateBudgetsSelectorAfterCondition(t *testing.T) {
	conditionCalls, selectorCalls := 0, 0
	initial := FunctionValue(stdlibFunction("budget.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("budget.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("budget.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(2), nil
	}))
	selector := FunctionValue(stdlibFunction("budget.selector", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		selectorCalls++
		return NumberFromInt64(10), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next, selector}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, int64(unsafe.Sizeof(Value{})))
	_, err = generated.ListItem(ctx, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("selector callback error = %v, want byte-limit error", err)
	}
	if conditionCalls != 1 {
		t.Fatalf("condition calls = %d, want 1", conditionCalls)
	}
	if selectorCalls != 0 {
		t.Fatalf("selector calls = %d, want 0", selectorCalls)
	}
}


func TestListGenerateRunsCallbacksInMStateMachineOrder(t *testing.T) {
	var events []string
	initial := FunctionValue(stdlibFunction("ordered.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		events = append(events, "initial")
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("ordered.condition", []string{"state"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
		events = append(events, "condition:"+args[0].String())
		return LogicalValue(args[0].String() <= "2"), nil
	}))
	next := FunctionValue(stdlibFunction("ordered.next", []string{"state"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
		events = append(events, "next:"+args[0].String())
		if args[0].String() == "1" {
			return NumberFromInt64(2), nil
		}
		return NumberFromInt64(3), nil
	}))
	selector := FunctionValue(stdlibFunction("ordered.selector", []string{"state"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
		events = append(events, "selector:"+args[0].String())
		return args[0], nil
	}))

	generated, err := listGenerateValue([]Value{initial, condition, next, selector}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	for index, want := range []string{"1", "2"} {
		item, itemErr := generated.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || item.String() != want {
			t.Fatalf("item %d = %v, %v; want %s", index, item, itemErr, want)
		}
	}
	if _, err := generated.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
	}
	wantEvents := []string{
		"initial", "condition:1", "selector:1",
		"next:1", "condition:2", "selector:2",
		"next:2", "condition:3",
	}
	if len(events) != len(wantEvents) {
		t.Fatalf("callback events = %v, want %v", events, wantEvents)
	}
	for i := range wantEvents {
		if events[i] != wantEvents[i] {
			t.Fatalf("callback event %d = %q, want %q; all events: %v", i, events[i], wantEvents[i], events)
		}
	}
}


func TestListGeneratePermanentCallbackErrorsReleaseProducer(t *testing.T) {
	for _, stage := range []string{"initial", "next", "selector"} {
		t.Run(stage, func(t *testing.T) {
			initial := FunctionValue(stdlibFunction("terminal.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				if stage == "initial" {
					return Value{}, ErrTypeMismatch
				}
				return NumberFromInt64(1), nil
			}))
			condition := FunctionValue(stdlibFunction("terminal.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				return LogicalValue(true), nil
			}))
			next := FunctionValue(stdlibFunction("terminal.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				if stage == "next" {
					return Value{}, ErrTypeMismatch
				}
				return NumberFromInt64(2), nil
			}))
			args := []Value{initial, condition, next}
			if stage == "selector" {
				selector := FunctionValue(stdlibFunction("terminal.selector", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
					return Value{}, ErrTypeMismatch
				}))
				args = append(args, selector)
			}
			generated, err := listGenerateValue(args, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			if stage == "next" {
				if item, itemErr := generated.ListItem(NewEvaluationContext(), 0); itemErr != nil || item.String() != "1" {
					t.Fatalf("first item = %v, %v; want 1", item, itemErr)
				}
			}
			_, firstErr := generated.ListItem(NewEvaluationContext(), map[string]int64{"initial": 0, "next": 1, "selector": 0}[stage])
			if !errors.Is(firstErr, ErrTypeMismatch) {
				t.Fatalf("terminal callback error = %v, want ErrTypeMismatch", firstErr)
			}
			generator := generated.listGenerator
			generator.mu.Lock()
			if generator.next != nil {
				generator.mu.Unlock()
				t.Fatal("terminal generator retained producer callback")
			}
			if !errors.Is(generator.err, ErrTypeMismatch) {
				gotErr := generator.err
				generator.mu.Unlock()
				t.Fatalf("terminal generator error = %v, want ErrTypeMismatch", gotErr)
			}
			generator.mu.Unlock()
			_, retryErr := generated.ListItem(NewEvaluationContext(), map[string]int64{"initial": 0, "next": 1, "selector": 0}[stage])
			if !errors.Is(retryErr, ErrTypeMismatch) {
				t.Fatalf("repeated terminal error = %v, want ErrTypeMismatch", retryErr)
			}
		})
	}
}
