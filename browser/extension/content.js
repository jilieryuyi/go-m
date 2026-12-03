const emit = (type, details = {}) => chrome.runtime.sendMessage({
  type: "GO_M_PAGE_EVENT",
  event: { type, url: location.href, at: Date.now(), ...details }
}).catch(() => {});

function conversationIdFromURL() {
  const match = location.pathname.match(/\/c\/([^/]+)/);
  return match?.[1] || "";
}

function findComposer() {
  return document.querySelector("#prompt-textarea")
    || document.querySelector('[contenteditable="true"][data-placeholder]')
    || document.querySelector('[contenteditable="true"]');
}

function findSendButton() {
  return document.querySelector('button[data-testid="send-button"]')
    || document.querySelector('button[aria-label*="Send"]');
}

function setComposerValue(element, value) {
  element.focus();
  if (element instanceof HTMLTextAreaElement) {
    const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value").set;
    setter.call(element, value);
  } else {
    element.textContent = value;
  }
  element.dispatchEvent(new InputEvent("input", { bubbles: true, inputType: "insertText", data: value }));
}

async function waitFor(predicate, timeout = 15000) {
  const started = Date.now();
  while (Date.now() - started < timeout) {
    const result = predicate();
    if (result) return result;
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error("timed out waiting for ChatGPT UI");
}

function assistantTextAfterTaskPrompt(prompt) {
  const messages = [...document.querySelectorAll('[data-message-author-role]')];
  const prefix = prompt.trim().replace(/\s+/g, " ").slice(0, 100);
  const user = [...messages].reverse().find(node =>
    node.getAttribute("data-message-author-role") === "user"
    && (node.innerText || "").replace(/\s+/g, " ").includes(prefix)
  );
  if (!user) return "";
  const index = messages.indexOf(user);
  return messages.slice(index + 1)
    .filter(node => node.getAttribute("data-message-author-role") === "assistant")
    .map(node => node.innerText || "").join("\n").trim();
}

function observeAssistant(taskId, prompt) {
  let lastText = assistantTextAfterTaskPrompt(prompt);
  let stableCount = 0;
  let hadResponse = Boolean(lastText);
  let responseStarted = false;
  const observer = new MutationObserver(() => {
    const text = assistantTextAfterTaskPrompt(prompt);
    if (!text || text === lastText) return;
    hadResponse = true;
    stableCount = 0;
    lastText = text;
    emit("response.chunk", {
      taskId,
      conversationId: conversationIdFromURL(),
      text: text.slice(-100000)
    });
  });
  observer.observe(document.documentElement, { childList: true, subtree: true, characterData: true });

  const timer = setInterval(() => {
    const stop = document.querySelector('button[data-testid="stop-button"]');
    if (hadResponse && lastText && !stop) {
      stableCount++;
      if (stableCount >= 4) {
        clearInterval(timer);
        observer.disconnect();
        emit("response.completed", {
          taskId,
          conversationId: conversationIdFromURL(),
          text: lastText.slice(-100000)
        });
      }
    } else if (stop) {
      hadResponse = true;
      stableCount = 0;
      if (!responseStarted) {
        responseStarted = true;
        emit("response.started", { taskId, conversationId: conversationIdFromURL() });
      }
    }
  }, 500);
  return () => { clearInterval(timer); observer.disconnect(); };
}

async function runTask(task) {
  emit("page.ready", { taskId: task.id, conversationId: conversationIdFromURL() });
  const currentConversation = conversationIdFromURL();
  if (task.conversationId && currentConversation !== task.conversationId) {
    throw new Error("active conversation does not match persisted task conversation");
  }
  if (!task.conversationId && currentConversation) {
    const newChat = document.querySelector('a[href="/"]') || document.querySelector('button[aria-label*="New chat"]');
    if (!newChat) throw new Error("cannot locate the New chat control");
    newChat.click();
    await waitFor(() => !conversationIdFromURL() && findComposer());
  }
  const composer = await waitFor(() => findComposer());
  emit("chat.ready", { taskId: task.id, conversationId: conversationIdFromURL() });
  const promptPrefix = task.prompt.trim().replace(/\s+/g, " ").slice(0, 100);
  const alreadySent = [...document.querySelectorAll('[data-message-author-role="user"]')]
    .some(node => (node.innerText || "").replace(/\s+/g, " ").includes(promptPrefix));
  if (alreadySent) {
    emit("message.already_present", { taskId: task.id, conversationId: conversationIdFromURL() });
    observeAssistant(task.id, task.prompt);
    return;
  }
  setComposerValue(composer, task.prompt);
  const send = await waitFor(() => findSendButton());
  send.click();
  await waitFor(() => {
    const messages = [...document.querySelectorAll('[data-message-author-role="user"]')];
    return messages.some(node => (node.innerText || "").includes(task.prompt.slice(0, 80)));
  }, 10000);
  emit("message.sent", { taskId: task.id, conversationId: conversationIdFromURL() });
  observeAssistant(task.id, task.prompt);
}

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (message?.type !== "GO_M_RUN_CHAT_TASK") return;
  runTask(message.task).then(() => sendResponse({ ok: true }))
    .catch(error => { emit("page.error", { taskId: message.task?.id, error: String(error) }); sendResponse({ ok: false, error: String(error) }); });
  return true;
});

emit("page.ready", { conversationId: conversationIdFromURL() });
