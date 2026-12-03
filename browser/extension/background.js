const CHATGPT = "https://chatgpt.com/";
const pending = new Map();
let nativePort = null;
let nativeSequence = 0;
const nativeRequests = new Map();
let dispatchChain = Promise.resolve();
const scheduledTasks = new Set();

function enqueueTask(task) {
  if (scheduledTasks.has(task.id)) return dispatchChain;
  scheduledTasks.add(task.id);
  const run = async () => {
    try { await dispatchTask(task); }
    finally { scheduledTasks.delete(task.id); }
  };
  const result = dispatchChain.then(run, run);
  dispatchChain = result.catch(() => {});
  return result;
}

function getNativePort() {
  if (nativePort) return nativePort;
  const port = chrome.runtime.connectNative("com.jilieryuyi.go_m");
  nativePort = port;
  port.onMessage.addListener(message => {
    if (!message?.id) return;
    const waiter = nativeRequests.get(message.id);
    if (!waiter) return;
    nativeRequests.delete(message.id);
    message.ok ? waiter.resolve(message) : waiter.reject(new Error(message.error || "native host error"));
  });
  port.onDisconnect.addListener(() => {
    const error = chrome.runtime.lastError?.message || "native host disconnected";
    nativePort = null;
    for (const waiter of nativeRequests.values()) waiter.reject(new Error(error));
    nativeRequests.clear();
  });
  return port;
}

function nativeRequest(payload) {
  const port = getNativePort();
  const id = "req-" + (++nativeSequence);
  return new Promise((resolve, reject) => {
    nativeRequests.set(id, { resolve, reject });
    try { port.postMessage({ ...payload, id }); }
    catch (error) { nativeRequests.delete(id); reject(error); }
  });
}

function forwardPageEvent(event) {
  try { getNativePort().postMessage({ type: "event", event }); }
  catch (error) { console.warn("go-m native host unavailable", error); }
}

async function findChatGPTTab() {
  const tabs = await chrome.tabs.query({ url: "https://chatgpt.com/*" });
  return tabs.find(tab => tab.id != null) || null;
}

async function ensureChatGPTTab(task) {
  let tab = await findChatGPTTab();
  if (!tab) {
    const url = task.conversationId
      ? CHATGPT + "c/" + encodeURIComponent(task.conversationId)
      : CHATGPT;
    tab = await chrome.tabs.create({ url, active: true });
  } else if (task.conversationId && !tab.url?.includes("/c/" + task.conversationId)) {
    tab = await chrome.tabs.update(tab.id, { url: CHATGPT + "c/" + encodeURIComponent(task.conversationId), active: true });
  }
  if (tab.status !== "complete") await waitForTab(tab.id);
  return await chrome.tabs.get(tab.id);
}

async function dispatchTask(task) {
  if (!task?.id || !task?.prompt) return;
  if (pending.has(task.id)) return;
  await nativeRequest({ type: "task.ensure", taskId: task.id, prompt: task.prompt });
  const tab = await ensureChatGPTTab(task);
  let finish;
  let fail;
  const completed = new Promise((resolve, reject) => { finish = resolve; fail = reject; });
  const timer = setTimeout(() => fail(new Error("task response timeout")), 10 * 60 * 1000);
  pending.set(task.id, { tabId: tab.id, startedAt: Date.now(), finish, fail, timer });
  try {
    let ack;
    try {
      ack = await chrome.tabs.sendMessage(tab.id, { type: "GO_M_RUN_CHAT_TASK", task });
    } catch {
      await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ["content.js"] });
      ack = await chrome.tabs.sendMessage(tab.id, { type: "GO_M_RUN_CHAT_TASK", task });
    }
    if (!ack?.ok) throw new Error(ack?.error || "content script rejected task");
    await completed;
  } catch (error) {
    try {
      forwardPageEvent({ type: "page.error", taskId: task.id, error: String(error), at: Date.now() });
    } catch {}
    throw error;
  } finally {
    clearTimeout(timer);
    pending.delete(task.id);
  }
}

async function resumePersistedTasks() {
  try {
    await nativeRequest({ type: "task.recover" });
    const result = await nativeRequest({ type: "task.list" });
    for (const task of result.tasks || []) {
      if (task.state === "queued" || task.state === "interrupted") {
        enqueueTask(task).catch(error => console.warn("go-m task recovery failed", task.id, error));
      }
    }
  } catch (error) {
    console.warn("go-m task recovery unavailable", error);
  }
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
    chrome.tabs.get(tabId).then(tab => {
      if (tab.status === "complete") { cleanup(); resolve(tab); }
    }).catch(error => { cleanup(); reject(error); });
  });
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  (async () => {
    if (message?.type === "GO_M_EXECUTE_TASK") {
      const task = message.task;
      if (!task?.id || !task?.prompt) throw new Error("task id and prompt are required");
      await nativeRequest({ type: "task.ensure", taskId: task.id, prompt: task.prompt });
      enqueueTask(task).catch(error => console.warn("go-m task failed", task.id, error));
      sendResponse({ ok: true, queued: true });
      return;
    }
    if (message?.type === "GO_M_LIST_TASKS") {
      const result = await nativeRequest({ type: "task.list" });
      sendResponse({ ok: true, tasks: result.tasks || [] });
      return;
    }
    if (message?.type === "GO_M_PAGE_EVENT") {
      const event = message.event;
      if (event?.taskId) forwardPageEvent(event);
      if (event?.taskId && pending.has(event.taskId)) {
        const current = pending.get(event.taskId);
        current.lastEvent = event;
        if (event.type === "response.completed") current.finish(event);
        if (event.type === "page.error") current.fail(new Error(event.error || "page automation failed"));
      }
      sendResponse({ ok: true });
      return;
    }
    sendResponse({ ok: false, error: "unsupported message" });
  })().catch(error => sendResponse({ ok: false, error: String(error) }));
  return true;
});

chrome.runtime.onStartup.addListener(() => { pending.clear(); resumePersistedTasks(); });
chrome.runtime.onInstalled.addListener(() => resumePersistedTasks());
