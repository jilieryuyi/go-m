package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func newStdioTestDispatcher(t *testing.T) *HostDispatcher {
	t.Helper()
	registry := NewHostFunctionRegistry()
	function := FunctionValue(&NativeFunction{
		Name: "Echo",
		Implementation: func(args []Value) (Value, error) {
			if len(args) == 0 { return NullValue(), nil }
			return args[0], nil
		},
	})
	if _, err := registry.Register("Echo", function); err != nil { t.Fatal(err) }
	return NewHostDispatcher(registry)
}

func TestHostStdioServeMultipleRequestsAndEOF(t *testing.T) {
	dispatcher := newStdioTestDispatcher(t)
	handle, err := dispatcher.Registry.Register("Echo2", FunctionValue(&NativeFunction{
		Name: "Echo2", Implementation: func(args []Value) (Value, error) { return TextValue("ok"), nil },
	}))
	if err != nil { t.Fatal(err) }
	request := HostProtocolRequest{Version: HostProtocolVersion, RequestID: "one", Method: HostMethodInvoke, Function: &handle}
	line, err := json.Marshal(request)
	if err != nil { t.Fatal(err) }
	input := append(append([]byte{}, line...), '\n')
	input = append(input, '\n')
	input = append(input, line...)
	var output bytes.Buffer
	if err := NewHostStdioServer(dispatcher).Serve(context.Background(), bytes.NewReader(input), &output); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 { t.Fatalf("got %d response lines: %q", len(lines), output.String()) }
	for _, raw := range lines {
		var response HostProtocolResponse
		if err := json.Unmarshal([]byte(raw), &response); err != nil { t.Fatal(err) }
		if err := response.Validate(); err != nil { t.Fatalf("invalid response: %v", err) }
	}
}

func TestHostStdioRecoversAfterMalformedAndOversizedFrames(t *testing.T) {
	dispatcher := newStdioTestDispatcher(t)
	handle, err := dispatcher.Registry.Register("Echo3", FunctionValue(&NativeFunction{
		Name: "Echo3", Implementation: func([]Value) (Value, error) { return TextValue("ok"), nil },
	}))
	if err != nil { t.Fatal(err) }
	request, _ := json.Marshal(HostProtocolRequest{Version: HostProtocolVersion, RequestID: "after-error", Method: HostMethodInvoke, Function: &handle})
	input := append([]byte("{bad json}\n"), []byte(strings.Repeat("x", 513)+"\n")...)
	input = append(input, request...)
	input = append(input, '\n')
	var output bytes.Buffer
	server := NewHostStdioServer(dispatcher)
	server.MaxFrameBytes = 512
	if err := server.Serve(context.Background(), bytes.NewReader(input), &output); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 3 { t.Fatalf("got %d responses: %q", len(lines), output.String()) }
	codes := make([]string, 0, 2)
	for i, raw := range lines {
		var response HostProtocolResponse
		if err := json.Unmarshal([]byte(raw), &response); err != nil { t.Fatal(err) }
		if err := response.Validate(); err != nil { t.Fatalf("response %d invalid: %v", i, err) }
		if response.Error != nil { codes = append(codes, response.Error.Code) }
	}
	if len(codes) != 2 || codes[0] != "invalid_json" || codes[1] != "frame_too_large" {
		t.Fatalf("error codes = %#v", codes)
	}
}

func TestHostStdioContextCancellationAndWriterFailure(t *testing.T) {
	dispatcher := newStdioTestDispatcher(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewHostStdioServer(dispatcher).Serve(ctx, strings.NewReader(""), &bytes.Buffer{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Serve error = %v", err)
	}
	writer := failingHostWriter{}
	request := HostProtocolRequest{Version: HostProtocolVersion, RequestID: "bad", Method: HostMethodInvoke, Function: &HostFunctionHandle{Version: HostProtocolVersion, ID: "missing"}}
	data, _ := json.Marshal(request)
	if err := NewHostStdioServer(dispatcher).Serve(context.Background(), bytes.NewReader(append(data, byte(10))), writer); err == nil {
		t.Fatal("expected writer error")
	}
}

type failingHostWriter struct{}
func (failingHostWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestHostStdioRejectsTrailingJSONAndUnknownFields(t *testing.T) {
	dispatcher := newStdioTestDispatcher(t)
	input := "{\"version\":1,\"requestId\":\"x\",\"method\":\"invoke\",\"function\":{\"version\":1,\"id\":\"missing\"},\"extra\":true}\n" +
		"{\"version\":1,\"requestId\":\"y\",\"method\":\"invoke\",\"function\":{\"version\":1,\"id\":\"missing\"}} {}\n"
	var output bytes.Buffer
	if err := NewHostStdioServer(dispatcher).Serve(context.Background(), strings.NewReader(input), &output); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 { t.Fatalf("got %d responses", len(lines)) }
	for _, line := range lines {
		var response HostProtocolResponse
		if err := json.Unmarshal([]byte(line), &response); err != nil { t.Fatal(err) }
		if response.Error == nil || response.Error.Code != "invalid_json" {
			t.Fatalf("response = %#v, want invalid_json", response)
		}
	}
}

func TestHostStdioProcessesFinalFrameWithoutNewline(t *testing.T) {
	dispatcher := newStdioTestDispatcher(t)
	handle, err := dispatcher.Registry.Register("Final", FunctionValue(&NativeFunction{
		Name: "Final", Implementation: func([]Value) (Value, error) { return TextValue("done"), nil },
	}))
	if err != nil { t.Fatal(err) }
	request, _ := json.Marshal(HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "final", Method: HostMethodInvoke, Function: &handle,
	})
	var output bytes.Buffer
	if err := NewHostStdioServer(dispatcher).Serve(context.Background(), bytes.NewReader(request), &output); err != nil { t.Fatal(err) }
	var response HostProtocolResponse
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil { t.Fatal(err) }
	if err := response.Validate(); err != nil { t.Fatal(err) }
	if response.RequestID != "final" { t.Fatalf("request id = %q", response.RequestID) }
}
