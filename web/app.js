'use strict';

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

let state = { profiles: [], dst: [] };
let view = 'frp';
let current = { kind: null, id: null };
let logTimer = null;
let logOffset = 0;
let logSource = 'launcher';
let dstConfigData = null;
let stopped = false;
let steamBusy = false;
let steamLogDismissed = false;
let steamDownloading = false;
// steamLogFollow pins the steamcmd log to its bottom; it resets whenever a new
// update starts so the first lines are visible but manual scrolling sticks.
let steamLogFollow = true;
let logViews = {};
let logSourcesSig = "";
let logForceBottom = false;

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

async function api(url, opts = {}) {
  const res = await fetch(url, opts);
  if (res.status === 204) return null;
  const text = await res.text();
  let data = null;
  if (text) {
    try { data = JSON.parse(text); } catch { data = text; }
  }
  if (!res.ok) {
    const msg = data && data.error ? data.error : `${res.status} ${res.statusText}`;
    throw new Error(msg);
  }
  return data;
}

function banner(msg, ok = false) {
  const el = $('#banner');
  if (!msg) { el.hidden = true; return; }
  el.hidden = false;
  el.textContent = msg;
  el.classList.toggle('ok', ok);
}

function listFor(v) {
  return v === 'frp' ? state.profiles : (state.dst || []);
}

async function refresh(showMissing = true) {
  if (stopped) return;
  try {
    const data = await api('/api/state');
    data.dst = data.dst || [];
    state = data;
    $('#version').textContent = 'v' + state.version;
    $('#root').textContent = state.root;
    $('#listen').textContent = state.listen;
    renderList();
    if (showMissing) {
      const missing = [];
      if (!state.bin.frpc) missing.push('frpc');
      if (!state.bin.frps) missing.push('frps');
      banner(missing.length ? `未找到 ${missing.join(' / ')}：放入 bin/ 或与 exe 同级目录后点刷新。` : '');
    }
    if (current.kind && current.id) syncDetail();
  } catch (err) {
    banner('面板连接失败：' + err.message);
  }
}

function renderList() {
  const wrap = $('#list');
  const items = listFor(view);
  if (!items.length) {
    wrap.innerHTML = `<p class="empty">${view === 'frp'
      ? '还没有 frp 实例，点右上角新建。'
      : '还没有 DST 服务器，点右上角新建。'}</p>`;
    return;
  }
  wrap.innerHTML = items.map(p => (view === 'frp' ? frpCard(p) : dstCard(p))).join('');
}

function actionButtons(kind, p) {
  return `${p.running
    ? `<button class="ghost" data-act="stop" data-kind="${kind}" data-id="${esc(p.id)}">停止</button>
       <button class="ghost" data-act="restart" data-kind="${kind}" data-id="${esc(p.id)}">重启</button>`
    : `<button class="primary" data-act="start" data-kind="${kind}" data-id="${esc(p.id)}">启动</button>`}
    <button class="ghost" data-act="detail" data-kind="${kind}" data-id="${esc(p.id)}">详情</button>
    <button class="ghost danger" data-act="delete" data-kind="${kind}" data-id="${esc(p.id)}">删除</button>`;
}

function frpCard(p) {
  const meta = [
    esc(p.id),
    p.running ? 'pid ' + p.pid : '',
    p.webPort ? 'dashboard :' + p.webPort : '',
  ].filter(Boolean).join(' · ');
  return `<article class="card">
    <div class="card-top">
      <span class="dot ${p.running ? 'on' : ''}"></span>
      <strong title="${esc(p.name)}">${esc(p.name)}</strong>
      <span class="chip">${p.kind === 'server' ? 'frps' : 'frpc'}</span>
    ${p.autoStart ? '<span class="chip">自启</span>' : ''}
    </div>
    <div class="small muted">${meta}</div>
    ${p.binError ? `<div class="small warn">${esc(p.binError)}</div>` : ''}
    <div class="card-actions">${actionButtons('frp', p)}</div>
  </article>`;
}

function dstCard(p) {
  const shards = (p.shards || []).map(s => `${s.name}:${s.port}`).join(' · ');
  const meta = [esc(p.id), p.running ? 'pid ' + p.pid : ''].filter(Boolean).join(' · ');
  const runningShards = (p.shards || []).filter(s => s.running).length;
  return `<article class="card">
    <div class="card-top">
      <span class="dot ${p.running ? 'on' : ''}"></span>
      <strong title="${esc(p.name)}">${esc(p.name)}</strong>
      <span class="chip">DST</span>
      ${p.autoStart ? '<span class="chip">自启</span>' : ''}
    </div>
    <div class="small muted">${meta}${runningShards ? ' · 运行分片 ' + runningShards : ''}</div>
    <div class="small muted mono ellipsis" title="${esc(p.clusterDir)}">${esc(p.clusterDir)}</div>
    ${p.clusterDirOk ? '' : '<div class="small warn">集群目录不存在</div>'}
    ${shards ? `<div class="small muted ellipsis">${esc(shards)}</div>` : '<div class="small warn">未识别到世界</div>'}
    <div class="card-actions">${actionButtons('dst', p)}</div>
  </article>`;
}

$('#list').addEventListener('click', async (e) => {
  const btn = e.target.closest('button[data-act]');
  if (!btn) return;
  const { act, kind, id } = btn.dataset;
  const base = kind === 'frp' ? `/api/profiles/${id}` : `/api/dst/${id}`;
  btn.disabled = true;
  try {
    if (act === 'detail') {
      await openDetail(kind, id);
      return;
    }
    if (act === 'delete') {
      const label = kind === 'frp' ? '实例' : 'DST 服务器';
      if (!confirm(`删除${label} ${id}？${kind === 'dst' ? '（不会删除集群目录）' : '（配置与日志会删除）'}`)) return;
      await api(base, { method: 'DELETE' });
      if (current.kind === kind && current.id === id) closeDetail();
    } else {
      await api(`${base}/${act}`, { method: 'POST' });
      if (kind === 'dst' && act !== 'stop' && current.kind === 'dst' && current.id === id) {
        // A new run writes a fresh server_log.txt; drop cached offsets/text.
        logViews = {};
        logSourcesSig = '';
        logOffset = 0;
        logForceBottom = true;
        $('#logText').textContent = '';
        resetConsole();
        if (!$('#tab-logs').hidden) { startLogs(); startConsole(); }
      }
    }
    await refresh();
  } catch (err) {
    banner(err.message);
  } finally {
    btn.disabled = false;
  }
});

function switchView(next) {
  if (view === next) return;
  view = next;
  $$('.nav-item').forEach(b => b.classList.toggle('active', b.dataset.view === next));
  $('#viewTitle').textContent = next === 'frp' ? 'frp 实例' : 'DST 服务器';
  $('#viewHint').textContent = next === 'frp'
    ? '管理 frpc / frps 进程、配置与 dashboard'
    : '集群目录、bat 启动、日志与常用配置';
  $('#newBtn').textContent = next === 'frp' ? '+ 新建 frp 实例' : '+ 新建 DST 服务器';
  $('#steamBar').hidden = next !== 'dst';
  $('#modsBtn').hidden = next !== 'dst';
  closeDetail();
  renderList();
  if (next === 'dst') {
    loadSettings();
    loadSteamStatus();
  }
}

$$('.nav-item').forEach(btn => btn.addEventListener('click', () => switchView(btn.dataset.view)));

const TABS_FRP = [['config', '配置'], ['logs', '日志'], ['status', '状态']];
const TABS_DST = [['config', '配置'], ['mods', 'Mods'], ['logs', '日志'], ['status', '状态']];
let modsData = null;
let dstMode = 'existing';
let frpMode = 'form';

async function openDetail(kind, id) {
  const item = listFor(kind === 'frp' ? 'frp' : 'dst').find(x => x.id === id);
  if (!item) return;
  current = { kind, id };
  logViews = {};
  logSourcesSig = '';
  logSource = 'launcher';
  logOffset = 0;
  $('#logText').textContent = '';
  $('#placeholder').hidden = true;
  $('#detail').hidden = false;
  $('#detailTitle').textContent = item.name || id;
  modsData = null;
  $('#modsList').innerHTML = '';
  syncDetail();
  buildTabs(kind);

  if (kind === 'frp') {
    $('#frpConfig').hidden = false;
    $('#dstConfig').hidden = true;
    $('#dstConsole').hidden = true;
    $('#configText').value = '';
    $('#configPath').textContent = '';
    try {
      const data = await api(`/api/profiles/${id}/config`);
      $('#configPath').textContent = data.path;
      $('#configText').value = data.content;
    } catch (err) {
      banner('读取配置失败：' + err.message);
    }
  } else {
    $('#frpConfig').hidden = true;
    $('#dstConfig').hidden = false;
    logSource = ((item.shards || []).find(s => s.isMaster) || {}).name || 'launcher';
    renderLogSources(item);
    resetConsole();
    renderConsole(item);
    try {
      await loadDstConfig(id);
    } catch (err) {
      banner('读取配置失败：' + err.message);
    }
  }
  switchTab('config');
}

function syncDetail() {
  if (!current.kind) return;
  const item = listFor(current.kind === 'frp' ? 'frp' : 'dst').find(x => x.id === current.id);
  if (!item) return;
  $('#detailTitle').textContent = item.name || current.id;
  $('#detailSub').textContent = current.kind === 'frp' ? (item.configPath || '') : (item.clusterDir || '');
  const dash = $('#dashLink');
  if (current.kind === 'frp' && item.webUrl) {
    dash.hidden = false;
    dash.dataset.url = item.webUrl;
  } else {
    dash.hidden = true;
    dash.dataset.url = '';
  }
  if (current.kind === 'dst') {
    renderLogSources(item);
    renderConsole(item);
  }
}

function buildTabs(kind) {
  const tabs = kind === 'dst' ? TABS_DST : TABS_FRP;
  $('#tabs').innerHTML = tabs
    .map(([id, label], i) => `<button class="tab ${i === 0 ? 'active' : ''}" data-tab="${id}">${label}</button>`)
    .join('');
  $$('.tab').forEach(t => t.addEventListener('click', () => switchTab(t.dataset.tab)));
}

function switchTab(name) {
  $$('.tab').forEach(t => t.classList.toggle('active', t.dataset.tab === name));
  ['config', 'mods', 'logs', 'status'].forEach(id => {
    const el = $('#tab-' + id);
    if (el) el.hidden = id !== name;
  });
  if (name === 'logs') {
    startLogs();
    if (current.kind === 'dst') startConsole();
  } else {
    saveLogView();
    stopLogs();
    stopConsole();
  }
  if (name === 'mods') loadMods();
  if (name === 'status') loadStatus();
}

function closeDetail() {
  current = { kind: null, id: null };
  stopLogs();
  stopConsole();
  $('#detail').hidden = true;
  $('#placeholder').hidden = false;
}

/* ---- logs ---- */

function renderLogSources(item) {
  const wrap = $('#logSources');
  if (current.kind !== 'dst') {
    wrap.innerHTML = '';
    logSourcesSig = '';
    return;
  }
  const sources = [{ id: 'launcher', label: '启动日志' }]
    .concat((item.shards || []).map(s => ({ id: s.name, label: s.name })));
  if (!sources.some(s => s.id === logSource)) logSource = 'launcher';
  const sig = sources.map(s => s.id).join('|');
  if (sig !== logSourcesSig) {
    logSourcesSig = sig;
    wrap.innerHTML = sources.map(s =>
      `<button class="src" data-src="${esc(s.id)}">${esc(s.label)}</button>`
    ).join('');
    $$('.src', wrap).forEach(b => b.addEventListener('click', () => {
      saveLogView();
      logSource = b.dataset.src;
      logForceBottom = true;
      renderLogSources(item);
      if (!$('#tab-logs').hidden) startLogs();
    }));
  }
  $$('.src', wrap).forEach(b => b.classList.toggle('active', b.dataset.src === logSource));
}

function saveLogView() {
  if (current.kind !== 'dst') return;
  logViews[logSource] = { offset: logOffset, text: $('#logText').textContent };
}

function startLogs() {
  stopLogs();
  const view = logViews[logSource] || { offset: 0, text: '' };
  logOffset = view.offset;
  const pre = $('#logText');
  pre.textContent = view.text;
  pre.scrollTop = pre.scrollHeight;
  logForceBottom = true;
  loadLogs();
  logTimer = setInterval(loadLogs, 1500);
}

function stopLogs() {
  if (logTimer) {
    clearInterval(logTimer);
    logTimer = null;
  }
}

async function loadLogs() {
  if (!current.kind) return;
  const base = current.kind === 'frp' ? '/api/profiles/' : '/api/dst/';
  let url = `${base}${current.id}/logs?offset=${logOffset}`;
  if (current.kind === 'dst') url += `&source=${encodeURIComponent(logSource)}`;
  try {
    const data = await api(url);
    const pre = $('#logText');
    const lines = data.lines || [];
    if (data.reset) {
      pre.textContent = '';
      logForceBottom = true;
    }
    if (lines.length) {
      const nearBottom = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 40;
      pre.textContent += lines.join('\n') + '\n';
      if (logForceBottom || nearBottom) {
        pre.scrollTop = pre.scrollHeight;
        logForceBottom = false;
      }
    } else if (logForceBottom) {
      pre.scrollTop = pre.scrollHeight;
      logForceBottom = false;
    }
    logOffset = data.next;
    if (current.kind === 'dst') {
      logViews[logSource] = { offset: logOffset, text: pre.textContent };
    }
  } catch {
    // log file may not exist yet
  }
}

async function loadStatus() {
  if (!current.kind) return;
  const base = current.kind === 'frp' ? '/api/profiles/' : '/api/dst/';
  try {
    const st = await api(`${base}${current.id}/status`);
    $('#statusText').textContent = JSON.stringify(st, null, 2);
  } catch (err) {
    $('#statusText').textContent = String(err.message);
  }
}

/* ---- DST in-game console ---- */

let consoleShard = '';
let consoleSeq = 0;
let consoleTimer = null;
let consoleHistory = [];
let consoleHistoryIdx = -1;

function renderConsole(item) {
  const box = $('#dstConsole');
  const shards = item.shards || [];
  if (current.kind !== 'dst' || !shards.length) {
    box.hidden = true;
    return;
  }
  if (!shards.some(s => s.name === consoleShard)) {
    const master = shards.find(s => s.isMaster) || shards[0];
    consoleShard = master.name;
  }
  $('#consoleShard').innerHTML = shards.map(s =>
    `<option value="${esc(s.name)}" ${s.name === consoleShard ? 'selected' : ''}>${esc(s.name)}</option>`
  ).join('');
  box.hidden = false;
}

// resetConsole clears the cursor and the pane; a fresh run must not show the
// previous run's replies.
function resetConsole() {
  consoleSeq = 0;
  consoleShard = '';
  $('#consoleOut').textContent = '';
}

function startConsole() {
  stopConsole();
  pollConsole();
  consoleTimer = setInterval(pollConsole, 1500);
}

function stopConsole() {
  if (consoleTimer) {
    clearInterval(consoleTimer);
    consoleTimer = null;
  }
}

async function pollConsole() {
  if (current.kind !== 'dst' || $('#tab-logs').hidden) return;
  try {
    const res = await api(`/api/dst/${current.id}/console?shard=${encodeURIComponent(consoleShard)}&since=${consoleSeq}`);
    appendConsole(res.lines || []);
    if (typeof res.next === 'number') consoleSeq = res.next;
    const state = $('#consoleState');
    state.textContent = res.running ? '已连接' : (res.message || '未在运行');
    state.classList.toggle('warn', !res.running);
  } catch {
    // panel may be shutting down
  }
}

function appendConsole(lines) {
  if (!lines.length) return;
  const out = $('#consoleOut');
  const nearBottom = out.scrollTop + out.clientHeight >= out.scrollHeight - 30;
  out.textContent += lines.join('\n') + '\n';
  if (nearBottom) out.scrollTop = out.scrollHeight;
}

async function sendConsole(command) {
  if (current.kind !== 'dst') return;
  const text = String(command ?? $('#consoleInput').value).trim();
  if (!text) return;
  if (/c_shutdown/i.test(text) && !confirm('这条指令会关闭该分片，确定发送？')) return;
  const btn = $('#consoleSend');
  btn.disabled = true;
  try {
    await api(`/api/dst/${current.id}/console`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ shard: consoleShard, command: text }),
    });
    appendConsole([`> ${text}`]);
    $('#consoleOut').scrollTop = $('#consoleOut').scrollHeight;
    if (!consoleHistory.length || consoleHistory[consoleHistory.length - 1] !== text) {
      consoleHistory.push(text);
      if (consoleHistory.length > 50) consoleHistory.shift();
    }
    consoleHistoryIdx = consoleHistory.length;
    $('#consoleInput').value = '';
    if (!consoleTimer) startConsole();
  } catch (err) {
    banner('指令发送失败：' + err.message);
  } finally {
    btn.disabled = false;
  }
}

$('#consoleSend').addEventListener('click', () => sendConsole());
$('#consoleClear').addEventListener('click', () => { $('#consoleOut').textContent = ''; });
$('#consoleShard').addEventListener('change', (e) => {
  consoleShard = e.target.value;
  consoleSeq = 0;
  $('#consoleOut').textContent = '';
  if ($('#tab-logs') && !$('#tab-logs').hidden) startConsole();
});
$$('.console-quick [data-cmd]').forEach(b => b.addEventListener('click', () => sendConsole(b.dataset.cmd)));
$('#consoleInput').addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    e.preventDefault();
    sendConsole();
    return;
  }
  if (!consoleHistory.length) return;
  if (e.key === 'ArrowUp') {
    e.preventDefault();
    consoleHistoryIdx = Math.max(0, consoleHistoryIdx - 1);
    $('#consoleInput').value = consoleHistory[consoleHistoryIdx];
  } else if (e.key === 'ArrowDown') {
    e.preventDefault();
    consoleHistoryIdx = Math.min(consoleHistory.length - 1, consoleHistoryIdx + 1);
    $('#consoleInput').value = consoleHistory[consoleHistoryIdx];
  }
});

/* ---- frp config ---- */

$('#saveConfig').addEventListener('click', async () => {
  if (current.kind !== 'frp') return;
  const btn = $('#saveConfig');
  btn.disabled = true;
  try {
    const res = await api(`/api/profiles/${current.id}/config`, {
      method: 'PUT',
      headers: { 'Content-Type': 'text/plain' },
      body: $('#configText').value,
    });
    const running = !!(state.profiles.find(p => p.id === current.id) || {}).running;
    if (res && res.reloadError) {
      banner('已保存，但热重载失败：' + res.reloadError);
    } else {
      banner('配置已保存并通过 frp 校验' + (running ? '，已热重载' : ''), true);
    }
    await refresh(false);
  } catch (err) {
    banner('保存失败：' + err.message);
  } finally {
    btn.disabled = false;
  }
});

/* ---- DST config ---- */

async function loadDstConfig(id) {
  const data = await api(`/api/dst/${id}/config`);
  dstConfigData = data;
  renderDstConfig(data);
}

function renderDstConfig(cfg) {
  const c = cfg.cluster;
  const gameModes = ['survival', 'endless', 'wilderness'];
  $('#dstConfigFields').innerHTML = `
    <section class="cfg-section">
      <h4>集群 cluster.ini</h4>
      <div class="row">
        <label>房间名 <input data-cluster="name" value="${esc(c.name)}"></label>
        <label>密码 <input data-cluster="password" value="${esc(c.password)}"></label>
        <label>语言 <input data-cluster="language" value="${esc(c.language)}"></label>
        <label>描述 <input data-cluster="description" value="${esc(c.description)}"></label>
        <label>游戏模式
          <select data-cluster="gameMode">
            ${gameModes.map(m => `<option value="${m}" ${m === c.gameMode ? 'selected' : ''}>${m}</option>`).join('')}
          </select>
        </label>
        <label>最大玩家 <input type="number" data-cluster="maxPlayers" min="1" max="64" value="${c.maxPlayers}"></label>
        <label>master_port <input type="number" data-cluster="masterPort" value="${c.masterPort}"></label>
        <label>cluster_key <input data-cluster="clusterKey" value="${esc(c.clusterKey)}"></label>
        <label class="check-label"><span>PVP</span><input type="checkbox" data-cluster="pvp" ${c.pvp ? 'checked' : ''}></label>
        <label class="check-label"><span>空服暂停</span><input type="checkbox" data-cluster="pauseWhenEmpty" ${c.pauseWhenEmpty ? 'checked' : ''}></label>
        <label class="check-label"><span>分片</span><input type="checkbox" data-cluster="shardEnabled" ${c.shardEnabled ? 'checked' : ''}></label>
        <label class="check-label"><span>控制台</span><input type="checkbox" data-cluster="consoleEnabled" ${c.consoleEnabled ? 'checked' : ''}></label>
      </div>
    </section>

    <section class="cfg-section">
      <h4>世界 server.ini（自动识别）</h4>
      <div class="world-grid">
        ${(cfg.shards || []).map(sh => `
          <div class="world-card" data-shard="${esc(sh.name)}">
            <div class="card-top"><strong>${esc(sh.name)}</strong>
              <span class="chip">${sh.isMaster ? '主世界' : '洞穴'}</span></div>
            <label>server_port <input type="number" data-shard-key="port" value="${sh.port}"></label>
            <label>master_server_port <input type="number" data-shard-key="masterServerPort" value="${sh.masterServerPort}"></label>
            <label>authentication_port <input type="number" data-shard-key="authPort" value="${sh.authPort}"></label>
            <label class="check-label"><span>is_master</span><input type="checkbox" data-shard-key="isMaster" ${sh.isMaster ? 'checked' : ''}></label>
          </div>`).join('')}
      </div>
    </section>

    <section class="cfg-section">
      <h4>cluster_token.txt</h4>
      <textarea class="short" data-text="token">${esc(cfg.token)}</textarea>
      <h4>adminlist.txt</h4>
      <textarea class="short" data-text="adminList">${esc(cfg.adminList)}</textarea>
      <div class="small muted mono">${(cfg.files || []).map(esc).join('<br>')}</div>
    </section>`;
}

function collectDstConfig() {
  const cfg = JSON.parse(JSON.stringify(dstConfigData));
  $$('#dstConfigFields [data-cluster]').forEach(el => {
    const key = el.dataset.cluster;
    cfg.cluster[key] = el.type === 'checkbox' ? el.checked
      : el.type === 'number' ? Number(el.value) : el.value;
  });
  $$('#dstConfigFields .world-card').forEach(card => {
    const sh = (cfg.shards || []).find(x => x.name === card.dataset.shard);
    if (!sh) return;
    $$('[data-shard-key]', card).forEach(el => {
      const key = el.dataset.shardKey;
      sh[key] = el.type === 'checkbox' ? el.checked
        : el.type === 'number' ? Number(el.value) : el.value;
    });
  });
  $$('#dstConfigFields [data-text]').forEach(el => { cfg[el.dataset.text] = el.value; });
  return cfg;
}

$('#saveDstConfig').addEventListener('click', async () => {
  if (current.kind !== 'dst' || !dstConfigData) return;
  const btn = $('#saveDstConfig');
  btn.disabled = true;
  try {
    const fresh = await api(`/api/dst/${current.id}/config`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(collectDstConfig()),
    });
    dstConfigData = fresh;
    renderDstConfig(fresh);
    banner('配置已写回集群目录', true);
  } catch (err) {
    banner('保存失败：' + err.message);
  } finally {
    btn.disabled = false;
  }
});

$('#dashLink').addEventListener('click', () => {
  const url = $('#dashLink').dataset.url;
  if (url) window.open(url, '_blank', 'noopener');
});

$('#closeDetail').addEventListener('click', closeDetail);

/* ---- dst mods ---- */

async function loadMods() {
  if (current.kind !== 'dst') return;
  try {
    modsData = await api(`/api/dst/${current.id}/mods`);
    renderMods(modsData);
  } catch (err) {
    $('#modsList').innerHTML = `<p class="small warn">${esc(err.message)}</p>`;
  }
}

function renderMods(data) {
  const wrap = $('#modsList');
  const shards = data.shards || [];
  const hasMaster = shards.includes('Master');
  const hasCaves = shards.includes('Caves');
  const warning = data.setupError
    ? `<p class="small warn">下载列表不可用：${esc(data.setupError)}</p>`
    : '';
  if (!(data.mods || []).length) {
    wrap.innerHTML = warning + '<p class="empty">还没有 Mod。用右上角“Mods”搜索并加入下载列表，或点“从存档同步 Mod”。</p>';
    updateModsSelCount();
    return;
  }
  wrap.innerHTML = warning + (data.mods || []).map(m => {
    const name = m.name || '未命名 Mod';
    return `<div class="mod-row">
      <div class="mod-info">
        <input type="checkbox" data-mod-sel="${esc(m.id)}" title="选择此 Mod">
        <strong title="${esc(name)}">${esc(name)}</strong>
        <span class="mono small muted">workshop-${esc(m.id)}</span>
        <span class="chip">${m.inSetup ? '下载列表 ✓' : '下载列表 ✗'}</span>
        <span class="chip ${m.downloaded ? '' : 'warn-chip'}">${m.downloaded ? '已下载' : '未下载'}</span>
      </div>
      <div class="actions">
        <label class="check-label"><span>Master</span><input type="checkbox" data-mod-enable="Master" data-id="${esc(m.id)}" ${m.masterEnabled ? 'checked' : ''} ${hasMaster ? '' : 'disabled'}></label>
        <label class="check-label"><span>Caves</span><input type="checkbox" data-mod-enable="Caves" data-id="${esc(m.id)}" ${m.cavesEnabled ? 'checked' : ''} ${hasCaves ? '' : 'disabled'}></label>
      </div>
    </div>`;
  }).join('');
  updateModsSelCount();
}

function modsSelectedIds() {
  return $$('#modsList [data-mod-sel]:checked').map(cb => cb.dataset.modSel);
}

function updateModsSelCount() {
  const boxes = $$('#modsList [data-mod-sel]');
  const n = boxes.filter(cb => cb.checked).length;
  const count = $('#modsSelCount');
  if (count) count.textContent = boxes.length ? `已选 ${n} / ${boxes.length}` : '';
  const all = $('#modsSelectAll');
  if (all) {
    all.checked = boxes.length > 0 && n === boxes.length;
    all.indeterminate = n > 0 && n < boxes.length;
  }
  const none = n === 0;
  $('#modsEnableSel').disabled = none;
  $('#modsDisableSel').disabled = none;
}

// targetShards keeps bulk writes inside the shards this cluster actually has.
function targetShards() {
  const avail = (modsData && modsData.shards) || [];
  const scope = $('#modsShardScope').value;
  const wanted = scope === 'both' ? ['Master', 'Caves'] : [scope];
  const picked = wanted.filter(s => !avail.length || avail.includes(s));
  return picked.length ? picked : avail;
}

async function applyModsBatch(enabled) {
  const ids = modsSelectedIds();
  if (!ids.length) { banner('先勾选要批量处理的 Mod'); return; }
  const shards = targetShards();
  if (!shards.length) { banner('没有可写入的分片'); return; }
  const buttons = [$('#modsEnableSel'), $('#modsDisableSel')];
  buttons.forEach(b => b.disabled = true);
  banner(`正在为 ${ids.length} 个 Mod 写入 ${shards.join('/')}…`);
  try {
    modsData = await api(`/api/dst/${current.id}/mods`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids, enabled, shards }),
    });
    renderMods(modsData);
    banner(`已${enabled ? '启用' : '禁用'} ${ids.length} 个 Mod（${shards.join('/')}），重启服务器后生效`, true);
  } catch (err) {
    banner('批量失败：' + err.message);
    buttons.forEach(b => b.disabled = false);
  }
}

$('#modsList').addEventListener('change', async (e) => {
  if (current.kind !== 'dst') return;
  const sel = e.target.closest('[data-mod-sel]');
  if (sel) {
    updateModsSelCount();
    return;
  }
  const cb = e.target.closest('[data-mod-enable]');
  if (!cb) return;
  const id = cb.dataset.id;
  const shard = cb.dataset.modEnable;
  cb.disabled = true;
  try {
    await api(`/api/dst/${current.id}/mods/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled: cb.checked, shards: [shard] }),
    });
    await loadMods();
    banner('已保存，重启服务器后生效', true);
  } catch (err) {
    cb.checked = !cb.checked;
    banner(err.message);
  } finally {
    cb.disabled = false;
  }
});

$('#modsSelectAll').addEventListener('change', (e) => {
  $$('#modsList [data-mod-sel]').forEach(cb => cb.checked = e.target.checked);
  updateModsSelCount();
});
$('#modsEnableSel').addEventListener('click', () => applyModsBatch(true));
$('#modsDisableSel').addEventListener('click', () => applyModsBatch(false));

// The 存档 (shard modoverrides.lua + the world save's modindex) is the source of
// truth for which mods a world needs; the panel also does this on register and
// before every start, the button just makes it visible.
async function syncModsFromSave() {
  if (current.kind !== 'dst') return;
  const btn = $('#modsSyncSave');
  btn.disabled = true;
  banner('正在扫描存档里的 Mod…');
  try {
    const res = await api(`/api/dst/${current.id}/mods/sync`, { method: 'POST' });
    modsData = res.mods;
    renderMods(modsData);
    const addedSetup = (res.addedSetup || []).length;
    const addedOverrides = Object.values(res.addedOverrides || {}).reduce((n, ids) => n + ids.length, 0);
    let msg;
    if (addedSetup || addedOverrides) {
      msg = `已从存档同步：下载列表 +${addedSetup}，分片启用 +${addedOverrides}，重启服务器后生效`;
    } else if (!res.found) {
      msg = '存档里没有找到 Mod 记录';
    } else {
      msg = `存档里的 ${res.found} 个 Mod 都已经在下载列表和分片配置里`;
    }
    const warn = (res.warnings || [])[0];
    banner(warn ? `${msg}（${warn}）` : msg, !warn);
  } catch (err) {
    banner('同步失败：' + err.message);
  } finally {
    btn.disabled = false;
  }
}

$('#modsSyncSave').addEventListener('click', syncModsFromSave);

/* ---- global mods / Steam workshop ---- */

let globalMods = null;
let modSearchResults = [];

async function loadGlobalMods() {
  try {
    globalMods = await api('/api/mods/setup');
    renderSetupList();
    renderSearchResults();
  } catch (err) {
    $('#modSetupList').innerHTML = `<p class="small warn">${esc(err.message)}</p>`;
  }
}

function renderSetupList() {
  const wrap = $('#modSetupList');
  if (!globalMods) return;
  $('#modSetupPath').textContent = globalMods.setupPath || '';
  const err = globalMods.error ? `<p class="small warn">${esc(globalMods.error)}</p>` : '';
  if (!(globalMods.mods || []).length) {
    wrap.innerHTML = err + '<p class="empty">下载列表为空</p>';
    return;
  }
  wrap.innerHTML = err + globalMods.mods.map(m => `
    <div class="mod-row">
      <div class="mod-info">
        <strong>${esc(m.name || m.id)}</strong>
        <span class="mono small muted">${esc(m.id)}</span>
        <span class="chip">${m.downloaded ? '已下载' : '未下载'}</span>
      </div>
      <div class="actions"><button class="ghost danger" data-setup-del="${esc(m.id)}">移出</button></div>
    </div>`).join('');
}

function renderSearchResults() {
  const wrap = $('#modSearchResults');
  if (!modSearchResults.length) {
    wrap.innerHTML = wrap.dataset.searched === '1' ? '<p class="empty">没有结果</p>' : '';
    return;
  }
  const added = new Set((globalMods?.mods || []).map(m => m.id));
  wrap.innerHTML = modSearchResults.map(r => `
    <div class="mod-row">
      <div class="mod-info">
        <strong title="${esc(r.title)}">${esc(r.title)}</strong>
        <span class="mono small muted">${esc(r.id)}</span>
        ${r.size ? `<span class="chip">${(r.size / 1048576).toFixed(1)} MB</span>` : ''}
        ${r.subscriptions ? `<span class="chip">${r.subscriptions} 订阅</span>` : ''}
      </div>
      <div class="actions">
        <a class="hint" href="${esc(r.url)}" target="_blank" rel="noopener">工坊</a>
        <button class="${added.has(r.id) ? 'ghost' : 'primary'}" data-setup-add="${esc(r.id)}" data-name="${esc(r.title)}" ${added.has(r.id) ? 'disabled' : ''}>${added.has(r.id) ? '已添加' : '添加'}</button>
      </div>
    </div>`).join('');
}

async function doModSearch(q) {
  const wrap = $('#modSearchResults');
  wrap.dataset.searched = '0';
  wrap.textContent = '搜索中…';
  try {
    const data = await api('/api/mods/search?q=' + encodeURIComponent(q));
    modSearchResults = data.results || [];
    wrap.dataset.searched = '1';
    renderSearchResults();
  } catch (err) {
    wrap.innerHTML = `<p class="small warn">${esc(err.message)}</p>`;
  }
}

async function addSetupMod(id, name) {
  try {
    globalMods = await api('/api/mods/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ workshopID: id, name }),
    });
    renderSetupList();
    renderSearchResults();
    if (current.kind === 'dst' && !$('#tab-mods').hidden) await loadMods();
    banner('已加入下载列表，服务器启动时下载', true);
  } catch (err) {
    banner('添加失败：' + err.message);
  }
}

async function removeSetupMod(id) {
  globalMods = await api(`/api/mods/setup/${id}`, { method: 'DELETE' });
  renderSetupList();
  renderSearchResults();
  if (current.kind === 'dst' && !$('#tab-mods').hidden) await loadMods();
  banner('已移出下载列表', true);
}

$('#globalModsDialog').addEventListener('click', async (e) => {
  const add = e.target.closest('[data-setup-add]');
  if (add) {
    await addSetupMod(add.dataset.setupAdd, add.dataset.name);
    return;
  }
  const del = e.target.closest('[data-setup-del]');
  if (del) {
    if (!confirm(`把 ${del.dataset.setupDel} 移出下载列表？`)) return;
    try {
      await removeSetupMod(del.dataset.setupDel);
    } catch (err) {
      banner(err.message);
    }
  }
});

$('#modsBtn').addEventListener('click', async () => {
  $('#globalModsDialog').showModal();
  await loadSettings();
  await loadGlobalMods();
});

$('#closeGlobalMods').addEventListener('click', () => $('#globalModsDialog').close());
$('#modSearchBtn').addEventListener('click', () => doModSearch($('#modSearch').value.trim()));
$('#modTrendingBtn').addEventListener('click', () => {
  $('#modSearch').value = '';
  doModSearch('');
});
$('#modSearch').addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    e.preventDefault();
    doModSearch($('#modSearch').value.trim());
  }
});
$('#manualModAdd').addEventListener('click', async () => {
  const id = $('#manualModId').value.trim();
  if (!id) return;
  await addSetupMod(id, $('#manualModName').value.trim());
  $('#manualModId').value = '';
  $('#manualModName').value = '';
});

/* ---- create dialog ---- */

/* ---- dst create defaults & port conflict hints ---- */

let dstPorts = [];

async function loadDSTPorts() {
  try {
    const data = await api('/api/dst/ports');
    dstPorts = data.ports || [];
  } catch {
    dstPorts = [];
  }
}

// fillDstDefaults mirrors the server-side fallbacks so the user sees the value
// a blank field will actually get.
async function fillDstDefaults() {
  const el = $('#createForm').elements;
  const root = state.root ? `${state.root}/DoNotStarveTogether` : '数据目录/DoNotStarveTogether';
  el.root.placeholder = `留空用 ${root}`;
  $('#dstDefaultRootHint').textContent = root;
  const used = new Set((state.dst || []).map(d => d.name));
  let n = 1;
  while (used.has(`服务器${n}`)) n += 1;
  el.newName.placeholder = `留空自动命名为 服务器${n}`;
  await loadDSTPorts();
  checkDstPorts();
}

function dstPortFields() {
  const el = $('#createForm').elements;
  const cavesOn = el.enableCaves.checked;
  return [
    { label: 'Master 端口', input: el.masterPort, value: Number(el.masterPort.value), on: true },
    { label: 'Caves 端口', input: el.cavesPort, value: Number(el.cavesPort.value), on: cavesOn },
    { label: 'master_port', input: el.shardPort, value: Number(el.shardPort.value), on: true },
  ];
}

// checkDstPorts only paints warnings; creating is never blocked by them.
function checkDstPorts() {
  const warn = $('#dstPortWarn');
  const fields = dstPortFields();
  fields.forEach(f => f.input.classList.remove('port-conflict'));
  if (dstMode !== 'new') {
    warn.hidden = true;
    warn.textContent = '';
    return;
  }
  const msgs = new Set();
  const active = fields.filter(f => f.on && Number.isInteger(f.value) && f.value > 0);
  for (let i = 0; i < active.length; i += 1) {
    for (let j = i + 1; j < active.length; j += 1) {
      if (active[i].value === active[j].value) {
        active[i].input.classList.add('port-conflict');
        active[j].input.classList.add('port-conflict');
        msgs.add(`${active[i].label} 与 ${active[j].label} 都是 ${active[i].value}`);
      }
    }
  }
  active.forEach(f => {
    const hit = dstPorts.find(u => u.port === f.value);
    if (hit) {
      f.input.classList.add('port-conflict');
      msgs.add(`${f.label} ${f.value} 已被「${hit.who} · ${hit.what}」使用`);
    }
  });
  warn.textContent = msgs.size ? `端口重复（不影响创建，可稍后修改）：${[...msgs].join('；')}` : '';
  warn.hidden = msgs.size === 0;
}

function markRequired(root) {
  $$('[required]', root).forEach(el => { el.dataset.required = '1'; });
}

function setRequired(root, on) {
  $$('[data-required="1"]', root).forEach(el => { el.required = on; });
}

function setDstMode(mode) {
  dstMode = mode;
  $$('.mode[data-dst-mode]').forEach(b => b.classList.toggle('active', b.dataset.dstMode === mode));
  $('#dstExisting').hidden = mode !== 'existing';
  $('#dstNew').hidden = mode !== 'new';
  setRequired($('#dstExisting'), mode === 'existing');
  setRequired($('#dstNew'), mode === 'new');
  checkDstPorts();
}

function setFrpMode(mode) {
  frpMode = mode;
  $$('.mode[data-frp-mode]').forEach(b => b.classList.toggle('active', b.dataset.frpMode === mode));
  $('#frpForm').hidden = mode !== 'form';
  $('#frpImport').hidden = mode !== 'import';
  // Importing may leave 名称 blank (the panel derives it); the form cannot.
  $('#createForm').elements.name.required = mode === 'form';
  showImportWarn('');
}

function showImportWarn(text) {
  const el = $('#importWarn');
  el.textContent = text;
  el.hidden = !text;
}

$('#importFile').addEventListener('change', async (e) => {
  const file = e.target.files && e.target.files[0];
  if (!file) return;
  if (file.size > 512 * 1024) {
    showImportWarn(`文件过大（${Math.round(file.size / 1024)}KB，上限 512KB）`);
    e.target.value = '';
    return;
  }
  const text = await file.text();
  $('#importText').value = text;
  showImportWarn('');
  const nameInput = $('#createForm').elements.name;
  if (!nameInput.value.trim()) {
    nameInput.placeholder = `留空用 ${file.name.replace(/\.[^.]+$/, '')}`;
  }
});

function openCreate() {
  $('#createTitle').textContent = view === 'frp' ? '新建 frp 实例' : '新建 DST 服务器';
  $('#frpFields').hidden = view !== 'frp';
  $('#dstFields').hidden = view !== 'dst';
  setRequired($('#frpFields'), view === 'frp');
  if (view === 'dst') {
    setDstMode(dstMode);
  } else {
    setRequired($('#dstExisting'), false);
    setRequired($('#dstNew'), false);
  }
  if (view === 'frp') setFrpMode(frpMode);
  $('#createHint').textContent = '';
  $('#dstPortWarn').hidden = true;
  $('#createDialog').showModal();
  if (view === 'dst' && dstMode === 'new') fillDstDefaults();
}

function addProxyRow() {
  const row = $('#proxyRow').content.firstElementChild.cloneNode(true);
  $('.p-type', row).addEventListener('change', () => syncProxyRow(row));
  $('.remove', row).addEventListener('click', () => row.remove());
  syncProxyRow(row);
  $('#proxies').append(row);
}

function syncProxyRow(row) {
  const type = $('.p-type', row).value;
  $('.p-remote', row).hidden = !(type === 'tcp' || type === 'udp');
  $('.p-domains', row).hidden = !(type === 'http' || type === 'https' || type === 'tcpmux');
  $('.p-secret', row).hidden = !(type === 'stcp' || type === 'xtcp' || type === 'sudp');
}

function proxyPayload() {
  return $$('#proxies .proxy-row').map(row => {
    const type = $('.p-type', row).value;
    const item = {
      name: $('.p-name', row).value.trim(),
      type,
      localIP: $('.p-ip', row).value.trim() || '127.0.0.1',
      localPort: Number($('.p-local', row).value) || 0,
    };
    if (type === 'tcp' || type === 'udp') {
      item.remotePort = Number($('.p-remote', row).value) || 0;
    }
    if (type === 'http' || type === 'https' || type === 'tcpmux') {
      item.customDomains = $('.p-domains', row).value.split(',').map(s => s.trim()).filter(Boolean);
    }
    if (type === 'stcp' || type === 'xtcp' || type === 'sudp') {
      item.secretKey = $('.p-secret', row).value.trim();
    }
    return item;
  }).filter(p => p.name);
}

function parsePorts(text) {
  return text.split(/[,\s]+/).map(s => s.trim()).filter(Boolean).map(s => {
    const [a, b] = s.split('-').map(Number);
    return b === undefined ? { single: a } : { start: a, end: b };
  });
}

$('#createForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  const form = e.target;
  const el = form.elements;
  try {
    $('#createHint').textContent = '创建中…';
    let created;
    let warnings = [];
    if (view === 'frp' && frpMode === 'import') {
      const content = $('#importText').value;
      if (!content.trim()) {
        showImportWarn('先粘贴 TOML 内容，或选择一个 .toml 文件');
        $('#createHint').textContent = '';
        return;
      }
      const file = $('#importFile').files[0];
      created = await api('/api/profiles/import', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: el.name.value.trim(),
          kind: el.kind.value,
          fileName: file ? file.name : '',
          content,
          fillWebServer: $('#importFillWeb').checked,
        }),
      });
      warnings = (created && created.warnings) || [];
    } else if (view === 'frp') {
      const body = { name: el.name.value.trim(), kind: el.kind.value };
      if (el.kind.value === 'client') {
        body.client = {
          serverAddr: el.serverAddr.value.trim(),
          serverPort: Number(el.serverPort.value),
          token: el.token.value,
          webPort: Number(el.webPort.value),
          webUser: 'admin',
          webPass: el.webPass.value,
          proxies: proxyPayload(),
        };
      } else {
        body.server = {
          bindPort: Number(el.bindPort.value),
          token: el.tokenS.value,
          webPort: Number(el.webPortS.value),
          webUser: 'admin',
          webPass: el.webPassS.value,
          allowPorts: parsePorts(el.allowPorts.value),
        };
      }
      created = await api('/api/profiles', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
    } else {
      let body;
      if (dstMode === 'existing') {
        body = {
          mode: 'existing',
          name: el.dstName.value.trim(),
          clusterDir: el.clusterDir.value.trim(),
        };
      } else {
        body = {
          mode: 'new',
          name: el.newName.value.trim(),
          root: el.root.value.trim(),
          clusterName: el.clusterName.value.trim(),
          token: el.newToken.value,
          gameMode: el.gameMode.value,
          maxPlayers: Number(el.maxPlayers.value),
          pvp: el.pvp.checked,
          password: el.password.value,
          masterPort: Number(el.masterPort.value),
          cavesPort: Number(el.cavesPort.value),
          shardPort: Number(el.shardPort.value),
          enableCaves: el.enableCaves.checked,
        };
      }
      created = await api('/api/dst', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
    }
    $('#createDialog').close();
    await refresh();
    await openDetail(view === 'frp' ? 'frp' : 'dst', created.id);
    if (warnings.length) banner('已导入，但有提示：' + warnings.join('；'), true);
    if (frpMode === 'import') {
      $('#importText').value = '';
      $('#importFile').value = '';
    }
  } catch (err) {
    $('#createHint').textContent = '';
    banner('创建失败：' + err.message);
    if (view === 'frp' && frpMode === 'import') showImportWarn(err.message);
  }
});

$('#newBtn').addEventListener('click', openCreate);

$$('.mode[data-frp-mode]').forEach(b => b.addEventListener('click', () => setFrpMode(b.dataset.frpMode)));

['masterPort', 'cavesPort', 'shardPort', 'enableCaves'].forEach(name => {
  const input = $('#createForm').elements[name];
  input.addEventListener('input', checkDstPorts);
  input.addEventListener('change', checkDstPorts);
});
$$('.mode[data-dst-mode]').forEach(btn => btn.addEventListener('click', () => {
  if (btn.dataset.dstMode === 'new') fillDstDefaults();
}));
$('#closeCreate').addEventListener('click', () => $('#createDialog').close());
$('#addProxy').addEventListener('click', addProxyRow);
$$('.mode[data-dst-mode]').forEach(b => b.addEventListener('click', () => setDstMode(b.dataset.dstMode)));

$('#kind').addEventListener('change', () => {
  const client = $('#kind').value === 'client';
  $('#clientFields').hidden = !client;
  $('#serverFields').hidden = client;
});

/* ---- steamcmd ---- */

// applySteamDefault surfaces the panel fallback directory (<data>/steamcmd) so a
// first-time user can download SteamCMD without typing a path.
function applySteamDefault(s) {
  const def = s && s.defaultSteamcmdDir;
  if (!def) return;
  const bar = $('#steamcmdDir');
  if (bar) bar.title = '留空则使用默认目录：' + def;
  const set = $('#setSteamcmd');
  if (set) set.placeholder = def;
  const out = $('#setSteamcmdDefault');
  if (out) out.textContent = '（当前默认：' + def + '）';
}

async function loadSettings() {
  try {
    const s = await api('/api/settings');
    applySteamDefault(s);
    const input = $('#steamcmdDir');
    if (document.activeElement !== input) input.value = s.steamcmdDir || '';
  } catch (err) {
    banner(err.message);
  }
}

/* ---- global settings ---- */

let settingsData = null;

function fillSettings() {
  if (!settingsData) return;
  applySteamDefault(settingsData);
  if (document.activeElement !== $('#setListen')) $('#setListen').value = settingsData.listen || '';
  const steamInput = $('#setSteamcmd');
  if (document.activeElement !== steamInput) steamInput.value = settingsData.steamcmdDir || '';
  $('#setAutoOpen').checked = !!settingsData.autoOpen;
  const launch = $('#setAutoLaunch');
  launch.checked = !!settingsData.autoLaunch;
  launch.disabled = !settingsData.autostartSupported;
  const state = $('#setAutostartState');
  if (!settingsData.autostartSupported) {
    state.textContent = settingsData.autostartError || '当前系统不支持自动配置';
  } else {
    state.textContent = settingsData.autostartApplied ? '已注册' : '未注册';
  }
  $('#setAutostartHint').textContent = settingsData.autostartCommand
    ? '启动命令：' + settingsData.autostartCommand
    : 'Windows 写入当前用户注册表 Run 项；Linux 写入 systemd 服务（root 用系统服务，普通用户用用户服务）。';
  renderSettingsInstances();
}

function renderSettingsInstances() {
  const wrap = $('#setInstances');
  const rows = [];
  (state.profiles || []).forEach(p => rows.push({
    kind: 'frp', id: p.id, name: p.name, sub: p.kind === 'server' ? 'frps' : 'frpc', autoStart: p.autoStart,
  }));
  (state.dst || []).forEach(p => rows.push({
    kind: 'dst', id: p.id, name: p.name, sub: 'DST', autoStart: p.autoStart,
  }));
  if (!rows.length) {
    wrap.innerHTML = '<p class="empty">还没有实例，先新建 frp 实例或 DST 服务器。</p>';
    return;
  }
  wrap.innerHTML = rows.map(r => `<div class="mod-row">
    <div class="mod-info">
      <strong title="${esc(r.name)}">${esc(r.name)}</strong>
      <span class="chip">${esc(r.sub)}</span>
      <span class="mono small muted">${esc(r.id)}</span>
    </div>
    <div class="actions">
      <label class="check-label"><span>自启</span><input type="checkbox" data-autostart="${esc(r.kind)}:${esc(r.id)}" ${r.autoStart ? 'checked' : ''}></label>
    </div>
  </div>`).join('');
}

async function openSettings() {
  $('#settingsDialog').showModal();
  try {
    settingsData = await api('/api/settings');
    await refresh(false);
    fillSettings();
  } catch (err) {
    banner(err.message);
  }
}

$('#settingsBtn').addEventListener('click', openSettings);
$('#closeSettings').addEventListener('click', () => $('#settingsDialog').close());
$('#saveSettings').addEventListener('click', async () => {
  const btn = $('#saveSettings');
  btn.disabled = true;
  $('#settingsHint').textContent = '保存中…';
  try {
    settingsData = await api('/api/settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        listen: $('#setListen').value.trim(),
        steamcmdDir: $('#setSteamcmd').value.trim(),
        autoOpen: $('#setAutoOpen').checked,
        autoLaunch: $('#setAutoLaunch').checked,
      }),
    });
    fillSettings();
    await refresh(false);
    $('#settingsHint').textContent = '已保存';
    banner('全局设置已保存', true);
  } catch (err) {
    $('#settingsHint').textContent = '';
    banner('保存失败：' + err.message);
  } finally {
    btn.disabled = false;
  }
});

// Instance-level auto-start: the panel registers once with the OS, then starts
// exactly these instances when it comes up.
$('#setInstances').addEventListener('change', async (e) => {
  const cb = e.target.closest('[data-autostart]');
  if (!cb) return;
  const [kind, id] = cb.dataset.autostart.split(':');
  cb.disabled = true;
  try {
    const base = kind === 'frp' ? `/api/profiles/${id}/autostart` : `/api/dst/${id}/autostart`;
    await api(base, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled: cb.checked }),
    });
    await refresh(false);
    banner(cb.checked ? `${id} 已设为随面板自启` : `${id} 已取消自启`, true);
  } catch (err) {
    cb.checked = !cb.checked;
    banner(err.message);
  } finally {
    cb.disabled = false;
  }
});

async function loadSteamStatus() {
  if (view !== 'dst' || stopped || steamDownloading) return;
  try {
    const st = await api('/api/steamcmd/status');
    const status = $('#steamStatus');
    status.className = 'hint';
    status.title = '';
    if (st.running) {
      steamLogDismissed = false;
      const stage = st.phase || '更新';
      const label = st.rounds && st.round > 0 ? `第 ${st.round}/${st.rounds} 轮 ${stage}` : stage;
      status.textContent = `${label}中… ${st.elapsed || 0}s`;
      status.classList.add('warn');
      status.title = '下载/校验中，steamcmd 会自动断点续传';
    } else if (st.success) {
      status.classList.add('ok-text');
      if (steamLogDismissed) {
        status.textContent = '更新完成，服务端已就绪';
      } else {
        status.textContent = '更新完成，服务端已就绪（点击关闭日志）';
        status.classList.add('clickable');
        status.title = '点击关闭日志窗口';
      }
    } else if (st.error) {
      status.textContent = st.error;
      status.classList.add('warn');
    } else if (st.serverFound) {
      status.textContent = '服务端已找到';
    } else if (st.steamcmdError) {
      status.textContent = st.steamcmdError;
      status.classList.add('warn');
    } else if (st.serverError) {
      status.textContent = st.serverError;
      status.classList.add('warn');
    } else {
      status.textContent = '';
    }

    const log = $('#steamLog');
    const lines = st.lines || [];
    if (lines.length && !steamLogDismissed) {
      const wasHidden = log.hidden;
      log.hidden = false;
      log.textContent = lines.join('\n');
      // Follow the tail unless the user scrolled up to read older output.
      if (steamLogFollow || wasHidden) log.scrollTop = log.scrollHeight;
    } else if (steamLogDismissed) {
      log.hidden = true;
    }
    if (!st.running && steamBusy) {
      steamBusy = false;
      await refresh(false);
    }
  } catch {
    // panel may be shutting down
  }
}

$('#saveSteamcmd').addEventListener('click', async () => {
  try {
    const s = await api('/api/settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ steamcmdDir: $('#steamcmdDir').value.trim() }),
    });
    applySteamDefault(s);
    const input = $('#steamcmdDir');
    input.value = s.steamcmdDir || '';
    banner('steamcmd 目录已保存：' + input.value, true);
    await loadSteamStatus();
  } catch (err) {
    banner(err.message);
  }
});

$('#steamStatus').addEventListener('click', async () => {
  const status = $('#steamStatus');
  if (!status.classList.contains('clickable')) return;
  try {
    await api('/api/steamcmd/clear', { method: 'POST' });
  } catch (err) {
    banner(err.message);
    return;
  }
  steamLogDismissed = true;
  $('#steamLog').hidden = true;
  status.classList.remove('clickable');
  status.title = '';
  status.textContent = '更新完成，服务端已就绪';
});

$('#downloadSteamcmd').addEventListener('click', async () => {
  // A blank field is fine: the panel installs into <data>/steamcmd.
  const dir = $('#steamcmdDir').value.trim();
  const btn = $('#downloadSteamcmd');
  const status = $('#steamStatus');
  btn.disabled = true;
  steamDownloading = true;
  status.className = 'hint warn';
  status.textContent = '下载 steamcmd…';
  try {
    const res = await api('/api/steamcmd/install', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dir }),
    });
    const text = res.already ? 'steamcmd 已存在，未重复下载' : 'steamcmd 下载完成，点「更新服务端」开始下载 DST 服务端';
    banner(text + '：' + (res.steamcmdDir || dir), true);
    await loadSettings();
  } catch (err) {
    banner('下载失败：' + err.message);
  } finally {
    steamDownloading = false;
    btn.disabled = false;
    await loadSteamStatus();
  }
});

// A manual scroll decides whether the pane keeps following the tail.
$('#steamLog').addEventListener('scroll', () => {
  const log = $('#steamLog');
  steamLogFollow = log.scrollTop + log.clientHeight >= log.scrollHeight - 30;
});

$('#updateSteamcmd').addEventListener('click', async () => {
  if (!confirm('将运行 steamcmd 更新 343050（未安装会自动下载服务端，可能较久，期间请勿关闭），继续？')) return;
  try {
    steamBusy = true;
    steamLogDismissed = false;
    steamLogFollow = true;
    $('#steamLog').hidden = false;
    $('#steamLog').textContent = '等待 steamcmd 启动...';
    await api('/api/steamcmd/update', { method: 'POST' });
    await loadSteamStatus();
  } catch (err) {
    steamBusy = false;
    banner(err.message);
  }
});

$('#quitPanel').addEventListener('click', async () => {
  if (!confirm('退出面板会停止所有正在运行的实例，确定？')) return;
  stopped = true;
  clearInterval(refreshTimer);
  clearInterval(steamTimer);
  stopLogs();
  stopConsole();
  try {
    await api('/api/quit', { method: 'POST' });
  } catch {
    // server may close the connection right after replying
  }
  banner('面板已退出，所有实例已停止，可以关闭此页面。', true);
  $$('button').forEach(b => { b.disabled = true; });
});

function randomPass() {
  const chars = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789';
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return [...bytes].map(v => chars[v % chars.length]).join('');
}

markRequired($('#frpFields'));
markRequired($('#dstFields'));
setRequired($('#dstFields'), false);
$('#webPass').value = randomPass();
$('#webPassS').value = randomPass();
addProxyRow();
refresh();
loadSettings();
const refreshTimer = setInterval(() => refresh(false), 4000);
const steamTimer = setInterval(loadSteamStatus, 2000);
