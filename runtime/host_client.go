package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

const MaxHostClientInFlight = 1024

var (
	ErrHostClientClosed = errors.New("host protocol client is closed")
	ErrHostClientResponse = errors.New("invalid host protocol response")
	ErrHostClientLimit = errors.New("host protocol client in-flight request limit reached")
)

// HostProtocolClient multiplexes concurrent requests over one ordered
// request/response stream. The connection must be full-duplex and exclusively
// owned by the client.
type HostProtocolClient struct {
	conn io.ReadWriteCloser
	codec ValueCodec
	maxFrameBytes int
	maxInFlight int

	writeMu sync.Mutex
	mu sync.Mutex
	pending map[string]chan hostClientResult
	next atomic.Uint64
	closed chan struct{}
	closeOnce sync.Once
}

type hostClientResult struct {
	response HostProtocolResponse
	err error
}

// NewHostProtocolClient starts the response reader. Close owns and closes conn.
func NewHostProtocolClient(conn io.ReadWriteCloser) (*HostProtocolClient, error) {
	return NewHostProtocolClientWithLimit(conn, MaxHostStdioLineBytes)
}

// NewHostProtocolClientWithLimit creates a client with a fixed frame bound.
func NewHostProtocolClientWithLimit(conn io.ReadWriteCloser, limit int) (*HostProtocolClient, error) {
	if conn == nil { return nil, fmt.Errorf("%w: nil connection", ErrInvalidHostRequest) }
	if limit <= 0 { return nil, fmt.Errorf("%w: frame limit must be positive", ErrInvalidHostRequest) }
	client := &HostProtocolClient{
		conn: conn, codec: NewValueCodec(), maxFrameBytes: limit, maxInFlight: MaxHostClientInFlight,
		pending: make(map[string]chan hostClientResult), closed: make(chan struct{}),
	}
	go client.readResponses()
	return client, nil
}

// Invoke sends one call and waits for its correlated response. Multiple callers
// may invoke concurrently; writes are serialized and responses are dispatched
// by request ID. Cancellation abandons the local wait but cannot retract a
// request already written to the peer.
func (c *HostProtocolClient) Invoke(ctx context.Context, handle HostFunctionHandle, arguments ...Value) (Value, error) {
	return c.InvokeWithCapabilities(ctx, handle, nil, arguments...)
}

func (c *HostProtocolClient) InvokeWithCapabilities(ctx context.Context, handle HostFunctionHandle, capabilities []string, arguments ...Value) (Value, error) {
	if ctx == nil { ctx = context.Background() }
	if c == nil { return Value{}, ErrHostClientClosed }
	if err := ctx.Err(); err != nil { return Value{}, err }
	encoded := make([]HostValue, len(arguments))
	evaluation := NewEvaluationContextWithContext(ctx)
	for index, argument := range arguments {
		value, err := c.codec.Encode(argument, evaluation)
		if err != nil { return Value{}, err }
		encoded[index] = value
	}
	requestID := "go-m-" + strconv.FormatUint(c.next.Add(1), 10)
	request := HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: requestID, Method: HostMethodInvoke,
		Function: &handle, Arguments: encoded, Capabilities: append([]string(nil), capabilities...),
	}
	response, err := c.roundTrip(ctx, request)
	if err != nil { return Value{}, err }
	if response.Error != nil { return Value{}, protocolResponseError(response.Error) }
	if response.Result == nil { return Value{}, ErrHostClientResponse }
	return c.codec.Decode(*response.Result)
}

// Release revokes a handle on the peer and waits for its acknowledgement.
func (c *HostProtocolClient) Release(ctx context.Context, handle HostFunctionHandle) error {
	if c == nil { return ErrHostClientClosed }
	if ctx == nil { ctx = context.Background() }
	response, err := c.roundTrip(ctx, HostProtocolRequest{
		Version: HostProtocolVersion, RequestID: "go-m-" + strconv.FormatUint(c.next.Add(1), 10),
		Method: HostMethodRelease, Function: &handle,
	})
	if err != nil { return err }
	if response.Error != nil { return protocolResponseError(response.Error) }
	if response.Result == nil { return ErrHostClientResponse }
	_, err = c.codec.Decode(*response.Result)
	return err
}

func protocolResponseError(wire *HostProtocolError) error {
	if wire == nil { return ErrHostClientResponse }
	switch wire.Code {
	case "cancelled": return context.Canceled
	case "deadline_exceeded": return context.DeadlineExceeded
	case "capability_denied": return fmt.Errorf("%w: %s", ErrCapabilityDenied, wire.Message)
	case "unknown_function": return fmt.Errorf("%w: %s", ErrUnknownFunctionHandle, wire.Message)
	case "host_closed": return fmt.Errorf("%w: %s", ErrFunctionRegistryClosed, wire.Message)
	case "invalid_request": return fmt.Errorf("%w: %s", ErrInvalidHostRequest, wire.Message)
	default: return fmt.Errorf("remote %s: %s", wire.Code, wire.Message)
	}
}

func (c *HostProtocolClient) roundTrip(ctx context.Context, request HostProtocolRequest) (HostProtocolResponse, error) {
	if c == nil { return HostProtocolResponse{}, ErrHostClientClosed }
	if err := ctx.Err(); err != nil { return HostProtocolResponse{}, err }
	if err := request.Validate(); err != nil { return HostProtocolResponse{}, err }
	waiter := make(chan hostClientResult, 1)
	c.mu.Lock()
	select {
	case <-c.closed:
		c.mu.Unlock()
		return HostProtocolResponse{}, ErrHostClientClosed
	default:
	}
	if len(c.pending) >= c.maxInFlight {
		c.mu.Unlock()
		return HostProtocolResponse{}, ErrHostClientLimit
	}
	c.pending[request.RequestID] = waiter
	limit := c.maxFrameBytes
	c.mu.Unlock()
	if err := ctx.Err(); err != nil { c.removePending(request.RequestID); return HostProtocolResponse{}, err }

	payload, err := json.Marshal(request)
	if err != nil { c.removePending(request.RequestID); return HostProtocolResponse{}, err }
	if len(payload) > limit { c.removePending(request.RequestID); return HostProtocolResponse{}, ErrHostStdioFrameTooLarge }
	payload = append(payload, '\n')
	c.writeMu.Lock()
	err = writeHostClientFrame(c.conn, payload)
	c.writeMu.Unlock()
	if err != nil {
		c.removePending(request.RequestID)
		c.fail(err)
		return HostProtocolResponse{}, err
	}

	select {
	case result := <-waiter:
		return result.response, result.err
	case <-ctx.Done():
		c.removePending(request.RequestID)
		return HostProtocolResponse{}, ctx.Err()
	case <-c.closed:
		select {
		case result := <-waiter: return result.response, result.err
		default: return HostProtocolResponse{}, ErrHostClientClosed
		}
	}
}

func writeHostClientFrame(writer io.Writer, payload []byte) error {
	for len(payload) > 0 {
		written, err := writer.Write(payload)
		if err != nil { return fmt.Errorf("write host protocol request: %w", err) }
		if written == 0 { return io.ErrShortWrite }
		payload = payload[written:]
	}
	return nil
}

func (c *HostProtocolClient) removePending(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *HostProtocolClient) readResponses() {
	reader := bufio.NewReader(c.conn)
	for {
		frame, err := readHostStdioFrame(reader, c.maxFrameBytes)
		if len(bytes.TrimSpace(frame)) > 0 {
			var response HostProtocolResponse
			if decodeErr := decodeHostProtocolResponse(frame, &response); decodeErr != nil {
				c.fail(fmt.Errorf("%w: %v", ErrHostClientResponse, decodeErr))
				return
			}
			if validateErr := response.Validate(); validateErr != nil {
				c.fail(fmt.Errorf("%w: %v", ErrHostClientResponse, validateErr))
				return
			}
			c.mu.Lock()
			waiter := c.pending[response.RequestID]
			delete(c.pending, response.RequestID)
			c.mu.Unlock()
			if waiter != nil { waiter <- hostClientResult{response: response} }
		}
		if err != nil {
			if errors.Is(err, io.EOF) { c.fail(io.EOF) } else { c.fail(err) }
			return
		}
	}
}

func decodeHostProtocolResponse(frame []byte, response *HostProtocolResponse) error {
	decoder := json.NewDecoder(bytes.NewReader(frame))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(response); err != nil { return err }
	return ensureJSONEOF(decoder)
}

func (c *HostProtocolClient) fail(err error) {
	if err == nil { err = ErrHostClientClosed }
	c.closeOnce.Do(func() {
		c.mu.Lock()
		pending := c.pending
		c.pending = make(map[string]chan hostClientResult)
		close(c.closed)
		c.mu.Unlock()
		for _, waiter := range pending { waiter <- hostClientResult{err: err} }
		_ = c.conn.Close()
	})
}

// Close terminates the stream and wakes every in-flight request.
func (c *HostProtocolClient) Close() error {
	if c == nil { return nil }
	c.fail(ErrHostClientClosed)
	return nil
}
