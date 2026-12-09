const $ = (id) => document.getElementById(id);
let items = [];
let active = false;
let starting = false;
let activeJob = 0;
let page = 0;
const pageSize = 3;
const settings = () => ({
  width: +$("width").value,
  fps: +$("fps").value,
  speed: +$("speed").value,
  zoom: +$("zoom").value,
  hold: +$("hold").value,
  sound: $("sound").checked,
  fieldArtwork: $("field-artwork").checked,
});
function showError(error) {
  $("error").textContent = error.message || String(error);
  $("error").title = $("error").textContent;
  $("error").hidden = false;
}
function controls() {
  const locked = active || starting;
  $("settings").disabled = locked;
  $("choose").disabled = locked;
  $("choose-center").disabled = locked;
  const waiting = items.filter((item) => item.state === "waiting").length;
  $("export").disabled = locked || !waiting;
  $("export").textContent = active
    ? "正在导出"
    : waiting > 1
    ? `导出 ${waiting} 个录像`
    : "导出 MP4";
  $("cancel").hidden = !active;
  $("cancel").textContent = items.length > 1 ? "停止队列" : "取消导出";
  $("clear-finished").disabled = locked;
  for (const button of $("queue-items").querySelectorAll(
    "button[data-action]",
  )) {
    button.disabled = locked;
  }
}
function resetPreview(name = "拖入录像") {
  $("empty-title").textContent = name;
  $("empty-title").title = name;
  $("choose-center").textContent = "添加录像";
  $("error").hidden = true;
  $("result").hidden = true;
  $("reveal").hidden = true;
  $("video").pause();
  $("video").removeAttribute("src");
  $("video").load();
  $("video").hidden = true;
  $("preview").hidden = true;
  $("empty").hidden = false;
  $("status").hidden = true;
  $("stats").hidden = true;
  $("progress").hidden = true;
  $("phase").textContent = "";
  $("progress").value = 0;
  $("percent").textContent = "";
  $("frames").textContent = "";
  $("elapsed").textContent = "";
}
function renderQueue() {
  $("queue").hidden = !items.length;
  const done = items.filter((item) => item.state === "done").length;
  const failed = items.filter((item) => item.state === "failed").length;
  const current = items.findIndex((item) => item.state === "running");
  $("queue-summary").textContent =
    active && current >= 0
      ? `正在导出 ${current + 1} / ${items.length}`
      : `${items.length} 个录像 · ${done} 个完成${
          failed ? ` · ${failed} 个失败` : ""
        }`;
  $("clear-finished").hidden = !done;
  const pages = Math.max(1, Math.ceil(items.length / pageSize));
  page = Math.min(page, pages - 1);
  $("queue-pages").hidden = pages < 2;
  $("queue-page").textContent = `${page + 1} / ${pages}`;
  $("queue-prev").disabled = page === 0;
  $("queue-next").disabled = page === pages - 1;
  const rows = items
    .slice(page * pageSize, (page + 1) * pageSize)
    .map((item) => {
      const row = document.createElement("li");
      row.dataset.state = item.state;
      const name = document.createElement("span");
      name.className = "queue-name";
      name.textContent = item.file.name;
      name.title = item.file.path;
      const state = document.createElement("span");
      state.className = "queue-state";
      state.textContent = {
        waiting: "待导出",
        running: "导出中",
        done: "已完成",
        failed: "失败",
      }[item.state];
      row.append(name, state);
      const button = (label, title, action, click) => {
        const element = document.createElement("button");
        element.className = "secondary";
        element.textContent = label;
        element.title = title;
        element.setAttribute("aria-label", `${title}：${item.file.name}`);
        if (action) element.dataset.action = action;
        element.onclick = click;
        row.append(element);
      };
      if (item.state === "failed") {
        state.title = item.error;
        button("重试", item.error, "retry", () =>
          changeQueue(item.id, "retry"),
        );
      }
      if (item.state === "done") {
        button("查看", "在文件夹中查看", "reveal", () =>
          window.studio.revealExport(item.id).catch(showError),
        );
        button("↻", "重新加入队列", "retry", () =>
          changeQueue(item.id, "retry"),
        );
      }
      button("×", "移除录像", "remove", () => changeQueue(item.id, "remove"));
      return row;
    });
  $("queue-items").replaceChildren(...rows);
  controls();
}
function setQueue(state) {
  const added = state.items.some(
    (item) => !items.some((previous) => previous.id === item.id),
  );
  items = state.items;
  active = state.running;
  const current = items.findIndex((item) => item.state === "running");
  if (current >= 0) page = Math.floor(current / pageSize);
  if (!active && (added || !items.length)) {
    activeJob = 0;
    resetPreview(items.find((item) => item.state === "waiting")?.file.name);
  }
  renderQueue();
}
async function changeQueue(id, action) {
  try {
    const state = await window.studio.updateQueue(id, action);
    setQueue(state);
    if (!active && !$("empty").hidden) {
      $("empty-title").textContent =
        items.find((item) => item.state === "waiting")?.file.name || "拖入录像";
      $("empty-title").title = $("empty-title").textContent;
    }
  } catch (error) {
    showError(error);
  }
}
async function choose() {
  try {
    setQueue(await window.studio.selectReplays());
  } catch (error) {
    showError(error);
  }
}
window.studio.onQueueChanged(setQueue);
// 原生拖放接口读取文件路径，页面事件只负责拖入时的视觉提示。
let dragDepth = 0;
const clearDrop = () => {
  dragDepth = 0;
  document.body.classList.remove("dragging-file");
};
window.addEventListener("dragenter", (event) => {
  if (!Array.from(event.dataTransfer?.types || []).includes("Files")) return;
  dragDepth++;
  if (!active && !starting) document.body.classList.add("dragging-file");
});
window.addEventListener("dragleave", () => {
  if (--dragDepth <= 0) clearDrop();
});
window.addEventListener("drop", clearDrop);
window.addEventListener("dragend", clearDrop);
window.addEventListener("blur", clearDrop);
$("choose").onclick = $("choose-center").onclick = choose;
$("queue-prev").onclick = () => {
  page--;
  renderQueue();
};
$("queue-next").onclick = () => {
  page++;
  renderQueue();
};
$("clear-finished").onclick = () => changeQueue(0, "clear");
$("export").onclick = async () => {
  if (!$("hold").checkValidity()) {
    $("hold").reportValidity();
    return;
  }
  $("error").hidden = true;
  starting = true;
  controls();
  try {
    await window.studio.startExport(settings());
  } catch (error) {
    showError(error);
  } finally {
    starting = false;
    controls();
  }
};
$("cancel").onclick = async () => {
  $("cancel").disabled = true;
  $("phase").textContent = "正在停止并清理临时文件";
  try {
    await window.studio.cancelExport();
  } catch (error) {
    showError(error);
    $("cancel").disabled = false;
  }
};
$("reveal").onclick = () => window.studio.revealExport(0).catch(showError);
window.studio.onProgress((update) => {
  if (update.jobId && update.phase === "准备导出") {
    activeJob = update.jobId;
    resetPreview(update.fileName);
  } else if (update.jobId && update.jobId !== activeJob) {
    return;
  }
  if (update.phase) {
    $("status").hidden = false;
    $("phase").textContent = update.phase;
  }
  if (update.percent != null) {
    $("progress").hidden = false;
    $("progress").value = update.percent;
    $("percent").textContent = update.percent + "%";
  }
  if (update.preview) {
    $("preview").src = update.preview;
    $("preview").hidden = false;
    $("empty").hidden = true;
  }
  if (update.seconds != null) {
    $("stats").hidden = false;
    $("frames").textContent = `已生成 ${update.seconds.toFixed(1)} 秒${
      update.frames ? ` · ${update.frames} 帧` : ""
    }`;
  }
  if (update.elapsed != null) {
    $("stats").hidden = false;
    $("elapsed").textContent = `已用时 ${Math.floor(
      update.elapsed / 60,
    )} 分 ${Math.floor(update.elapsed % 60)} 秒`;
  }
  if (update.running != null) {
    active = update.running;
    controls();
    $("cancel").disabled = false;
  }
  if (update.error) showError(update.error);
  if (update.result) {
    $("preview").hidden = true;
    $("video").src = update.videoUrl;
    $("video").hidden = false;
    $("empty").hidden = true;
    $("result-summary").textContent = `${update.result.duration.toFixed(
      1,
    )} 秒 · ${update.result.settings.width} × ${
      update.result.settings.height
    } · ${update.result.settings.fps} FPS`;
    $("result-path").textContent = update.result.output;
    $("result-path").title = update.result.output;
    $("result").hidden = false;
    $("reveal").hidden = false;
  }
});
