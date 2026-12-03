const form = document.querySelector("#task-form");
const promptInput = document.querySelector("#prompt");
const submitButton = document.querySelector("#submit");
const statusNode = document.querySelector("#status");
const tasksNode = document.querySelector("#tasks");

function showStatus(message) { statusNode.textContent = message; }

async function send(message) {
  const result = await chrome.runtime.sendMessage(message);
  if (!result?.ok) throw new Error(result?.error || "extension request failed");
  return result;
}

async function refreshTasks() {
  try {
    const result = await send({ type: "GO_M_LIST_TASKS" });
    tasksNode.replaceChildren();
    for (const task of [...result.tasks].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)).slice(0, 20)) {
      const item = document.createElement("li");
      const title = document.createElement("div");
      title.className = "task-title";
      title.textContent = task.prompt.slice(0, 100);
      const meta = document.createElement("div");
      meta.className = "task-meta";
      meta.textContent = task.state + (task.conversationId ? " · chat " + task.conversationId : "");
      item.append(title, meta);
      if (task.lastError) {
        const error = document.createElement("div");
        error.className = "task-meta";
        error.textContent = task.lastError;
        item.append(error);
      }
      tasksNode.append(item);
    }
  } catch (error) {
    showStatus("Native host unavailable: " + error.message);
  }
}

form.addEventListener("submit", async event => {
  event.preventDefault();
  const prompt = promptInput.value.trim();
  if (!prompt) return;
  submitButton.disabled = true;
  showStatus("Creating task...");
  try {
    await send({ type: "GO_M_EXECUTE_TASK", task: { id: crypto.randomUUID(), prompt } });
    promptInput.value = "";
    showStatus("Task queued. The ChatGPT tab will be reused when available.");
    await refreshTasks();
  } catch (error) {
    showStatus(error.message);
  } finally {
    submitButton.disabled = false;
  }
});

document.querySelector("#refresh").addEventListener("click", refreshTasks);
refreshTasks();
