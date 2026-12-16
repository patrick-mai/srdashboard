// target-core-series.js: series focus and footer.
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

function footerItem(label, value, visible) {
  if (!visible) return '';
  return `<span class="footer-item"><span class="label">${label}:</span><span class="value">${value}</span></span>`;
}

function footerItemTwoLines(label, line1, line2, visible) {
  if (!visible) return '';
  return `<span class="footer-item footer-item-twolines"><span class="label">${label}:</span><span class="value"><span class="value-line">${line1}</span><span class="value-line">${line2}</span></span></span>`;
}

const SERIES_LEN = 10;

function chunkSeries(shots, size) {
  const out = [];
  if (!shots || !shots.length || size <= 0) return out;
  for (let i = 0; i < shots.length; i += size) {
    out.push(shots.slice(i, i + size));
  }
  return out;
}

function seriesShotsForFocus(rangeData, focus) {
  if (!focus) return null;
  if (focus.live) return rangeData.shots || [];
  if ((focus.kind || 'comp') === 'warmup') {
    return chunkSeries(rangeData.warmupShots || [], SERIES_LEN)[focus.index] || [];
  }
  return (rangeData.seriesShots || [])[focus.index] || [];
}

function isAnalyseMount(el) {
  return !!(el && el.closest && el.closest('.analyse-layout, .analyse-panel'));
}

function allShotsOverlapOn(host, rangeData) {
  if (!rangeData || !allShotsOverlapByKey[focusKey(rangeData)]) return false;
  return isAnalyseMount(host);
}

function displayOpts(host, rangeData) {
  return { allShotsOverlap: allShotsOverlapOn(host, rangeData) };
}

function shotCopy(s, extra) {
  return Object.assign({}, s, extra || {});
}

/** Every retained shot: Probe first (flagged), then Wertung. Open series is not copied twice. */
function allShotsWithWarmupOverlap(rangeData) {
  const out = [];
  const warm = (rangeData && rangeData.warmupShots) || [];
  for (let i = 0; i < warm.length; i++) {
    out.push(shotCopy(warm[i], { overlapWarmup: true }));
  }
  if (!rangeData || rangeData.isWarmup) return out;
  const series = rangeData.seriesShots || [];
  for (let i = 0; i < series.length; i++) {
    const chunk = series[i] || [];
    for (let j = 0; j < chunk.length; j++) out.push(shotCopy(chunk[j]));
  }
  const open = rangeData.shots || [];
  if (open.length > 0 && open.length < SERIES_LEN) {
    for (let i = 0; i < open.length; i++) out.push(shotCopy(open[i]));
  }
  return out;
}

function competitionShotsPresent(rangeData) {
  if (!rangeData || rangeData.isWarmup) return false;
  if ((rangeData.seriesShots || []).length) return true;
  return ((rangeData.shots || []).length) > 0;
}

/** Triangle follows the series on the target: Probe review or live warmup. */
function displayIsWarmup(rangeData, opts) {
  if (opts && opts.allShotsOverlap && competitionShotsPresent(rangeData)) return false;
  const focus = rangeData && seriesFocusByRange[focusKey(rangeData)];
  if (focus != null) return (focus.kind || 'comp') === 'warmup';
  return !!(rangeData && rangeData.isWarmup);
}

/** Shots currently drawn on the target (live, a reviewed series, or Analyse all-shots). */
function shotsForDisplay(rangeData, opts) {
  if (opts && opts.allShotsOverlap) {
    const all = allShotsWithWarmupOverlap(rangeData);
    if (all.length) return all;
  }
  const focus = seriesFocusByRange[focusKey(rangeData)];
  if (focus != null) {
    const series = seriesShotsForFocus(rangeData, focus);
    if (series && series.length) return series;
  }
  return (rangeData && rangeData.shots) || [];
}

/** Bar-chart values for the shots currently drawn. Never a rolling window of shots already cleared off the disc. */
function last10ForDisplay(rangeData, opts) {
  const shots = shotsForDisplay(rangeData, opts);
  if (shots && shots.length) {
    const shown = shots.length > SERIES_LEN ? shots.slice(shots.length - SERIES_LEN) : shots;
    return shown.map(function (s) { return Number(s.decValue); });
  }
  return (rangeData && rangeData.last10Values) || [];
}

function toggleAllShotsOverlap(rangeData) {
  const key = focusKey(rangeData);
  if (allShotsOverlapByKey[key]) {
    delete allShotsOverlapByKey[key];
  } else {
    allShotsOverlapByKey[key] = true;
    delete seriesFocusByRange[key];
  }
  userZoomedByRange[key] = false;
  pinFullUntilNewShotByRange[key] = false;
  resetRangeZoom(key, rangeData && rangeData.rangeNum);
}

/** Drop series review when a newer shot arrives or the series list no longer has that index. */
function syncSeriesFocus(rangeData) {
  if (!rangeData) return;
  const key = focusKey(rangeData);
  const n = rangeData.rangeNum;
  const focus = seriesFocusByRange[key];
  if (!focus) return;
  if ((rangeData.shotNumber || 0) > focus.atShotNumber) {
    delete seriesFocusByRange[key];
    userZoomedByRange[key] = false;
    pinFullUntilNewShotByRange[key] = false;
    resetRangeZoom(key, n);
    return;
  }
  if (focus.live) {
    if (!((rangeData.shots || []).length)) {
      delete seriesFocusByRange[key];
      userZoomedByRange[key] = false;
      resetRangeZoom(key, n);
    }
    return;
  }
  const series = seriesShotsForFocus(rangeData, focus);
  if (focus.index < 0 || !(series || []).length) {
    delete seriesFocusByRange[key];
    userZoomedByRange[key] = false;
    resetRangeZoom(key, n);
  }
}

function setSeriesFocus(rangeNum, index, rangeData, live, kind) {
  const data = (rangeNum && typeof rangeNum === 'object') ? rangeNum : rangeData;
  const key = focusKey(data, data && data.rangeNum);
  const n = data && data.rangeNum;
  const k = kind || 'comp';
  const cur = seriesFocusByRange[key];
  if (cur && cur.index === index && !!cur.live === !!live && (cur.kind || 'comp') === k) {
    delete seriesFocusByRange[key];
  } else {
    seriesFocusByRange[key] = {
      index: index,
      kind: k,
      live: !!live,
      atShotNumber: (data && data.shotNumber) || 0
    };
  }
  // Force autofit for the newly shown set.
  userZoomedByRange[key] = false;
  pinFullUntilNewShotByRange[key] = false;
  resetRangeZoom(key, n);
}

function paintSeriesFocusActive(footerEl, rangeData) {
  if (!footerEl) return;
  const data = (rangeData && typeof rangeData === 'object') ? rangeData : { rangeNum: rangeData };
  const focus = seriesFocusByRange[focusKey(data)];
  footerEl.querySelectorAll('.serien-col').forEach(function (btn) {
    const idx = parseInt(btn.dataset.seriesIdx, 10);
    const kind = btn.getAttribute('data-series-kind') || 'comp';
    const on = focus != null && idx === focus.index &&
      (focus.kind || 'comp') === kind &&
      !!focus.live === (btn.getAttribute('data-series-live') === '1');
    btn.classList.toggle('is-active', on);
    btn.setAttribute('aria-pressed', on ? 'true' : 'false');
  });
}

function wireSeriesClicks(footerEl, rangeData) {
  if (!footerEl || !rangeData) return;
  footerEl.onclick = function (ev) {
    const allBtn = ev.target.closest('.serien-all-toggle');
    if (allBtn && footerEl.contains(allBtn)) {
      toggleAllShotsOverlap(rangeData);
      const data = rangeDataForRepaint(rangeData);
      const mount = footerEl.closest('.classic-range-view') || footerEl.closest('.range-plugin-view');
      if (mount && mount.classList.contains('classic-range-view')) {
        renderClassicRangeView(mount, data);
      }
      return;
    }
    const btn = ev.target.closest('.serien-col');
    if (!btn || !footerEl.contains(btn)) return;
    const idx = parseInt(btn.dataset.seriesIdx, 10);
    if (!Number.isFinite(idx)) return;
    const isLive = btn.getAttribute('data-series-live') === '1';
    const kind = btn.getAttribute('data-series-kind') || 'comp';
    const series = seriesShotsForFocus(rangeData, { index: idx, live: isLive, kind: kind });
    if (!series || !series.length) return;
    delete allShotsOverlapByKey[focusKey(rangeData)];
    setSeriesFocus(rangeData, idx, rangeData, isLive, kind);
    // Frozen Analyse results keep their snapshot. Live stands refresh from the lane payload.
    const data = rangeDataForRepaint(rangeData);
    const mount = footerEl.closest('.classic-range-view') || footerEl.closest('.range-plugin-view');
    const panel = footerEl.closest('.range-panel');
    if (mount && mount.classList.contains('classic-range-view')) {
      renderClassicRangeView(mount, data);
    } else if (panel) {
      const targetEl = panel.querySelector('.range-target');
      if (targetEl) renderTarget(targetEl, data, data.isWarmup);
      paintSeriesFocusActive(footerEl, data);
    }
  };
}

function plannedSeriesCount(rangeData) {
  const total = Number(rangeData && rangeData.totalShotsToFire) || 0;
  if (total <= 0) return 0;
  return Math.ceil(total / SERIES_LEN);
}

function sumShots(shots) {
  let sumInt = 0;
  let sumDec = 0;
  for (let i = 0; i < shots.length; i++) {
    sumInt += Number(shots[i].fullValue) || 0;
    sumDec += Number(shots[i].decValue) || 0;
  }
  return { sumInt: sumInt, sumDec: sumDec };
}

function seriesCol(kind, index, label, intV, decV, shots, live) {
  return {
    kind: kind,
    index: index,
    label: label,
    intV: intV,
    decV: decV,
    shots: shots || [],
    live: !!live
  };
}

/** Probe series from retained warmupShots (10-shot chunks; last may be short). */
function warmupSeriesColumns(rangeData) {
  const chunks = chunkSeries(rangeData.warmupShots || [], SERIES_LEN);
  const inWarmup = !!rangeData.isWarmup;
  return chunks.map(function (chunk, i) {
    const s = sumShots(chunk);
    const live = inWarmup && i === chunks.length - 1 && chunk.length > 0 && chunk.length < SERIES_LEN;
    return seriesCol('warmup', i, 'P' + (i + 1), s.sumInt, s.sumDec, chunk, live);
  });
}

/** Competition series only — during Probe these live in warmupShots instead. */
function competitionSeriesColumns(rangeData) {
  if (rangeData.isWarmup) return [];
  const ints = (rangeData.seriesSumsInt || []).slice();
  const decs = (rangeData.seriesSums || []).slice();
  const seriesShots = rangeData.seriesShots || [];
  const shots = rangeData.shots || [];
  const liveOpen = shots.length > 0 && shots.length < SERIES_LEN;
  const sumsHaveOpen = ints.length > seriesShots.length;
  if (liveOpen && !sumsHaveOpen) {
    const s = sumShots(shots);
    ints.push(s.sumInt);
    decs.push(s.sumDec);
  }
  const n = Math.max(ints.length, decs.length, seriesShots.length, plannedSeriesCount(rangeData));
  const cols = [];
  for (let i = 0; i < n; i++) {
    const live = liveOpen && i === (ints.length - 1);
    const shotList = live ? shots : (seriesShots[i] || []);
    cols.push(seriesCol(
      'comp',
      i,
      String(i + 1),
      ints[i] != null ? ints[i] : null,
      decs[i] != null ? decs[i] : null,
      shotList,
      live
    ));
  }
  return cols;
}

/** Series columns: Probe (P1…) first, then Wertung (1…); pad Wertung to the program length. */
function seriesDisplayColumns(rangeData) {
  const cols = warmupSeriesColumns(rangeData).concat(competitionSeriesColumns(rangeData));
  const shots = rangeData.shots || [];
  let currentIdx = -1;
  for (let i = 0; i < cols.length; i++) {
    if (cols[i].live) currentIdx = i;
  }
  if (currentIdx < 0 && shots.length === SERIES_LEN) {
    const kind = rangeData.isWarmup ? 'warmup' : 'comp';
    for (let i = cols.length - 1; i >= 0; i--) {
      if (cols[i].kind === kind && (cols[i].shots || []).length === SERIES_LEN) {
        currentIdx = i;
        break;
      }
    }
  }
  return { cols: cols, n: cols.length, currentIdx: currentIdx };
}

function seriesOverviewCount(rangeData) {
  return seriesDisplayColumns(rangeData).n;
}

function allShotsToggleHtml(rangeData) {
  const on = !!allShotsOverlapByKey[focusKey(rangeData)];
  return '<button type="button" class="serien-all-toggle' + (on ? ' is-active' : '') +
    '" aria-pressed="' + (on ? 'true' : 'false') +
    '" title="Alle Schüsse, Probe überlappend">Alle</button>';
}

function renderFooter(rangeData, opts) {
  const analyse = !!(opts && opts.analyse);
  const f = config.footer || {};
  const w = rangeData.currentValue != null && f.currentShotValue ? rangeData.currentValue.toFixed(1) : '–';
  const t = rangeData.currentTeiler != null && f.teiler ? rangeData.currentTeiler.toFixed(1) : '–';
  const best =
    f.teiler && rangeData.bestTeilerShot > 0
      ? Number(rangeData.bestTeiler).toFixed(1) + ' #' + rangeData.bestTeilerShot
      : '–';
  const sumInt = f.overallSumInt || f.overallSumDecimal ? String(rangeData.overallSumInt ?? 0) : '–';
  const sumDec = f.overallSumInt || f.overallSumDecimal ? (rangeData.overallSumDecimal ?? 0).toFixed(1) : '–';
  const hasPred = (rangeData.predictionInt != null && rangeData.predictionInt > 0) || (rangeData.predictionDecimal != null && rangeData.predictionDecimal > 0);
  const predInt = f.predictionInt || f.predictionDecimal ? (hasPred ? String(rangeData.predictionInt ?? 0) : '–') : '–';
  const predDec = f.predictionInt || f.predictionDecimal ? (hasPred ? (rangeData.predictionDecimal ?? 0).toFixed(1) : '–') : '–';
  const sharp = f.shotNumber ? (rangeData.shotNumber ?? '–') : '–';

  const thLabel = (label) => '<th class="footer-th footer-th-label"><span class="footer-label">' + label + ':</span></th>';
  const thValue = (val) => '<th class="footer-th footer-th-value"><span class="footer-value">' + val + '</span></th>';
  const thValueLeft = (val) => '<th class="footer-th footer-th-value footer-value-left"><span class="footer-value">' + val + '</span></th>';
  const tdLabel = (label) => '<td class="footer-td footer-td-label"><span class="footer-label">' + (label ? label + ':' : '') + '</span></td>';
  const tdValue = (val) => '<td class="footer-td footer-td-value"><span class="footer-value">' + val + '</span></td>';
  const tdValueLeft = (val) => '<td class="footer-td footer-td-value footer-value-left"><span class="footer-value">' + val + '</span></td>';

  let serienHtml = '';
  if (f.seriesSumsInt || f.seriesSumsDecimal) {
    const colsModel = seriesDisplayColumns(rangeData);
    const n = colsModel.n;
    const showInt = !!f.seriesSumsInt;
    const showDec = !!f.seriesSumsDecimal;
    let cols = '';
    if (n === 0) {
      cols = '<span class="serien-col serien-empty"><span class="serien-cell">–</span></span>';
    } else {
      for (let i = 0; i < n; i++) {
        const col = colsModel.cols[i];
        const intV = col.intV != null ? String(col.intV) : '';
        const decV = col.decV != null ? Number(col.decV).toFixed(1) : '';
        const hasShots = (col.shots && col.shots.length) || col.live;
        const pad = showDec && intV !== '' ? '<span class="serien-frac-slot" aria-hidden="true">.0</span>' : '';
        const tag = hasShots ? 'button' : 'span';
        const reviewing = seriesFocusByRange[focusKey(rangeData)] != null;
        const allOn = analyse && !!allShotsOverlapByKey[focusKey(rangeData)];
        const current = !reviewing && !allOn && i === colsModel.currentIdx;
        const warmupCls = col.kind === 'warmup' ? ' serien-warmup' : '';
        const titleKind = col.kind === 'warmup' ? 'Probeserie ' : 'Serie ';
        const titleNum = col.kind === 'warmup' ? (col.index + 1) : col.label;
        const attrs = hasShots
          ? ' type="button" class="serien-col' + warmupCls + (current ? ' serien-current' : '') + '" data-series-idx="' + col.index + '"' +
            ' data-series-kind="' + col.kind + '"' +
            (col.live ? ' data-series-live="1"' : '') +
            ' title="' + titleKind + titleNum + ' auf Scheibe anzeigen"'
          : ' class="serien-col serien-unavailable' + warmupCls + '"';
        cols += '<' + tag + attrs + '>' +
          '<span class="serien-cell serien-idx">' + col.label + '</span>';
        if (showInt) cols += '<span class="serien-cell serien-ints">' + intV + pad + '</span>';
        if (showDec) cols += '<span class="serien-cell serien-decs">' + decV + '</span>';
        cols += '</' + tag + '>';
      }
    }
    serienHtml =
      '<div class="footer-serien-row' + (n > 4 ? ' serien-many' : '') + (analyse ? ' has-all-toggle' : '') + '">' +
      '<span class="footer-label">Serien:</span>' +
      '<span class="serien-grid serien-cols">' + cols + '</span>' +
      (analyse ? allShotsToggleHtml(rangeData) : '') +
      '</div>';
  }
  if (analyse && !serienHtml) {
    serienHtml =
      '<div class="footer-serien-row has-all-toggle">' +
      allShotsToggleHtml(rangeData) +
      '</div>';
  }

  const innerTableWithValues =
    '<table class="footer-inner-table"><thead><tr>' +
    thLabel('Wert') + thValue(w) + thLabel('Teiler') + thValue(t) + thLabel('Summe') + thValueLeft(sumInt) + thLabel('Prognose') + thValueLeft(predInt) +
    '</tr></thead><tbody><tr>' +
    tdLabel('Schuss') + tdValue(sharp) + tdLabel('Bester T') + tdValue(best) + tdLabel('') + tdValueLeft(sumDec) + tdLabel('') + tdValueLeft(predDec) +
    '</tr></tbody></table>';

  const rng = rangeData && rangeData.rangeNum;
  const scattLink = rng
    ? '<a class="scatt-file" href="/api/scatt?range=' + rng + '">Scatt-Datei</a>'
    : '';

  return (
    '<div class="footer-stack">' +
    innerTableWithValues +
    serienHtml +
    scattLink +
    '</div>'
  );
}
