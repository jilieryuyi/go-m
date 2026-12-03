# go-m Browser Runtime (Chrome Extension)

This is the first browser adapter. It is deliberately separate from the M parser/runtime.

## Load unpacked

1. Open `chrome://extensions`.
2. Enable Developer mode.
3. Choose **Load unpacked** and select this directory.
4. Open or reload `https://chatgpt.com/`.

## Use the popup

Click the extension icon, enter a task instruction, and choose **Create and run**. The popup creates a stable task ID, queues it, and displays recent persisted task states. The background worker serializes tasks so one ChatGPT tab is not navigated while another task is still generating.

## Current protocol

The extension uses Chrome Native Messaging host `com.jilieryuyi.go_m` to persist tasks and forward page events. Build and register the host using [native messaging setup](../native-messaging.md) before dispatching tasks.

The extension accepts `GO_M_EXECUTE_TASK` through `chrome.runtime.sendMessage`:

```js
chrome.runtime.sendMessage({
  type: "GO_M_EXECUTE_TASK",
  task: { id: "stable-task-id", prompt: "..." }
});
```

The background worker reuses an existing ChatGPT tab and only creates one when none exists. The content script confirms that the user message appears before emitting `message.sent`. It observes assistant DOM mutations and emits response lifecycle events.

## Important limitations

- The first adapter uses DOM selectors that may need maintenance as ChatGPT's UI changes.
- Completion is a conservative heuristic: assistant text must have appeared, the stop button must be absent, and the content must remain stable across several checks. A Go-side verifier should still inspect the final response.
- No private React stores or undocumented endpoints are used. A page-world fetch/XHR hook can be added as optional telemetry, not as the source of truth.
- The extension is scoped to `https://chatgpt.com/*`. Do not expand host permissions or execute remote scripts without an explicit security review.
- The Go task store is the durable source of truth. MV3 service-worker memory is disposable. A completed page response is recorded as `verifying`; it is not marked successful until a Go-side verifier approves it.
