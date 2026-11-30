package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/parser"
)

type testHostExecutor struct {
	execute    func(context.Context, HostCall) (Value, error)
	closeFunc  func() error
	calls      atomic.Int32
	closed     atomic.Int32
}

func (e *testHostExecutor) Execute(ctx context.Context, call HostCall) (Value, error) {
	e.calls.Add(1)
	if e.execute != nil {
		return e.execute(ctx, call)
	}
	return NumberFromInt64(7), nil
}

func (e *testHostExecutor) Close() error {
	e.closed.Add(1)
	if e.closeFunc != nil {
		return e.closeFunc()
	}
	return nil
}

func evalHostSource(t *testing.T, source string, function *NativeFunction) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define(function.Name, FunctionValue(function)); err != nil {
		t.Fatal(err)
	}
	return NewEvaluator().Evaluate(program.Expression, environment)
}

func TestHostRegistryAdaptsExecutorToNativeFunction(t *testing.T) {
	executor := &testHostExecutor{
		execute: func(_ context.Context, call HostCall) (Value, error) {
			if call.Function != "remoteAdd" || len(call.Arguments) != 1 {
				t.Fatalf("unexpected host call: %#v", call)
			}
			if len(call.Capabilities) != 1 || call.Capabilities[0] != "network.read" {
				t.Fatalf("unexpected capabilities: %#v", call.Capabilities)
			}
			if call.Evaluation == nil {
				t.Fatal("evaluation context was not forwarded")
			}
			return call.Arguments[0], nil
		},
	}
	registry := NewHostRegistry()
	if err := registry.Register("python", executor, "network.read"); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("remoteAdd", "python", []NativeParameter{{Name: "value"}}, "network.read")
	if err != nil {
		t.Fatal(err)
	}
	got, err := evalHostSource(t, "remoteAdd(value = 31)", function)
	if err != nil || got.String() != "31" {
		t.Fatalf("host function result = %v, %v", got, err)
	}
	if executor.calls.Load() != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.calls.Load())
	}
}

func TestHostRegistryRejectsUnapprovedCapability(t *testing.T) {
	registry := NewHostRegistry()
	if err := registry.Register("restricted", &testHostExecutor{}, "filesystem.read"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Function("read", "restricted", nil, "network.access"); err == nil {
		t.Fatal("unapproved capability was accepted")
	}
}

func TestHostFunctionHonorsCancellation(t *testing.T) {
	executor := &testHostExecutor{}
	registry := NewHostRegistry()
	if err := registry.Register("host", executor); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("work", "host", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	program, diagnostics := parser.Parse("work()")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("work", FunctionValue(function)); err != nil {
		t.Fatal(err)
	}
	_, err = NewEvaluator().EvaluateWithContext(program.Expression, environment, NewEvaluationContextWithContext(ctx))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled host call error = %v", err)
	}
	if executor.calls.Load() != 0 {
		t.Fatalf("cancelled call reached executor %d times", executor.calls.Load())
	}
}

func TestHostFunctionPreservesExecutorError(t *testing.T) {
	sentinel := errors.New("bridge disconnected")
	registry := NewHostRegistry()
	if err := registry.Register("bridge", &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			return Value{}, sentinel
		},
	}); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("invoke", "bridge", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = evalHostSource(t, "invoke()", function)
	if !errors.Is(err, sentinel) {
		t.Fatalf("host error = %v; want wrapped original", err)
	}
}

func TestHostFunctionContainsExecutorPanic(t *testing.T) {
	registry := NewHostRegistry()
	if err := registry.Register("panic", &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			panic("adapter failure")
		},
	}); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("invoke", "panic", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = evalHostSource(t, "invoke()", function)
	if err == nil {
		t.Fatal("host panic escaped as success")
	}
}

func TestHostRegistryClosesExecutorsOnceAndRejectsNewCalls(t *testing.T) {
	executor := &testHostExecutor{}
	registry := NewHostRegistry()
	if err := registry.Register("host", executor); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("invoke", "host", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Close(); err != nil {
		t.Fatal(err)
	}
	if err := registry.Close(); err != nil {
		t.Fatal(err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
	if _, err := registry.Function("again", "host", nil); !errors.Is(err, ErrHostRegistryClosed) {
		t.Fatalf("function creation after close = %v", err)
	}
	if _, err := evalHostSource(t, "invoke()", function); !errors.Is(err, ErrHostRegistryClosed) {
		t.Fatalf("invocation after close = %v", err)
	}
}

func TestHostRegistryCloseWaitsForInFlightCalls(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	executor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			close(started)
			<-release
			return NumberFromInt64(1), nil
		},
	}
	registry := NewHostRegistry()
	if err := registry.Register("blocking", executor); err != nil {
		t.Fatal(err)
	}
	function, err := registry.Function("invoke", "blocking", nil)
	if err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse("invoke()")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("invoke", FunctionValue(function)); err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() {
		_, callErr := NewEvaluator().Evaluate(program.Expression, environment)
		callDone <- callErr
	}()
	<-started

	var closeWG sync.WaitGroup
	closeWG.Add(1)
	closeDone := make(chan error, 1)
	go func() {
		defer closeWG.Done()
		closeDone <- registry.Close()
	}()
	select {
	case err := <-closeDone:
		t.Fatalf("Close returned before in-flight call completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-callDone; err != nil {
		t.Fatal(err)
	}
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	closeWG.Wait()
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
}

func TestConcurrentHostRegistryCloseWaitsForFirstClose(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	sentinel := errors.New("close failed")
	executor := &testHostExecutor{
		closeFunc: func() error {
			close(started)
			<-release
			return sentinel
		},
	}
	registry := NewHostRegistry()
	if err := registry.Register("host", executor); err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	go func() { firstDone <- registry.Close() }()
	<-started
	go func() { secondDone <- registry.Close() }()
	select {
	case err := <-secondDone:
		t.Fatalf("second Close returned before first completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; !errors.Is(err, sentinel) {
		t.Fatalf("first Close error = %v", err)
	}
	if err := <-secondDone; !errors.Is(err, sentinel) {
		t.Fatalf("second Close error = %v; want same close error", err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
}
