const CHATGPT = "https://chatgpt.com/";
const pending = new Map();

async function findChatGPTTab() {
  const tabs = await chrome.tabs.query({ url: "https://chatgpt.com/*" });
  return tabs.find(tab => tab.id != null) || null;
}

async function ensureChatGPTTab() {
  const existing = await findChatGPTTab();
  if (existing) {
    if (existing.status !== "complete") await waitForTab(existing.id);
    return existing;
  }
  const tab = await chrome.tabs.create({ url: CHATGPT, active: true });
  await waitForTab(tab.id);
  return await chrome.tabs.get(tab.id);
}

async function waitForTab(tabId) {
  const current = await chrome.tabs.get(tabId);
  if (current.status === "complete") return current;
  return new Promise((resolve, reject) => {
    const timeout = setTimeout(() => { cleanup(); reject(new Error("tab load timeout")); }, 30000);
    const listener = (id, info, tab) => {
      if (id === tabId && info.status === "complete") { cleanup(); resolve(tab); }
    };
    function cleanup() { clearTimeout(timeout); chrome.tabs.onUpdated.removeListener(listener); }
    chrome.tabs.onUpdated.addListener(listener);
  });
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  (async () => {
    if (message?.type === "GO_M_EXECUTE_TASK") {
      const tab = await ensureChatGPTTab();
      const task = message.task;
      if (!task?.id || !task?.prompt) throw new Error("task id and prompt are required");
      pending.set(task.id, { tabId: tab.id, startedAt: Date.now() });
      await chrome.tabs.sendMessage(tab.id, { type: "GO_M_RUN_CHAT_TASK", task });
      sendResponse({ ok: true, tabId: tab.id, reused: Boolean(tab.url?.startsWith(CHATGPT)) });
      return;
    }
    if (message?.type === "GO_M_PAGE_EVENT") {
      const event = message.event;
      if (event?.taskId && pending.has(event.taskId)) {
        const current = pending.get(event.taskId);
        current.lastEvent = event;
        pending.set(event.taskId, current);
      }
      sendResponse({ ok: true });
      return;
    }
    sendResponse({ ok: false, error: "unsupported message" });
  })().catch(error => sendResponse({ ok: false, error: String(error) }));
  return true;
});

chrome.runtime.onStartup.addListener(() => pending.clear());
