// games.js — Minecraft / Terraria server management.
// Runs after app.js; patches existing globals to add game views.
(() => {
  const _switchView = switchView;
  const _renderList = renderList;
  const _openCreate = openCreate;

  window.gameKind = '';
  window.gameList = [];

  window.switchView = function (next) {
    if (next === 'minecraft' || next === 'terraria') {
      window.gameKind = next;
      view = next;
      $$('.nav-item').forEach(b => b.classList.toggle('active', b.dataset.view === next));
      $('#viewTitle').textContent = next === 'minecraft' ? 'Minecraft 服务器' : 'Terraria 服务器';
      $('#viewHint').textContent = '管理 ' + (next === 'minecraft' ? 'Java 版' : 'Terraria') + ' 服务端进程、配置与控制台';
      $('#newBtn').textContent = `+ 新建 ${next === 'minecraft' ? 'Minecraft' : 'Terraria'} 服务器`;
      $('#steamBar').hidden = true; $('#javaBar').hidden = next !== 'minecraft'; $('#modsBtn').hidden = true;
      closeDetail(); renderList(); loadGameList();
      return;
    }
    _switchView(next);
    // Clean up bars that belong to other views.
    $('#javaBar').hidden = next !== 'minecraft';
    $('#steamBar').hidden = next !== 'dst';
  };

  window.renderList = function () {
    if (view !== 'minecraft' && view !== 'terraria') { _renderList(); return; }
    const wrap = $('#list');
    const items = window.gameList;
    const label = view === 'minecraft' ? 'Minecraft' : 'Terraria';
    if (!items.length) { wrap.innerHTML = `<p class="empty">还没有 ${label} 服务器，点右上角新建。</p>`; return; }
    wrap.innerHTML = items.map(gameCard).join('');
  };

  window.openCreate = function () {
    if (view !== 'minecraft' && view !== 'terraria') { $('#gameFields').hidden = true; _openCreate(); return; }
    window.gameKind = view;
    $('#createTitle').textContent = `新建 ${view === 'minecraft' ? 'Minecraft' : 'Terraria'} 服务器`;
    $('#frpFields').hidden = true; $('#dstFields').hidden = true; $('#gameFields').hidden = false;
    setRequired($('#frpFields'), false); setRequired($('#dstFields'), false);
    $('#createForm').elements.gameName.required = true;
    $('#gameCreateHint').textContent = ''; $('#createHint').textContent = '';
    $('#createDialog').showModal();
  };

  function gameCard(p) {
    const meta = [esc(p.id), p.running ? 'pid ' + p.pid : '', p.port ? 'port ' + p.port : ''].filter(Boolean).join(' · ');
    return `<article class="card"><div class="card-top"><span class="dot ${p.running ? 'on' : ''}"></span><strong title="${esc(p.name)}">${esc(p.name)}</strong><span class="chip">${p.kind === 'minecraft' ? 'MC' : 'TR'}</span>${p.autoStart ? '<span class="chip">自启</span>' : ''}</div><div class="small muted">${meta}</div><div class="small muted mono ellipsis" title="${esc(p.gameDir)}">${esc(p.gameDir)}</div><div class="card-actions">${p.running ? `<button class="ghost" data-act="stop" data-kind="game" data-id="${esc(p.id)}">停止</button><button class="ghost" data-act="restart" data-kind="game" data-id="${esc(p.id)}">重启</button>` : `<button class="primary" data-act="start" data-kind="game" data-id="${esc(p.id)}">启动</button>`}<button class="ghost" data-act="detail" data-kind="game" data-id="${esc(p.id)}">详情</button><button class="ghost danger" data-act="delete" data-kind="game" data-id="${esc(p.id)}">删除</button></div></article>`;
  }

  window.loadGameList = async function () {
    if (!window.gameKind) return;
    try { window.gameList = await api(`/api/games/${window.gameKind}`); window.renderList(); }
    catch (err) { banner('加载失败：' + err.message); }
  };

  // Intercept form submit for game creation
  $('#createForm').addEventListener('submit', async (e) => {
    if (view !== 'minecraft' && view !== 'terraria') return;
    e.preventDefault(); e.stopImmediatePropagation();
    const el = e.target.elements;
    const name = el.gameName.value.trim();
    if (!name) { $('#gameCreateHint').textContent = '请填写服务器名称'; return; }
    $('#gameCreateHint').textContent = '创建中…';
    try {
      const created = await api(`/api/games/${window.gameKind}`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, dir: el.gameDir.value.trim(), javaPath: el.gameJava ? el.gameJava.value.trim() : '' }),
      });
      $('#createDialog').close();
      await loadGameList();
      await openGameDetail(created.id);
    } catch (err) { $('#gameCreateHint').textContent = ''; banner('创建失败：' + err.message); }
  });

window.openGameDetail = async function (id) {
    const item = window.gameList.find(x => x.id === id);
    if (!item) return;
    current = { kind: 'game', id, gameKind: item.kind };
    $('#placeholder').hidden = true; $('#detail').hidden = false;
    $('#detailTitle').textContent = item.name || id;
    $('#detailSub').textContent = item.gameDir || '';
    $('#dashLink').hidden = true; $('#frpConfig').hidden = true; $('#dstConfig').hidden = true;
    $('#dstConsole').hidden = true; $('#modsList').innerHTML = '';
    buildGameTabs(item); switchTab('status'); await loadGameStatus(id);
  };

  function buildGameTabs(item) {
    $('#tabs').innerHTML = [['status','状态'],['config','配置'],['logs','日志'],['console','控制台']]
      .map(([id,label],i) => `<button class="tab ${i===0?'active':''}" data-tab="${id}">${label}</button>`).join('');
    $$('.tab').forEach(t => t.addEventListener('click', () => switchTab(t.dataset.tab)));
  }

  async function loadGameStatus(id) {
    if (current.kind !== 'game') return;
    try {
      const st = await api(`/api/games/${current.gameKind}/${current.id}/status`);
      $('#statusText').textContent = JSON.stringify(st, null, 2);
    } catch (err) { $('#statusText').textContent = err.message; }
  }

  // config
  window.gameConfigData = null;
  async function loadGameConfig(id) {
    if (current.kind !== 'game') return;
    try {
      window.gameConfigData = await api(`/api/games/${current.gameKind}/${current.id}/config`);
      $('#configText').value = Object.entries(window.gameConfigData).map(([k,v]) => `${k} = ${v}`).join('\n');
      $('#configPath').textContent = '';
      $('#saveConfig').onclick = async () => {
        const obj = {};
        $('#configText').value.split('\n').forEach(line => {
          const idx = line.indexOf('=');
          if (idx > 0) obj[line.slice(0,idx).trim()] = line.slice(idx+1).trim();
        });
        try {
          await api(`/api/games/${current.gameKind}/${current.id}/config`, {
            method: 'PUT', headers: {'Content-Type':'application/json'}, body: JSON.stringify(obj),
          });
          banner('配置已保存', true);
        } catch (err) { banner('保存失败：' + err.message); }
      };
      $('#frpConfig').hidden = false;
    } catch (err) { banner('读取配置失败：' + err.message); }
  }

  // switchTab patch for game detail
  const _switchTab = switchTab;
  window.switchTab = function (name) {
    if (current.kind !== 'game') { _switchTab(name); return; }
    $$('.tab').forEach(t => t.classList.toggle('active', t.dataset.tab === name));
    ['config','logs','status','console'].forEach(id => { const el = $('#tab-'+id); if (el) el.hidden = id !== name; });
    saveLogView(); stopLogs(); stopConsole();
    if (name === 'logs') startGameLogs();
    if (name === 'status') loadGameStatus(current.id);
    if (name === 'config') loadGameConfig(current.id);
    if (name === 'console') startGameConsole();
  };

  // logs
  let gameLogOff = 0;
  function startGameLogs() { stopLogs(); gameLogOff = 0; loadGameLogs(); logTimer = setInterval(loadGameLogs, 1500); }
  async function loadGameLogs() {
    if (current.kind !== 'game') return;
    try {
      const d = await api(`/api/games/${current.gameKind}/${current.id}/logs?offset=${gameLogOff}`);
      if (d.reset) $('#logText').textContent = '';
      if (d.lines && d.lines.length) { $('#logText').textContent += d.lines.join('\n') + '\n'; $('#logText').scrollTop = $('#logText').scrollHeight; }
      gameLogOff = d.next;
    } catch {}
  }

  // console
  let gConsoleSeq = 0, gConsoleTimer = null;
  function startGameConsole() {
    stopConsole(); gConsoleSeq = 0;
    $('#consoleShard').innerHTML = ''; $('#consoleShard').hidden = true;
    $('#consoleState').textContent = '';
    $('#consoleOut').textContent = '';
    $('#dstConsole').hidden = false;
    pollGameConsole(); gConsoleTimer = setInterval(pollGameConsole, 1500);
  }
  async function pollGameConsole() {
    if (current.kind !== 'game' || $('#tab-console')?.hidden) return;
    try {
      const res = await api(`/api/games/${current.gameKind}/${current.id}/console?since=${gConsoleSeq}`);
      if (res.lines && res.lines.length) { $('#consoleOut').textContent += res.lines.join('\n') + '\n'; $('#consoleOut').scrollTop = $('#consoleOut').scrollHeight; }
      if (typeof res.next === 'number') gConsoleSeq = res.next;
      $('#consoleState').textContent = res.running ? '已连接' : (res.message || '未在运行');
    } catch {}
  }
  async function sendGameConsole(cmd) {
    if (current.kind !== 'game') return;
    const text = String(cmd ?? $('#consoleInput').value).trim();
    if (!text) return;
    $('#consoleSend').disabled = true;
    try {
      await api(`/api/games/${current.gameKind}/${current.id}/console`, {
        method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify({ command: text }),
      });
      appendConsole(['> ' + text]); $('#consoleOut').scrollTop = $('#consoleOut').scrollHeight;
      $('#consoleInput').value = '';
      if (!gConsoleTimer) startGameConsole();
    } catch (err) { banner('发送失败：' + err.message); }
    $('#consoleSend').disabled = false;
  }
  $('#consoleSend').onclick = () => sendGameConsole();

// "下载 Java" button
$('#downloadJavaBtn').onclick = async function () {
  const ver = prompt('Java 版本（默认 21）:', '21');
  if (!ver) return;
  const btn = $('#downloadJavaBtn');
  btn.disabled = true; btn.textContent = '下载中…';
  try {
    const res = await api('/api/games/minecraft/java-download', {
      method: 'POST', headers: {'Content-Type':'application/json'},
      body: JSON.stringify({ version: ver }),
    });
    if (res.path) {
      $('#createForm').elements.gameJava.value = res.path;
      banner(`Java ${res.version} 已下载到 ${res.path}`, true);
    }
  } catch (err) { banner('下载 Java 失败：' + err.message); }
  btn.disabled = false; btn.textContent = '下载 Java';
};
})();

// ---- rebind nav listeners to the patched switchView ---- //
$$('.nav-item').forEach(btn => {
  const clone = btn.cloneNode(true);
  btn.parentNode && btn.parentNode.replaceChild(clone, btn);
  clone.addEventListener('click', () => window.switchView(clone.dataset.view));
});

// #newBtn also captured the old openCreate — rebind.
const newBtn = $('#newBtn');
if (newBtn) {
  const clone = newBtn.cloneNode(true);
  newBtn.parentNode && newBtn.parentNode.replaceChild(clone, newBtn);
  clone.addEventListener('click', () => window.openCreate());
}

// #list click handler in app.js doesn't know about kind='game'; intercept it.
document.getElementById('list').addEventListener('click', async function(e) {
  const btn = e.target.closest('button[data-act]');
  if (!btn || btn.dataset.kind !== 'game') return;
  e.stopImmediatePropagation();
  const { act, id } = btn.dataset;
  const base = `/api/games/${window.gameKind}/${id}`;
  if (act === 'detail') { await openGameDetail(id); return; }
  if (act === 'delete') {
    if (!confirm(`删除服务器 ${id}？（游戏目录不会被删除）`)) return;
    await api(base, { method: 'DELETE' });
    if (current.id === id) closeDetail();
  } else {
    btn.disabled = true;
    try { await api(`${base}/${act}`, { method: 'POST' }); }
    catch (err) { banner(err.message); }
    btn.disabled = false;
  }
  await loadGameList();
}, true); // capture phase: runs before app.js's bubble-phase handler

// renderList calls listFor — patch so minecraft/terraria return gameList.
const _listFor = listFor;
window.listFor = function (v) {
  if (v === 'minecraft' || v === 'terraria') return window.gameList || [];
  return _listFor(v);
};

// Fix: download button needs the full logic, but only when gameFields is shown.
$('#downloadJavaBtn').onclick = null; // clear old inline handler
$('#downloadJavaBtn').addEventListener('click', async function () {
  if ($('#gameFields').hidden) return;
  const ver = prompt('Java 版本（默认 21）:', '21');
  if (!ver) return;
  const btn = $('#downloadJavaBtn');
  btn.disabled = true; btn.textContent = '下载中…';
  try {
    const res = await api('/api/games/minecraft/java-download', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version: ver }),
    });
    if (res.path) {
      $('#createForm').elements.gameJava.value = res.path;
      banner(`Java ${res.version} 已下载到 ${res.path}`, true);
    }
  } catch (err) { banner('下载 Java 失败：' + err.message); }
  btn.disabled = false; btn.textContent = '下载 Java';
});

// Top-bar "下载 Java" button + system Java scanner.
async function loadJavaList() {
  const sel = $('#javaVersionSel');
  sel.innerHTML = '<option value="">(扫描中…)</option>';
  try {
    const list = await api('/api/games/minecraft/java-list');
    const opts = [];
    opts.push('<option value="">(未检测到，可手动填写或下载)</option>');
    if (list && list.length) {
      list.forEach(j => opts.push(`<option value="${esc(j.path)}">${esc(j.label)}</option>`));
    }
    sel.innerHTML = opts.join('');
    // Pre-select downloaded JDK, or first system one.
    const dl = list.find(j => j.source === 'download');
    if (dl) sel.value = dl.path;
    else if (list.length) sel.value = list[0].path;
    sel.dispatchEvent(new Event('change'));
  } catch { sel.innerHTML = '<option value="">(加载失败，可手动填写)</option>'; }
}

// Sync: dropdown → manual input, manual input → dropdown.
$('#javaVersionSel').addEventListener('change', function () {
  const path = this.value;
  if (path) $('#javaManualPath').value = path;
});
$('#javaManualPath').addEventListener('input', function () {
  const sel = $('#javaVersionSel');
  if (this.value && sel.value !== this.value) sel.value = '';
});

// Patch openCreate to fill javaPath from the bar.
const _openCreate3 = window.openCreate;
window.openCreate = function () {
  _openCreate3();
  if (view === 'minecraft') {
    const manual = $('#javaManualPath').value.trim();
    const sel = $('#javaVersionSel').value;
    const el = $('#createForm').elements;
    if (el.gameJava) el.gameJava.value = manual || sel || '';
  }
};

// Download handler: async with progress polling.
$('#downloadJavaBarBtn').onclick = async function () {
  const ver = prompt('要下载的 Java 版本（21 / 17 / 8）：', '21');
  if (!ver) return;
  const btn = this;
  btn.disabled = true;
  try {
    await api('/api/games/minecraft/java-download', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version: ver }),
    });
    btn.textContent = '0%';
    pollJavaProgress(btn);
  } catch (err) {
    banner('启动下载失败：' + err.message);
    btn.disabled = false; btn.textContent = '下载 Java';
  }
};

function pollJavaProgress(btn) {
  const timer = setInterval(async () => {
    try {
      const s = await api('/api/games/minecraft/java-download/status');
      if (!s.running) {
        clearInterval(timer);
        if (s.success) {
          btn.textContent = '下载 Java';
          btn.disabled = false;
          banner(`Java ${s.version} 已下载`, true);
          $('#javaManualPath').value = s.dest || '';
          await loadJavaList();
        } else {
          btn.textContent = '下载 Java';
          btn.disabled = false;
          banner('下载失败：' + (s.error || '未知错误'));
        }
        return;
      }
      const pct = s.percent || 0;
      btn.textContent = pct + '%';
      if (s.total > 0) {
        btn.title = `${formatSize(s.downloaded)} / ${formatSize(s.total)}`;
      }
    } catch (err) {
      clearInterval(timer);
      btn.textContent = '下载 Java';
      btn.disabled = false;
      banner('查询进度失败：' + err.message);
    }
  }, 1500);
}

function formatSize(bytes) {
  if (!bytes) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let i = 0, n = bytes;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return n.toFixed(1) + ' ' + units[i];
}