# Browser automation subsystem

The browser subsystem is an optional host integration for go-m. It does not participate in M parsing or evaluation.

- `extension/`: Chrome Manifest V3 adapter, task popup, and ChatGPT DOM observer.
- `automation/`: Go task lifecycle, state machine, recovery, and durable JSON store.
- `cmd/go-m-native-host/`: standard-library Chrome Native Messaging host.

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

The current vertical slice supports popup task submission, existing-tab reuse, fresh-chat creation for unbound tasks, conversation ID persistence, response observation, sequential dispatch, and restart recovery. The Native Messaging host installation steps are in [native-messaging.md](native-messaging.md). A general workflow executor, Go-side response verifier, and optional MAIN-world telemetry bridge remain subsequent layers.
