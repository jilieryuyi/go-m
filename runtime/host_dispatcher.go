package runtime

import (
	"context"
	"errors"
	"fmt"
)

// HostDispatcher executes transport-neutral protocol requests against a local
// function registry. It owns neither the registry nor any transport.
type HostDispatcher struct {
	Registry *HostFunctionRegistry
	Codec    ValueCodec
}

// NewHostDispatcher creates a dispatcher using the default bounded codec.
func NewHostDispatcher(registry *HostFunctionRegistry) *HostDispatcher {
	return &HostDispatcher{Registry: registry, Codec: NewValueCodec()}
}

// Dispatch validates, decodes, invokes and encodes one request. The request ID
// is copied to every response so transports can correlate concurrent calls.
func (d *HostDispatcher) Dispatch(ctx context.Context, request HostProtocolRequest) (response HostProtocolResponse) {
	response = HostProtocolResponse{Version: HostProtocolVersion, RequestID: request.RequestID}
	defer func() {
		if recovered := recover(); recovered != nil {
			response.Result = nil
			response.Error = &HostProtocolError{Code: "host_panic", Message: fmt.Sprint(recovered)}
		}
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	if d == nil || d.Registry == nil {
		return d.fail(response, ErrFunctionRegistryClosed)
	}
	if err := request.Validate(); err != nil {
		return d.fail(response, err)
	}
	if err := ctx.Err(); err != nil {
		return d.fail(response, err)
	}

	switch request.Method {
	case HostMethodRelease:
		if err := d.Registry.Release(*request.Function); err != nil {
			return d.fail(response, err)
		}
		encoded, err := d.Codec.Encode(NullValue(), NewEvaluationContextWithContext(ctx))
		if err != nil {
			return d.fail(response, err)
		}
		response.Result = &encoded
		return response
	case HostMethodInvoke:
		function, err := d.Registry.ResolveWithCapabilities(*request.Function, request.Capabilities)
		if err != nil {
			return d.fail(response, err)
		}
		if err := ctx.Err(); err != nil {
			return d.fail(response, err)
		}
		arguments, decodeErr := d.Codec.DecodeMany(request.Arguments)
		if decodeErr != nil {
			return d.fail(response, decodeErr)
		}
		evaluation := NewEvaluationContextWithContext(ctx)
		result, err := invokeHostFunction(function, arguments, evaluation)
		if err != nil {
			return d.fail(response, err)
		}
		encoded, err := d.Codec.Encode(result, evaluation)
		if err != nil {
			return d.fail(response, err)
		}
		response.Result = &encoded
		return response
	default:
		return d.fail(response, ErrInvalidHostRequest)
	}
}

func (d *HostDispatcher) fail(response HostProtocolResponse, err error) HostProtocolResponse {
	response.Result = nil
	response.Error = HostErrorToProtocol(err)
	return response
}

// invokeLegacyCallableWithContext centralizes depth accounting for the legacy
// Callable interface, which cannot accept an EvaluationContext directly.
func invokeLegacyCallableWithContext(callable Callable, arguments []Value, evaluation *EvaluationContext) (Value, error) {
	if callable == nil {
		return Value{}, ErrInvalidFunctionHandle
	}
	if evaluation == nil {
		evaluation = NewEvaluationContext()
	}
	leaveDepth, err := evaluation.enterEvaluationDepth()
	if err != nil {
		return Value{}, err
	}
	defer leaveDepth()
	return callable.Call(arguments), nil
}

func invokeHostFunction(function Value, arguments []Value, evaluation *EvaluationContext) (Value, error) {
	if function.Kind() != KindFunction {
		return Value{}, ErrInvalidFunctionHandle
	}
	callable, ok := function.Function()
	if !ok {
		return Value{}, ErrInvalidFunctionHandle
	}
	switch typed := callable.(type) {
	case *NativeFunction:
		if typed.Lazy != nil {
			thunks := make([]*Thunk, len(arguments))
			for index, argument := range arguments {
				value := argument
				thunks[index] = NewThunk(func(*EvaluationContext) (Value, error) {
					return value, nil
				})
			}
			return typed.InvokeWithThunks(thunks, evaluation)
		}
		return typed.Invoke(arguments, evaluation)
	case *Closure:
		return typed.InvokeWithContext(arguments, evaluation)
	default:
		result, invokeErr := invokeLegacyCallableWithContext(callable, arguments, evaluation)
		if invokeErr != nil {
			return Value{}, invokeErr
		}
		if result.Kind() == KindError {
			return Value{}, mErrorFromValue(result)
		}
		if result.Kind() == KindInvalid {
			return Value{}, errors.New("host function returned an invalid value")
		}
		return result, nil
	}
}
