# Chrome Native Messaging installation

Build the host on the target machine:

```powershell
go build -o go-m-native-host.exe ./cmd/go-m-native-host
```

Create a native host manifest. Replace the executable path and extension ID:

```json
{
  "name": "com.jilieryuyi.go_m",
  "description": "go-m durable automation task host",
  "path": "C:\\absolute\\path\\to\\go-m-native-host.exe",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://YOUR_EXTENSION_ID/"]
}
```

On Windows, register the manifest path as the default value under:

`HKEY_CURRENT_USER\\Software\\Google\\Chrome\\NativeMessagingHosts\\com.jilieryuyi.go_m`

Reload the unpacked extension in `chrome://extensions`. Tasks are stored under the platform user config directory in `go-m/tasks.json`; set `GO_M_TASK_STORE` to override it.

## Wire protocol

Chrome handles the four-byte little-endian Native Messaging frame. The Go host reads and writes framed JSON messages with a 1 MiB frame limit.

Supported requests: `task.create`, `task.ensure` (idempotent caller-supplied ID), `task.list`, `task.recover`, `task.transition`, and `event`.

The extension calls `task.ensure` before dispatch and forwards page lifecycle events. A separate Go-side scheduler/client can be layered on this protocol. The browser extension does not execute arbitrary M source or remote JavaScript.

## Operational notes

- The native host allowlist must contain the exact extension ID.
- Keep the host manifest and executable in a user-controlled directory.
- The extension is limited to ChatGPT host permissions.
- Native Messaging ports can disconnect when Chrome or the host exits. The task store is authoritative; reconnect and reconcile before resuming.
- `response.completed` moves a task to `verifying`, not `completed`. A Go-side verifier must inspect the response and requested repository changes before marking success.
