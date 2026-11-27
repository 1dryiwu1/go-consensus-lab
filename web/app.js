const get = id => document.getElementById(id);
const labels = {
  normal: "正常运行",
  minority: "仅一个节点可用",
  recovery: "节点停机后的恢复",
  badbackup: "备份节点发送冲突消息",
  badprimary: "主节点发送不同提案"
};
let exercises = [];
let protocol = "raft";
let drafts = {};
let saveTimer;
let saveQueue = Promise.resolve();
let saveVersion = 0;
let recording;
let sourceLines = [];
let selectedNode = 1;
let nodeSnapshot = [];
let currentFrame;
let frameIndex = -1;
const nodeControls = [];

function make(tag, label, className) {
  const el = document.createElement(tag);
  if (label !== undefined) el.textContent = label;
  if (className) el.className = className;
  return el;
}

async function api(path, method = "GET", body) {
  if (globalThis.browserLabAPI) return globalThis.browserLabAPI(path, method, body);
  const options = {method};
  if (body !== undefined) {
    options.headers = {"Content-Type": "application/json", "X-Consensus-Lab": "1"};
    options.body = JSON.stringify(body);
  }
  const response = await fetch("./api/" + path, options);
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || "请求失败");
  return result;
}

function showError(message = "") {
  get("error").hidden = !message;
  get("error").textContent = message;
}

function selected() {
  return exercises.find(exercise => exercise.id === get("exercise").value);
}

function appendCode(parent, source) {
  const tokens = /("(?:\\.|[^"\\])*"|`[^`]*`|\/\/.*|\b(?:package|import|func|type|struct|const|var|return|if|else|for|range|switch|case|break|continue|bool|int|string|true|false|nil)\b)/g;
  let from = 0;
  for (const match of source.matchAll(tokens)) {
    parent.append(document.createTextNode(source.slice(from, match.index)));
    const type = match[0].startsWith("//") ? "code-comment" : "code-keyword";
    parent.append(make("span", match[0], type));
    from = match.index + match[0].length;
  }
  parent.append(document.createTextNode(source.slice(from)));
}

function renderSource() {
  const editor = get("editor");
  const activeId = selected().id;
  const rows = sourceLines.map((line, index) => {
    const row = make("div", undefined, "code-row");
    if (line.trimStart().startsWith("//")) row.classList.add("comment-row");
    const number = make("span", index + 1, "code-no");
    number.setAttribute("aria-hidden", "true");
    const content = make("span", undefined, "code-content");
    const hole = /\/\* TODO:([a-z]+) \*\//.exec(line);
    if (!hole) {
      appendCode(content, line);
    } else {
      appendCode(content, line.slice(0, hole.index));
      if (hole[1] === activeId) {
        const input = make("input", undefined, "code-input");
        input.type = "text";
        input.id = "code";
        input.maxLength = 256;
        input.spellcheck = false;
        input.autocomplete = "off";
        input.placeholder = "TODO";
        input.value = drafts[activeId] || "";
        input.setAttribute("aria-label", "补全 Go 返回表达式");
        input.addEventListener("input", editDraft);
        row.classList.add("active");
        content.append(input);
      } else {
        content.append(make("span", drafts[hole[1]] || "/* TODO */", "code-comment"));
      }
      appendCode(content, line.slice(hole.index + hole[0].length));
    }
    row.append(number, content);
    return row;
  });
  editor.replaceChildren(...rows);
  centerHole();
}

function centerHole(focus = false) {
  const code = get("code");
  if (!code) return;
  const editor = get("editor");
  const row = code.closest(".code-row");
  let first = row;
  while (first.previousElementSibling?.classList.contains("comment-row")) {
    first = first.previousElementSibling;
  }
  const top = editor.getBoundingClientRect().top;
  const space = row.getBoundingClientRect().bottom - first.getBoundingClientRect().top;
  const leading = focus && space > editor.clientHeight ? row : first;
  editor.scrollTop += leading.getBoundingClientRect().top - top - 8;
  editor.scrollLeft = 0;
  if (focus) code.focus({preventScroll: true});
}

function showExercise() {
  const current = selected();
  get("task").textContent = current.title;
  get("prompt").textContent = current.prompt;
  renderSource();
  get("saved").textContent = "";
  showError();
}
function resetResults() {
  recording = undefined;
  currentFrame = undefined;
  frameIndex = -1;
  get("replay").hidden = true;
  get("export").disabled = true;
  get("checks").textContent = "运行后查看当前场景结果，或一次测试三个场景。";
  get("events").replaceChildren(make("li", "暂无事件", "muted"));
  get("result").textContent = "运行后显示节点角色及连接状态";
  get("time").textContent = "— ms";
  get("status").textContent = "等待运行";
  const placeholders = nodeControls.map((_, index) => ({
    id: index + 1,
    online: true, role: "—", term: "—", timeout: 0, remaining: 0, votes: "—",
    promised: "—", acceptedRound: "—", value: "—"
  }));
  showNodes(placeholders);
}

function showProtocol(next) {
  protocol = next;
  for (const button of document.querySelectorAll("[data-protocol]")) {
    button.setAttribute("aria-pressed", String(button.dataset.protocol === protocol));
  }
  get("exercise").replaceChildren(...exercises.filter(ex => ex.protocol === next).map(ex => {
    const option = make("option", ex.title);
    option.value = ex.id;
    return option;
  }));
  const hasSeed = next === "raft";
  get("seed-field").hidden = !hasSeed;
  get("seed-field").parentElement.classList.toggle("has-seed", hasSeed);
  get("seed").disabled = !hasSeed;
  const scenarios = next === "pbft" ? ["normal", "badbackup", "badprimary"] : ["normal", "minority", "recovery"];
  get("scenario").replaceChildren(...scenarios.map(id => {
    const option = make("option", labels[id]);
    option.value = id;
    return option;
  }));
  createNodes(next === "pbft" ? 4 : 3);
  showExercise();
  resetResults();
}

function createNodes(count) {
  nodeSnapshot = [];
  nodeControls.length = 0;
  get("node-list").replaceChildren();
  get("graph").replaceChildren(get("edges"));
  get("graph").classList.toggle("pbft", count === 4);
  selectedNode = Math.min(selectedNode, count);
  for (let id = 1; id <= count; id++) {
    const reference = "节点 " + id;
    const list = make("button", undefined, "node-" + id);
    const listRole = make("small");
    list.append(make("span", undefined, "list-dot"), make("span", reference), listRole);

    const graph = make("button", undefined, "graph-node node-" + id);
    const dot = make("span", undefined, "dot");
    const graphRole = make("small");
    graph.append(dot, make("span", reference, "name"), graphRole);
    for (const button of [list, graph]) {
      button.type = "button";
      button.addEventListener("click", () => {
        selectedNode = id;
        showNodes(nodeSnapshot);
      });
    }
    get("graph").append(graph);
    get("node-list").append(list);
    nodeControls.push({list, listRole, graph, graphRole, dot});
  }
}

function drawConnections() {
  if (nodeSnapshot.length !== nodeControls.length) return;
  const canvas = get("edges");
  const bounds = canvas.getBoundingClientRect();
  const scale = window.devicePixelRatio || 1;
  const width = Math.max(1, Math.round(bounds.width * scale));
  const height = Math.max(1, Math.round(bounds.height * scale));
  if (canvas.width !== width || canvas.height !== height) {
    canvas.width = width;
    canvas.height = height;
  }
  const ctx = canvas.getContext("2d");
  ctx.setTransform(scale, 0, 0, scale, 0, 0);
  ctx.clearRect(0, 0, bounds.width, bounds.height);
  const centers = nodeControls.map(({dot}) => {
    const circle = dot.getBoundingClientRect();
    return [circle.left - bounds.left + circle.width / 2, circle.top - bounds.top + circle.height / 2];
  });
  for (let i = 0; i < centers.length; i++) {
    for (let j = i + 1; j < centers.length; j++) {
      const reachable = nodeSnapshot[i].online && nodeSnapshot[j].online;
      const from = "节点 " + nodeSnapshot[i].id;
      const to = "节点 " + nodeSnapshot[j].id;
      const active = currentFrame?.messages?.some(message =>
        (message.from === from && message.to === to) || (message.from === to && message.to === from));
      ctx.strokeStyle = active ? "#7ce3f5" : reachable ? "#8da7bb" : "#707780";
      ctx.setLineDash(reachable ? [] : [5,6]);
      ctx.lineWidth = active ? 3 : reachable ? 1.7 : 1;
      ctx.beginPath();
      ctx.moveTo(...centers[i]);
      ctx.lineTo(...centers[j]);
      ctx.stroke();
    }
  }
}

function nodeFields(node) {
  const role = !node.online ? "已停机" : node.role;
  const waiting = role === "—";
  if (protocol === "pbft") {
    return [["角色", node.byzantine ? role + "（拜占庭）" : role],
            ["阶段", node.phase || "—"], ["提案", node.value || "—"],
            ["匹配 Prepare", node.prepares ?? "—"], ["匹配 Commit", node.commits ?? "—"],
            ["Prepared", waiting ? "—" : node.prepared ? "是" : "否"]];
  }
  if (protocol === "paxos") {
    return [["角色", role], ["承诺编号", node.promised],
            ["已接受编号", node.acceptedRound], ["已接受值", node.value || "—"]];
  }
  const counting = node.online && node.role !== "Leader" && node.timeout > 0;
  return [["角色", role], ["任期 Term", node.term], ["选举超时", waiting ? "—" : node.timeout + " ms"],
          ["剩余时间", counting ? Math.max(0, node.remaining) + " ms" : "—"], ["获得票数", node.votes],
          ["日志", node.log?.map(entry => entry.term + ":" + entry.value).join(" / ") || "—"],
          ["提交索引", waiting ? "—" : node.commit], ["本任期投给", waiting ? "—" : node.votedFor ? "节点 " + node.votedFor : "尚未投票"]];
}

function showNodes(nodes) {
  nodeSnapshot = nodes;
  if (!nodes.length) return;
  const header = make("thead");
  const labels = make("tr");
  for (const label of ["节点", ...nodeFields(nodes[0]).map(([name]) => name)]) {
    const cell = make("th", label);
    cell.scope = "col";
    labels.append(cell);
  }
  header.append(labels);
  const body = make("tbody");
  for (const node of nodes) {
    const current = node.id === selectedNode;
    const controls = nodeControls[node.id - 1];
    const displayRole = node.online ? node.role : "已停机";
    for (const button of [controls.list, controls.graph]) {
      button.setAttribute("aria-pressed", String(current));
      button.dataset.role = node.online ? node.role : "offline";
      button.dataset.byzantine = String(Boolean(node.byzantine));
    }
    controls.listRole.textContent = node.byzantine ? "拜占庭" : displayRole;
    controls.graphRole.textContent = protocol === "raft" && node.online && node.term !== "—"
      ? displayRole + " · Term " + node.term : (node.byzantine ? "拜占庭 · " : "") + displayRole;
    const row = make("tr");
    row.dataset.selected = String(current);
    row.append(make("td", "节点 " + node.id));
    const fields = nodeFields(node);
    for (const [, value] of fields) row.append(make("td", value));
    body.append(row);
    if (current) {
      const details = make("dl", undefined, "inspect-data");
      for (const [name, value] of [["节点", "节点 " + node.id], ...fields]) {
        details.append(make("dt", name), make("dd", value));
      }
      showInspector(node, details);
    }
  }
  get("nodes").replaceChildren(header, body);
  showSummary();
  showMessages();
  drawConnections();
}
function showInspector(node, fields) {
  const inspect = get("node-inspector");
  const reachable = nodeSnapshot.filter(peer => peer.id !== node.id && peer.online).length;
  fields.append(make("dt", "可达同伴"), make("dd", currentFrame ? (node.online ? reachable : 0) : "—"));
  if (protocol === "raft") {
    fields.append(make("dt", "最近 Leader 消息"), make("dd", node.heartbeatAt == null ? "—" : node.heartbeatAt + " ms"));
  }
  inspect.replaceChildren(fields);
  if (!currentFrame || !node.online) return;
  if (protocol === "raft" && node.role !== "Leader" && node.timeout > 0) {
    addMeter(inspect, "选举倒计时", Math.max(0, node.remaining), node.timeout, " ms");
  }
  if (protocol === "pbft") {
    addMeter(inspect, "Prepare 协议门槛", node.prepares, 2);
    addMeter(inspect, "Commit 协议门槛", node.commits, 3);
  }
}

function addMeter(inspect, label, value, max, units = "") {
  const item = make("div", undefined, "detail-meter");
  const title = make("div");
  title.append(make("span", label), make("strong", value + " / " + max + units));
  const progress = make("progress");
  progress.max = max;
  progress.value = Math.min(value, max);
  progress.setAttribute("aria-label", label);
  item.append(title, progress);
  inspect.append(item);
}

function showSummary() {
  const nodes = nodeSnapshot;
  const online = nodes.filter(node => node.online).length;
  const stats = [["在线节点", currentFrame ? online + " / " + nodes.length : "—"]];
  if (protocol === "raft") {
    const leaders = nodes.filter(node => node.online && node.role === "Leader");
    stats.push(["当前 Leader", leaders.map(node => "节点 " + node.id).join("、") || "—"],
      ["最高任期", currentFrame ? Math.max(...nodes.map(node => node.term)) : "—"],
      ["最高提交索引", currentFrame ? Math.max(...nodes.map(node => node.commit)) : "—"]);
  } else if (protocol === "paxos") {
    stats.push(["当前轮次", currentFrame?.round ?? "—"], ["当前阶段", currentFrame?.phase ?? "—"],
      ["当前提议值", currentFrame?.proposal ?? "—"]);
  } else {
    stats.push(["当前阶段", currentFrame?.phase ?? "—"],
      ["已标记拜占庭节点", currentFrame ? nodes.filter(node => node.byzantine).length : "—"],
      ["已提交副本", currentFrame ? nodes.filter(node => node.phase === "已提交").length : "—"]);
  }
  get("cluster-summary").replaceChildren(...stats.map(([name, value]) => {
    const stat = make("div");
    stat.append(make("dt", name), make("dd", value));
    return stat;
  }));
}

function showMessages() {
  const selectedName = "节点 " + selectedNode;
  const filtering = get("message-filter").checked;
  get("message-filter-node").textContent = filtering ? selectedName : "";
  const frames = recording && !recording.test ? recording.frames.slice(0, frameIndex + 1) : [];
  const messages = frames.flatMap(frame => (frame.messages || []).map(message => ({...message, time: frame.time})));
  const matching = filtering ? messages.filter(message => message.from === selectedName || message.to === selectedName) : messages;
  const count = matching.length;
  get("message-count").textContent = count > 80 ? "最近 80 / " + count + " 条" : count + " 条";
  const rows = matching.slice(-80).reverse().map(message => {
    const row = make("tr");
    row.dataset.outcome = message.outcome || "";
    for (const value of [message.time + " ms", message.from + " → " + message.to,
      message.kind, message.detail, message.outcome || "—"]) row.append(make("td", value));
    return row;
  });
  if (!rows.length) {
    const row = make("tr");
    const cell = make("td", frames.length ? "截至当前帧暂无匹配消息" : "单场景运行后显示消息", "muted");
    cell.colSpan = 5;
    row.append(cell);
    rows.push(row);
  }
  get("message-rows").replaceChildren(...rows);
}

function eventLine(time, event) {
  const line = make("li");
  line.append(make("time", time + " ms"), document.createTextNode(event));
  return line;
}

function showFrame(frame) {
  currentFrame = frame;
  showNodes(frame.nodes);
  get("time").textContent = frame.time + " ms";
  get("result").textContent = frame.result;
}

function seek(index) {
  frameIndex = index;
  const frames = recording.frames;
  const frame = frames[index];
  showFrame(frame);
  const list = get("events");
  const events = frames.slice(0, index + 1).flatMap(item =>
    (item.events || []).map(event => eventLine(item.time, event)));
  list.replaceChildren(...(events.length ? events : [make("li", "暂无事件", "muted")]));
  list.scrollTop = list.scrollHeight;
  get("frame-position").value = index;
  get("frame-position-label").textContent = frame.time + " ms · " + (index + 1) + " / " + frames.length;
  get("replay-prev").disabled = index === 0;
  get("replay-next").disabled = index === frames.length - 1;
  get("replay-end").disabled = index === frames.length - 1;
}

function nextEvent(direction) {
  const frames = recording.frames;
  for (let i = frameIndex + direction; i >= 0 && i < frames.length; i += direction) {
    if (frames[i].events?.length) { seek(i); return; }
  }
  seek(direction < 0 ? 0 : frames.length - 1);
}
function showChecks(frame) {
  if (!frame.checks) return;
  const line = make("div", undefined, "check-row");
  line.append(make("strong", labels[frame.scenario || recording.scenario]));
  for (const check of frame.checks) {
    line.append(make("span", (check.pass ? "通过 · " : "未通过 · ") + check.label, check.pass ? "pass" : "fail"));
  }
  get("checks").append(line);
}

function setBusy(busy) {
  for (const control of document.querySelectorAll("[data-protocol], #exercise, #code, #scenario, #run, #tests")) {
    control.disabled = busy;
  }
  get("seed").disabled = busy || protocol !== "raft";
}

function saveDrafts() {
  const version = ++saveVersion;
  const snapshot = {...drafts};
  saveQueue = saveQueue.catch(() => {}).then(() => api("drafts", "PUT", snapshot));
  saveQueue.then(() => {
    if (version === saveVersion) get("saved").textContent = "草稿已保存";
  }, () => {
    if (version === saveVersion) get("saved").textContent = "草稿保存失败";
  });
}

async function run(test) {
  if (!selected()) return;
  const code = get("code").value.trim();
  if (!code) { showError("请先补全 return 表达式"); get("source").scrollIntoView(); centerHole(true); return; }
  if (!get("seed").disabled && !get("seed").checkValidity()) { get("seed").reportValidity(); return; }
  resetResults();
  showError();
  setBusy(true);
  recording = {exercise: selected().id, protocol, code, seed: protocol === "raft" ? Number(get("seed").value) : 0, scenario: get("scenario").value, test, frames: []};
  get("checks").textContent = test ? "正在运行三个场景…" : "场景完成后显示测试结果。";
  get("status").textContent = "正在编译 Go";
  if (saveTimer) {
    clearTimeout(saveTimer);
    saveTimer = undefined;
    saveDrafts();
  }
  try {
    const {id} = await api("run", "POST", {
      exercise: recording.exercise, code, seed: recording.seed, scenario: recording.scenario, test
    });
    while (true) {
      const state = await api("run?id=" + id + "&from=" + recording.frames.length);
      if (state.status === "error") throw new Error(state.error);
      get("status").textContent = state.status === "compiling" ? (globalThis.browserLabAPI ? "正在准备工具链并编译 Go" : "正在编译 Go") : "正在运行";
      const previousCount = recording.frames.length;
      for (const frame of state.frames || []) {
        if (frame.checks && !recording.frames.some(item => item.checks)) get("checks").replaceChildren();
        recording.frames.push(frame);
        showChecks(frame);
      }
      if (!test && recording.frames.length !== previousCount) seek(recording.frames.length - 1);
      if (state.status === "done") break;
      await new Promise(resolve => setTimeout(resolve, 150));
    }
    get("status").textContent = test ? "测试结束" : "运行结束";
    get("export").disabled = recording.frames.length === 0;
    if (!test && recording.frames.length > 1) {
      get("frame-position").max = recording.frames.length - 1;
      get("replay").hidden = false;
      seek(recording.frames.length - 1);
    }
  } catch (error) {
    get("status").textContent = "运行失败";
    get("checks").textContent = "修正代码后重新运行。";
    showError(error.message);
    get("error").scrollIntoView({block:"nearest"});
  } finally {
    setBusy(false);
  }
}

async function init() {
  setBusy(true);
  try {
    let template;
    [exercises, drafts, template] = await Promise.all([api("exercises"), api("drafts"), api("source")]);
    sourceLines = template.source.split(/\r?\n/);
    get("source-file").textContent = template.file;
    new ResizeObserver(drawConnections).observe(get("graph"));
    drafts ||= {};
    showProtocol(protocol);
    setBusy(false);
  } catch {
    showError("无法加载实验，请刷新页面重试。");
  }
}

for (const button of document.querySelectorAll("[data-protocol]")) {
  button.addEventListener("click", () => showProtocol(button.dataset.protocol));
}
get("exercise").addEventListener("change", () => { showExercise(); resetResults(); });
function editDraft() {
  drafts[selected().id] = get("code").value;
  get("saved").textContent = "正在保存";
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => { saveTimer = undefined; saveDrafts(); }, 350);
}
get("message-filter").addEventListener("change", showMessages);
get("frame-position").addEventListener("input", event => seek(Number(event.target.value)));
get("replay-prev").addEventListener("click", () => nextEvent(-1));
get("replay-next").addEventListener("click", () => nextEvent(1));
get("replay-end").addEventListener("click", () => seek(recording.frames.length - 1));
get("jump").addEventListener("click", () => centerHole(true));
get("run").addEventListener("click", () => run(false));
get("tests").addEventListener("click", () => run(true));
get("export").addEventListener("click", () => {
  const url = URL.createObjectURL(new Blob([JSON.stringify(recording, null, 2)], {type:"application/json"}));
  const link = make("a");
  link.href = url;
  link.download = recording.exercise + "-results.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
});
init();








