package runtime

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestHostFunctionRegistryConcurrentLifecycle(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{
		Name: "Concurrent",
		Implementation: func([]Value) (Value, error) { return NullValue(), nil },
	})

	const workers = 64
	var group sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			handle, err := registry.Register(fmt.Sprintf("fn-%d", index), function)
			if err != nil { errs <- err; return }
			if _, err := registry.Resolve(handle); err != nil {
				errs <- fmt.Errorf("resolve immediately after register: %w", err)
				return
			}
			if err := registry.Release(handle); err != nil {
				errs <- fmt.Errorf("release: %w", err)
				return
			}
			if _, err := registry.Resolve(handle); !errors.Is(err, ErrUnknownFunctionHandle) {
				errs <- fmt.Errorf("resolve after release = %v", err)
			}
		}(i)
	}
	group.Wait()
	close(errs)
	for err := range errs { t.Error(err) }

	if err := registry.Close(); err != nil { t.Fatal(err) }
	if err := registry.Close(); err != nil { t.Fatalf("second close: %v", err) }
	if _, err := registry.Register("after-close", function); !errors.Is(err, ErrFunctionRegistryClosed) {
		t.Fatalf("register after close = %v", err)
	}
}

func TestHostFunctionRegistryResolveRacingRelease(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{
		Name: "Race",
		Implementation: func([]Value) (Value, error) { return NullValue(), nil },
	})
	handle, err := registry.Register("race", function)
	if err != nil { t.Fatal(err) }

	start := make(chan struct{})
	var group sync.WaitGroup
	group.Add(2)
	go func() {
		defer group.Done()
		<-start
		_, err := registry.Resolve(handle)
		if err != nil && !errors.Is(err, ErrUnknownFunctionHandle) {
			t.Errorf("concurrent resolve = %v", err)
		}
	}()
	go func() {
		defer group.Done()
		<-start
		if err := registry.Release(handle); err != nil { t.Errorf("concurrent release = %v", err) }
	}()
	close(start)
	group.Wait()
	if _, err := registry.Resolve(handle); !errors.Is(err, ErrUnknownFunctionHandle) {
		t.Fatalf("resolve after release = %v", err)
	}
}
