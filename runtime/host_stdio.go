package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	// MaxHostStdioLineBytes bounds one NDJSON request or response frame.
	MaxHostStdioLineBytes = 8 << 20
)

var ErrHostStdioFrameTooLarge = errors.New("host stdio frame exceeds size limit")

// HostStdioServer adapts the transport-neutral dispatcher to newline-delimited
// JSON over an input/output stream. The writer must be dedicated to protocol
// traffic; diagnostics belong on a separate stream.
type HostStdioServer struct {
	Dispatcher *HostDispatcher
	MaxFrameBytes int
}

// NewHostStdioServer creates a bounded NDJSON server.
func NewHostStdioServer(dispatcher *HostDispatcher) *HostStdioServer {
	return &HostStdioServer{Dispatcher: dispatcher, MaxFrameBytes: MaxHostStdioLineBytes}
}

// Serve processes requests sequentially until EOF or a fatal I/O/context error.
// A malformed or oversized frame receives a transport error response and does
// not prevent processing the next frame. Each non-empty input line yields one
// response line. Cancellation is checked between frames and passed to dispatch;
// it cannot interrupt an arbitrary Reader blocked inside Read. The method does
// not close either stream or the registry.
func (s *HostStdioServer) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	if s == nil || s.Dispatcher == nil || s.Dispatcher.Registry == nil {
		return ErrFunctionRegistryClosed
	}
	if input == nil || output == nil {
		return fmt.Errorf("%w: nil stdio stream", ErrInvalidHostRequest)
	}
	if ctx == nil { ctx = context.Background() }
	limit := s.MaxFrameBytes
	if limit <= 0 { limit = MaxHostStdioLineBytes }
	reader := bufio.NewReader(input)
	for {
		if err := ctx.Err(); err != nil { return err }
		frame, readErr := readHostStdioFrame(reader, limit)
		if len(bytes.TrimSpace(frame)) > 0 || errors.Is(readErr, ErrHostStdioFrameTooLarge) {
			response := HostProtocolResponse{Version: HostProtocolVersion, RequestID: "transport-error"}
			if errors.Is(readErr, ErrHostStdioFrameTooLarge) {
				response.Error = &HostProtocolError{Code: "frame_too_large", Message: readErr.Error()}
			} else {
				var request HostProtocolRequest
				if err := decodeHostProtocolRequest(frame, &request); err != nil {
					response.Error = &HostProtocolError{Code: "invalid_json", Message: err.Error()}
				} else {
					response = s.Dispatcher.Dispatch(ctx, request)
				}
			}
			if err := writeHostStdioResponse(output, response, limit); err != nil { return err }
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) { return nil }
			if errors.Is(readErr, ErrHostStdioFrameTooLarge) { continue }
			return readErr
		}
	}
}

func decodeHostProtocolRequest(frame []byte, request *HostProtocolRequest) error {
	decoder := json.NewDecoder(bytes.NewReader(frame))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil { return err }
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil { return fmt.Errorf("multiple JSON values in one frame") }
		return err
	}
	return nil
}

func writeHostStdioResponse(output io.Writer, response HostProtocolResponse, limit int) error {
	if response.RequestID == "" { response.RequestID = "transport-error" }
	if err := response.Validate(); err != nil {
		response.Result = nil
		response.Error = &HostProtocolError{Code: "internal_protocol_error", Message: err.Error()}
	}
	encoded, err := json.Marshal(response)
	if err != nil { return fmt.Errorf("encode host stdio response: %w", err) }
	if len(encoded) > limit { return ErrHostStdioFrameTooLarge }
	encoded = append(encoded, '\n')
	if _, err := output.Write(encoded); err != nil { return fmt.Errorf("write host stdio response: %w", err) }
	return nil
}

// readHostStdioFrame reads one bounded line. It drains an oversized frame so
// the caller can safely resume at the next newline without buffering the rest.
func readHostStdioFrame(reader *bufio.Reader, limit int) ([]byte, error) {
	var frame []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(frame)+len(part) > limit+1 {
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = reader.ReadSlice('\n')
			}
			return nil, ErrHostStdioFrameTooLarge
		}
		frame = append(frame, part...)
		if errors.Is(err, bufio.ErrBufferFull) { continue }
		if len(frame) > 0 && frame[len(frame)-1] == '\n' { frame = frame[:len(frame)-1] }
		if err != nil { return frame, err }
		return frame, nil
	}
}
