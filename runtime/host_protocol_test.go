package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestHostProtocolRequestValidation(t *testing.T) {
	handle := &HostFunctionHandle{Version: HostProtocolVersion, ID: "opaque-id", Name: "Transform"}
	valid := HostProtocolRequest{Version: HostProtocolVersion, RequestID: "req-1", Method: HostMethodInvoke, Function: handle}
	if err := valid.Validate(); err != nil { t.Fatalf("valid request rejected: %v", err) }
	cases := []HostProtocolRequest{
		{Version: 99, RequestID: "req-1", Method: HostMethodInvoke, Function: handle},
		{Version: HostProtocolVersion, Method: HostMethodInvoke, Function: handle},
		{Version: HostProtocolVersion, RequestID: "req-1", Method: "unknown", Function: handle},
		{Version: HostProtocolVersion, RequestID: "req-1", Method: HostMethodInvoke},
		{Version: HostProtocolVersion, RequestID: "req-1", Method: HostMethodRelease, Function: handle, Arguments: []HostValue{{Version: HostValueVersion, Value: &HostValueNode{Kind: "null"}}}},
	}
	for i, request := range cases {
		if err := request.Validate(); !errors.Is(err, ErrInvalidHostRequest) { t.Errorf("case %d error = %v", i, err) }
	}
}

func TestHostFunctionRegistryRegisterResolveRelease(t *testing.T) {
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	})
	handle, err := registry.Register("Identity", function)
	if err != nil { t.Fatal(err) }
	if handle.Version != HostProtocolVersion || handle.ID == "" { t.Fatalf("invalid handle: %#v", handle) }
	resolved, err := registry.Resolve(handle)
	if err != nil { t.Fatal(err) }
	if resolved.Kind() != KindFunction { t.Fatalf("resolved kind = %v", resolved.Kind()) }
	if err := registry.Release(handle); err != nil { t.Fatal(err) }
	if _, err := registry.Resolve(handle); !errors.Is(err, ErrUnknownFunctionHandle) { t.Fatalf("resolve after release = %v", err) }
}

func TestHostFunctionRegistryRejectsInvalidAndClosed(t *testing.T) {
	registry := NewHostFunctionRegistry()
	if _, err := registry.Register("not-function", TextValue("x")); !errors.Is(err, ErrInvalidFunctionHandle) {
		t.Fatalf("register scalar error = %v", err)
	}
	handle, err := registry.Register("f", FunctionValue(&NativeFunction{Name: "f", Implementation: func([]Value) (Value, error) { return NullValue(), nil }}))
	if err != nil { t.Fatal(err) }
	if err := registry.Close(); err != nil { t.Fatal(err) }
	if _, err := registry.Resolve(handle); !errors.Is(err, ErrFunctionRegistryClosed) { t.Fatalf("resolve after close = %v", err) }
	if _, err := registry.Register("g", FunctionValue(&NativeFunction{Name: "g", Implementation: func([]Value) (Value, error) { return NullValue(), nil }})); !errors.Is(err, ErrFunctionRegistryClosed) {
		t.Fatalf("register after close = %v", err)
	}
}

func TestHostErrorToProtocol(t *testing.T) {
	cases := []struct { err error; code string }{
		{context.Canceled, "cancelled"},
		{context.DeadlineExceeded, "deadline_exceeded"},
		{ErrUnknownFunctionHandle, "unknown_function"},
		{ErrHostRegistryClosed, "host_closed"},
		{errors.New("boom"), "host_error"},
	}
	for _, item := range cases {
		got := HostErrorToProtocol(item.err)
		if got == nil || got.Code != item.code { t.Errorf("HostErrorToProtocol(%v) = %#v, want code %q", item.err, got, item.code) }
	}
	if HostErrorToProtocol(nil) != nil { t.Fatal("nil error should map to nil") }
}

func TestHostProtocolJSONRoundTrip(t *testing.T) {
	request := HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "request-42", Method: HostMethodInvoke,
		Function: &HostFunctionHandle{Version: HostProtocolVersion, ID: "abc123", Name: "F"},
		Arguments: []HostValue{{Version: HostValueVersion, Value: &HostValueNode{Kind: "number", Number: "9007199254740993"}}},
		Capabilities: []string{"read-document"},
	}
	data, err := json.Marshal(request)
	if err != nil { t.Fatal(err) }
	var decoded HostProtocolRequest
	if err := json.Unmarshal(data, &decoded); err != nil { t.Fatal(err) }
	if err := decoded.Validate(); err != nil { t.Fatal(err) }
	if decoded.Arguments[0].Value.Number != "9007199254740993" { t.Fatalf("number payload lost precision: %s", decoded.Arguments[0].Value.Number) }
}


func TestHostProtocolResponseValidation(t *testing.T) {
	valid := HostProtocolResponse{
		Version: HostProtocolVersion, RequestID: "req-1",
		Result: &HostValue{Version: HostValueVersion, Value: &HostValueNode{Kind: "null"}},
	}
	if err := valid.Validate(); err != nil { t.Fatalf("valid response rejected: %v", err) }
	invalid := []HostProtocolResponse{
		{Version: 99, RequestID: "req-1", Result: valid.Result},
		{Version: HostProtocolVersion, Result: valid.Result},
		{Version: HostProtocolVersion, RequestID: "req-1"},
		{Version: HostProtocolVersion, RequestID: "req-1", Result: valid.Result, Error: &HostProtocolError{Code: "failed"}},
	}
	for i, response := range invalid {
		if err := response.Validate(); !errors.Is(err, ErrInvalidHostRequest) { t.Errorf("case %d error = %v", i, err) }
	}
}


func TestHostProtocolRequestMetadataLimits(t *testing.T) {
	handle := &HostFunctionHandle{Version: HostProtocolVersion, ID: "opaque-id"}
	base := HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "bounded", Method: HostMethodInvoke, Function: handle,
	}
	tooManyArguments := base
	tooManyArguments.Arguments = make([]HostValue, MaxHostProtocolArguments+1)
	if err := tooManyArguments.Validate(); !errors.Is(err, ErrInvalidHostRequest) {
		t.Fatalf("too many arguments error = %v", err)
	}
	tooManyCapabilities := base
	tooManyCapabilities.Capabilities = make([]string, MaxHostProtocolCapabilities+1)
	for i := range tooManyCapabilities.Capabilities {
		tooManyCapabilities.Capabilities[i] = fmt.Sprintf("cap-%d", i)
	}
	if err := tooManyCapabilities.Validate(); !errors.Is(err, ErrInvalidHostRequest) {
		t.Fatalf("too many capabilities error = %v", err)
	}
}

func TestHostProtocolResponseRejectsMalformedOutcome(t *testing.T) {
	cases := []HostProtocolResponse{
		{Version: HostProtocolVersion, RequestID: "bad-result", Result: &HostValue{Version: HostValueVersion}},
		{Version: HostProtocolVersion, RequestID: "bad-error", Error: &HostProtocolError{Code: "failed"}},
		{Version: HostProtocolVersion, RequestID: "bad-error-message", Error: &HostProtocolError{Message: "failed"}},
	}
	for i, response := range cases {
		if err := response.Validate(); !errors.Is(err, ErrInvalidHostRequest) {
			t.Errorf("case %d error = %v", i, err)
		}
	}
}
