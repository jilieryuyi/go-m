package runtime

import (
	"context"
	"errors"
	"math/big"
	"testing"
)

func TestHostDispatcherInvokeRoundTrip(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{
		Name: "Add",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(arguments []Value) (Value, error) {
			left, _ := arguments[0].Number()
			right, _ := arguments[1].Number()
			return NumberValue(new(big.Rat).Add(left, right)), nil
		},
	})
	handle, err := registry.RegisterWithCapabilities("Add", function, "compute")
	if err != nil { t.Fatal(err) }
	dispatcher := NewHostDispatcher(registry)
	request := HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "invoke-1", Method: HostMethodInvoke,
		Function: &handle, Capabilities: []string{"compute"},
		Arguments: []HostValue{
			{Version: HostValueVersion, Value: &HostValueNode{Kind: "number", Number: "9007199254740993"}},
			{Version: HostValueVersion, Value: &HostValueNode{Kind: "number", Number: "7"}},
		},
	}
	response := dispatcher.Dispatch(context.Background(), request)
	if err := response.Validate(); err != nil { t.Fatalf("invalid response: %v", err) }
	if response.RequestID != request.RequestID || response.Error != nil { t.Fatalf("unexpected response: %#v", response) }
	value, err := dispatcher.Codec.Decode(*response.Result)
	if err != nil { t.Fatal(err) }
	number, _ := value.Number()
	if number.RatString() != "9007199254741000" { t.Fatalf("result = %s", number.RatString()) }
}

func TestHostDispatcherCapabilityDenied(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{Name: "F", Implementation: func([]Value) (Value, error) { return NullValue(), nil }})
	handle, err := registry.RegisterWithCapabilities("F", function, "read")
	if err != nil { t.Fatal(err) }
	response := NewHostDispatcher(registry).Dispatch(context.Background(), HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "denied", Method: HostMethodInvoke,
		Function: &handle, Capabilities: []string{"write"},
	})
	if response.Error == nil || response.Error.Code != "capability_denied" { t.Fatalf("response = %#v", response) }
}

func TestHostDispatcherCancellationAndRelease(t *testing.T) {
	registry := NewHostFunctionRegistry()
	called := false
	function := FunctionValue(&NativeFunction{
		Name: "Context",
		Contextual: func([]Value, *EvaluationContext) (Value, error) { called = true; return NullValue(), nil },
	})
	handle, err := registry.Register("Context", function)
	if err != nil { t.Fatal(err) }
	dispatcher := NewHostDispatcher(registry)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	response := dispatcher.Dispatch(ctx, HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "cancelled", Method: HostMethodInvoke, Function: &handle,
	})
	if response.Error == nil || response.Error.Code != "cancelled" { t.Fatalf("response = %#v", response) }
	if called { t.Fatal("cancelled request invoked function") }

	released := dispatcher.Dispatch(context.Background(), HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "release", Method: HostMethodRelease, Function: &handle,
	})
	if err := released.Validate(); err != nil { t.Fatalf("release response invalid: %v", err) }
	if _, err := registry.Resolve(handle); !errors.Is(err, ErrUnknownFunctionHandle) { t.Fatalf("resolve after release = %v", err) }
}

func TestHostDispatcherRejectsMalformedArgument(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{Name: "F", Implementation: func([]Value) (Value, error) { return NullValue(), nil }})
	handle, err := registry.Register("F", function)
	if err != nil { t.Fatal(err) }
	response := NewHostDispatcher(registry).Dispatch(context.Background(), HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "bad-value", Method: HostMethodInvoke,
		Function: &handle, Arguments: []HostValue{{Version: 99}},
	})
	if response.Error == nil || response.Error.Code != "invalid_request" { t.Fatalf("response = %#v", response) }
}
