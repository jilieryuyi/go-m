package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

const HostProtocolVersion = 1

const (
	HostMethodInvoke = "invoke"
	HostMethodRelease = "release"
)

var (
	ErrInvalidHostRequest = errors.New("invalid host protocol request")
	ErrInvalidFunctionHandle = errors.New("invalid host function handle")
	ErrUnknownFunctionHandle = errors.New("unknown host function handle")
	ErrFunctionRegistryClosed = errors.New("host function registry is closed")
)

// HostFunctionHandle is an opaque reference to a runtime function. It is safe
// to transmit; it contains no executable code or Go pointer.
type HostFunctionHandle struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
}

// HostProtocolRequest is the transport-neutral request envelope. Arguments
// use HostValue so transport adapters do not need to understand Go Values.
type HostProtocolRequest struct {
	Version      int                  `json:"version"`
	RequestID    string               `json:"requestId"`
	Method       string               `json:"method"`
	Function     *HostFunctionHandle  `json:"function,omitempty"`
	Arguments    []HostValue          `json:"arguments,omitempty"`
	Capabilities []string             `json:"capabilities,omitempty"`
}

// HostProtocolResponse is the matching response envelope. Exactly one of
// Result and Error should be populated for a completed invocation.
type HostProtocolResponse struct {
	Version   int                `json:"version"`
	RequestID string             `json:"requestId"`
	Result    *HostValue         `json:"result,omitempty"`
	Error     *HostProtocolError `json:"error,omitempty"`
}

// Validate ensures a response has a supported version, a correlation ID,
// and exactly one outcome (result or error).
func (r HostProtocolResponse) Validate() error {
	if r.Version != HostProtocolVersion || r.RequestID == "" || (r.Result == nil) == (r.Error == nil) {
		return fmt.Errorf("%w: malformed response envelope", ErrInvalidHostRequest)
	}
	return nil
}

// HostProtocolError is a stable, language-neutral error description.
type HostProtocolError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
}

// Validate checks the protocol envelope before dispatch. Release requests do
// not carry arguments; invoke requests require a versioned function handle.
func (r HostProtocolRequest) Validate() error {
	if r.Version != HostProtocolVersion || r.RequestID == "" {
		return fmt.Errorf("%w: unsupported version or empty request id", ErrInvalidHostRequest)
	}
	switch r.Method {
	case HostMethodInvoke:
		if r.Function == nil || r.Function.Version != HostProtocolVersion || r.Function.ID == "" {
			return fmt.Errorf("%w: invoke requires a valid function handle", ErrInvalidHostRequest)
		}
	case HostMethodRelease:
		if r.Function == nil || r.Function.Version != HostProtocolVersion || r.Function.ID == "" || len(r.Arguments) != 0 {
			return fmt.Errorf("%w: release requires a valid function handle and no arguments", ErrInvalidHostRequest)
		}
	default:
		return fmt.Errorf("%w: unsupported method %q", ErrInvalidHostRequest, r.Method)
	}
	return nil
}

// HostFunctionRegistry stores local executable functions behind opaque,
// revocable handles. Handles are identifiers, never serialized closures.
type HostFunctionRegistry struct {
	mu        sync.RWMutex
	functions map[string]Value
	closed    bool
}

func NewHostFunctionRegistry() *HostFunctionRegistry {
	return &HostFunctionRegistry{functions: make(map[string]Value)}
}

// Register creates a cryptographically random handle for a function Value.
func (r *HostFunctionRegistry) Register(name string, function Value) (HostFunctionHandle, error) {
	if r == nil || function.Kind() != KindFunction {
		return HostFunctionHandle{}, ErrInvalidFunctionHandle
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return HostFunctionHandle{}, fmt.Errorf("generate host function handle: %w", err)
	}
	handle := HostFunctionHandle{Version: HostProtocolVersion, ID: hex.EncodeToString(idBytes), Name: name}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return HostFunctionHandle{}, ErrFunctionRegistryClosed
	}
	if r.functions == nil {
		r.functions = make(map[string]Value)
	}
	r.functions[handle.ID] = function
	return handle, nil
}

// Resolve returns the function associated with a handle after validating its
// protocol version. The caller remains responsible for invocation semantics.
func (r *HostFunctionRegistry) Resolve(handle HostFunctionHandle) (Value, error) {
	if r == nil || handle.Version != HostProtocolVersion || handle.ID == "" {
		return Value{}, ErrInvalidFunctionHandle
	}
	r.mu.RLock()
	function, exists := r.functions[handle.ID]
	closed := r.closed
	r.mu.RUnlock()
	if closed {
		return Value{}, ErrFunctionRegistryClosed
	}
	if !exists {
		return Value{}, ErrUnknownFunctionHandle
	}
	return function, nil
}

// Release revokes a handle. Existing copies of the handle stop resolving.
func (r *HostFunctionRegistry) Release(handle HostFunctionHandle) error {
	if r == nil || handle.Version != HostProtocolVersion || handle.ID == "" {
		return ErrInvalidFunctionHandle
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrFunctionRegistryClosed
	}
	if _, exists := r.functions[handle.ID]; !exists {
		return ErrUnknownFunctionHandle
	}
	delete(r.functions, handle.ID)
	return nil
}

// Close revokes all handles and prevents further registration.
func (r *HostFunctionRegistry) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	r.closed = true
	r.functions = nil
	r.mu.Unlock()
	return nil
}

// HostErrorToProtocol maps Go/runtime failures into stable wire error codes.
// Cancellation is kept distinct so a host does not accidentally retry it.
func HostErrorToProtocol(err error) *HostProtocolError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, context.Canceled):
		return &HostProtocolError{Code: "cancelled", Message: err.Error()}
	case errors.Is(err, context.DeadlineExceeded):
		return &HostProtocolError{Code: "deadline_exceeded", Message: err.Error(), Retryable: true}
	case errors.Is(err, ErrUnknownFunctionHandle):
		return &HostProtocolError{Code: "unknown_function", Message: err.Error()}
	case errors.Is(err, ErrFunctionRegistryClosed), errors.Is(err, ErrHostRegistryClosed):
		return &HostProtocolError{Code: "host_closed", Message: err.Error()}
	default:
		var mError *MError
		if errors.As(err, &mError) {
			return &HostProtocolError{Code: "m_error", Message: mError.Error()}
		}
		return &HostProtocolError{Code: "host_error", Message: err.Error()}
	}
}
