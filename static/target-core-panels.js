// target-core-panels.js: range panels, layout, wettkampf tile, render(), poll().
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

/** Stand is "live" when OpticScore assigned a shooter or any shots exist. */
function rangeHasActivity(r) {
  if (!r) return false;
  if (String(r.shooterName || '').trim()) return true;
  if (r.shots && r.shots.length) return true;
  if (r.shotNumber > 0) return true;
  return false;
}

/**
 * Optionally hide idle stands (plugin setting hideIdleRanges) so active panels
 * get the viewport. If the setting is off, or nobody is live yet, show all.
 */
function syncRangeVisibility(data) {
  const grid = document.getElementById('ranges-grid');
  if (!grid) return false;
  const byNum = {};
  (data && data.ranges ? data.ranges : []).forEach(function (r) {
    byNum[r.rangeNum] = r;
  });
  const panels = Array.prototype.slice.call(grid.querySelectorAll('.range-panel'));
  let activeCount = 0;
  for (let i = 0; i < panels.length; i++) {
    if (isWettkampfPanel(panels[i])) continue;
    const num = parseInt(panels[i].dataset.range, 10);
    if (rangeHasActivity(byNum[num])) activeCount++;
  }
  const hideIdle = hideIdleRangesEnabled() && activeCount > 0;
  let changed = false;
  for (let i = 0; i < panels.length; i++) {
    const panel = panels[i];
    if (isWettkampfPanel(panel)) {
      const hideWk = !wettkampfTileEnabled();
      if (panel.hidden !== hideWk) {
        panel.hidden = hideWk;
        changed = true;
      }
      continue;
    }
    const num = parseInt(panel.dataset.range, 10);
      const hide = isRangeInactive(num) || (hideIdle && !rangeHasActivity(byNum[num]));
    const wasHidden = panel.hidden;
    if (panel.hidden !== hide) {
      panel.hidden = hide;
      changed = true;
    }
    // Chart may have been measured while hidden (0×0) — redraw when shown again.
    if (wasHidden && !hide && byNum[num]) {
      const chartWrap = panel.querySelector('.last10-chart-wrap');
      const data = panel._paintedRange || byNum[num];
      if (chartWrap) renderLast10Chart(chartWrap, last10ForDisplay(data, displayOpts(panel, data)), num, data);
    }
  }
  applyLayout();
  return changed;
}

function applyLayout() {
  const grid = document.getElementById('ranges-grid');
  if (!grid) return;
  const preferredCols = Math.max(1, config.layoutColumns || 4);
  const visible = Array.prototype.slice.call(grid.querySelectorAll('.range-panel')).filter(function (p) {
    return !p.hidden;
  });
  const wk = visible.filter(isWettkampfPanel)[0] || null;
  const ranges = visible.filter(function (p) { return !isWettkampfPanel(p); });
  ranges.forEach(function (p) {
    p.style.gridColumn = '';
    p.style.gridRow = '';
  });
  const wkDom = grid.querySelector('.range-panel[data-slot="wettkampf"]');
  if (wkDom && wkDom !== wk) {
    wkDom.style.gridColumn = '';
    wkDom.style.gridRow = '';
  }
  grid.classList.toggle('has-wettkampf', !!wk);

  if (wk && ranges.length === 0) {
    grid.style.gridTemplateColumns = 'minmax(0, 1fr)';
    grid.style.gridTemplateRows = 'minmax(0, 1fr)';
    wk.style.gridColumn = '1';
    wk.style.gridRow = '1';
    return;
  }

  const n = Math.max(1, ranges.length || config.ranges || 1);
  const compact = document.body.classList.contains('compact-display');
  const cols = compact ? 1 : packRangeColumns(n, preferredCols);
  const rows = Math.max(1, Math.ceil(n / cols));
  if (wk) {
    // Bahn tiles pack into a hole-free grid (e.g. 4 live → 2×2, not 3+1).
    // Wettkampf is a fixed-ish right column spanning the Masterdisplay height.
    grid.style.gridTemplateColumns = 'repeat(' + cols + ', minmax(0, 1fr)) minmax(15rem, 22rem)';
    grid.style.gridTemplateRows = 'repeat(' + rows + ', minmax(0, 1fr))';
    wk.style.gridColumn = String(cols + 1);
    wk.style.gridRow = '1 / -1';
    return;
  }
  grid.style.gridTemplateColumns = 'repeat(' + cols + ', minmax(0, 1fr))';
  grid.style.gridTemplateRows = 'repeat(' + rows + ', minmax(0, 1fr))';
}

/** Pack live Bahnen under layoutColumns.
 *  4 live + 3-col cap → 2×2 (not 3+1). 5 live must be 3+2, not 1×5 just to avoid one hole. */
function packRangeColumns(n, preferredCols) {
  n = Math.max(1, n);
  const maxCols = Math.max(1, Math.min(preferredCols, n));
  let best = maxCols;
  let bestScore = -Infinity;
  for (let c = 1; c <= maxCols; c++) {
    const rows = Math.ceil(n / c);
    const empty = c * rows - n;
    const score = -empty * 50 - Math.abs(c - preferredCols) - rows * 200;
    if (score > bestScore) {
      bestScore = score;
      best = c;
    }
  }
  return best;
}

function formatRangeHeader(r) {
  const line1 = r.shooterName || ('Stand ' + r.rangeNum + ' – kein Schütze');
  const line2 = r.clubName || '';
  const line3 = r.discipline || '';
  const stand = 'Stand ' + r.rangeNum;
  return { line1, line2, line3, stand };
}

function formatShotChip(r) {
  const val = r.currentValue != null ? Number(r.currentValue).toFixed(1) : '–';
  const n = r.shotNumber != null ? r.shotNumber : (r.shots && r.shots.length) || '–';
  const teiler = r.currentTeiler != null ? Number(r.currentTeiler).toFixed(1) : '';
  return {
    val: val,
    meta: '#' + n + (teiler !== '' ? ' · T ' + teiler : '') + (r.isWarmup ? ' · Probe' : '')
  };
}

function rangeChromeSignature(r) {
  const shots = r.shots || [];
  const last = shots.length ? shots[shots.length - 1] : null;
  return [
    r.rangeNum,
    r.shotNumber,
    shots.length,
    last ? `${last.x}:${last.y}:${last.decValue}` : '',
    r.overallSumInt,
    r.overallSumDecimal,
    r.currentValue,
    r.currentTeiler,
    r.bestTeiler,
    r.bestTeilerShot,
    r.predictionInt,
    r.predictionDecimal,
    r.isWarmup ? 1 : 0,
    (r.warmupShots || []).length,
    r.sessionResultId || r.resultId || '',
    r.sessionResultLive === false ? 0 : 1,
    (function () {
      const f = seriesFocusByRange[focusKey(r)];
      return f ? ((f.kind || 'comp') + ':' + f.index + ':' + (f.live ? 1 : 0)) : '';
    })(),
    allShotsOverlapByKey[focusKey(r)] ? 1 : 0,
    r.shooterName || '',
    r.clubName || '',
    r.discipline || '',
    disciplineOverrideByRange[r.rangeNum] || 'auto',
    r.totalShotsToFire || 0,
    (r.seriesSumsInt || []).join(','),
    (r.seriesSums || []).join(','),
    (r.last10Values || []).join(','),
    seriesOverviewCount(r),
    getShotStrokeWidth()
  ].join('|');
}

function paintShotValCanvas(canvas, text) {
  const label = text == null || text === '' ? '–' : String(text);
  canvas.setAttribute('aria-label', label);
  const rootStyle = getComputedStyle(document.documentElement);
  const score = (rootStyle.getPropertyValue('--score') || '').trim();
  const ink = (rootStyle.getPropertyValue('--ink') || '#15202b').trim() || '#15202b';
  const fill = score || ink;
  // Heavier than the shooter name (600/20px) so the current value leads the header row
  const fontCss = '700 32px "Segoe UI", system-ui, sans-serif';
  const dpr = window.devicePixelRatio || 1;
  const ss = 4; // supersample, then CSS-downscale — smooths Skia stair-steps vs Notepad
  const scale = dpr * ss;

  const measure = document.createElement('canvas').getContext('2d');
  measure.font = fontCss;
  const textW = Math.ceil(measure.measureText(label).width);
  const cssW = Math.max(52, textW + 6);
  const cssH = 30;

  canvas.width = Math.ceil(cssW * scale);
  canvas.height = Math.ceil(cssH * scale);
  canvas.style.width = cssW + 'px';
  canvas.style.height = cssH + 'px';

  const ctx = canvas.getContext('2d');
  ctx.setTransform(scale, 0, 0, scale, 0, 0);
  ctx.clearRect(0, 0, cssW, cssH);
  ctx.font = fontCss;
  ctx.textAlign = 'right';
  ctx.textBaseline = 'middle';
  ctx.fillStyle = fill;
  ctx.fillText(label, cssW - 2, cssH / 2);
}

function repaintAllShotVals() {
  document.querySelectorAll('canvas.shot-val').forEach(function (c) {
    paintShotValCanvas(c, c.getAttribute('aria-label') || '–');
  });
}

if (typeof document !== 'undefined') {
  document.addEventListener('srdashboard:themechange', function () {
    repaintAllShotVals();
    repaintShotColors();
  });
  document.addEventListener('srdashboard:shotsatchange', repaintShotColors);
  document.addEventListener('srdashboard:shotmodechange', repaintShotColors);
  window.addEventListener('resize', function () {
    repaintAllShotVals();
    // Re-measure last-10 charts so preserveAspectRatio=none does not stretch a stale viewBox.
    document.querySelectorAll('.last10-chart-wrap').forEach(function (wrap) {
      const panel = wrap.closest('[data-range]');
      const rangeNum = panel ? parseInt(panel.dataset.range, 10) : NaN;
      let values = null;
      let rangeData = panel && panel._paintedRange;
      if (rangeData) values = last10ForDisplay(rangeData, displayOpts(wrap, rangeData));
      else if (lastLiveData && lastLiveData.ranges) {
        const r = lastLiveData.ranges.find(function (x) {
          return x.rangeNum === rangeNum;
        });
        if (r) {
          rangeData = r;
          values = last10ForDisplay(r, displayOpts(wrap, r));
        }
      }
      renderLast10Chart(wrap, values, rangeNum, rangeData);
    });
  });
}

function fillRangeHeader(header, rangeData) {
  delete header._crcHtml;
  header.style.backgroundColor = '';
  header.removeAttribute('title');
  if (header.classList.contains('crc-header') || header.querySelector('.crc-header-line')) {
    header.innerHTML = '';
  }
  header.className = 'range-header' + (rangeData.shooterName ? '' : ' empty');
  const h = formatRangeHeader(rangeData);
  const chip = formatShotChip(rangeData);

  let top = header.querySelector('.range-header-top');
  let metaRow = header.querySelector('.range-header-meta-row');
  let line3 = header.querySelector(':scope > .range-header-line3');

  if (!top || !metaRow || !line3) {
    header.innerHTML = '';
    top = document.createElement('div');
    top.className = 'range-header-top';
    top.innerHTML =
      '<div class="range-header-text"><div class="range-header-line1"></div></div>' +
      '<div class="range-header-actions">' +
      '<button type="button" class="range-qr-btn" title="Ergebnis-QR (Ring Reader)" aria-label="Ergebnis-QR">QR</button>' +
      '<div class="range-shot-chip"><canvas class="shot-val" role="img"></canvas></div>' +
      '</div>';
    header.appendChild(top);

    metaRow = document.createElement('div');
    metaRow.className = 'range-header-meta-row';
    metaRow.innerHTML = '<span class="range-club"></span><span class="shot-meta"></span>';
    header.appendChild(metaRow);

    line3 = document.createElement('div');
    line3.className = 'range-header-line3';
    line3.innerHTML = '<button type="button" class="range-discipline"></button><span class="range-stand"></span>';
    header.appendChild(line3);
  } else if (!header.querySelector('.range-qr-btn')) {
    const chip = header.querySelector('.range-shot-chip');
    if (chip && !chip.parentElement.classList.contains('range-header-actions')) {
      const actions = document.createElement('div');
      actions.className = 'range-header-actions';
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'range-qr-btn';
      btn.title = 'Ergebnis-QR (Ring Reader)';
      btn.setAttribute('aria-label', 'Ergebnis-QR');
      btn.textContent = 'QR';
      chip.parentElement.insertBefore(actions, chip);
      actions.appendChild(btn);
      actions.appendChild(chip);
    }
  }

  const qrBtn = header.querySelector('.range-qr-btn');
  if (qrBtn) {
    qrBtn.dataset.range = String(rangeData.rangeNum || '');
    if (rangeData.sessionResultId) {
      qrBtn.dataset.result = String(rangeData.sessionResultId);
    } else if (rangeData.resultId) {
      qrBtn.dataset.result = String(rangeData.resultId);
    } else {
      delete qrBtn.dataset.result;
    }
    const canExport = !!(
      (rangeData.warmupShots && rangeData.warmupShots.length) ||
      (rangeData.seriesShots && rangeData.seriesShots.length) ||
      (rangeData.shots && rangeData.shots.length)
    );
    qrBtn.disabled = !canExport;
    qrBtn.hidden = !rangeData.shooterName && !canExport;
  }

  header.querySelector('.range-sum-row')?.remove();

  // Migrate older span.shot-val nodes to canvas (live panels without remount).
  let shotVal = header.querySelector('.shot-val');
  if (shotVal && shotVal.tagName !== 'CANVAS') {
    const canvas = document.createElement('canvas');
    canvas.className = 'shot-val';
    canvas.setAttribute('role', 'img');
    shotVal.replaceWith(canvas);
    shotVal = canvas;
  }

  const line1 = header.querySelector('.range-header-line1');
  const clubEl = metaRow.querySelector('.range-club');
  let discEl = line3.querySelector('.range-discipline');
  const standEl = line3.querySelector('.range-stand');
  const shotMeta = metaRow.querySelector('.shot-meta');

  if (line1) {
    line1.textContent = h.line1;
    line1.title = rangeData.shooterName ? h.line1 : '';
  }
  if (clubEl) {
    clubEl.textContent = h.line2;
    clubEl.title = h.line2 || '';
    clubEl.hidden = !h.line2;
  }
  metaRow.hidden = !h.line2 && !chip.meta;
  if (discEl) {
    if (discEl.tagName !== 'BUTTON') {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = discEl.className || 'range-discipline';
      discEl.replaceWith(btn);
      discEl = btn;
    }
    const canToggle = canControlDisplay() && !!rangeData.shooterName;
    const manual = disciplineOverrideIsManual(rangeData);
    discEl.textContent = formatDisciplineHeader(rangeData);
    discEl.title = canToggle
      ? 'Disziplin. Tippen öffnet Automatisch / LG / LP / KK.'
      : (formatDisciplineHeader(rangeData) || '');
    discEl.classList.toggle('range-disc-toggle', canToggle);
    discEl.classList.toggle('is-manual', manual);
    discEl.disabled = !canToggle;
    if (canToggle) {
      discEl.dataset.range = String(rangeData.rangeNum || '');
      discEl.setAttribute('aria-haspopup', 'true');
      discEl.setAttribute('aria-expanded', disciplineMenuRange === rangeData.rangeNum ? 'true' : 'false');
      discEl.setAttribute('aria-controls', 'range-disc-menu');
      discEl.setAttribute('aria-label', discEl.title);
    } else {
      discEl.removeAttribute('data-range');
      discEl.removeAttribute('aria-haspopup');
      discEl.removeAttribute('aria-expanded');
      discEl.removeAttribute('aria-controls');
    }
  }
  if (standEl) standEl.textContent = h.stand;
  line3.hidden = false;
  if (shotVal) paintShotValCanvas(shotVal, chip.val);
  if (shotMeta) shotMeta.textContent = chip.meta;
}

function renderRangePanel(rangeData) {
  const panel = document.createElement('div');
  panel.className = 'range-panel';
  panel.dataset.range = rangeData.rangeNum;

  const header = document.createElement('div');
  fillRangeHeader(header, rangeData);
  panel.appendChild(header);

  const targetContainer = document.createElement('div');
  targetContainer.className = 'range-target' + (displayIsWarmup(rangeData) ? ' warmup' : '');
  panel.appendChild(targetContainer);

  const f = config.footer || {};
  const showLast10 = f.last10Int || f.last10Decimal;
  if (showLast10) {
    const chartWrap = document.createElement('div');
    chartWrap.className = 'last10-chart-wrap';
    panel.appendChild(chartWrap);
  }

  const footer = document.createElement('div');
  footer.className = 'range-footer';
  footer.innerHTML = renderFooter(rangeData);
  footer.dataset.seriesN = String(seriesOverviewCount(rangeData));
  panel.appendChild(footer);

  syncSeriesFocus(rangeData);
  renderTarget(targetContainer, rangeData, rangeData.isWarmup);
  wireSeriesClicks(footer, rangeData);
  paintSeriesFocusActive(footer, rangeData);
  if (showLast10) {
    const chartWrap = panel.querySelector('.last10-chart-wrap');
    if (chartWrap) renderLast10Chart(chartWrap, last10ForDisplay(rangeData), rangeData.rangeNum, rangeData);
  }
  rememberPaintedRange(panel, rangeData);
  panel.dataset.chromeSig = rangeChromeSignature(rangeData);

  return panel;
}

/** Strip target/chart/footer that legacy syncRangePanel attached next to the plugin mount. */
function stripLegacyPanelChrome(panel) {
  if (!panel) return;
  const kids = Array.prototype.slice.call(panel.children);
  for (let i = 0; i < kids.length; i++) {
    const child = kids[i];
    if (child.classList.contains('range-plugin-view') || child.classList.contains('range-header')) continue;
    if (
      child.classList.contains('last10-chart-wrap') ||
      child.classList.contains('range-footer') ||
      child.classList.contains('range-target')
    ) {
      child.remove();
    }
  }
}

function renderClassicRangeView(container, rangeData, opts) {
  if (!container || !rangeData) return;
  rememberPaintedRange(container, rangeData);

  // Drop leftover markup from another plugin (e.g. autorennen) before painting.
  if (
    container.querySelector('.ar-master-layout, .ar-shooter-layout, .plugin-fallback, .plugin-error') ||
    (container.dataset.pluginId && container.dataset.pluginId !== 'classic-range')
  ) {
    container.innerHTML = '';
  }
  container.dataset.pluginId = 'classic-range';

  syncSeriesFocus(rangeData);
  const disp = displayOpts(container, rangeData);

  // One chart lives inside the mount; drop duplicates left on the parent panel.
  const hostPanel = container.closest('.range-panel');
  if (hostPanel) stripLegacyPanelChrome(hostPanel);

  let targetEl = container.querySelector(':scope > .range-target');
  if (!targetEl) {
    targetEl = document.createElement('div');
    targetEl.className = 'range-target';
    container.appendChild(targetEl);
  }
  targetEl.classList.toggle('warmup', displayIsWarmup(rangeData, disp));
  targetEl.classList.toggle('all-shots-overlap', !!disp.allShotsOverlap);

  const f = config.footer || {};
  const showLast10 = f.last10Int || f.last10Decimal;
  // Keep a single direct-child chart (racey remounts used to append extras).
  const extraCharts = container.querySelectorAll(':scope > .last10-chart-wrap');
  for (let i = 1; i < extraCharts.length; i++) extraCharts[i].remove();
  let chartWrap = container.querySelector(':scope > .last10-chart-wrap');
  if (showLast10) {
    if (!chartWrap) {
      chartWrap = document.createElement('div');
      chartWrap.className = 'last10-chart-wrap';
      const footerEl = container.querySelector(':scope > .range-footer');
      if (footerEl) container.insertBefore(chartWrap, footerEl);
      else container.appendChild(chartWrap);
    }
    renderLast10Chart(chartWrap, last10ForDisplay(rangeData, disp), rangeData.rangeNum, rangeData);
  } else if (chartWrap) {
    chartWrap.remove();
  }

  let footerEl = container.querySelector(':scope > .range-footer');
  if (!footerEl) {
    footerEl = document.createElement('div');
    footerEl.className = 'range-footer';
    container.appendChild(footerEl);
  }
  const seriesN = seriesOverviewCount(rangeData);
  footerEl.innerHTML = renderFooter(rangeData, { analyse: isAnalyseMount(container) });
  footerEl.dataset.seriesN = String(seriesN);
  wireSeriesClicks(footerEl, rangeData);
  paintSeriesFocusActive(footerEl, rangeData);
  renderTarget(targetEl, rangeData, rangeData.isWarmup, opts);
}

function syncRangePanel(panel, r) {
  if (!panel || !r) return;
  if (isFrozenSessionView(panel)) return;
  rememberPaintedRange(panel, r);
  // Plugin mounts own target/chart/footer — never paint a second copy on the panel.
  if (panel.classList.contains('plugin-hosted') || panel.querySelector(':scope > .range-plugin-view')) {
    stripLegacyPanelChrome(panel);
    return;
  }
  const sig = rangeChromeSignature(r);
  if (panel.dataset.chromeSig === sig) return;
  panel.dataset.chromeSig = sig;

  const header = panel.querySelector('.range-header');
  const targetEl = panel.querySelector('.range-target');
  const footerEl = panel.querySelector('.range-footer');
  const f = config.footer || {};
  const showLast10 = f.last10Int || f.last10Decimal;
  if (header) fillRangeHeader(header, r);
  if (targetEl) targetEl.classList.toggle('warmup', displayIsWarmup(r));

  const seriesN = seriesOverviewCount(r);
  syncSeriesFocus(r);
  if (footerEl) {
    footerEl.innerHTML = renderFooter(r);
    footerEl.dataset.seriesN = String(seriesN);
    wireSeriesClicks(footerEl, r);
    paintSeriesFocusActive(footerEl, r);
  }
  if (showLast10) {
    let chartWrap = panel.querySelector('.last10-chart-wrap');
    if (!chartWrap) {
      chartWrap = document.createElement('div');
      chartWrap.className = 'last10-chart-wrap';
      panel.insertBefore(chartWrap, footerEl);
    }
    renderLast10Chart(chartWrap, last10ForDisplay(r), r.rangeNum, r);
  } else {
    const chartWrap = panel.querySelector('.last10-chart-wrap');
    if (chartWrap) chartWrap.remove();
  }
  renderTarget(targetEl, r, r.isWarmup);
}

/** Empty range shell for plugin-hosted UI: header + .range-plugin-view mount. */
function ensurePluginPanels(numRanges) {
  const grid = document.getElementById('ranges-grid');
  if (!grid) return;
  const n = Math.max(1, numRanges || (config && config.ranges) || 1);
  const inactive = inactiveRangeSet();
  const keep = new Set();
  for (let i = 1; i <= n; i++) {
    if (inactive[i]) continue;
    keep.add(i);
    let panel = grid.querySelector('.range-panel[data-range="' + i + '"]');
    if (!panel) {
      panel = document.createElement('div');
      panel.className = 'range-panel plugin-hosted';
      panel.dataset.range = String(i);
      const header = document.createElement('div');
      header.className = 'range-header';
      fillRangeHeader(header, { rangeNum: i });
      panel.appendChild(header);
      const mount = document.createElement('div');
      mount.className = 'range-plugin-view';
      panel.appendChild(mount);
      grid.appendChild(panel);
    } else if (!panel.querySelector('.range-plugin-view')) {
      const mount = document.createElement('div');
      mount.className = 'range-plugin-view';
      panel.appendChild(mount);
    }
    panel.classList.add('plugin-hosted');
    stripLegacyPanelChrome(panel);
  }
  grid.querySelectorAll('.range-panel').forEach(function (panel) {
    if (isWettkampfPanel(panel)) return;
    const num = parseInt(panel.dataset.range, 10);
    if (!keep.has(num)) panel.remove();
  });
  // appendChild moves an existing node — rebuild 1…N order so a re-activated
  // Bahn is not left at the end of the grid.
  for (let i = 1; i <= n; i++) {
    if (!keep.has(i)) continue;
    const panel = grid.querySelector('.range-panel[data-range="' + i + '"]');
    if (panel) grid.appendChild(panel);
  }
  ensureWettkampfPanel(grid);
}

function ensureWettkampfPanel(grid) {
  if (!grid) return;
  let panel = grid.querySelector('.range-panel[data-slot="wettkampf"]');
  if (!wettkampfTileEnabled()) {
    if (panel) panel.remove();
    return;
  }
  if (!panel) {
    panel = document.createElement('div');
    panel.className = 'range-panel plugin-hosted crc-panel crc-wettkampf-panel';
    panel.setAttribute('data-slot', 'wettkampf');
    const header = document.createElement('div');
    header.className = 'range-header crc-header';
    panel.appendChild(header);
    const mount = document.createElement('div');
    mount.className = 'range-plugin-view crc-wettkampf-view';
    mount.dataset.pluginId = masterdisplayPluginId || 'classic-range-condensed';
    panel.appendChild(mount);
    grid.appendChild(panel);
  }
  panel.classList.add('plugin-hosted', 'crc-panel', 'crc-wettkampf-panel');
  stripLegacyPanelChrome(panel);
  grid.appendChild(panel);
}

function updatePluginPanelHeader(rangeNum, rangeData) {
  const grid = document.getElementById('ranges-grid');
  if (!grid) return;
  const panel = grid.querySelector(`.range-panel[data-range="${rangeNum}"]`);
  if (!panel) return;
  const header = panel.querySelector('.range-header');
  if (!header) return;
  const data = rangeData || { rangeNum: rangeNum };
  const mount = panel.querySelector('.range-plugin-view');
  const condensed = isCondensedMasterdisplayPlugin(masterdisplayPluginId) ||
    (mount && isCondensedMasterdisplayPlugin(mount.dataset.pluginId));
  if (condensed) {
    // Do not paint Classic QR/chip/title chrome while Condensed is active —
    // a live frame before crc-panel is set used to mix the two headers.
    const api = condensedMasterdisplayApi(masterdisplayPluginId) ||
      condensedMasterdisplayApi(mount && mount.dataset.pluginId) ||
      window.SRClassicRangeCondensed ||
      window.SRWPS;
    if (api) {
      panel.classList.add('crc-panel');
      api.fillHeader(header, data);
    }
    return;
  }
  panel.classList.remove('crc-panel');
  fillRangeHeader(header, data);
}

function render(data) {
  lastLiveData = data;
  const grid = document.getElementById('ranges-grid');
  if (!grid || !data) return;

  // Masterdisplay maximum from config.ranges only — never grow the grid from live payloads.
  const configured = Math.max(1, (config && config.ranges) || 1);
  ensurePluginPanels(configured);

  const byNum = {};
  (data.ranges || []).forEach((r) => { byNum[r.rangeNum] = r; });
  const inactive = inactiveRangeSet();
  for (let i = 1; i <= configured; i++) {
    if (inactive[i]) continue;
    updatePluginPanelHeader(i, byNum[i] || { rangeNum: i });
  }
  syncRangeVisibility(data);
  paintWettkampfTile();
}

function paintWettkampfTile() {
  if (!wettkampfTileEnabled()) return;
  const api = condensedMasterdisplayApi(masterdisplayPluginId) || window.SRClassicRangeCondensed || window.SRWPS;
  const fn = api && api.paintWettkampf;
  if (typeof fn !== 'function') return;
  const panel = document.querySelector('.range-panel[data-slot="wettkampf"]');
  if (!panel) return;
  const mount = panel.querySelector('.range-plugin-view');
  const header = panel.querySelector('.range-header');
  fn(mount, header, lastWettkampf, lastLiveData);
}

async function poll() {
  try {
    const data = await fetchLive();
    if (data) render(data);
  } catch (e) {
    console.warn('Poll failed:', e);
  }
}
