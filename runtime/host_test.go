package runtime

import (
	"context"
	"fmt"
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


func TestHostRegistryRegistersNativeFunctionsAsOneBatch(t *testing.T) {
	executor := &testHostExecutor{
		execute: func(_ context.Context, call HostCall) (Value, error) {
			if call.Function != "remoteValue" {
				t.Fatalf("host function = %q, want remoteValue", call.Function)
			}
			if len(call.Capabilities) != 1 || call.Capabilities[0] != "data.read" {
				t.Fatalf("host capabilities = %#v", call.Capabilities)
			}
			return NumberFromInt64(42), nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor, "data.read"); err != nil {
		t.Fatal(err)
	}
	natives := NewNativeRegistry()
	if err := natives.Register(nativeReturning("localValue", 8)); err != nil {
		t.Fatal(err)
	}

	err := hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "remoteValue", ExecutorName: "python", Capabilities: []string{"data.read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := natives.Revision(); got != 2 {
		t.Fatalf("native registry revision = %d, want 2 (one batch commit)", got)
	}
	environment := NewEnvironment(nil)
	if _, err := natives.InstallVersioned(environment); err != nil {
		t.Fatal(err)
	}
	for source, want := range map[string]string{"remoteValue()": "42", "localValue()": "8"} {
		value, err := evaluateNativeTestSource(t, source, environment)
		if err != nil || value.String() != want {
			t.Fatalf("%s = %v, %v; want %s", source, value, err, want)
		}
	}
	if executor.calls.Load() != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.calls.Load())
	}
}

func TestHostRegistryNativeBatchValidationIsAtomic(t *testing.T) {
	hosts := NewHostRegistry()
	if err := hosts.Register("python", &testHostExecutor{}, "data.read"); err != nil {
		t.Fatal(err)
	}
	natives := NewNativeRegistry()
	if err := natives.Register(nativeReturning("existing", 1)); err != nil {
		t.Fatal(err)
	}
	beforeNames := natives.Names()
	beforeRevision := natives.Revision()

	err := hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "wouldBePartial", ExecutorName: "python"},
		{FunctionName: "denied", ExecutorName: "python", Capabilities: []string{"filesystem.write"}},
	})
	if err == nil {
		t.Fatal("batch with an ungranted capability succeeded")
	}
	if got := natives.Names(); len(got) != len(beforeNames) || got[0] != beforeNames[0] {
		t.Fatalf("native names changed after invalid host spec: %#v", got)
	}
	if got := natives.Revision(); got != beforeRevision {
		t.Fatalf("native revision changed after invalid host spec: %d, want %d", got, beforeRevision)
	}

	err = hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "wouldBePartial", ExecutorName: "python"},
		{FunctionName: "existing", ExecutorName: "python"},
	})
	if !errors.Is(err, ErrDuplicateNative) {
		t.Fatalf("target registry conflict = %v, want ErrDuplicateNative", err)
	}
	if got := natives.Names(); len(got) != len(beforeNames) || got[0] != beforeNames[0] {
		t.Fatalf("native names changed after target conflict: %#v", got)
	}
	if got := natives.Revision(); got != beforeRevision {
		t.Fatalf("native revision changed after target conflict: %d, want %d", got, beforeRevision)
	}
}

func TestHostRegistryCloseCannotSplitNativeFunctionBatchRegistration(t *testing.T) {
	executor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	natives := NewNativeRegistry()
	if err := hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "first", ExecutorName: "python"},
		{FunctionName: "second", ExecutorName: "python"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := natives.Names(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("registered native names = %#v", got)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
	environment := NewEnvironment(nil)
	if _, err := natives.InstallVersioned(environment); err != nil {
		t.Fatal(err)
	}
	if _, err := evaluateNativeTestSource(t, "first()", environment); !errors.Is(err, ErrHostRegistryClosed) {
		t.Fatalf("call after host shutdown = %v, want ErrHostRegistryClosed", err)
	}
}


func TestHostRegistryUnregistersOnlyItsOwnedNativeFunctions(t *testing.T) {
	hosts := NewHostRegistry()
	if err := hosts.Register("python", &testHostExecutor{}); err != nil {
		t.Fatal(err)
	}
	natives := NewNativeRegistry()
	if err := natives.Register(nativeReturning("unrelated", 99)); err != nil {
		t.Fatal(err)
	}
	if err := hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "first", ExecutorName: "python"},
		{FunctionName: "second", ExecutorName: "python"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := hosts.UnregisterNativeFunctions(natives, []string{"first", "unrelated"}); !errors.Is(err, ErrUnknownHost) {
		t.Fatalf("unregister including foreign function = %v, want ErrUnknownHost", err)
	}
	if _, err := natives.Get("first"); err != nil {
		t.Fatalf("failed unregister partially removed owned function: %v", err)
	}
	if err := hosts.UnregisterNativeFunctions(natives, []string{"first", "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := natives.Get("first"); !errors.Is(err, ErrUnknownNative) {
		t.Fatalf("first still registered: %v", err)
	}
	if _, err := natives.Get("unrelated"); err != nil {
		t.Fatalf("unrelated native function removed: %v", err)
	}
}

func TestHostRegistryReplacesOnlyOwnedNativeFunctions(t *testing.T) {
	executorV1 := &testHostExecutor{execute: func(context.Context, HostCall) (Value, error) {
		return NumberFromInt64(1), nil
	}}
	executorV2 := &testHostExecutor{execute: func(context.Context, HostCall) (Value, error) {
		return NumberFromInt64(2), nil
	}}
	hosts := NewHostRegistry()
	if err := hosts.Register("v1", executorV1); err != nil {
		t.Fatal(err)
	}
	if err := hosts.Register("v2", executorV2); err != nil {
		t.Fatal(err)
	}
	natives := NewNativeRegistry()
	if err := natives.Register(nativeReturning("local", 7)); err != nil {
		t.Fatal(err)
	}
	if err := hosts.RegisterNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "remote", ExecutorName: "v1"},
	}); err != nil {
		t.Fatal(err)
	}
	beforeRevision := natives.Revision()
	if err := hosts.ReplaceNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "remote", ExecutorName: "v2"},
	}); err != nil {
		t.Fatal(err)
	}
	if natives.Revision() != beforeRevision+1 {
		t.Fatalf("replace revision = %d, want %d", natives.Revision(), beforeRevision+1)
	}
	environment := NewEnvironment(nil)
	if _, err := natives.InstallVersioned(environment); err != nil {
		t.Fatal(err)
	}
	for source, want := range map[string]string{"remote()": "2", "local()": "7"} {
		value, err := evaluateNativeTestSource(t, source, environment)
		if err != nil || value.String() != want {
			t.Fatalf("%s = %v, %v; want %s", source, value, err, want)
		}
	}
	if err := hosts.ReplaceNativeFunctions(natives, []HostFunctionSpec{
		{FunctionName: "local", ExecutorName: "v1"},
	}); !errors.Is(err, ErrUnknownHost) {
		t.Fatalf("replace foreign native = %v, want ErrUnknownHost", err)
	}
}

func TestHostRegistryNativeFunctionOwnershipIsScopedPerTarget(t *testing.T) {
	hosts := NewHostRegistry()
	if err := hosts.Register("host", &testHostExecutor{}); err != nil {
		t.Fatal(err)
	}
	first, second := NewNativeRegistry(), NewNativeRegistry()
	if err := hosts.RegisterNativeFunctions(first, []HostFunctionSpec{
		{FunctionName: "shared", ExecutorName: "host"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := hosts.RegisterNativeFunctions(second, []HostFunctionSpec{
		{FunctionName: "shared", ExecutorName: "host"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := hosts.UnregisterNativeFunctions(first, []string{"shared"}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Get("shared"); err != nil {
		t.Fatalf("unregister in first target affected second target: %v", err)
	}
	if err := hosts.UnregisterNativeFunctions(second, []string{"shared"}); err != nil {
		t.Fatal(err)
	}
}


func TestHostRegistryReplacementDrainsOldGenerationBeforeClose(t *testing.T) {
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	oldExecutor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			close(oldStarted)
			<-releaseOld
			return NumberFromInt64(1), nil
		},
	}
	newExecutor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			return NumberFromInt64(2), nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", oldExecutor, "data.read"); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remoteValue", "python", nil, "data.read")
	if err != nil {
		t.Fatal(err)
	}
	oldGeneration, err := hosts.ExecutorGeneration("python")
	if err != nil {
		t.Fatal(err)
	}

	oldCallDone := make(chan error, 1)
	go func() {
		_, callErr := evalHostSource(t, "remoteValue()", function)
		oldCallDone <- callErr
	}()
	<-oldStarted

	replacementDone := make(chan error, 1)
	go func() {
		replacementDone <- hosts.ReplaceExecutor("python", newExecutor, "data.read")
	}()
	deadline := time.After(2 * time.Second)
	for {
		generation, generationErr := hosts.ExecutorGeneration("python")
		if generationErr != nil {
			t.Fatal(generationErr)
		}
		if generation != oldGeneration {
			break
		}
		select {
		case <-deadline:
			t.Fatal("replacement did not publish a new generation")
		case <-time.After(time.Millisecond):
		}
	}

	if oldExecutor.closed.Load() != 0 {
		t.Fatal("old executor closed while its call was still running")
	}
	if _, err := evalHostSource(t, "remoteValue()", function); err != nil {
		t.Fatalf("new call through existing native descriptor: %v", err)
	}
	if newExecutor.calls.Load() != 1 {
		t.Fatalf("new executor calls = %d, want 1", newExecutor.calls.Load())
	}
	select {
	case err := <-replacementDone:
		t.Fatalf("replacement returned before old call drained: %v", err)
	default:
	}

	close(releaseOld)
	if err := <-oldCallDone; err != nil {
		t.Fatal(err)
	}
	if err := <-replacementDone; err != nil {
		t.Fatal(err)
	}
	if oldExecutor.closed.Load() != 1 {
		t.Fatalf("old executor close count = %d, want 1", oldExecutor.closed.Load())
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if newExecutor.closed.Load() != 1 {
		t.Fatalf("new executor close count = %d, want 1", newExecutor.closed.Load())
	}
}

func TestHostRegistryReplacementRejectsCapabilityDriftAtomically(t *testing.T) {
	oldExecutor := &testHostExecutor{}
	newExecutor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("node", oldExecutor, "filesystem.read"); err != nil {
		t.Fatal(err)
	}
	before, err := hosts.ExecutorGeneration("node")
	if err != nil {
		t.Fatal(err)
	}
	if err := hosts.ReplaceExecutor("node", newExecutor, "filesystem.write"); !errors.Is(err, ErrInvalidHostExecutor) {
		t.Fatalf("replacement with changed grants = %v, want ErrInvalidHostExecutor", err)
	}
	after, err := hosts.ExecutorGeneration("node")
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("generation changed after rejected replacement: %d -> %d", before, after)
	}
	if oldExecutor.closed.Load() != 0 || newExecutor.closed.Load() != 0 {
		t.Fatal("rejected replacement unexpectedly closed an executor")
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHostRegistryReplacementRejectsSameExecutorInstance(t *testing.T) {
	executor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	if err := hosts.ReplaceExecutor("python", executor); !errors.Is(err, ErrInvalidHostExecutor) {
		t.Fatalf("same-instance replacement = %v, want ErrInvalidHostExecutor", err)
	}
	if executor.closed.Load() != 0 {
		t.Fatal("same-instance rejection closed active executor")
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
}


func TestHostRegistryRejectsExecutorInstanceSharedAcrossNames(t *testing.T) {
	executor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	if err := hosts.Register("python-alias", executor); !errors.Is(err, ErrInvalidHostExecutor) {
		t.Fatalf("register shared executor instance = %v, want ErrInvalidHostExecutor", err)
	}
	if err := hosts.ReplaceExecutor("python", executor); !errors.Is(err, ErrInvalidHostExecutor) {
		t.Fatalf("replace with owned executor instance = %v, want ErrInvalidHostExecutor", err)
	}
	if executor.closed.Load() != 0 {
		t.Fatal("rejected shared instance was closed")
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
}


func TestHostRegistryReplaceExecutorContextCancelsWaitButKeepsCleanup(t *testing.T) {
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	oldClosed := make(chan struct{})
	oldExecutor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			close(oldStarted)
			<-releaseOld
			return NumberFromInt64(1), nil
		},
		closeFunc: func() error {
			close(oldClosed)
			return nil
		},
	}
	newExecutor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", oldExecutor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remoteValue", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() {
		_, callErr := evalHostSource(t, "remoteValue()", function)
		callDone <- callErr
	}()
	<-oldStarted

	ctx, cancel := context.WithCancel(context.Background())
	replaceDone := make(chan error, 1)
	go func() {
		replaceDone <- hosts.ReplaceExecutorContext(ctx, "python", newExecutor)
	}()
	deadline := time.After(2 * time.Second)
	for {
		statuses := hosts.ExecutorStatuses()
		activeNew := false
		for _, status := range statuses {
			if status.Name == "python" && status.State == "active" && status.Generation > 1 {
				activeNew = true
			}
		}
		if activeNew {
			break
		}
		select {
		case <-deadline:
			t.Fatal("replacement generation was not published")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-replaceDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("ReplaceExecutorContext error = %v, want context.Canceled", err)
	}
	statuses := hosts.ExecutorStatuses()
	if len(statuses) != 2 {
		t.Fatalf("statuses after canceled wait = %#v, want active and draining generations", statuses)
	}
	if oldExecutor.closed.Load() != 0 {
		t.Fatal("old executor closed before its in-flight call returned")
	}

	close(releaseOld)
	if err := <-callDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-oldClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("background cleanup did not close drained executor")
	}
	// The executor's Close callback signals oldClosed before
	// finalizeGeneration reacquires the registry lock and removes the retired
	// generation. Wait for that bookkeeping to complete instead of assuming
	// the callback signal and registry publication are one atomic event.
	cleanupDeadline := time.After(2 * time.Second)
	for {
		statuses = hosts.ExecutorStatuses()
		if len(statuses) == 1 && statuses[0].State == "active" {
			break
		}
		select {
		case <-cleanupDeadline:
			t.Fatalf("statuses after cleanup = %#v, want only active generation", statuses)
		case <-time.After(time.Millisecond):
		}
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if oldExecutor.closed.Load() != 1 || newExecutor.closed.Load() != 1 {
		t.Fatalf("close counts old=%d new=%d, want 1 each", oldExecutor.closed.Load(), newExecutor.closed.Load())
	}
}

func TestHostRegistryReplaceExecutorContextHonorsPreCanceledContext(t *testing.T) {
	oldExecutor := &testHostExecutor{}
	newExecutor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("node", oldExecutor); err != nil {
		t.Fatal(err)
	}
	before, err := hosts.ExecutorGeneration("node")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := hosts.ReplaceExecutorContext(ctx, "node", newExecutor); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled replacement error = %v, want context.Canceled", err)
	}
	after, err := hosts.ExecutorGeneration("node")
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("generation changed after pre-canceled replacement: %d -> %d", before, after)
	}
	if newExecutor.closed.Load() != 0 {
		t.Fatal("pre-canceled replacement unexpectedly closed candidate executor")
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestHostRegistryCloseContextCancelsCallsAndClosesAfterDrain(t *testing.T) {
	started := make(chan struct{})
	callReturned := atomic.Bool{}
	closed := make(chan struct{})
	executor := &testHostExecutor{
		execute: func(ctx context.Context, _ HostCall) (Value, error) {
			close(started)
			<-ctx.Done()
			callReturned.Store(true)
			return Value{}, ctx.Err()
		},
		closeFunc: func() error {
			if !callReturned.Load() {
				t.Error("executor closed before in-flight Execute returned")
			}
			close(closed)
			return nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remoteWait", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() {
		_, callErr := evalHostSource(t, "remoteWait()", function)
		callDone <- callErr
	}()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := hosts.CloseContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CloseContext error = %v, want context.DeadlineExceeded", err)
	}
	if err := <-callDone; err == nil {
		t.Fatal("canceled host call unexpectedly succeeded")
	}
	if !callReturned.Load() {
		t.Fatal("in-flight executor did not observe cancellation")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("executor was not closed after the in-flight call drained")
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
	if statuses := hosts.ExecutorStatuses(); len(statuses) != 0 {
		t.Fatalf("statuses after completed shutdown = %#v, want empty", statuses)
	}
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].State != "closed" || metrics[0].Cancellations != 1 {
		t.Fatalf("canceled invocation metrics = %#v, want one closed generation with one cancellation", metrics)
	}
	if err := hosts.Close(); err != nil {
		t.Fatalf("Close after completed CloseContext = %v", err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count after repeated close = %d, want 1", executor.closed.Load())
	}
}

func TestHostRegistryCloseContextWithoutTimeoutWaitsForDrain(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	executor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			close(started)
			<-release
			return NumberFromInt64(1), nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("node", executor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remoteValue", "node", nil)
	if err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() {
		_, callErr := evalHostSource(t, "remoteValue()", function)
		callDone <- callErr
	}()
	<-started

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- hosts.CloseContext(context.Background())
	}()
	deadline := time.After(2 * time.Second)
	for {
		if _, err := hosts.ExecutorGeneration("node"); !errors.Is(err, ErrHostRegistryClosed) {
			select {
			case <-deadline:
				t.Fatal("registry did not stop accepting new calls")
			case <-time.After(time.Millisecond):
			}
			continue
		}
		break
	}
	select {
	case err := <-closeDone:
		t.Fatalf("CloseContext returned before in-flight call drained: %v", err)
	default:
	}
	close(release)
	if err := <-callDone; err != nil {
		t.Fatal(err)
	}
	if err := <-closeDone; err != nil {
		t.Fatal(err)
	}
	if executor.closed.Load() != 1 {
		t.Fatalf("executor close count = %d, want 1", executor.closed.Load())
	}
}


func TestHostRegistryExecutorMetricsCountOutcomesAndDuration(t *testing.T) {
	executor := &testHostExecutor{
		execute: func(_ context.Context, call HostCall) (Value, error) {
			// Take measurable time so the recorded wall-clock duration is not
			// swallowed by the platform timer resolution.
			time.Sleep(time.Millisecond)
			if call.Function == "failRemote" {
				return Value{}, errors.New("remote failure")
			}
			return NumberFromInt64(42), nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	success, err := hosts.Function("successRemote", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	failure, err := hosts.Function("failRemote", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evalHostSource(t, "successRemote()", success); err != nil {
		t.Fatal(err)
	}
	if _, err := evalHostSource(t, "failRemote()", failure); err == nil {
		t.Fatal("expected host failure")
	}

	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 1 {
		t.Fatalf("metrics count = %d, want 1: %#v", len(metrics), metrics)
	}
	got := metrics[0]
	if got.TotalCalls != 2 || got.ActiveCalls != 0 || got.Successes != 1 || got.Failures != 1 || got.Cancellations != 0 {
		t.Fatalf("unexpected metrics counters: %#v", got)
	}
	if got.TotalDuration <= 0 || got.AverageDuration <= 0 {
		t.Fatalf("duration metrics were not recorded: %#v", got)
	}
	if got.TotalDuration < got.AverageDuration {
		t.Fatalf("total duration %s is below average %s", got.TotalDuration, got.AverageDuration)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	metrics = hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].State != "closed" {
		t.Fatalf("closed generation metrics were not retained: %#v", metrics)
	}
}

func TestHostRegistryExecutorMetricsRetainRetiredGeneration(t *testing.T) {
	oldExecutor := &testHostExecutor{}
	newExecutor := &testHostExecutor{}
	hosts := NewHostRegistry()
	if err := hosts.Register("node", oldExecutor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remoteValue", "node", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evalHostSource(t, "remoteValue()", function); err != nil {
		t.Fatal(err)
	}
	oldGeneration, err := hosts.ExecutorGeneration("node")
	if err != nil {
		t.Fatal(err)
	}
	if err := hosts.ReplaceExecutor("node", newExecutor); err != nil {
		t.Fatal(err)
	}
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 2 {
		t.Fatalf("metrics count after replacement = %d, want 2: %#v", len(metrics), metrics)
	}
	var foundRetired bool
	for _, metric := range metrics {
		if metric.Generation == oldGeneration {
			foundRetired = true
			if metric.State != "closed" || metric.TotalCalls != 1 || metric.Successes != 1 {
				t.Fatalf("unexpected retired generation metrics: %#v", metric)
			}
		}
	}
	if !foundRetired {
		t.Fatalf("retired generation %d missing from metrics: %#v", oldGeneration, metrics)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestHostRegistryExecutorMetricsExposeActiveCalls(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	executor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			close(started)
			<-release
			return NumberFromInt64(9), nil
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("slowRemote", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	callDone := make(chan error, 1)
	go func() {
		_, callErr := evalHostSource(t, "slowRemote()", function)
		callDone <- callErr
	}()
	<-started
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].TotalCalls != 1 || metrics[0].ActiveCalls != 1 {
		t.Fatalf("active call metrics = %#v, want total=1 active=1", metrics)
	}
	close(release)
	if err := <-callDone; err != nil {
		t.Fatal(err)
	}
	metrics = hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].ActiveCalls != 0 || metrics[0].Successes != 1 {
		t.Fatalf("completed call metrics = %#v, want active=0 successes=1", metrics)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestHostRegistryMetricsHistoryLimitPrunesOldestGenerations(t *testing.T) {
	hosts := NewHostRegistry()
	if got := hosts.MetricsHistoryLimit(); got != 128 {
		t.Fatalf("default metrics history limit = %d, want 128", got)
	}
	if err := hosts.SetMetricsHistoryLimit(2); err != nil {
		t.Fatal(err)
	}
	executors := []*testHostExecutor{
		{}, {}, {}, {},
	}
	if err := hosts.Register("python", executors[0]); err != nil {
		t.Fatal(err)
	}
	var generations []uint64
	generation, err := hosts.ExecutorGeneration("python")
	if err != nil {
		t.Fatal(err)
	}
	generations = append(generations, generation)
	for _, executor := range executors[1:] {
		if err := hosts.ReplaceExecutor("python", executor); err != nil {
			t.Fatal(err)
		}
		generation, err = hosts.ExecutorGeneration("python")
		if err != nil {
			t.Fatal(err)
		}
		generations = append(generations, generation)
	}
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 3 {
		t.Fatalf("metrics count = %d, want 2 retained closed + 1 active: %#v", len(metrics), metrics)
	}
	for _, metric := range metrics {
		if metric.Generation == generations[0] {
			t.Fatalf("oldest generation %d was not pruned: %#v", generations[0], metrics)
		}
	}
	for _, retained := range generations[1:3] {
		found := false
		for _, metric := range metrics {
			if metric.Generation == retained && metric.State == "closed" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected closed generation %d to be retained: %#v", retained, metrics)
		}
	}
	foundActive := false
	for _, metric := range metrics {
		if metric.Generation == generations[3] && metric.State == "active" {
			foundActive = true
		}
	}
	if !foundActive {
		t.Fatalf("expected active generation %d to be retained: %#v", generations[3], metrics)
	}
	if err := hosts.SetMetricsHistoryLimit(0); err != nil {
		t.Fatal(err)
	}
	metrics = hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].State != "active" {
		t.Fatalf("zero history limit should retain only active metrics: %#v", metrics)
	}
	if err := hosts.SetMetricsHistoryLimit(-1); err == nil {
		t.Fatal("negative history limit unexpectedly succeeded")
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	if metrics := hosts.ExecutorMetrics(); len(metrics) != 0 {
		t.Fatalf("zero history limit retained metrics after close: %#v", metrics)
	}
}

func TestHostRegistryMetricsHistoryLimitCanBeReducedImmediately(t *testing.T) {
	hosts := NewHostRegistry()
	if err := hosts.Register("node", &testHostExecutor{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := hosts.ReplaceExecutor("node", &testHostExecutor{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := hosts.SetMetricsHistoryLimit(1); err != nil {
		t.Fatal(err)
	}
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 2 {
		t.Fatalf("metrics count after reducing retention = %d, want 1 closed + 1 active: %#v", len(metrics), metrics)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
}



func TestHostRegistryExecutorPanicIsCountedAsFailure(t *testing.T) {
	executor := &testHostExecutor{
		execute: func(context.Context, HostCall) (Value, error) {
			panic("simulated host backend panic")
		},
	}
	hosts := NewHostRegistry()
	if err := hosts.Register("python", executor); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("panicRemote", "python", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evalHostSource(t, "panicRemote()", function); err == nil {
		t.Fatal("executor panic unexpectedly returned success")
	}
	metrics := hosts.ExecutorMetrics()
	if len(metrics) != 1 {
		t.Fatalf("metrics count = %d, want 1: %#v", len(metrics), metrics)
	}
	got := metrics[0]
	if got.TotalCalls != 1 || got.ActiveCalls != 0 || got.Successes != 0 || got.Failures != 1 || got.Cancellations != 0 {
		t.Fatalf("panic metrics = %#v, want one settled failure", got)
	}
	if err := hosts.Close(); err != nil {
		t.Fatal(err)
	}
	metrics = hosts.ExecutorMetrics()
	if len(metrics) != 1 || metrics[0].State != "closed" || metrics[0].Failures != 1 {
		t.Fatalf("closed panic metrics = %#v, want retained closed failure", metrics)
	}
}

func TestHostRegistryConcurrentExecuteReplaceMetricsAndClose(t *testing.T) {
	hosts := NewHostRegistry()
	if err := hosts.Register("worker", &testHostExecutor{}); err != nil {
		t.Fatal(err)
	}
	function, err := hosts.Function("remote", "worker", nil)
	if err != nil {
		t.Fatal(err)
	}

	var workers sync.WaitGroup
	errs := make(chan error, 8*40+32)
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := 0; i < 40; i++ {
				_, callErr := function.Contextual(nil, NewEvaluationContext())
				if callErr != nil && !errors.Is(callErr, ErrHostRegistryClosed) {
					errs <- callErr
					return
				}
			}
		}()
	}

	replaceDone := make(chan struct{})
	go func() {
		defer close(replaceDone)
		for i := 0; i < 24; i++ {
			replaceErr := hosts.ReplaceExecutorContext(context.Background(), "worker", &testHostExecutor{})
			if errors.Is(replaceErr, ErrHostRegistryClosed) {
				return
			}
			if replaceErr != nil {
				errs <- replaceErr
				return
			}
		}
	}()

	metricsDone := make(chan struct{})
	go func() {
		defer close(metricsDone)
		for i := 0; i < 200; i++ {
			snapshots := hosts.ExecutorMetrics()
			seen := make(map[uint64]struct{}, len(snapshots))
			for _, snapshot := range snapshots {
				if snapshot.ActiveCalls < 0 {
					errs <- fmt.Errorf("negative active call count: %#v", snapshot)
					return
				}
				if _, duplicate := seen[snapshot.Generation]; duplicate {
					errs <- fmt.Errorf("duplicate generation in metrics snapshot: %#v", snapshot)
					return
				}
				seen[snapshot.Generation] = struct{}{}
				settled := snapshot.Successes + snapshot.Failures + snapshot.Cancellations
				if settled+uint64(snapshot.ActiveCalls) != snapshot.TotalCalls {
					errs <- fmt.Errorf("metrics lease accounting mismatch: %#v", snapshot)
					return
				}
				if snapshot.State != "active" && snapshot.State != "draining" && snapshot.State != "closed" {
					errs <- fmt.Errorf("unknown generation state in metrics snapshot: %#v", snapshot)
					return
				}
			}
		}
	}()

	workers.Wait()
	closeDone := make(chan error, 1)
	go func() { closeDone <- hosts.CloseContext(context.Background()) }()
	<-replaceDone
	<-metricsDone
	if closeErr := <-closeDone; closeErr != nil {
		t.Fatal(closeErr)
	}
	select {
	case callErr := <-errs:
		t.Fatal(callErr)
	default:
	}
	metrics := hosts.ExecutorMetrics()
	for _, snapshot := range metrics {
		if snapshot.ActiveCalls != 0 {
			t.Fatalf("active calls remain after shutdown: %#v", snapshot)
		}
	}
}
