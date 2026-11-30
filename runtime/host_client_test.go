package runtime

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"
)

func TestHostProtocolClientConcurrentRoundTrips(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	registry := NewHostFunctionRegistry()
	handle, err := registry.Register("Echo", FunctionValue(&NativeFunction{
		Name: "Echo", Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	}))
	if err != nil { t.Fatal(err) }
	server := NewHostStdioServer(NewHostDispatcher(registry))
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(context.Background(), serverConn, serverConn) }()
	client, err := NewHostProtocolClient(clientConn)
	if err != nil { t.Fatal(err) }
	defer client.Close()

	const calls = 48
	var group sync.WaitGroup
	errorsFound := make(chan error, calls)
	for i := 0; i < calls; i++ {
		group.Add(1)
		go func(value int64) {
			defer group.Done()
			got, callErr := client.Invoke(context.Background(), handle, NumberFromInt64(value))
			if callErr != nil { errorsFound <- callErr; return }
			number, ok := got.Number()
			if !ok || number.Cmp(new(big.Rat).SetInt64(value)) != 0 {
				errorsFound <- fmt.Errorf("echo(%d) = %v", value, got)
			}
		}(int64(i))
	}
	group.Wait()
	close(errorsFound)
	for callErr := range errorsFound { t.Error(callErr) }
	_ = client.Close()
	_ = serverConn.Close()
	select {
	case <-serverDone:
	case <-time.After(time.Second): t.Fatal("stdio server did not stop after peer close")
	}
}

func TestHostProtocolClientReleaseAndRemoteError(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	registry := NewHostFunctionRegistry()
	handle, err := registry.Register("Echo", FunctionValue(&NativeFunction{
		Name: "Echo", Implementation: func([]Value) (Value, error) { return TextValue("ok"), nil },
	}))
	if err != nil { t.Fatal(err) }
	serverDone := make(chan error, 1)
	go func() { serverDone <- NewHostStdioServer(NewHostDispatcher(registry)).Serve(context.Background(), serverConn, serverConn) }()
	client, err := NewHostProtocolClient(clientConn)
	if err != nil { t.Fatal(err) }
	defer client.Close()
	if err := client.Release(context.Background(), handle); err != nil { t.Fatal(err) }
	if _, err := client.Invoke(context.Background(), handle); !errors.Is(err, ErrUnknownFunctionHandle) {
		t.Fatalf("invoke after release = %v", err)
	}
	_ = client.Close()
	_ = serverConn.Close()
	<-serverDone
}

func TestHostProtocolClientContextCancellation(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	registry := NewHostFunctionRegistry()
	handle, err := registry.Register("Slow", FunctionValue(&NativeFunction{
		Name: "Slow", Implementation: func([]Value) (Value, error) {
			time.Sleep(80 * time.Millisecond)
			return TextValue("late"), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	serverDone := make(chan error, 1)
	go func() { serverDone <- NewHostStdioServer(NewHostDispatcher(registry)).Serve(context.Background(), serverConn, serverConn) }()
	client, err := NewHostProtocolClient(clientConn)
	if err != nil { t.Fatal(err) }
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := client.Invoke(ctx, handle); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled invocation = %v", err)
	}
	_ = client.Close()
	_ = serverConn.Close()
	<-serverDone
}
