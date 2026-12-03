# Browser automation subsystem

The browser subsystem is an optional host integration for go-m. It does not participate in M parsing or evaluation.

- `extension/`: Chrome Manifest V3 adapter and ChatGPT DOM observer.
- `automation/`: Go task lifecycle and durable JSON store.

The intended production topology is:

```
M workflow / Go scheduler
        |
Automation Manager + FileStore
        |
Task/event transport (Native Messaging or localhost WebSocket)
        |
Chrome extension background worker
        |
Content script ---- optional MAIN-world telemetry bridge
        |
ChatGPT tab
```

The initial commit provides the task model/store and extension message protocol. Native Messaging/WebSocket transport and a general workflow executor are subsequent layers.
