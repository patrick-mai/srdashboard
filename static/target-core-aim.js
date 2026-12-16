// target-core-aim.js: Zielweg from SIDS (Scatt in der Scheibe), SCATT Basic.
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

const traceByRange = {};
const TRACE_FOLLOW_MS = 2000;

function ensureTraceState(rangeNum) {
  if (!traceByRange[rangeNum]) {
    traceByRange[rangeNum] = {
      points: [],
      gen: 0,
      dx: 0,
      dy: 0,
      anchor: null,
      lockedGen: null,
      shotNumber: 0,
      baseline: false,
      pendingShot: null,
      pendingGen: 0,
      pendingKey: '',
      lockedKey: '',
      archive: {},
      savedZoom: null,
      followUntil: 0,
      followTimer: 0,
      deferredGen: 0,
      deferredPoints: null,
      calDx: 0,
      calDy: 0
    };
  }
  return traceByRange[rangeNum];
}

function tracePointsOf(msg) {
  const raw = (msg && msg.points) || [];
  const out = [];
  for (let i = 0; i < raw.length && out.length < 400; i++) {
    const x = Number(raw[i].x);
    const y = Number(raw[i].y);
    if (!Number.isFinite(x) || !Number.isFinite(y)) continue;
    if (Math.abs(x) > 200 || Math.abs(y) > 200) continue;
    out.push({ x: x, y: y, shot: !!(raw[i].shot || raw[i].Shot) });
  }
  return out;
}

function shotPoint(points) {
  if (!points) return null;
  for (let i = 0; i < points.length; i++) {
    if (points[i].shot) return points[i];
  }
  return null;
}

function insertTraceAnchor(points, anchor) {
  if (!anchor || !points.length) return points;
  let best = 0;
  let bestD = Infinity;
  for (let i = 0; i < points.length; i++) {
    const d = Math.hypot(points[i].x - anchor.x, points[i].y - anchor.y);
    if (d < bestD) {
      bestD = d;
      best = i;
    }
  }
  if (bestD < 0.02) return points;
  const out = points.slice();
  out.splice(best, 0, { x: anchor.x, y: anchor.y });
  return out;
}

function traceDist(a, b) {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

function clearFollowHold(st) {
  if (!st) return;
  if (st.followTimer) {
    clearTimeout(st.followTimer);
    st.followTimer = 0;
  }
  st.followUntil = 0;
  st.deferredGen = 0;
  st.deferredPoints = null;
}

function followOpen(st) {
  return !!(st && st.followUntil && Date.now() < st.followUntil && st.anchor && st.lockedKey);
}

function pointNear(points, target, tol) {
  for (let i = 0; i < points.length; i++) {
    if (traceDist(points[i], target) <= tol) return i;
  }
  return -1;
}

// Same shot's trace keeps the OpticScore hole as origin. A buffer that still
// contains the anchor, or that continues from the tail, belongs to this shot.
// Anything else is the next aim and waits until the follow-through hold ends.
function adoptFollow(existing, anchor, incoming) {
  if (!incoming.length) return { points: existing, kept: true };
  if (pointNear(incoming, anchor, 0.5) >= 0) return { points: incoming, kept: true };
  const last = existing.length ? existing[existing.length - 1] : anchor;
  const overlap = pointNear(incoming, last, 0.3);
  if (overlap >= 0) {
    if (incoming.length >= existing.length - 2) return { points: incoming, kept: true };
    const out = existing.slice();
    for (let i = overlap + 1; i < incoming.length && out.length < 400; i++) out.push(incoming[i]);
    return { points: out, kept: true };
  }
  if (traceDist(incoming[0], last) <= 8) {
    const out = existing.slice();
    for (let i = 0; i < incoming.length && out.length < 400; i++) out.push(incoming[i]);
    return { points: out, kept: true };
  }
  return { points: existing, kept: false };
}

function scheduleFollowRelease(rangeNum) {
  const st = traceByRange[rangeNum];
  if (!st || !st.followUntil) return;
  if (st.followTimer) clearTimeout(st.followTimer);
  const token = st.followUntil;
  const wait = Math.max(0, token - Date.now());
  st.followTimer = setTimeout(function () {
    const cur = traceByRange[rangeNum];
    if (!cur || cur.followUntil !== token) return;
    cur.followTimer = 0;
    cur.followUntil = 0;
    if (!cur.deferredPoints) return;
    storeLockedTrace(cur);
    cur.gen = cur.deferredGen;
    cur.points = cur.deferredPoints;
    cur.lockedGen = null;
    cur.lockedKey = '';
    cur.anchor = null;
    cur.dx = cur.calDx || 0;
    cur.dy = cur.calDy || 0;
    cur.deferredGen = 0;
    cur.deferredPoints = null;
    paintTrace(rangeNum);
  }, wait + 30);
}

function traceSpread(points) {
  if (!points || points.length < 2) return 0;
  let max = 0;
  const a = points[0];
  for (let i = 1; i < points.length; i++) {
    const d = traceDist(points[i], a);
    if (d > max) max = d;
  }
  return max;
}

function tryPinTrace(rangeNum) {
  const st = traceByRange[rangeNum];
  if (!st || !st.pendingShot || !st.points.length) return;
  if (st.lockedGen === st.gen && st.anchor) return;
  const anchor = shotPoint(st.points);
  if (!anchor) return;
  const ts = getTargetScale(rangeNum);
  const unit = ts.dsgPerSvgUnit || 100;
  const sx = st.pendingShot.x / unit;
  const sy = st.pendingShot.y / unit;
  if (!Number.isFinite(sx) || !Number.isFinite(sy)) return;
  st.anchor = { x: anchor.x, y: anchor.y };
  st.dx = sx - anchor.x;
  st.dy = sy - anchor.y;
  st.calDx = st.dx;
  st.calDy = st.dy;
  st.lockedGen = st.gen;
  st.lockedKey = st.pendingKey || '';
  st.pendingShot = null;
  st.pendingKey = '';
  st.followUntil = Date.now() + TRACE_FOLLOW_MS;
  st.deferredGen = 0;
  st.deferredPoints = null;
  storeLockedTrace(st);
  scheduleFollowRelease(rangeNum);
}

function aimTraceFromShot(shot) {
  const raw = shot && shot.aimTrace;
  if (!raw || !raw.length) return null;
  const points = [];
  for (let i = 0; i < raw.length && points.length < 400; i++) {
    const x = Number(raw[i].x);
    const y = Number(raw[i].y);
    if (!Number.isFinite(x) || !Number.isFinite(y)) continue;
    if (Math.abs(x) > 200 || Math.abs(y) > 200) continue;
    points.push({ x: x, y: y, shot: !!(raw[i].shot || raw[i].Shot) });
  }
  if (!points.length) return null;
  const unit = (getTargetScale(null).dsgPerSvgUnit) || 100;
  const sx = Number(shot.x) / unit;
  const sy = Number(shot.y) / unit;
  const anchor = shotPoint(points) || points[points.length - 1];
  const dx = Number.isFinite(sx) ? sx - anchor.x : 0;
  const dy = Number.isFinite(sy) ? sy - anchor.y : 0;
  return {
    points: points,
    dx: dx,
    dy: dy,
    anchor: { x: anchor.x, y: anchor.y }
  };
}

/** Rebuild per-shot Zielweg archive from server aimTrace (survives browser refresh). */
function hydrateAimTraces(rangeNum, rangeData) {
  if (!Number.isFinite(rangeNum) || !rangeData) return;
  const st = ensureTraceState(rangeNum);
  function ingest(shot) {
    if (!shot) return;
    const key = shotTraceKey(shot);
    if (!key || st.archive[key]) return;
    const model = aimTraceFromShot(shot);
    if (model) st.archive[key] = model;
  }
  (rangeData.shots || []).forEach(ingest);
  (rangeData.warmupShots || []).forEach(ingest);
  const series = rangeData.seriesShots || [];
  for (let s = 0; s < series.length; s++) {
    (series[s] || []).forEach(ingest);
  }
  applyLatestCal(st, rangeData);
}

// The last hole minus its trace hit is the zero for the next aim.
// Each new shot replaces that correction.
function applyLatestCal(st, rangeData) {
  if (!st || !rangeData) return;
  const list = [];
  (rangeData.warmupShots || []).forEach(function (s) { list.push(s); });
  const series = rangeData.seriesShots || [];
  for (let s = 0; s < series.length; s++) {
    (series[s] || []).forEach(function (sh) { list.push(sh); });
  }
  (rangeData.shots || []).forEach(function (s) { list.push(s); });
  for (let i = list.length - 1; i >= 0; i--) {
    const model = st.archive[shotTraceKey(list[i])];
    if (!model || !Number.isFinite(model.dx) || !Number.isFinite(model.dy)) continue;
    st.calDx = model.dx;
    st.calDy = model.dy;
    return;
  }
}

function noteTraceShots(rangeNum, rangeData) {
  const st = ensureTraceState(rangeNum);
  const shots = (rangeData && rangeData.shots) || [];
  const shotNumber = rangeData && Number(rangeData.shotNumber) || 0;
  if (!st.baseline) {
    st.baseline = true;
    st.shotNumber = shotNumber;
    hydrateAimTraces(rangeNum, rangeData);
    return;
  }
  if (shotNumber < st.shotNumber) {
    st.points = [];
    st.anchor = null;
    st.lockedGen = null;
    st.dx = 0;
    st.dy = 0;
    st.calDx = 0;
    st.calDy = 0;
    st.pendingShot = null;
    st.pendingGen = 0;
    st.pendingKey = '';
    st.lockedKey = '';
    st.archive = {};
    st.savedZoom = null;
    clearFollowHold(st);
    clearShotTraceFocus(rangeNum);
    st.shotNumber = shotNumber;
    hydrateAimTraces(rangeNum, rangeData);
    return;
  }
  if (isFrozenSessionData(rangeData)) {
    hydrateAimTraces(rangeNum, rangeData);
    return;
  }
  if (shotNumber > st.shotNumber) {
    clearShotTraceFocus(rangeNum);
    storeLockedTrace(st);
    if (st.followTimer) {
      clearTimeout(st.followTimer);
      st.followTimer = 0;
    }
    st.followUntil = 0;
    const last = shots[shots.length - 1];
    const used = st.lockedGen === st.gen && st.anchor;
    if (last && Number.isFinite(Number(last.x)) && Number.isFinite(Number(last.y))) {
      st.pendingShot = { x: Number(last.x), y: Number(last.y) };
      st.pendingKey = shotTraceKey(last);
      if (st.deferredPoints && st.deferredPoints.length && st.deferredGen && st.deferredGen !== st.lockedGen) {
        st.gen = st.deferredGen;
        st.points = st.deferredPoints;
        st.lockedGen = null;
        st.lockedKey = '';
        st.anchor = null;
        st.dx = st.calDx || 0;
        st.dy = st.calDy || 0;
      } else if (!used) {
        st.lockedGen = null;
        st.lockedKey = '';
        st.anchor = null;
      }
    }
    st.deferredGen = 0;
    st.deferredPoints = null;
    st.shotNumber = shotNumber;
  }
  hydrateAimTraces(rangeNum, rangeData);
  tryPinTrace(rangeNum);
}

function shooterAimText(phase, pointCount) {
  if (phase === 'calibration') {
    if (pointCount > 0) return 'Kalibrierungsschuss';
    return 'Kalibrierungsschuss. Auf die Scheibe halten.';
  }
  if (phase === 'shot') return 'Gewerteter Schuss';
  return '';
}

function paintShooterAim(rangeNum, phase, pointCount) {
  if (!window.SRDisplay || SRDisplay.display !== 'shooter' || Number(SRDisplay.rangeNum) !== Number(rangeNum)) return;
  const el = document.getElementById('shooter-aim');
  if (!el) return;
  const text = shooterAimText(phase, pointCount);
  el.hidden = !text;
  el.textContent = text;
}

function renderTrace(rangeNum, msg) {
  const st = ensureTraceState(rangeNum);
  const gen = Number(msg && msg.gen) || 0;
  const incoming = tracePointsOf(msg);
  const phase = (msg && msg.phase) || '';
  st.phase = phase;
  if (incoming.length && traceSpread(incoming) < 0.4 && traceSpread(st.points) >= 0.4) {
    tryPinTrace(rangeNum);
    storeLockedTrace(st);
    paintTrace(rangeNum);
    paintShooterAim(rangeNum, phase, (st.points || []).length);
    return;
  }
  if (gen !== st.gen && followOpen(st)) {
    const adopted = adoptFollow(st.points, st.anchor, incoming);
    if (adopted.kept) {
      st.gen = gen;
      st.lockedGen = gen;
      st.points = adopted.points;
      st.deferredGen = 0;
      st.deferredPoints = null;
      storeLockedTrace(st);
      paintTrace(rangeNum);
      paintShooterAim(rangeNum, phase, (st.points || []).length);
      return;
    }
    clearFollowHold(st);
  }
  if (gen !== st.gen) {
    storeLockedTrace(st);
    st.gen = gen;
    st.lockedGen = null;
    st.lockedKey = '';
    st.anchor = null;
    st.dx = st.calDx || 0;
    st.dy = st.calDy || 0;
    clearFollowHold(st);
  }
  if (gen === st.gen && st.lockedGen === st.gen && st.anchor) {
    const adopted = adoptFollow(st.points, st.anchor, incoming);
    if (adopted.kept) st.points = adopted.points;
  } else {
    st.points = incoming;
  }
  tryPinTrace(rangeNum);
  storeLockedTrace(st);
  paintTrace(rangeNum);
  paintShooterAim(rangeNum, phase, (st.points || []).length);
}

function traceSvgs(rangeNum) {
  const list = [];
  const seen = [];
  function add(svg) {
    if (!svg || seen.indexOf(svg) >= 0) return;
    seen.push(svg);
    list.push(svg);
  }
  document.querySelectorAll(
    '.range-panel[data-range="' + rangeNum + '"] svg.target-svg-root, .analyse-panel[data-range="' + rangeNum + '"] svg.target-svg-root'
  ).forEach(add);
  if (window.SRDisplay && SRDisplay.display === 'shooter' && Number(SRDisplay.rangeNum) === Number(rangeNum)) {
    const root = document.getElementById('shooter-plugin-view');
    if (root) add(root.querySelector('svg.target-svg-root'));
  }
  return list;
}

function shotTraceKey(shot) {
  if (!shot) return '';
  const dec = Number(shot.decValue);
  const decS = Number.isFinite(dec) ? dec.toFixed(1) : '';
  return [shot.x, shot.y, decS, shot.at || '', shot.receivedAt || ''].join('|');
}

function snapshotTrace(st) {
  return {
    points: (st.points || []).map(function (p) { return { x: p.x, y: p.y }; }),
    dx: st.dx,
    dy: st.dy,
    anchor: st.anchor ? { x: st.anchor.x, y: st.anchor.y } : null
  };
}

function storeLockedTrace(st) {
  if (!st || !st.lockedKey || st.lockedGen !== st.gen) return;
  st.archive[st.lockedKey] = snapshotTrace(st);
}

function emptyTraceModel() {
  return { points: [], dx: 0, dy: 0, anchor: null, locked: false };
}

function modelFromSaved(saved) {
  return {
    points: saved.points,
    dx: saved.dx,
    dy: saved.dy,
    anchor: saved.anchor,
    locked: true
  };
}

function archiveForShot(rangeNum, shot) {
  const st = traceByRange[rangeNum];
  if (!st || !shot) return null;
  return st.archive[shotTraceKey(shot)] || null;
}

function traceHost(svg) {
  return svg && svg.closest('.analyse-panel, .range-panel, .classic-range-view');
}

function traceModelForHost(rangeNum, host) {
  const st = traceByRange[rangeNum];
  const data = (host && host._paintedRange) || liveRangeData(rangeNum);
  const focusIdx = focusedShotIndex(rangeNum, data, host);
  if (focusIdx >= 0) {
    const shots = shotsForDisplay(data, displayOpts(host, data));
    const saved = archiveForShot(rangeNum, shots[focusIdx]);
    return saved ? modelFromSaved(saved) : emptyTraceModel();
  }
  if (host && (isFrozenSessionView(host) || isFrozenSessionData(data))) {
    const shots = shotsForDisplay(data, displayOpts(host, data));
    const saved = archiveForShot(rangeNum, shots[shots.length - 1]);
    return saved ? modelFromSaved(saved) : emptyTraceModel();
  }
  if (st && st.points.length) {
    const locked = st.lockedGen === st.gen;
    return {
      points: st.points,
      dx: locked ? st.dx : (st.calDx || 0),
      dy: locked ? st.dy : (st.calDy || 0),
      anchor: locked ? st.anchor : null,
      locked: locked
    };
  }
  // After refresh the live buffer is empty — show the last shot's stored Zielweg.
  const shots = shotsForDisplay(data, displayOpts(host, data));
  if (shots.length) {
    const saved = archiveForShot(rangeNum, shots[shots.length - 1]);
    if (saved) return modelFromSaved(saved);
  }
  return emptyTraceModel();
}

function traceRadius(points, dx, dy) {
  let maxR = 0;
  for (let i = 0; i < points.length; i++) {
    const r = Math.hypot(points[i].x + dx, points[i].y + dy);
    if (r > maxR) maxR = r;
  }
  return maxR;
}

function windowForTrace(rangeNum, maxR) {
  const ts = getTargetScale(rangeNum);
  const half = Math.min(ts.svgSize / 2, Math.max(ts.ring8RadiusMm, maxR + 6));
  return clampZoomWindow(
    rangeNum,
    ts.centerX - half, ts.centerX + half,
    ts.centerY - half, ts.centerY + half
  );
}

function copyZoom(box) {
  if (!box) return null;
  return { x: box.x, y: box.y, w: box.w, h: box.h };
}

function fitViewToTrace(rangeNum, svg, model) {
  const st = traceByRange[rangeNum];
  if (!svg || !model) return;
  const key = (svg.dataset && svg.dataset.viewKey) || ('r:' + rangeNum);
  const hover = focusedShotIndex(rangeNum, null, null) >= 0;
  const win = windowForTrace(rangeNum, traceRadius(model.points, model.dx, model.dy));
  if (hover) {
    if (st) {
      if (!st.savedZoom) st.savedZoom = {};
      if (!st.savedZoom[key]) {
        st.savedZoom[key] = {
          box: copyZoom(zoomStateByRange[key]),
          user: !!userZoomedByRange[key]
        };
      }
    }
    const hold = st && st.savedZoom && st.savedZoom[key] && st.savedZoom[key].box;
    if (!model.points.length && hold) {
      applyViewBox(svg, hold, rangeNum);
      return;
    }
    if (hold && hold.w > win.w + 0.5) {
      applyViewBox(svg, hold, rangeNum);
    } else {
      applyViewBox(svg, win, rangeNum);
    }
    return;
  }
  const kept = st && st.savedZoom && st.savedZoom[key];
  if (kept) {
    if (kept.box) zoomStateByRange[key] = kept.box;
    userZoomedByRange[key] = !!kept.user;
    delete st.savedZoom[key];
    if (kept.box) applyViewBox(svg, kept.box, rangeNum);
  }
  if (userZoomedByRange[key]) return;
  const cur = zoomStateByRange[key];
  if (cur && cur.w > win.w + 0.5) return;
  if (!model.points.length) return;
  zoomStateByRange[key] = win;
  applyViewBox(svg, win, rangeNum);
}

function paintTrace(rangeNum) {
  const svgs = traceSvgs(rangeNum);
  if (!svgs.length) return;
  const ts = getTargetScale(rangeNum);
  svgs.forEach(function (svg) {
    const model = traceModelForHost(rangeNum, traceHost(svg));
    let raw = model.points || [];
    const dx = model.dx || 0;
    const dy = model.dy || 0;
    if (model.locked) raw = insertTraceAnchor(raw, model.anchor);
    const coords = [];
    for (let i = 0; i < raw.length; i++) {
      coords.push((ts.centerX + raw[i].x + dx).toFixed(3) + ',' + (ts.centerY - (raw[i].y + dy)).toFixed(3));
    }
    const pointsAttr = coords.join(' ');
    let g = svg.querySelector('.target-trace');
    const shots = svg.querySelector('.target-shots');
    if (!g) {
      g = document.createElementNS('http://www.w3.org/2000/svg', 'g');
      g.setAttribute('class', 'target-trace');
      g.setAttribute('pointer-events', 'none');
      if (shots) svg.insertBefore(g, shots);
      else svg.appendChild(g);
    } else if (shots && g.nextSibling !== shots) {
      svg.insertBefore(g, shots);
    }
    g.textContent = '';
    if (pointsAttr) {
    const halo = document.createElementNS('http://www.w3.org/2000/svg', 'polyline');
    const line = document.createElementNS('http://www.w3.org/2000/svg', 'polyline');
    [halo, line].forEach(function (el) {
      el.setAttribute('points', pointsAttr);
      el.setAttribute('fill', 'none');
      el.setAttribute('stroke-linejoin', 'round');
      el.setAttribute('stroke-linecap', 'round');
    });
    halo.setAttribute('stroke', '#f4f7f8');
    halo.setAttribute('stroke-width', '0.55');
    line.setAttribute('stroke', '#147a3d');
    line.setAttribute('stroke-width', '0.28');
    line.setAttribute('class', 'target-trace-line');
    g.appendChild(halo);
    g.appendChild(line);
    const end = raw[raw.length - 1];
    const dot = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
    dot.setAttribute('class', 'target-trace-dot');
    dot.setAttribute('cx', (ts.centerX + end.x + dx).toFixed(3));
    dot.setAttribute('cy', (ts.centerY - (end.y + dy)).toFixed(3));
    dot.setAttribute('r', '0.55');
    dot.setAttribute('fill', '#147a3d');
    dot.setAttribute('stroke', '#f4f7f8');
    dot.setAttribute('stroke-width', '0.15');
    g.appendChild(dot);
    }
    fitViewToTrace(rangeNum, svg, model);
  });
}
