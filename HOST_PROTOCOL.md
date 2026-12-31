# Host protocol and stdio transport

The runtime host boundary is split into three layers:

1. `HostValue` is the bounded, versioned value representation.
2. `HostProtocolRequest` / `HostProtocolResponse` and opaque function handles define transport-neutral invocation semantics.
3. `HostStdioServer` adapts the dispatcher to newline-delimited JSON (NDJSON).

The core runtime has no Python, Node.js, RPC, Office, or third-party dependency. A host may be written in any language that can exchange UTF-8 JSON lines.

## In-process setup

A Go host registers a runtime function, creates a dispatcher, and serves an input/output pair:

```go
registry := runtime.NewHostFunctionRegistry()
handle, err := registry.Register("Transform", runtime.FunctionValue(transform))
if err != nil {
    return err
}

dispatcher := runtime.NewHostDispatcher(registry)
server := runtime.NewHostStdioServer(dispatcher)
defer registry.Close()

return server.Serve(ctx, input, output)
```

The output writer must be reserved for protocol responses. Send diagnostics to stderr or another logging sink. The server does not close streams or the registry; their owner controls lifecycle.

## NDJSON framing

- One UTF-8 JSON request per line.
- One JSON response per non-empty request line.
- Blank lines are ignored.
- A final request without a trailing newline is processed at EOF.
- Requests are dispatched sequentially by this server. This preserves simple stream ordering; it is not a concurrent request multiplexer.
- The default maximum request/response frame size is 8 MiB. Set `HostStdioServer.MaxFrameBytes` to a positive value to override it.
- Oversized frames are drained to their next newline and receive a `frame_too_large` response. The next frame can still be processed.
- Malformed JSON, unknown JSON fields, and multiple JSON values on one line receive an `invalid_json` response. A transport-level error uses the request ID `transport-error` because a valid correlation ID may not be recoverable from malformed input.
- Fatal reader/writer errors and context cancellation terminate `Serve`. Cancellation is checked between frames and propagated into dispatch; a generic blocking `io.Reader` cannot be interrupted by context alone, so the owner must close/unblock the input stream when prompt shutdown is required.

## Request example

The function handle is opaque and is issued by the Go host. It must be treated as a capability-like reference, not guessed or persisted as executable code.

```json
{
  "version": 1,
  "requestId": "req-001",
  "method": "invoke",
  "function": {
    "version": 1,
    "id": "host-issued-random-id",
    "name": "Transform"
  },
  "arguments": [],
  "capabilities": []
}
```

An invocation response contains exactly one of `result` or `error`, and echoes the request ID. The result uses the versioned HostValue envelope; exact M numbers remain rational strings rather than JSON floating-point numbers.

## Handle lifecycle and concurrency

- Register creates a random opaque handle and binds its granted capability set.
- Resolve validates the handle and returns the registered function value.
- Release revokes future resolution of that handle.
- A dispatch that has already resolved a function may finish after Release; Release is not an interruption or cancellation primitive.
- Close revokes all handles and prevents further registration and resolution.
- Registry operations are synchronized. Hosts should still use request contexts for invocation cancellation and close the registry when the owning host session ends.

## Security and deployment boundary

The stdio adapter is suitable as a local process boundary when the parent process controls the child process and its streams. It does not provide peer authentication, encryption, network authorization, process sandboxing, or an execution timeout policy. Do not expose the protocol directly on an untrusted network without adding an authenticated transport and an explicit authorization model.

The current dispatcher and codec are bounded eager-value interfaces. They do not yet define streaming table transfer, shared-memory transport, lease expiry, or a concurrent bidirectional RPC multiplexer.


## Concurrent Go client

A Go process can also connect to a peer that implements the same NDJSON protocol:

```go
client, err := runtime.NewHostProtocolClient(conn) // conn implements io.ReadWriteCloser
if err != nil { return err }
defer client.Close()

result, err := client.Invoke(ctx, handle, runtime.TextValue("input"))
if err != nil { return err }
_ = result
```

Use `NewHostProtocolClientWithLimit` to choose a fixed frame bound. The client serializes writes, assigns unique request IDs, and routes responses to concurrent callers. A canceled caller stops waiting and its late response is discarded; cancellation does not retract a request already delivered to the peer. Closing the client closes its connection and wakes all pending calls. The connection is exclusively owned by the client.

The Go client can concurrently issue correlated requests (up to 1,024 in flight by default), while the stdio server currently executes received frames sequentially. A canceled caller stops waiting after the request write completes; generic blocking stream reads/writes cannot be interrupted by context alone. The protocol does not yet support peer-initiated callbacks or streaming responses.


## Table values

Protocol version 1 also transports finite table values. The table payload carries an ordered column list (name, descriptive type label and optionality) plus record rows. The codec applies its existing shared depth/node budget to row values and accounts for schema columns against the same node budget. This is a runtime snapshot format, not a claim that all M table values or streaming sources are serializable.
