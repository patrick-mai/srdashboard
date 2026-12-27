(function () {
  const app = document.getElementById('wps-app');
  if (!app) return;

  const WPS_UI_VER = 'wps-9';
  let activeRanking = ''; // '' = Gesamt, else maennlich|weiblich|schueler

  const css = document.createElement('link');
  css.rel = 'stylesheet';
  css.href = '/wps.css?' + WPS_UI_VER;
  document.head.appendChild(css);

  document.body.classList.add('wps-display');

  let snapshot = null;
  let snowEnabled = true;
  let saveTimer = null;
  let dirtyKeys = {};
  let focusTarget = null;
  let tableBuilt = false;

  function canEdit() {
    return !(window.SRMode && window.SRMode.canControl === false);
  }

  function escapeHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function fmtDec(n) {
    if (n == null || !Number.isFinite(Number(n))) return '–';
    return Number(n).toFixed(1).replace('.', ',');
  }

  function categoryLabel(cat) {
    if (cat === 'maennlich') return 'Männlich';
    if (cat === 'weiblich') return 'Weiblich';
    if (cat === 'schueler') return 'Schüler';
    return '—';
  }

  function isDieActive() {
    const a = document.activeElement;
    return !!(a && a.classList && a.classList.contains('wps-die'));
  }

  /** Never open prompt() while typing — that steals focus after the save debounce. */
  function saveFetch(body) {
    const opts = {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: body
    };
    if (window.SRAuth && typeof window.SRAuth.headers === 'function') {
      opts.headers = window.SRAuth.headers(opts.headers);
    }
    return fetch('/api/wettkampf', opts);
  }

  function ensureShell() {
    if (app.querySelector('.wps-page')) return;
    app.innerHTML =
      '<div class="wps-snow" id="wps-snow" aria-hidden="true"></div>' +
      '<div class="wps-page">' +
      '<header class="wps-head">' +
      '<div class="wps-brand">' +
      '<a class="wps-back" href="/">← Live</a>' +
      '<div>' +
      '<h1>Weihnachtspreisschiessen</h1>' +
      '<p class="wps-sub">Beste 3 Schüsse (Ganzwert) + Würfel</p>' +
      '</div></div>' +
      '<div class="wps-actions">' +
      '<button type="button" class="btn btn-ghost" id="wps-snow-toggle">Schnee aus</button>' +
      '</div></header>' +
      '<div class="wps-rank-tabs" id="wps-rank-tabs" role="tablist" aria-label="Ranglisten">' +
      '<button type="button" class="wps-rank-tab is-active" data-rank="" role="tab" aria-selected="true">Gesamt<span class="wps-tab-count" data-count=""></span></button>' +
      '<button type="button" class="wps-rank-tab" data-rank="maennlich" role="tab" aria-selected="false">Männlich<span class="wps-tab-count" data-count="maennlich"></span></button>' +
      '<button type="button" class="wps-rank-tab" data-rank="weiblich" role="tab" aria-selected="false">Weiblich<span class="wps-tab-count" data-count="weiblich"></span></button>' +
      '<button type="button" class="wps-rank-tab" data-rank="schueler" role="tab" aria-selected="false">Schüler<span class="wps-tab-count" data-count="schueler"></span></button>' +
      '</div>' +
      '<div id="wps-status" class="wps-status">Laden…</div>' +
      '<div id="wps-table-wrap" class="wps-table-wrap"></div>' +
      '</div>';

    const tabs = document.getElementById('wps-rank-tabs');
    if (tabs) {
      tabs.addEventListener('click', function (ev) {
        const btn = ev.target && ev.target.closest && ev.target.closest('.wps-rank-tab');
        if (!btn) return;
        activeRanking = btn.getAttribute('data-rank') || '';
        tabs.querySelectorAll('.wps-rank-tab').forEach(function (el) {
          const on = el === btn;
          el.classList.toggle('is-active', on);
          el.setAttribute('aria-selected', on ? 'true' : 'false');
        });
        tableBuilt = false;
        paintTable();
      });
    }

    const snowBtn = document.getElementById('wps-snow-toggle');
    if (snowBtn) {
      snowBtn.addEventListener('click', function () {
        snowEnabled = !snowEnabled;
        document.body.classList.toggle('wps-snow-off', !snowEnabled);
        snowBtn.textContent = snowEnabled ? 'Schnee aus' : 'Schnee an';
        if (snowEnabled) ensureSnow();
      });
    }
  }

  function ensureSnow() {
    const layer = document.getElementById('wps-snow');
    if (!layer || !snowEnabled || document.body.classList.contains('wps-snow-off')) return;
    if (layer.childElementCount) return;
    let html = '';
    for (let i = 0; i < 18; i++) {
      const left = Math.round(Math.random() * 100);
      const delay = (Math.random() * 12).toFixed(1);
      const dur = (10 + Math.random() * 14).toFixed(1);
      const size = (0.45 + Math.random() * 0.7).toFixed(2);
      const drift = (Math.random() * 40 - 20).toFixed(0);
      html += '<span class="wps-flake" style="left:' + left + '%;--wps-delay:' + delay +
        's;--wps-dur:' + dur + 's;--wps-size:' + size + 'em;--wps-drift:' + drift +
        'px"></span>';
    }
    layer.innerHTML = html;
  }

  function countForCategory(cat) {
    const list = (snapshot && snapshot.wpsRanking) || [];
    if (!cat) return list.length;
    let n = 0;
    for (let i = 0; i < list.length; i++) {
      if (list[i].category === cat) n++;
    }
    return n;
  }

  function syncTabCounts() {
    document.querySelectorAll('.wps-tab-count').forEach(function (el) {
      const cat = el.getAttribute('data-count') || '';
      el.textContent = '(' + countForCategory(cat) + ')';
    });
  }

  function rankingRows() {
    const list = (snapshot && snapshot.wpsRanking) || [];
    const cat = activeRanking || '';
    if (!cat) return list.slice();
    const filtered = list.filter(function (row) { return row.category === cat; });
    // Class ranking uses its own 1..n order.
    return filtered.map(function (row, i) {
      return Object.assign({}, row, { rank: i + 1 });
    });
  }

  function durchgangLabel(row) {
    if (!row || !(row.starts > 1)) return '';
    const n = row.durchgang > 0 ? row.durchgang : 1;
    return '<span class="wps-run">' + escapeHtml(String(n) + '. Durchgang') + '</span>';
  }

  function rankingCountLabel(rows) {
    const list = rows || [];
    let multi = false;
    for (let i = 0; i < list.length; i++) {
      if (list[i] && list[i].starts > 1) {
        multi = true;
        break;
      }
    }
    if (multi) return list.length + (list.length === 1 ? ' Start' : ' Starts');
    return list.length + ' Schützen';
  }

  function rankingTitle() {
    if (activeRanking === 'maennlich') return 'Rangliste Männlich';
    if (activeRanking === 'weiblich') return 'Rangliste Weiblich';
    if (activeRanking === 'schueler') return 'Rangliste Schüler';
    return 'Gesamtrangliste';
  }

  function shotCells(shots) {
    const list = shots || [];
    let html = '<div class="wps-shots">';
    for (let i = 0; i < 5; i++) {
      const s = list[i];
      html += '<span class="wps-shot">' + (s ? escapeHtml(fmtDec(s.decValue)) : '–') + '</span>';
    }
    html += '</div>';
    return html;
  }

  function diceInputs(row, editable) {
    const dice = row.dice || [];
    let html = '<div class="wps-dice" data-key="' + escapeHtml(row.key) + '">';
    for (let round = 0; round < 3; round++) {
      html += '<div class="wps-dice-round" data-round="' + round + '">';
      for (let d = 0; d < 3; d++) {
        const idx = round * 3 + d;
        const val = dice[idx] > 0 ? String(dice[idx]) : '';
        if (editable) {
          html += '<input class="wps-die" type="text" inputmode="numeric" maxlength="1" ' +
            'autocomplete="off" data-die="' + idx + '" value="' + escapeHtml(val) +
            '" aria-label="Würfel ' + (idx + 1) + '">';
        } else {
          html += '<span class="wps-die is-ro">' + escapeHtml(val || '·') + '</span>';
        }
      }
      html += '</div>';
    }
    html += '</div>';
    return html;
  }

  function categorySelect(row, editable) {
    const cat = row.category || '';
    if (!editable) {
      return '<span class="wps-cat-label">' + escapeHtml(categoryLabel(cat)) + '</span>';
    }
    return '<select class="wps-cat" data-key="' + escapeHtml(row.key) + '">' +
      '<option value=""' + (!cat ? ' selected' : '') + '>—</option>' +
      '<option value="maennlich"' + (cat === 'maennlich' ? ' selected' : '') + '>Männlich</option>' +
      '<option value="weiblich"' + (cat === 'weiblich' ? ' selected' : '') + '>Weiblich</option>' +
      '<option value="schueler"' + (cat === 'schueler' ? ' selected' : '') + '>Schüler</option>' +
      '</select>';
  }

  function findRowByKey(key) {
    return Array.prototype.find.call(app.querySelectorAll('tr[data-key]'), function (el) {
      return el.getAttribute('data-key') === key;
    }) || null;
  }

  function rankingByKey() {
    const map = {};
    ((snapshot && snapshot.wpsRanking) || []).forEach(function (row) {
      map[row.key] = row;
    });
    return map;
  }

  function setStatus(text) {
    const status = document.getElementById('wps-status');
    if (status) status.textContent = text + ' · ' + WPS_UI_VER;
  }

  function syncShots(tr, shots) {
    const spans = tr.querySelectorAll('.wps-shot');
    for (let i = 0; i < spans.length; i++) {
      const s = shots && shots[i];
      spans[i].textContent = s ? fmtDec(s.decValue) : '–';
    }
  }

  function syncRowTotals(tr, row) {
    if (!tr || !row) return;
    const rank = tr.querySelector('.wps-rank');
    const best3 = tr.querySelector('.wps-best3');
    const diceSum = tr.querySelector('.wps-dice-sum');
    const total = tr.querySelector('.wps-total');
    if (rank) rank.textContent = String(row.rank);
    syncShots(tr, row.shots);
    if (best3) best3.textContent = String(row.best3Int || 0);
    // Never overwrite dice <input> values while the operator is typing in this row.
    const active = document.activeElement;
    const editingThisRow = !!(active && active.closest && active.closest('tr') === tr &&
      active.classList.contains('wps-die'));
    if (!editingThisRow) {
      const diceWrap = tr.querySelector('.wps-dice');
      if (diceWrap && row.dice) {
        diceWrap.querySelectorAll('input.wps-die').forEach(function (inp) {
          const idx = parseInt(inp.getAttribute('data-die'), 10);
          if (!Number.isFinite(idx)) return;
          const v = row.dice[idx] > 0 ? String(row.dice[idx]) : '';
          if (inp.value !== v) inp.value = v;
        });
      }
      if (diceSum) diceSum.textContent = String(row.diceSum || 0);
      if (total) total.textContent = String(row.total || 0);
    }
  }

  function refreshLocalDiceTotals(tr) {
    if (!tr) return;
    const diceWrap = tr.querySelector('.wps-dice');
    if (!diceWrap) return;
    const dice = collectDice(diceWrap);
    let sum = 0;
    for (let i = 0; i < dice.length; i++) sum += dice[i] || 0;
    const best3El = tr.querySelector('.wps-best3');
    const best3 = best3El ? (parseInt(best3El.textContent, 10) || 0) : 0;
    const diceSum = tr.querySelector('.wps-dice-sum');
    const total = tr.querySelector('.wps-total');
    if (diceSum) diceSum.textContent = String(sum);
    if (total) total.textContent = String(best3 + sum);
  }

  /** Soft update only — inputs stay in the DOM forever after first build. */
  function paintScores() {
    const rows = rankingRows();
    const byKey = {};
    rows.forEach(function (row) { byKey[row.key] = row; });
    app.querySelectorAll('tr[data-key]').forEach(function (tr) {
      syncRowTotals(tr, byKey[tr.getAttribute('data-key') || '']);
    });
    syncTabCounts();
    setStatus(rankingTitle() + ' · ' + rankingCountLabel(rows));
  }

  function domRowKeys() {
    return Array.prototype.map.call(app.querySelectorAll('tr[data-key]'), function (tr) {
      return tr.getAttribute('data-key') || '';
    });
  }

  /** True when shooters were added/removed or the filter set changed. */
  function rankingStructureChanged() {
    const rows = rankingRows();
    const keys = domRowKeys();
    if (rows.length !== keys.length) return true;
    const seen = {};
    for (let i = 0; i < keys.length; i++) seen[keys[i]] = true;
    for (let i = 0; i < rows.length; i++) {
      if (!seen[rows[i].key]) return true;
    }
    return false;
  }

  function applySnapshot(data) {
    snapshot = data;
    // Keep existing inputs while typing, but always rebuild when the shooter set changes.
    if (!tableBuilt || rankingStructureChanged()) {
      if (isDieActive()) {
        paintScores();
        return;
      }
      tableBuilt = false;
      paintTable();
      return;
    }
    paintScores();
  }

  function paintTable() {
    const wrap = document.getElementById('wps-table-wrap');
    if (!wrap) return;
    // Soft-update only when structure is unchanged and inputs already exist.
    if (tableBuilt && wrap.querySelector('input.wps-die') && !rankingStructureChanged()) {
      paintScores();
      return;
    }
    const rows = rankingRows();
    const editable = canEdit();
    syncTabCounts();
    if (!rows.length) {
      const empty = activeRanking
        ? 'Keine Schützen in dieser Klasse. In der Gesamtliste die Kategorie je Schütze setzen.'
        : 'Noch keine Schützen im Wettkampf.';
      wrap.innerHTML = '<p class="wps-empty">' + escapeHtml(empty) + '</p>';
      setStatus(rankingTitle() + ' · 0 Schützen');
      tableBuilt = false;
      return;
    }
    let html = '<table class="wps-table"><thead><tr>' +
      '<th>Rang</th><th>Schütze</th><th>Kategorie</th><th>Schüsse</th>' +
      '<th>Beste 3</th><th>Würfel</th><th>Würfel Σ</th><th>Gesamt</th>' +
      '</tr></thead><tbody>';
    rows.forEach(function (row) {
      html += '<tr data-key="' + escapeHtml(row.key) + '">' +
        '<td class="wps-rank">' + escapeHtml(String(row.rank)) + '</td>' +
        '<td class="wps-name"><strong>' + escapeHtml(row.name) + '</strong>' +
        '<span class="wps-club">' + escapeHtml(row.club || '') + '</span>' +
        durchgangLabel(row) + '</td>' +
        '<td>' + categorySelect(row, editable) + '</td>' +
        '<td>' + shotCells(row.shots) + '</td>' +
        '<td class="wps-num wps-best3">' + escapeHtml(String(row.best3Int || 0)) + '</td>' +
        '<td>' + diceInputs(row, editable) + '</td>' +
        '<td class="wps-num wps-dice-sum">' + escapeHtml(String(row.diceSum || 0)) + '</td>' +
        '<td class="wps-total">' + escapeHtml(String(row.total || 0)) + '</td>' +
        '</tr>';
    });
    html += '</tbody></table>';
    wrap.innerHTML = html;
    tableBuilt = true;
    setStatus(rankingTitle() + ' · ' + rankingCountLabel(rows));
    bindEditors(wrap);
  }

  function collectDice(wrap) {
    const out = [];
    for (let i = 0; i < 9; i++) out.push(0);
    wrap.querySelectorAll('input.wps-die').forEach(function (inp) {
      const idx = parseInt(inp.getAttribute('data-die'), 10);
      if (!Number.isFinite(idx) || idx < 0 || idx > 8) return;
      const n = parseInt(inp.value, 10);
      out[idx] = (n >= 1 && n <= 6) ? n : 0;
    });
    return out;
  }

  function queueSave(key) {
    dirtyKeys[key] = true;
    if (saveTimer) clearTimeout(saveTimer);
    saveTimer = setTimeout(flushSaves, 450);
  }

  function flushSaves() {
    saveTimer = null;
    const keys = Object.keys(dirtyKeys);
    dirtyKeys = {};
    if (!keys.length || !canEdit()) return;
    const roster = [];
    keys.forEach(function (key) {
      const tr = findRowByKey(key);
      if (!tr) return;
      const catEl = tr.querySelector('.wps-cat');
      const diceWrap = tr.querySelector('.wps-dice');
      const patch = { key: key };
      if (catEl) patch.wpsCategory = catEl.value || '';
      if (diceWrap) patch.wpsDice = collectDice(diceWrap);
      roster.push(patch);
    });
    if (!roster.length) return;

    setStatus('Speichern…');
    const active = document.activeElement;
    const keepDie = !!(active && active.classList && active.classList.contains('wps-die'));
    const keepCat = !!(active && active.classList && active.classList.contains('wps-cat'));
    const keepEl = (keepDie || keepCat) ? active : null;
    const keepRowKey = keepEl
      ? ((keepEl.getAttribute('data-key') ||
        (keepEl.closest('tr') && keepEl.closest('tr').getAttribute('data-key')) || ''))
      : '';
    const keepDieIdx = keepDie ? parseInt(active.getAttribute('data-die'), 10) : -1;

    saveFetch(JSON.stringify({ roster: roster }))
      .then(function (res) {
        if (!res.ok) {
          return res.text().then(function (t) {
            throw new Error(t || ('HTTP ' + res.status));
          });
        }
        return res.json();
      })
      .then(function (data) {
        applySnapshot(data);
      })
      .catch(function (err) {
        const msg = err && err.message ? String(err.message) : String(err);
        setStatus('Speichern fehlgeschlagen: ' + msg +
          (/403|Forbidden/i.test(msg) ? ' — Control-Token fehlt/falsch' : ''));
      })
      .then(function () {
        // Only restore the field that was actually focused — never jump back to a stale die.
        if (keepCat && keepRowKey) {
          const tr = findRowByKey(keepRowKey);
          const sel = tr && tr.querySelector('.wps-cat');
          if (sel) sel.focus();
          return;
        }
        if (keepDie && keepRowKey && Number.isFinite(keepDieIdx) && keepDieIdx >= 0) {
          if (keepEl && document.body.contains(keepEl)) {
            keepEl.focus();
            return;
          }
          const tr = findRowByKey(keepRowKey);
          const inp = tr && tr.querySelector('input.wps-die[data-die="' + keepDieIdx + '"]');
          if (inp) inp.focus();
        }
      });
  }

  function dieInputsIn(dice) {
    return dice ? Array.prototype.slice.call(dice.querySelectorAll('input.wps-die')) : [];
  }

  function focusDie(inp) {
    if (!inp) return;
    const dice = inp.closest('.wps-dice');
    const die = parseInt(inp.getAttribute('data-die'), 10);
    focusTarget = {
      key: dice ? (dice.getAttribute('data-key') || '') : '',
      die: Number.isFinite(die) ? die : 0
    };
    inp.focus();
  }

  function advanceFrom(inp) {
    const dice = inp.closest('.wps-dice');
    const all = dieInputsIn(dice);
    const idx = all.indexOf(inp);
    if (idx >= 0 && idx < all.length - 1) focusDie(all[idx + 1]);
    else focusDie(inp);
  }

  function bindEditors(wrap) {
    if (!canEdit()) return;
    wrap.querySelectorAll('.wps-cat').forEach(function (sel) {
      sel.addEventListener('focus', function () {
        // Category editing must not be overridden by a previous die focusTarget.
        focusTarget = null;
      });
      sel.addEventListener('change', function () {
        focusTarget = null;
        queueSave(sel.getAttribute('data-key') || '');
      });
    });
    wrap.querySelectorAll('input.wps-die').forEach(function (inp) {
      inp.addEventListener('keydown', function (ev) {
        const dice = inp.closest('.wps-dice');
        const key = dice ? dice.getAttribute('data-key') : '';
        const all = dieInputsIn(dice);
        const idx = all.indexOf(inp);
        const tr = inp.closest('tr');

        if (ev.key >= '1' && ev.key <= '6') {
          ev.preventDefault();
          inp.value = ev.key;
          refreshLocalDiceTotals(tr);
          queueSave(key || '');
          advanceFrom(inp);
          return;
        }

        if (ev.key === 'Backspace' || ev.key === 'Delete') {
          if (inp.value) {
            ev.preventDefault();
            inp.value = '';
            refreshLocalDiceTotals(tr);
            queueSave(key || '');
            focusDie(inp);
            return;
          }
          if (ev.key === 'Backspace' && idx > 0) {
            ev.preventDefault();
            all[idx - 1].value = '';
            refreshLocalDiceTotals(tr);
            queueSave(key || '');
            focusDie(all[idx - 1]);
          }
          return;
        }

        if (ev.key === 'ArrowLeft' && idx > 0) {
          ev.preventDefault();
          focusDie(all[idx - 1]);
          return;
        }
        if (ev.key === 'ArrowRight' && idx >= 0 && idx < all.length - 1) {
          ev.preventDefault();
          focusDie(all[idx + 1]);
          return;
        }

        if (ev.key.length === 1 && !(ev.ctrlKey || ev.metaKey || ev.altKey)) {
          ev.preventDefault();
        }
      });

      inp.addEventListener('focus', function () {
        const dice = inp.closest('.wps-dice');
        const die = parseInt(inp.getAttribute('data-die'), 10);
        focusTarget = {
          key: dice ? (dice.getAttribute('data-key') || '') : '',
          die: Number.isFinite(die) ? die : 0
        };
      });
    });
  }

  function load() {
    ensureShell();
    ensureSnow();
    return fetch('/api/wettkampf', { cache: 'no-store' })
      .then(function (res) { return res.json(); })
      .then(function (data) {
        snapshot = data;
        paintTable();
      })
      .catch(function () {
        setStatus('Wettkampf konnte nicht geladen werden');
      });
  }

  function connectWs() {
    let proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    let ws;
    try {
      ws = new WebSocket(proto + '//' + location.host + '/ws');
    } catch (e) {
      return;
    }
    ws.onmessage = function (ev) {
      try {
        const msg = JSON.parse(ev.data);
        if (msg && msg.type === 'wettkampf' && msg.wettkampf) {
          applySnapshot(msg.wettkampf);
        }
      } catch (e) { /* ignore */ }
    };
  }

  const ready = (window.SRMode && window.SRMode.ready) || Promise.resolve();
  ready.finally(function () {
    load();
    connectWs();
  });
})();
