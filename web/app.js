'use strict';
/* CronFlow Studio: canvas kéo thả, nối dây, cấu hình node và theo dõi chạy trực tiếp qua WebSocket. */
const NODE_W = 208, NODE_H = 72;
const $ = (s, r = document) => r.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const clone = o => JSON.parse(JSON.stringify(o));

const ICONS = {
  trigger: '<path d="M13 2 4 14h6l-1 8 9-12h-6z"/>',
  http: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18"/>',
  condition: '<circle cx="6" cy="5" r="2"/><circle cx="6" cy="19" r="2"/><circle cx="18" cy="9" r="2"/><path d="M6 7v10M18 11c0 4-6 3-12 6"/>',
  transform: '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>',
  alert: '<path d="M6 17v-6a6 6 0 0 1 12 0v6l2 2H4z"/><path d="M10 21a2 2 0 0 0 4 0"/>',
};
const TYPES = {
  trigger: { label: 'Trigger', def: { mode: 'manual', cron: '*/30 * * * * *' } },
  http: { label: 'HTTP Request', def: { method: 'GET', url: 'https://', headers: '', body: '', timeoutSec: 15, retries: 3, continueOnError: false } },
  condition: { label: 'Điều kiện', def: { left: '', operator: '==', right: '' } },
  transform: { label: 'Transform', def: { mapping: '{\n  "ketQua": "{{http_1.output.body}}"\n}' } },
  alert: { label: 'Cảnh báo', def: { level: 'warning', message: '', channel: 'log', webhookUrl: '', telegramToken: '', chatId: '' } },
};
const icon = (t, cls = 'n-ico') => `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[t]}</svg>`;
const tcStyle = t => `--tc:var(--c-${t})`;
const OPS = [['==', 'bằng (==)'], ['!=', 'khác (!=)'], ['>', 'lớn hơn (>)'], ['<', 'nhỏ hơn (<)'], ['>=', 'lớn hơn hoặc bằng (>=)'], ['<=', 'nhỏ hơn hoặc bằng (<=)'], ['contains', 'chứa (contains)'], ['not_contains', 'không chứa']];

const FIELDS = {
  trigger: [
    { k: 'mode', t: 'select', l: 'Kiểu kích hoạt', o: [['manual', 'Chạy tay (Manual)'], ['cron', 'Theo lịch Cron'], ['webhook', 'Webhook']], rerender: true },
    { k: 'sample', t: 'area', l: 'Dữ liệu mẫu khi bấm Run Now (JSON)', show: c => c.mode === 'webhook', ph: '{"orderId": "DH-1", "total": 1000000}', h: 'Dùng làm nội dung webhook khi chạy thử; webhook thật dùng dữ liệu gửi tới.' },
    { k: 'cron', t: 'text', l: 'Biểu thức Cron', show: c => c.mode === 'cron', h: 'Dạng 6 trường: giây phút giờ ngày tháng thứ. Ví dụ */30 * * * * * là mỗi 30 giây, 0 0 9 * * 1-5 là 9 giờ sáng các ngày trong tuần. Cũng nhận 5 trường và @every 5m.' },
  ],
  http: [
    { k: 'method', t: 'select', l: 'Phương thức', o: ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].map(m => [m, m]), rerender: true },
    { k: 'url', t: 'text', l: 'URL', h: 'Hỗ trợ biến, ví dụ {{base_url}}/healthz' },
    { k: 'headers', t: 'area', l: 'Headers (JSON)', ph: '{"Authorization": "Bearer ..."}' },
    { k: 'body', t: 'area', l: 'Body', show: c => !['GET', 'HEAD'].includes(c.method), h: 'JSON hoặc văn bản, dùng được {{biến}}.' },
    { row: [{ k: 'timeoutSec', t: 'number', l: 'Timeout (giây)' }, { k: 'retries', t: 'number', l: 'Thử lại (tối đa 6)' }] },
    { k: 'continueOnError', t: 'check', l: 'Không dừng khi lỗi kết nối hoặc 5xx. Đầu ra có status và error để node Điều kiện xử lý tiếp.' },
  ],
  condition: [
    { k: 'left', t: 'text', l: 'Vế trái', h: 'Ví dụ {{http_1.output.status}}' },
    { k: 'operator', t: 'select', l: 'Toán tử', o: OPS },
    { k: 'right', t: 'text', l: 'Vế phải' },
  ],
  transform: [
    { k: 'mapping', t: 'area', tall: true, l: 'Ánh xạ dữ liệu (JSON)', h: 'Mỗi giá trị có thể là {{node.output.đường.dẫn}}. Một biến đứng một mình giữ nguyên kiểu số hoặc object.' },
  ],
  alert: [
    { k: 'level', t: 'select', l: 'Mức độ', o: [['info', 'Thông tin'], ['warning', 'Cảnh báo'], ['critical', 'Nghiêm trọng']] },
    { k: 'message', t: 'area', l: 'Nội dung', ph: 'API sập: {{http_1.output.status}}' },
    { k: 'channel', t: 'select', l: 'Gửi tới', o: [['log', 'Chỉ ghi vào CronFlow'], ['discord', 'Discord webhook'], ['telegram', 'Telegram bot'], ['webhook', 'Webhook JSON tùy chọn']], rerender: true },
    { k: 'webhookUrl', t: 'text', l: 'Webhook URL', show: c => c.channel === 'discord' || c.channel === 'webhook' },
    { k: 'telegramToken', t: 'text', l: 'Bot token', show: c => c.channel === 'telegram' },
    { k: 'chatId', t: 'text', l: 'Chat ID', show: c => c.channel === 'telegram' },
  ],
};

const S = { workflows: [], cur: null, dirty: false, sel: null, states: {}, execId: null, running: false, pinned: false,
  view: { x: 60, y: 90, k: 1 }, tab: 'cfg', drawerTab: 'runs', execs: [], alerts: [], lastInput: null, wsOpen: false };
const nodeEls = {};

/* ---------- tiện ích ---------- */
async function api(method, url, body) {
  const r = await fetch(url, { method, headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined });
  const txt = await r.text();
  let data = null;
  try { data = txt ? JSON.parse(txt) : null; } catch { /* không phải JSON */ }
  if (!r.ok) throw new Error((data && data.error) || ('Lỗi ' + r.status));
  return data;
}
function toast(msg, kind = '') {
  const t = document.createElement('div');
  t.className = 'toast ' + kind; t.textContent = msg;
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), kind === 'err' ? 7000 : 3200);
}
const ago = ms => {
  if (!ms) return 'chưa chạy';
  const s = Math.floor((Date.now() - ms) / 1000);
  if (s < 5) return 'vừa xong';
  if (s < 60) return s + ' giây trước';
  if (s < 3600) return Math.floor(s / 60) + ' phút trước';
  if (s < 86400) return Math.floor(s / 3600) + ' giờ trước';
  return new Date(ms).toLocaleDateString('vi-VN');
};
const clock = ms => new Date(ms).toLocaleString('vi-VN', { hour12: false });
const STATUS_VI = { success: 'Thành công', failed: 'Thất bại', running: 'Đang chạy', skipped: 'Bỏ qua' };
const TRIG_VI = { manual: 'Chạy tay', cron: 'Cron', webhook: 'Webhook' };
function hl(v) {
  if (v === undefined || v === null) return '<span class="muted">không có</span>';
  let s = typeof v === 'string' ? v : JSON.stringify(v, null, 2);
  if (s.length > 30000) s = s.slice(0, 30000) + '\n… (đã cắt bớt)';
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/("(\\u[a-fA-F0-9]{4}|\\[^u]|[^\\"])*"(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d*)?(?:[eE][+\-]?\d+)?)/g, m => {
      let c = 'num';
      if (m[0] === '"') c = /:$/.test(m) ? 'key' : 'str';
      else if (m === 'true' || m === 'false') c = 'bool';
      else if (m === 'null') c = 'null';
      return `<span class="j-${c}">${m}</span>`;
    });
}
const nodeById = id => S.cur && S.cur.nodes.find(n => n.id === id);

/* ---------- khởi động ---------- */
async function init() {
  buildPalette(); bindCanvas(); bindChrome(); connectWS();
  try {
    await loadWorkflows();
    loadAlerts();
    if (S.workflows[0]) await selectWorkflow(S.workflows[0].id, true); else renderAll();
  } catch (e) { toast(e.message, 'err'); renderAll(); }
  setInterval(renderList, 30000);
}
async function loadWorkflows() { S.workflows = await api('GET', '/api/workflows'); renderList(); }
async function loadAlerts() { try { S.alerts = await api('GET', '/api/alerts'); renderAlertCount(); if (S.drawerTab === 'alerts') renderDrawer(); } catch { /* bỏ qua */ } }
async function loadExecs() {
  if (!S.cur) { S.execs = []; renderDrawer(); return; }
  const id = S.cur.id;
  try { const list = await api('GET', `/api/workflows/${id}/executions?limit=60`); if (S.cur && S.cur.id === id) { S.execs = list; renderDrawer(); } } catch { /* bỏ qua */ }
}

async function selectWorkflow(id, force) {
  if (!force && S.cur && S.cur.id !== id && S.dirty && !confirm('Workflow hiện tại có thay đổi chưa lưu. Bỏ thay đổi và chuyển workflow?')) return;
  const wf = S.workflows.find(w => w.id === id);
  if (!wf) return;
  S.cur = clone(wf); S.dirty = false; S.sel = null; S.states = {}; S.execId = null; S.running = false; S.pinned = false; S.tab = 'cfg';
  renderAll(); fitView();
  await loadExecs();
  if (S.cur && S.cur.id === id && S.execs[0] && S.execs[0].status !== 'running') await showExecution(S.execs[0].id, false);
}

async function showExecution(id, pin) {
  try {
    const d = await api('GET', '/api/executions/' + id);
    if (!S.cur || d.workflowId !== S.cur.id) return;
    S.states = {};
    for (const n of d.nodes) S.states[n.nodeId] = { status: n.status, durationMs: n.durationMs, input: n.input, output: n.output, error: n.error };
    S.execId = id; S.running = d.status === 'running'; S.pinned = pin;
    applyStates(); refreshData(); renderDrawer();
  } catch (e) { toast(e.message, 'err'); }
}

/* ---------- render tổng ---------- */
function renderAll() { renderTopbar(); renderList(); renderCanvas(); renderInspector(); renderDrawer(); renderAlertCount(); }

function renderTopbar() {
  const nm = $('#wfName');
  nm.disabled = !S.cur;
  if (document.activeElement !== nm) nm.value = S.cur ? S.cur.name : '';
  $('#dirtyTag').hidden = !S.dirty;
  $('#btnSave').disabled = !S.cur || !S.dirty;
  $('#btnRun').disabled = !S.cur;
  document.querySelectorAll('.pal-btn').forEach(b => b.disabled = !S.cur);
}
function markDirty() { S.dirty = true; renderTopbar(); }

function renderList() {
  const ul = $('#wfList');
  ul.innerHTML = '';
  if (!S.workflows.length) { ul.innerHTML = '<li class="none">Chưa có workflow nào.</li>'; return; }
  for (const w of S.workflows) {
    const li = document.createElement('li');
    li.className = 'wf-item' + (S.cur && S.cur.id === w.id ? ' sel' : '');
    const st = w.lastRun ? w.lastRun.status : '';
    const on = w.status === 'ACTIVE';
    li.innerHTML = `<span class="wf-name">${esc(w.name)}</span>
      <button class="switch" role="switch" aria-checked="${on}" aria-label="${on ? 'Tắt' : 'Bật'} lịch chạy tự động" title="${on ? 'ACTIVE: đang chạy theo lịch và nhận webhook' : 'INACTIVE: đã tắt'}"></button>
      <span class="wf-meta"><i class="dot ${st}"></i>${w.lastRun ? ago(w.lastRun.startedAt) : 'chưa chạy'}</span>`;
    li.addEventListener('click', () => selectWorkflow(w.id));
    li.querySelector('.switch').addEventListener('click', ev => { ev.stopPropagation(); toggleStatus(w); });
    ul.appendChild(li);
  }
}
async function toggleStatus(w) {
  const next = w.status === 'ACTIVE' ? 'INACTIVE' : 'ACTIVE';
  try {
    await api('PUT', `/api/workflows/${w.id}/status`, { status: next });
    w.status = next;
    if (S.cur && S.cur.id === w.id) { S.cur.status = next; if (!S.sel) renderInspector(); }
    renderList();
    toast(next === 'ACTIVE' ? `Đã bật "${w.name}"` : `Đã tắt "${w.name}"`);
  } catch (e) { toast(e.message, 'err'); }
}

/* ---------- canvas ---------- */
function subtitle(n) {
  const c = n.config || {};
  const cut = (s, m = 28) => { s = String(s ?? ''); return s.length > m ? s.slice(0, m - 1) + '…' : s; };
  switch (n.type) {
    case 'trigger': return c.mode === 'cron' ? 'cron ' + cut(c.cron, 22) : c.mode === 'webhook' ? 'POST /webhook/…' : 'chạy tay';
    case 'http': return cut((c.method || 'GET') + ' ' + String(c.url || '').replace(/^https?:\/\//, ''), 30);
    case 'condition': return cut(`${c.left ?? ''} ${c.operator || '=='} ${c.right ?? ''}`, 30);
    case 'transform': { let m = c.mapping; if (typeof m === 'string') { try { m = JSON.parse(m); } catch { m = null; } } return m && typeof m === 'object' ? Object.keys(m).length + ' trường' : 'chưa cấu hình'; }
    case 'alert': return cut((c.level || 'warning') + ': ' + (c.message || ''), 30);
  }
  return '';
}
function makeNode(n) {
  const d = document.createElement('div');
  d.className = 'node t-' + n.type + (S.sel && S.sel.kind === 'node' && S.sel.id === n.id ? ' sel' : '');
  d.dataset.id = n.id;
  d.style.transform = `translate(${n.x}px,${n.y}px)`;
  let ports = n.type === 'trigger' ? '' : '<span class="port in" data-port="in"></span>';
  ports += n.type === 'condition'
    ? '<span class="port out yes" data-port="out" data-handle="true" title="Nhánh Đúng"></span><span class="port out no" data-port="out" data-handle="false" title="Nhánh Sai"></span><span class="port-lbl yes">Đúng</span><span class="port-lbl no">Sai</span>'
    : '<span class="port out" data-port="out" data-handle=""></span>';
  d.innerHTML = `<div class="n-head">${icon(n.type)}<span class="n-name">${esc(n.name)}</span><i class="n-dot"></i></div><div class="n-sub">${esc(subtitle(n))}</div><div class="n-foot"></div>${ports}`;
  nodeEls[n.id] = d;
  return d;
}
function refreshNode(id) {
  const n = nodeById(id), el = nodeEls[id];
  if (!n || !el) return;
  el.querySelector('.n-name').textContent = n.name;
  el.querySelector('.n-sub').textContent = subtitle(n);
}
function renderCanvas() {
  const wrap = $('#nodes');
  wrap.innerHTML = '';
  for (const k of Object.keys(nodeEls)) delete nodeEls[k];
  const es = $('#emptyState');
  if (!S.cur) {
    es.hidden = false;
    es.innerHTML = '<h3>Chưa có workflow nào</h3><p>Tạo workflow đầu tiên rồi kéo các node vào sơ đồ.</p><button class="btn primary" id="emptyNew">Tạo workflow</button>';
    $('#emptyNew').onclick = newWorkflow;
    $('#edges').innerHTML = '';
    return;
  }
  es.hidden = true;
  S.cur.nodes.forEach(n => wrap.appendChild(makeNode(n)));
  renderEdges(); applyView(); applyStates();
}
const outPos = (n, h) => [n.x + NODE_W, n.y + (n.type === 'condition' ? (h === 'true' ? 22 : 52) : NODE_H / 2)];
const inPos = n => [n.x, n.y + NODE_H / 2];
function bez(x1, y1, x2, y2) { const dx = Math.max(50, Math.abs(x2 - x1) / 2); return `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}`; }
function renderEdges() {
  const svg = $('#edges');
  if (!S.cur) { svg.innerHTML = ''; return; }
  let h = '';
  for (const e of S.cur.edges) {
    const s = nodeById(e.source), t = nodeById(e.target);
    if (!s || !t) continue;
    const [x1, y1] = outPos(s, e.handle), [x2, y2] = inPos(t);
    const d = bez(x1, y1, x2, y2);
    h += `<g data-eid="${esc(e.id)}"><path class="edge-hit" d="${d}"/><path class="edge" d="${d}"/></g>`;
  }
  svg.innerHTML = h;
  svg.querySelectorAll('.edge-hit').forEach(p => p.addEventListener('mousedown', ev => {
    ev.stopPropagation();
    setSel({ kind: 'edge', id: p.parentNode.dataset.eid });
  }));
  applyEdgeStates();
}
function edgeLive(e) {
  const st = S.states[e.source];
  if (!st || st.status !== 'success') return false;
  const src = nodeById(e.source);
  if (src && src.type === 'condition') return !!(st.output && String(st.output.branch) === e.handle);
  return true;
}
function applyEdgeStates() {
  if (!S.cur) return;
  $('#edges').querySelectorAll('g[data-eid]').forEach(g => {
    const e = S.cur.edges.find(x => x.id === g.dataset.eid);
    const p = g.querySelector('.edge');
    if (!e) return;
    let cls = 'edge';
    if (S.sel && S.sel.kind === 'edge' && S.sel.id === e.id) cls += ' sel';
    if (edgeLive(e)) {
      const ts = S.states[e.target];
      cls += (ts && (ts.status === 'success' || ts.status === 'failed')) || !S.running ? ' done' : ' flow';
    } else if (S.states[e.source]) cls += ' dim';
    p.setAttribute('class', cls);
  });
}
function applyNodeState(id) {
  const el = nodeEls[id];
  if (!el) return;
  el.classList.remove('s-running', 's-success', 's-failed', 's-skipped');
  const st = S.states[id], foot = el.querySelector('.n-foot');
  if (!st) { foot.textContent = ''; return; }
  el.classList.add('s-' + st.status);
  foot.textContent = st.status === 'running' ? 'đang chạy…' : st.status === 'skipped' ? 'bỏ qua' : st.status === 'failed' ? `lỗi sau ${st.durationMs} ms` : `${st.durationMs} ms`;
}
function applyStates() { for (const id of Object.keys(nodeEls)) applyNodeState(id); applyEdgeStates(); }

function applyView() {
  const { x, y, k } = S.view;
  $('#world').style.transform = `translate(${x}px,${y}px) scale(${k})`;
  const cv = $('#canvas');
  cv.style.backgroundPosition = `${x}px ${y}px`;
  cv.style.backgroundSize = `${24 * k}px ${24 * k}px`;
}
function fitView() {
  const cv = $('#canvas'), W = cv.clientWidth, H = cv.clientHeight;
  if (!S.cur || !S.cur.nodes.length || !W) { S.view = { x: 60, y: 90, k: 1 }; applyView(); return; }
  let x1 = Infinity, y1 = Infinity, x2 = -Infinity, y2 = -Infinity;
  for (const n of S.cur.nodes) { x1 = Math.min(x1, n.x); y1 = Math.min(y1, n.y); x2 = Math.max(x2, n.x + NODE_W); y2 = Math.max(y2, n.y + NODE_H); }
  const k = Math.max(.35, Math.min(1, (W - 120) / (x2 - x1), (H - 170) / (y2 - y1)));
  S.view = { k, x: (W - (x2 - x1) * k) / 2 - x1 * k, y: 56 + (H - 56 - (y2 - y1) * k) / 2 - y1 * k };
  applyView();
}
function toWorld(cx, cy) {
  const r = $('#canvas').getBoundingClientRect();
  return [(cx - r.left - S.view.x) / S.view.k, (cy - r.top - S.view.y) / S.view.k];
}
function setSel(sel) {
  S.sel = sel; S.tab = 'cfg'; S.lastInput = null;
  for (const [id, el] of Object.entries(nodeEls)) el.classList.toggle('sel', !!sel && sel.kind === 'node' && sel.id === id);
  applyEdgeStates();
  renderInspector();
}

function wouldCycle(src, tgt) {
  const adj = {};
  S.cur.edges.forEach(e => (adj[e.source] = adj[e.source] || []).push(e.target));
  const seen = new Set(), stack = [tgt];
  while (stack.length) { const u = stack.pop(); if (u === src) return true; if (seen.has(u)) continue; seen.add(u); (adj[u] || []).forEach(v => stack.push(v)); }
  return false;
}
function addEdge(src, handle, tgt) {
  if (src === tgt) return;
  const t = nodeById(tgt);
  if (!t) return;
  if (t.type === 'trigger') { toast('Node Trigger không có cổng đầu vào.', 'warn'); return; }
  if (S.cur.edges.some(e => e.source === src && e.target === tgt && e.handle === handle)) return;
  if (wouldCycle(src, tgt)) { toast('Không thể nối: dây này sẽ tạo vòng lặp khép kín.', 'err'); return; }
  S.cur.edges.push({ id: `e_${src}_${tgt}${handle ? '_' + handle : ''}`, source: src, target: tgt, handle });
  markDirty(); renderEdges();
}

let drag = null;
function bindCanvas() {
  const cv = $('#canvas');
  cv.addEventListener('mousedown', ev => {
    if (ev.button !== 0 || !S.cur) return;
    if (document.activeElement && document.activeElement !== document.body) document.activeElement.blur();
    const port = ev.target.closest('.port.out'), nodeEl = ev.target.closest('.node');
    if (port && nodeEl) {
      ev.preventDefault();
      const n = nodeById(nodeEl.dataset.id);
      const temp = document.createElementNS('http://www.w3.org/2000/svg', 'path');
      temp.setAttribute('class', 'edge temp');
      $('#edges').appendChild(temp);
      drag = { type: 'connect', src: n.id, handle: port.dataset.handle || '', temp };
    } else if (nodeEl) {
      ev.preventDefault();
      const n = nodeById(nodeEl.dataset.id);
      if (!(S.sel && S.sel.kind === 'node' && S.sel.id === n.id)) setSel({ kind: 'node', id: n.id });
      drag = { type: 'node', id: n.id, sx: ev.clientX, sy: ev.clientY, ox: n.x, oy: n.y, moved: false };
    } else {
      ev.preventDefault();
      if (S.sel) setSel(null);
      drag = { type: 'pan', sx: ev.clientX, sy: ev.clientY, vx: S.view.x, vy: S.view.y };
      cv.classList.add('panning');
    }
  });
  window.addEventListener('mousemove', ev => {
    if (!drag) return;
    if (drag.type === 'pan') { S.view.x = drag.vx + ev.clientX - drag.sx; S.view.y = drag.vy + ev.clientY - drag.sy; applyView(); }
    else if (drag.type === 'node') {
      const n = nodeById(drag.id);
      const dx = (ev.clientX - drag.sx) / S.view.k, dy = (ev.clientY - drag.sy) / S.view.k;
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 3) return;
      drag.moved = true;
      n.x = Math.round(drag.ox + dx); n.y = Math.round(drag.oy + dy);
      nodeEls[n.id].style.transform = `translate(${n.x}px,${n.y}px)`;
      renderEdges();
      const tmp = $('#edges').querySelector('.temp'); if (tmp) tmp.remove();
    } else if (drag.type === 'connect') {
      const s = nodeById(drag.src), [x1, y1] = outPos(s, drag.handle), [x2, y2] = toWorld(ev.clientX, ev.clientY);
      drag.temp.setAttribute('d', bez(x1, y1, x2, y2));
      document.querySelectorAll('.port.in.hot').forEach(p => p.classList.remove('hot'));
      const over = document.elementFromPoint(ev.clientX, ev.clientY), no = over && over.closest('.node');
      if (no) { const p = no.querySelector('.port.in'); if (p) p.classList.add('hot'); }
    }
  });
  window.addEventListener('mouseup', ev => {
    if (!drag) return;
    const d = drag; drag = null;
    cv.classList.remove('panning');
    if (d.type === 'node' && d.moved) markDirty();
    if (d.type === 'connect') {
      d.temp.remove();
      document.querySelectorAll('.port.in.hot').forEach(p => p.classList.remove('hot'));
      const over = document.elementFromPoint(ev.clientX, ev.clientY), no = over && over.closest('.node');
      if (no) addEdge(d.src, d.handle, no.dataset.id);
    }
  });
  cv.addEventListener('wheel', ev => {
    ev.preventDefault();
    const r = cv.getBoundingClientRect(), mx = ev.clientX - r.left, my = ev.clientY - r.top;
    const k0 = S.view.k, k1 = Math.max(.35, Math.min(1.6, k0 * (ev.deltaY < 0 ? 1.1 : 1 / 1.1)));
    S.view.x = mx - (mx - S.view.x) * (k1 / k0); S.view.y = my - (my - S.view.y) * (k1 / k0); S.view.k = k1;
    applyView();
  }, { passive: false });
  window.addEventListener('keydown', ev => {
    const tag = (ev.target.tagName || '').toLowerCase();
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 's') { ev.preventDefault(); if (S.dirty) save(); return; }
    if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
    if ((ev.key === 'Delete' || ev.key === 'Backspace') && S.sel) { ev.preventDefault(); removeSelected(); }
    if (ev.key === 'Escape' && S.sel) setSel(null);
  });
  window.addEventListener('resize', applyView);
}
function removeSelected() {
  if (!S.cur || !S.sel) return;
  if (S.sel.kind === 'node') {
    const id = S.sel.id;
    S.cur.nodes = S.cur.nodes.filter(n => n.id !== id);
    S.cur.edges = S.cur.edges.filter(e => e.source !== id && e.target !== id);
    delete S.states[id];
  } else S.cur.edges = S.cur.edges.filter(e => e.id !== S.sel.id);
  S.sel = null; markDirty(); renderCanvas(); renderInspector();
}
function buildPalette() {
  const p = $('#palette');
  for (const [t, m] of Object.entries(TYPES)) {
    const b = document.createElement('button');
    b.className = 'pal-btn'; b.style.cssText = tcStyle(t); b.title = 'Thêm node ' + m.label;
    b.innerHTML = icon(t, '') + `<span>${m.label}</span>`;
    b.addEventListener('click', () => addNode(t));
    p.appendChild(b);
  }
}
function addNode(type) {
  if (!S.cur) return;
  let i = 1; while (nodeById(`${type}_${i}`)) i++;
  const cv = $('#canvas'), r = cv.getBoundingClientRect();
  const [cx, cy] = toWorld(r.left + r.width / 2, r.top + r.height / 2);
  const jitter = (S.cur.nodes.length % 5) * 18;
  const n = { id: `${type}_${i}`, type, name: TYPES[type].label + (i > 1 ? ' ' + i : ''), x: Math.round(cx - NODE_W / 2 + jitter), y: Math.round(cy - NODE_H / 2 + jitter), config: clone(TYPES[type].def) };
  S.cur.nodes.push(n);
  markDirty(); renderCanvas(); setSel({ kind: 'node', id: n.id });
}

/* ---------- inspector ---------- */
function renderInspector() {
  const box = $('#inspector');
  if (!S.cur) { box.innerHTML = '<div class="insp-pad muted">Chọn hoặc tạo một workflow để bắt đầu.</div>'; return; }
  if (S.sel && S.sel.kind === 'node' && nodeById(S.sel.id)) return renderNodeInspector(box);
  if (S.sel && S.sel.kind === 'edge') return renderEdgeInspector(box);
  renderWorkflowInspector(box);
}
function copyBtn(text, label = 'Sao chép') { return `<button class="btn small" data-copy="${esc(text)}">${label}</button>`; }
function bindCopy(root) {
  root.querySelectorAll('[data-copy]').forEach(b => b.addEventListener('click', async () => {
    try { await navigator.clipboard.writeText(b.dataset.copy); toast('Đã sao chép'); } catch { toast('Trình duyệt chặn sao chép, hãy chọn và copy thủ công.', 'warn'); }
  }));
}
function renderWorkflowInspector(box) {
  const w = S.cur, on = w.status === 'ACTIVE';
  const hooks = w.nodes.filter(n => n.type === 'trigger' && n.config.mode === 'webhook');
  const url = `${location.origin}/webhook/${w.id}`;
  box.innerHTML = `<div class="insp-pad">
    <div class="insp-title"><div><h3>Thiết lập workflow</h3><small class="code">${esc(w.id)}</small></div></div>
    <div class="field"><label for="fDesc">Mô tả</label><textarea id="fDesc" data-k="@desc" style="min-height:70px;font-family:var(--font);font-size:13.5px">${esc(w.description || '')}</textarea></div>
    <div class="kv"><span>Trạng thái</span><span><span class="pill ${on ? 'success' : 'skipped'}">${on ? 'ACTIVE' : 'INACTIVE'}</span> <button class="btn small" id="btnToggle">${on ? 'Tắt' : 'Bật'}</button></span></div>
    <div class="kv"><span>Số node</span><b>${w.nodes.length}</b></div>
    <div class="kv"><span>Số dây nối</span><b>${w.edges.length}</b></div>
    ${hooks.length ? `<div class="sect">Webhook</div><div class="box"><code>POST ${esc(url)}</code><div style="margin:8px 0 0">${copyBtn(url, 'Sao chép URL')}</div><div class="hint muted" style="margin-top:8px">Cần workflow ở trạng thái ACTIVE. Thêm ?wait=1 để chờ kết quả.</div></div>` : ''}
    <div class="sect">Cách dùng nhanh</div>
    <div class="box muted">Kéo từ cổng tròn bên phải của một node sang node khác để nối dây. Bấm vào node để cấu hình, bấm vào dây rồi nhấn Delete để xóa. Cuộn chuột để thu phóng, kéo nền để di chuyển.</div>
    <div style="margin-top:22px"><button class="btn danger" id="btnDel">Xóa workflow này</button></div></div>`;
  bindCopy(box);
  $('#fDesc').addEventListener('input', e => { S.cur.description = e.target.value; markDirty(); });
  $('#btnToggle').onclick = () => toggleStatus(S.workflows.find(x => x.id === w.id));
  $('#btnDel').onclick = deleteWorkflow;
}
function renderEdgeInspector(box) {
  const e = S.cur.edges.find(x => x.id === S.sel.id);
  if (!e) { S.sel = null; return renderInspector(); }
  const s = nodeById(e.source), t = nodeById(e.target);
  box.innerHTML = `<div class="insp-pad"><div class="insp-title"><div><h3>Dây nối</h3><small>${esc(s ? s.name : e.source)} đến ${esc(t ? t.name : e.target)}</small></div></div>
    ${e.handle ? `<div class="kv"><span>Nhánh</span><b>${e.handle === 'true' ? 'Đúng' : 'Sai'}</b></div>` : ''}
    <div style="margin-top:18px"><button class="btn danger" id="btnDelEdge">Xóa dây nối</button></div></div>`;
  $('#btnDelEdge').onclick = removeSelected;
}
function upstream(id) {
  const seen = new Set(), stack = [id];
  while (stack.length) { const u = stack.pop(); S.cur.edges.filter(e => e.target === u).forEach(e => { if (!seen.has(e.source)) { seen.add(e.source); stack.push(e.source); } }); }
  return [...seen];
}
function renderNodeInspector(box) {
  const n = nodeById(S.sel.id);
  box.innerHTML = `<div class="insp-tabs"><button data-t="cfg" class="${S.tab === 'cfg' ? 'on' : ''}">Cấu hình</button><button data-t="data" class="${S.tab === 'data' ? 'on' : ''}">Dữ liệu chạy</button></div><div class="insp-pad" id="inspBody"></div>`;
  box.querySelectorAll('.insp-tabs button').forEach(b => b.addEventListener('click', () => { S.tab = b.dataset.t; renderNodeInspector(box); }));
  S.tab === 'cfg' ? renderCfg(n) : renderData(n);
}
function fieldHtml(f, c) {
  if (f.row) return `<div class="row2">${f.row.map(x => fieldHtml(x, c)).join('')}</div>`;
  if (f.show && !f.show(c)) return '';
  const v = c[f.k], id = 'f_' + f.k;
  let inp;
  if (f.t === 'select') inp = `<select id="${id}" data-k="${f.k}">${f.o.map(([val, lab]) => `<option value="${esc(val)}" ${String(v ?? f.o[0][0]) === val ? 'selected' : ''}>${esc(lab)}</option>`).join('')}</select>`;
  else if (f.t === 'area') inp = `<textarea id="${id}" data-k="${f.k}" spellcheck="false" placeholder="${esc(f.ph || '')}" style="${f.tall ? 'min-height:180px' : ''}">${esc(typeof v === 'string' ? v : v == null ? '' : JSON.stringify(v, null, 2))}</textarea>`;
  else if (f.t === 'check') return `<div class="field"><label class="check"><input type="checkbox" data-k="${f.k}" ${v ? 'checked' : ''}><span>${esc(f.l)}</span></label></div>`;
  else inp = `<input id="${id}" type="${f.t === 'number' ? 'number' : 'text'}" data-k="${f.k}" value="${esc(v ?? '')}" autocomplete="off" spellcheck="false">`;
  return `<div class="field"><label for="${id}">${esc(f.l)}</label>${inp}${f.h ? `<div class="hint">${esc(f.h)}</div>` : ''}</div>`;
}
function renderCfg(n) {
  const body = $('#inspBody'), c = n.config;
  const ups = upstream(n.id);
  let extra = '';
  if (n.type === 'trigger' && c.mode === 'webhook') {
    const url = `${location.origin}/webhook/${S.cur.id}`;
    extra = `<div class="box" style="margin-bottom:13px"><code>POST ${esc(url)}</code><div style="margin-top:8px">${copyBtn(url, 'Sao chép URL')}</div><div class="hint muted" style="margin-top:8px">Dữ liệu gửi lên có ở {{${esc(n.id)}.output.body}}. Workflow phải ở trạng thái ACTIVE.</div></div>`;
  }
  const chips = n.type === 'trigger' ? '' : `<div class="sect">Biến có thể chèn</div><div class="chips">${ups.map(u => `<button class="chip" data-ins="{{${esc(u)}.output.}}">${esc(u)}</button>`).join('')}<button class="chip" data-ins="{{now}}">now</button><button class="chip" data-ins="{{base_url}}">base_url</button></div><div class="hint muted" style="margin-top:6px;font-size:12px">Bấm vào ô cần điền rồi chọn biến. Dạng đầy đủ: {{id.output.đường.dẫn}}</div>`;
  body.innerHTML = `<div class="insp-title" style="${tcStyle(n.type)}">${icon(n.type, '')}<div><h3>${esc(TYPES[n.type].label)}</h3><small>id: <span class="code">${esc(n.id)}</span></small></div></div>
    <div class="field"><label for="f_name">Tên hiển thị</label><input id="f_name" type="text" data-k="@name" value="${esc(n.name)}"></div>
    ${extra}${FIELDS[n.type].map(f => fieldHtml(f, c)).join('')}${chips}
    <div style="margin-top:22px"><button class="btn danger" id="btnDelNode">Xóa node</button></div>`;
  bindCopy(body);
  body.addEventListener('focusin', e => { if (e.target.matches('input[type=text],textarea')) S.lastInput = e.target; });
  body.querySelectorAll('[data-k]').forEach(el => {
    const handler = () => {
      const k = el.dataset.k;
      if (k === '@name') n.name = el.value;
      else if (el.type === 'checkbox') c[k] = el.checked;
      else if (el.type === 'number') c[k] = el.value === '' ? '' : Number(el.value);
      else c[k] = el.value;
      markDirty(); refreshNode(n.id);
      const def = FIELDS[n.type].flatMap(f => f.row || [f]).find(f => f.k === k);
      if (def && def.rerender) { renderCfg(n); }
    };
    el.addEventListener(el.tagName === 'SELECT' || el.type === 'checkbox' ? 'change' : 'input', handler);
  });
  body.querySelectorAll('[data-ins]').forEach(b => b.addEventListener('mousedown', ev => ev.preventDefault()));
  body.querySelectorAll('[data-ins]').forEach(b => b.addEventListener('click', () => {
    const t = S.lastInput;
    if (!t || !document.body.contains(t)) { toast('Hãy bấm vào ô cần điền trước, rồi chọn biến.', 'warn'); return; }
    const s = t.selectionStart ?? t.value.length, e = t.selectionEnd ?? s;
    t.setRangeText(b.dataset.ins, s, e, 'end');
    if (b.dataset.ins.endsWith('.}}')) t.setSelectionRange(t.selectionStart - 2, t.selectionStart - 2);
    t.focus(); t.dispatchEvent(new Event('input', { bubbles: true }));
  }));
  $('#btnDelNode').onclick = removeSelected;
}
function renderData(n) {
  const body = $('#inspBody');
  if (!body) return;
  const st = S.states[n.id];
  if (!st) { body.innerHTML = `<div class="muted">Chưa có dữ liệu cho node này. Bấm Run Now hoặc chọn một lần chạy ở bảng Lịch sử bên dưới.</div>`; return; }
  body.innerHTML = `<div class="kv"><span>Trạng thái</span><span class="pill ${st.status}">${STATUS_VI[st.status] || st.status}</span></div>
    <div class="kv"><span>Thời gian</span><b>${st.status === 'skipped' ? '-' : st.durationMs + ' ms'}</b></div>
    ${st.error ? `<div class="sect">Lỗi</div><pre class="json" style="color:var(--s-failed)">${esc(st.error)}</pre>` : ''}
    <div class="sect">Dữ liệu vào (Input)</div><pre class="json">${hl(st.input)}</pre>
    <div class="sect">Dữ liệu ra (Output)</div><pre class="json">${hl(st.output)}</pre>`;
}
function refreshData() {
  if (S.sel && S.sel.kind === 'node' && S.tab === 'data') { const n = nodeById(S.sel.id); if (n) renderData(n); }
}

/* ---------- lưu / chạy / tạo / xóa ---------- */
async function save() {
  if (!S.cur) return false;
  try {
    const w = await api('PUT', '/api/workflows/' + S.cur.id, { name: S.cur.name, description: S.cur.description || '', nodes: S.cur.nodes, edges: S.cur.edges });
    const i = S.workflows.findIndex(x => x.id === w.id);
    if (i >= 0) S.workflows[i] = { ...w, lastRun: S.workflows[i].lastRun };
    S.cur = clone(w); S.dirty = false;
    renderAll(); toast('Đã lưu workflow');
    return true;
  } catch (e) { toast(e.message, 'err'); return false; }
}
async function runNow() {
  if (!S.cur) return;
  if (S.dirty && !(await save())) return;
  S.pinned = false;
  try {
    const r = await api('POST', `/api/workflows/${S.cur.id}/run`);
    toast('Đã gửi lệnh chạy');
    if (!S.wsOpen) pollExecution(r.executionId);
  } catch (e) { toast(e.message, 'err'); }
}
async function pollExecution(id) {
  for (let i = 0; i < 90; i++) {
    await new Promise(r => setTimeout(r, 700));
    if (S.wsOpen) return;
    try { const d = await api('GET', '/api/executions/' + id); await showExecution(id, false); if (d.status !== 'running') break; } catch { break; }
  }
  loadExecs(); loadWorkflows();
}
async function newWorkflow() {
  if (S.dirty && !confirm('Bỏ các thay đổi chưa lưu để tạo workflow mới?')) return;
  try { const w = await api('POST', '/api/workflows', { name: 'Workflow mới' }); S.workflows.push(w); renderList(); await selectWorkflow(w.id, true); $('#wfName').focus(); $('#wfName').select(); }
  catch (e) { toast(e.message, 'err'); }
}
async function deleteWorkflow() {
  if (!S.cur || !confirm(`Xóa workflow "${S.cur.name}" cùng toàn bộ lịch sử chạy? Không thể hoàn tác.`)) return;
  try {
    await api('DELETE', '/api/workflows/' + S.cur.id);
    S.workflows = S.workflows.filter(w => w.id !== S.cur.id);
    S.cur = null; S.dirty = false;
    if (S.workflows[0]) await selectWorkflow(S.workflows[0].id, true); else { S.sel = null; S.execs = []; renderAll(); }
    toast('Đã xóa workflow');
  } catch (e) { toast(e.message, 'err'); }
}
function bindChrome() {
  $('#btnSave').onclick = save; $('#btnRun').onclick = runNow; $('#btnNew').onclick = newWorkflow;
  $('#wfName').addEventListener('input', e => { if (S.cur) { S.cur.name = e.target.value; markDirty(); } });
  $('#zoomIn').onclick = () => { S.view.k = Math.min(1.6, S.view.k * 1.15); applyView(); };
  $('#zoomOut').onclick = () => { S.view.k = Math.max(.35, S.view.k / 1.15); applyView(); };
  $('#zoomFit').onclick = fitView;
  $('#drawerToggle').onclick = () => toggleDrawer();
  $('#drawerTabs').addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    S.drawerTab = b.dataset.tab; toggleDrawer(true);
    document.querySelectorAll('#drawerTabs button').forEach(x => x.classList.toggle('on', x === b));
    if (S.drawerTab === 'alerts') loadAlerts(); renderDrawer();
  });
  window.addEventListener('beforeunload', e => { if (S.dirty) { e.preventDefault(); e.returnValue = ''; } });
}

/* ---------- ngăn kéo lịch sử ---------- */
function toggleDrawer(open) {
  const d = $('#drawer'), want = open === undefined ? d.classList.contains('collapsed') : open;
  d.classList.toggle('collapsed', !want);
  $('#drawerToggle').setAttribute('aria-expanded', String(want));
  renderDrawer();
}
function renderAlertCount() {
  const el = $('#alertCount'), n = S.alerts.filter(a => Date.now() - a.createdAt < 86400000).length;
  el.hidden = n === 0; el.textContent = n > 99 ? '99+' : n;
}
function renderDrawer() {
  const body = $('#drawerBody'), hint = $('#drawerHint');
  if ($('#drawer').classList.contains('collapsed')) { hint.innerHTML = ''; return; }
  if (S.drawerTab === 'alerts') {
    hint.textContent = 'Cảnh báo mới nhất của mọi workflow';
    body.innerHTML = S.alerts.length ? `<table class="tbl"><thead><tr><th>Thời gian</th><th>Mức độ</th><th>Workflow</th><th>Nội dung</th></tr></thead><tbody>${S.alerts.map(a =>
      `<tr><td>${clock(a.createdAt)}</td><td><span class="pill ${esc(a.level)}">${esc(a.level)}</span></td><td>${esc(a.workflowName)}</td><td>${esc(a.message)}</td></tr>`).join('')}</tbody></table>` : '<div class="none">Chưa có cảnh báo nào.</div>';
    return;
  }
  hint.innerHTML = S.pinned ? 'Đang xem một lần chạy cũ. <button class="btn small" id="btnLive">Quay lại trực tiếp</button>' : (S.cur ? 'Bấm một dòng để xem dữ liệu từng node trên sơ đồ' : '');
  const live = $('#btnLive'); if (live) live.onclick = () => { S.pinned = false; if (S.execs[0]) showExecution(S.execs[0].id, false); };
  if (!S.cur) { body.innerHTML = '<div class="none">Chưa chọn workflow.</div>'; return; }
  body.innerHTML = S.execs.length ? `<table class="tbl"><thead><tr><th>Bắt đầu</th><th>Kích hoạt</th><th>Trạng thái</th><th style="text-align:right">Thời lượng</th><th>Lỗi</th></tr></thead><tbody>${S.execs.map(x =>
    `<tr class="rowlink ${x.id === S.execId ? 'viewing' : ''}" data-id="${esc(x.id)}"><td>${clock(x.startedAt)}</td><td>${TRIG_VI[x.trigger] || esc(x.trigger)}</td><td><span class="pill ${x.status}">${STATUS_VI[x.status] || x.status}</span></td><td class="num">${x.status === 'running' ? '-' : x.durationMs + ' ms'}</td><td>${esc(x.error || '')}</td></tr>`).join('')}</tbody></table>` : '<div class="none">Workflow này chưa chạy lần nào. Bấm Run Now để thử.</div>';
  body.querySelectorAll('tr.rowlink').forEach(tr => tr.addEventListener('click', () => showExecution(tr.dataset.id, true)));
}

/* ---------- WebSocket ---------- */
function setWs(on) {
  S.wsOpen = on;
  const el = $('#wsState'); el.classList.toggle('on', on); el.classList.toggle('off', !on);
  el.querySelector('b').textContent = on ? 'Trực tiếp' : 'Mất kết nối, đang thử lại';
}
function connectWS() {
  const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`);
  ws.onopen = () => { setWs(true); if (S.workflows.length) loadWorkflows(); };
  ws.onclose = () => { setWs(false); setTimeout(connectWS, 2000); };
  ws.onmessage = e => { try { onEvent(JSON.parse(e.data)); } catch (err) { console.error(err); } };
}
function onEvent(ev) {
  const w = S.workflows.find(x => x.id === ev.workflowId);
  const here = S.cur && S.cur.id === ev.workflowId;
  switch (ev.type) {
    case 'execution_start':
      if (w) { w.lastRun = { id: ev.executionId, status: 'running', startedAt: ev.startedAt, trigger: ev.trigger }; renderList(); }
      if (here) { loadExecs(); if (!S.pinned) { S.states = {}; S.execId = ev.executionId; S.running = true; applyStates(); refreshData(); } }
      break;
    case 'node':
      if (here && !S.pinned && ev.executionId === S.execId) {
        S.states[ev.nodeId] = { status: ev.status, durationMs: ev.durationMs, input: ev.input, output: ev.output, error: ev.error };
        applyNodeState(ev.nodeId); applyEdgeStates(); refreshData();
      }
      break;
    case 'execution_end':
      if (w) { w.lastRun = { ...(w.lastRun || {}), status: ev.status, durationMs: ev.durationMs }; renderList(); }
      if (here) { if (ev.executionId === S.execId) { S.running = false; applyEdgeStates(); } loadExecs(); }
      break;
    case 'alert':
      S.alerts.unshift(ev.alert); renderAlertCount();
      if (S.drawerTab === 'alerts') renderDrawer();
      toast(`${ev.alert.workflowName}: ${ev.alert.message}`, ev.alert.level === 'critical' ? 'err' : 'warn');
      break;
  }
}

init();
