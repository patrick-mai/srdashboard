// target-core-scheibe.js: target scale, zoom, SVG target, shot circles.
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

function updateTargetContext(rangeNum, rangeData) {
  const profileId = resolveTargetProfileId(rangeNum, rangeData);
  const prev = targetContextByRange[rangeNum];
  const registry = window.SRTargetRegistry;
  let scale;
  if (registry && typeof registry.buildScale === 'function') {
    scale = registry.buildScale(registry.getProfile(profileId));
  } else {
    scale = {
      profileId: profileId,
      file: '10_m_Air_Rifle_target.svg',
      dsgPerSvgUnit: DEFAULT_DSG_PER_SVG_UNIT,
      svgSize: DEFAULT_SVG_VIEW_SIZE,
      centerX: DEFAULT_SVG_CENTER,
      centerY: DEFAULT_SVG_CENTER,
      targetDiameterMm: TARGET_DIAMETER_MM,
      tenRingDiameterMm: TEN_RING_DIAMETER_MM,
      oneRingSvg: ONE_RING_SVG,
      ring8RadiusMm: RING_8_RADIUS_MM,
      shotRadiusSvg: SHOT_RADIUS_SVG,
      last10Max: 10.9
    };
  }
  if (prev && prev.profileId && prev.profileId !== scale.profileId) {
    resetRangeZoom(viewKey(rangeData, rangeNum), rangeNum);
  }
  if (scale.coordRadiusNeedsRefinement) {
    console.warn(
      'SRDashboard: target profile "' + scale.profileId +
      '" uses an unverified OpticScore coord scale (coordRadiusMm=' +
      scale.coordRadiusMm + '); shot placement may be off until log-verified.'
    );
  }
  targetContextByRange[rangeNum] = scale;
  activeScaleRangeNum = rangeNum;
  return scale;
}

function getTargetScale(rangeNum) {
  const n = rangeNum != null ? rangeNum : activeScaleRangeNum;
  if (n != null && targetContextByRange[n]) return targetContextByRange[n];
  return {
    profileId: 'air_rifle_10m',
    file: '10_m_Air_Rifle_target.svg',
    dsgPerSvgUnit: DEFAULT_DSG_PER_SVG_UNIT,
    svgSize: DEFAULT_SVG_VIEW_SIZE,
    centerX: DEFAULT_SVG_CENTER,
    centerY: DEFAULT_SVG_CENTER,
    targetDiameterMm: TARGET_DIAMETER_MM,
    tenRingDiameterMm: TEN_RING_DIAMETER_MM,
    oneRingSvg: ONE_RING_SVG,
    ring8RadiusMm: RING_8_RADIUS_MM,
    shotRadiusSvg: SHOT_RADIUS_SVG,
    last10Max: 10.9
  };
}

function getShotPelletRadius(rangeNum) {
  const ts = getTargetScale(rangeNum);
  return ts.shotRadiusSvg != null ? ts.shotRadiusSvg : SHOT_RADIUS_SVG;
}

function getShotFillRadius(rangeNum) {
  // Fill stays inside the stroke so the outline sits around the disk, not in it.
  return Math.max(0.05, getShotPelletRadius(rangeNum) - getShotStrokeWidth());
}

function getShotRingRadius(rangeNum) {
  // SVG stroke is centered on r; this puts the outer edge at the pellet radius.
  return Math.max(0.05, getShotPelletRadius(rangeNum) - getShotStrokeWidth() / 2);
}

function getShotStrokeWidth() {
  const w = Number(config && config.shotStrokeWidth);
  if (!Number.isFinite(w) || w <= 0) return DEFAULT_SHOT_STROKE_SVG;
  return Math.min(w, 2);
}

/** Optional base URL for the target face (e.g. plugin assetsBase). Empty → /assets/. */
let targetAssetBase = '';

function setTargetAssetBase(base) {
  const next = base ? String(base).replace(/\/?$/, '/') : '';
  if (next === targetAssetBase) return;
  targetAssetBase = next;
  // Force face remount on next render so the new href is picked up.
  document.querySelectorAll('svg.target-svg-root').forEach(function (el) {
    el.remove();
  });
}

function resolveTargetUrl(rangeNum) {
  const ts = getTargetScale(rangeNum);
  const file = (ts.file || '10_m_Air_Rifle_target.svg').replace(/^.*[\\/]/, '');
  const base = targetAssetBase || '/assets/';
  // Bump when face SVGs change so browsers do not keep a stale image href.
  const v = (ts.profileId || 'default') + '-' + (targetAssetBase ? 'plugin' : 'static') + '-face3';
  return base + encodeURIComponent(file) + '?v=' + encodeURIComponent(v);
}

/**
 * DISAG OpticScore → SVG mm (viewBox centre 100,100; Y flipped to screen/SVG).
 * Pass rangeNum so multi-lane renders never pick up another lane's scale.
 */
function dsgToSvg(xDsg, yDsg, rangeNum) {
  const ts = getTargetScale(rangeNum);
  return {
    x: ts.centerX + xDsg / ts.dsgPerSvgUnit,
    y: ts.centerY - yDsg / ts.dsgPerSvgUnit
  };
}

/** Empty / reset: frame the scoring disk (not the full 200 mm range). */
function fullDiskZoom(rangeNum) {
  const ts = getTargetScale(rangeNum);
  const half = ts.targetDiameterMm / 2 + SCORING_DISK_PAD_MM;
  return clampZoomWindow(
    rangeNum,
    ts.centerX - half, ts.centerX + half,
    ts.centerY - half, ts.centerY + half
  );
}

/** Entire DISAG 200 mm range (debug / max zoom-out). */
function rangeDiskZoom() {
  const ts = getTargetScale();
  return { x: 0, y: 0, w: ts.svgSize, h: ts.svgSize };
}

function resetRangeZoom(key, rangeNum) {
  if (rangeNum == null && (typeof key === 'number' || (typeof key === 'string' && key.indexOf(':') < 0))) {
    rangeNum = Number(key);
    key = 'r:' + String(rangeNum);
  }
  zoomStateByRange[key] = fullDiskZoom(rangeNum);
  userZoomedByRange[key] = false;
  pinFullUntilNewShotByRange[key] = false;
}

function viewSpan(state, rangeNum) {
  const ts = getTargetScale(rangeNum);
  if (!state || state.w == null) return ts.targetDiameterMm + 2 * SCORING_DISK_PAD_MM;
  return Math.max(state.w, state.h);
}

/** Square viewBox window, clamped to zoom limits, centred on the given bounds. */
function clampZoomWindow(rangeNum, x0, x1, y0, y1) {
  const ts = getTargetScale(rangeNum);
  const minSpan = ts.ring8RadiusMm * 2;
  // Cap at the SVG range. span > svgSize makes [span/2, svgSize-span/2] inverted and
  // pins the viewBox at (0,0) — disk jumps to the upper-left.
  const maxSpan = ts.svgSize;
  let cx = (x0 + x1) / 2;
  let cy = (y0 + y1) / 2;
  let span = Math.max(Math.abs(x1 - x0), Math.abs(y1 - y0), 1);
  span = Math.max(minSpan, Math.min(maxSpan, span));
  if (span >= ts.svgSize) {
    return { x: 0, y: 0, w: ts.svgSize, h: ts.svgSize };
  }
  cx = Math.max(span / 2, Math.min(ts.svgSize - span / 2, cx));
  cy = Math.max(span / 2, Math.min(ts.svgSize - span / 2, cy));
  return { x: cx - span / 2, y: cy - span / 2, w: span, h: span };
}

/** Tightest zoom that still shows all shots, always centred on the bullseye. */
function computeAutoFit(shots, rangeNum) {
  const ts = getTargetScale(rangeNum);
  if (!shots || shots.length === 0) {
    return fullDiskZoom(rangeNum);
  }
  let maxDist = 0;
  for (let i = 0; i < shots.length; i++) {
    const pt = dsgToSvg(Number(shots[i].x), Number(shots[i].y), rangeNum);
    const shotR = ts.shotRadiusSvg != null ? ts.shotRadiusSvg : SHOT_RADIUS_SVG;
    const dist = Math.hypot(pt.x - ts.centerX, pt.y - ts.centerY) + shotR;
    if (dist > maxDist) maxDist = dist;
  }
  if (maxDist <= ts.ring8RadiusMm) {
    const half = ts.ring8RadiusMm;
    return clampZoomWindow(
      rangeNum,
      ts.centerX - half, ts.centerX + half,
      ts.centerY - half, ts.centerY + half
    );
  }
  // maxDist already includes pellet radius — keep pad thin so zoom stays aggressive.
  // Floor remains ring 8 (ISSF max useful zoom-in).
  const shotR = ts.shotRadiusSvg != null ? ts.shotRadiusSvg : SHOT_RADIUS_SVG;
  const padFrac = ts.autoZoomPadFrac != null
    ? ts.autoZoomPadFrac
    : (ts.targetDiameterMm >= 100 ? AUTO_ZOOM_PAD_FRAC_LARGE : AUTO_ZOOM_PAD_FRAC);
  const pad = Math.max(shotR * 0.15, padFrac * maxDist);
  let half = Math.max(maxDist + pad, ts.ring8RadiusMm);
  half = Math.min(half, ts.svgSize / 2);
  return clampZoomWindow(
    rangeNum,
    ts.centerX - half, ts.centerX + half,
    ts.centerY - half, ts.centerY + half
  );
}

/** True if a shot point lies outside (or on the edge of) the current viewBox. */
function shotOutsideView(pt, state, rangeNum) {
  if (!state || state.w == null) return true;
  const ts = getTargetScale(rangeNum);
  const m = ts.shotRadiusSvg != null ? ts.shotRadiusSvg : SHOT_RADIUS_SVG;
  return (
    pt.x - m < state.x ||
    pt.x + m > state.x + state.w ||
    pt.y - m < state.y ||
    pt.y + m > state.y + state.h
  );
}

function applyViewBox(svg, state, rangeNum) {
  if (!svg || !state) return;
  svg.setAttribute('viewBox', `${state.x} ${state.y} ${state.w} ${state.h}`);
  const n = rangeNum != null ? rangeNum : Number(svg.dataset.rangeNum);
  const host = svg.closest('.range-target');
  if (!host || !Number.isFinite(n)) return;
  const ts = getTargetScale(n);
  const full = ts.targetDiameterMm + 2 * SCORING_DISK_PAD_MM;
  const cur = viewSpan(state, n);
  const zoom = cur > 0 ? full / cur : 1;
  host.style.setProperty('--target-zoom', String(zoom));
}

function rangeNumFromViewport(viewport, fallback) {
  const svg = viewport && viewport.querySelector && viewport.querySelector('.target-svg-root');
  const n = svg ? Number(svg.dataset.rangeNum) : NaN;
  return Number.isFinite(n) ? n : fallback;
}

/** Pixel-normalized wheel delta (line/page modes expanded). */
function wheelDeltaPx(e) {
  let dy = Number(e && e.deltaY) || 0;
  if (e.deltaMode === 1) dy *= 16;
  else if (e.deltaMode === 2) dy *= 400;
  return dy;
}

function wheelZoomFactor(e) {
  const ln = Math.max(-ZOOM_WHEEL_MAX_LN, Math.min(ZOOM_WHEEL_MAX_LN, wheelDeltaPx(e) * ZOOM_WHEEL_GAIN));
  return Math.exp(ln);
}

function clientToSvg(svg, clientX, clientY) {
  if (!svg || typeof svg.getScreenCTM !== 'function') return null;
  const ctm = svg.getScreenCTM();
  if (!ctm) return null;
  const pt = svg.createSVGPoint();
  pt.x = clientX;
  pt.y = clientY;
  return pt.matrixTransform(ctm.inverse());
}

/** Zoom keeping (svgX, svgY) in the same place in the frame. */
function zoomWindowAround(rangeNum, state, factor, svgX, svgY) {
  const span = viewSpan(state, rangeNum);
  const next = Math.max(span * factor, 1e-6);
  const ts = getTargetScale(rangeNum);
  let focusX = Number(svgX);
  let focusY = Number(svgY);
  if (!Number.isFinite(focusX) || !Number.isFinite(focusY)) {
    focusX = state.x + span / 2;
    focusY = state.y + span / 2;
  }
  const rx = span > 0 ? (focusX - state.x) / span : 0.5;
  const ry = span > 0 ? (focusY - state.y) / span : 0.5;
  const x0 = focusX - rx * next;
  const y0 = focusY - ry * next;
  const win = clampZoomWindow(rangeNum, x0, x0 + next, y0, y0 + next);
  if (win.w >= ts.svgSize) return win;
  // clampZoomWindow recentres; shift back so the cursor point stays put when possible.
  const dx = focusX - (win.x + rx * win.w);
  const dy = focusY - (win.y + ry * win.h);
  return panZoomWindow(rangeNum, win, dx, dy);
}

function panZoomWindow(rangeNum, state, dx, dy) {
  const ts = getTargetScale(rangeNum);
  const span = viewSpan(state, rangeNum);
  if (span >= ts.svgSize) {
    return { x: 0, y: 0, w: ts.svgSize, h: ts.svgSize };
  }
  let cx = state.x + span / 2 + (Number(dx) || 0);
  let cy = state.y + span / 2 + (Number(dy) || 0);
  cx = Math.max(span / 2, Math.min(ts.svgSize - span / 2, cx));
  cy = Math.max(span / 2, Math.min(ts.svgSize - span / 2, cy));
  return { x: cx - span / 2, y: cy - span / 2, w: span, h: span };
}

function setupZoomHandlers(viewport, fallbackRangeNum) {
  if (viewport.dataset.zoomHandlers === '1') return;
  viewport.dataset.zoomHandlers = '1';

  function currentRangeNum() {
    return rangeNumFromViewport(viewport, fallbackRangeNum);
  }

  function currentViewKey(n, svg) {
    return viewKeyFromSvg(svg || getSvg(), n);
  }

  function getState(n, svg) {
    const key = currentViewKey(n, svg);
    if (!zoomStateByRange[key]) zoomStateByRange[key] = fullDiskZoom(n);
    return zoomStateByRange[key];
  }

  function getSvg() {
    return viewport.querySelector('.target-svg-root');
  }

  viewport.addEventListener('wheel', (e) => {
    e.preventDefault();
    if (!e.deltaY) return;
    const n = currentRangeNum();
    const svg = getSvg();
    if (!Number.isFinite(n) || !svg) return;
    const factor = wheelZoomFactor(e);
    if (factor === 1) return;
    const state = getState(n, svg);
    const pt = clientToSvg(svg, e.clientX, e.clientY);
    const key = currentViewKey(n, svg);
    userZoomedByRange[key] = true;
    zoomStateByRange[key] = zoomWindowAround(
      n, state, factor,
      pt && pt.x, pt && pt.y
    );
    applyViewBox(svg, zoomStateByRange[key], n);
  }, { passive: false });

  let pan = null;

  viewport.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    // Shot pellets own click/hover for Zielweg replay — do not start a pan.
    if (e.target && e.target.closest && e.target.closest('circle[data-shot-idx]')) return;
    const n = currentRangeNum();
    const svg = getSvg();
    if (!Number.isFinite(n) || !svg) return;
    pan = { pointerId: e.pointerId, lastX: e.clientX, lastY: e.clientY, moved: false };
    try { viewport.setPointerCapture(e.pointerId); } catch (err) {}
  });

  viewport.addEventListener('pointermove', (e) => {
    if (!pan || e.pointerId !== pan.pointerId) return;
    const n = currentRangeNum();
    const svg = getSvg();
    if (!Number.isFinite(n) || !svg) return;
    const rect = svg.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const state = getState(n, svg);
    const dxPx = e.clientX - pan.lastX;
    const dyPx = e.clientY - pan.lastY;
    if (!pan.moved && (dxPx * dxPx + dyPx * dyPx) < 9) return;
    pan.moved = true;
    viewport.classList.add('is-panning');
    const dx = -(dxPx * state.w / rect.width);
    const dy = -(dyPx * state.h / rect.height);
    const key = currentViewKey(n, svg);
    userZoomedByRange[key] = true;
    zoomStateByRange[key] = panZoomWindow(n, state, dx, dy);
    applyViewBox(svg, zoomStateByRange[key], n);
    pan.lastX = e.clientX;
    pan.lastY = e.clientY;
  });

  function endPan(e) {
    if (!pan || (e && e.pointerId !== pan.pointerId)) return;
    pan = null;
    viewport.classList.remove('is-panning');
  }
  viewport.addEventListener('pointerup', endPan);
  viewport.addEventListener('pointercancel', endPan);

  viewport.addEventListener('dblclick', () => {
    const n = currentRangeNum();
    const svg = getSvg();
    if (!Number.isFinite(n) || !svg) return;
    const key = currentViewKey(n, svg);
    zoomStateByRange[key] = fullDiskZoom(n);
    userZoomedByRange[key] = false;
    pinFullUntilNewShotByRange[key] = true;
    applyViewBox(svg, zoomStateByRange[key], n);
  });
}

function ensureTargetSvg(container, rangeNum) {
  let wrapper = container.querySelector('.target-wrapper');
  if (!wrapper) {
    wrapper = document.createElement('div');
    wrapper.className = 'target-wrapper';
    container.appendChild(wrapper);
  }
  // Strip legacy Plotly / CSS-zoom layers only — never remount a healthy SVG (cache-bust URLs vary).
  wrapper.querySelectorAll('.target-plot, .target-svg, .zoom-debug').forEach((el) => el.remove());
  wrapper.style.transform = '';

  let svg = wrapper.querySelector('svg.target-svg-root');
  const ts = getTargetScale(rangeNum);
  if (svg && svg.dataset.profileId && svg.dataset.profileId !== ts.profileId) {
    svg.remove();
    svg = null;
  }
  if (svg && svg.querySelector('.target-face') && svg.querySelector('.target-shots')) {
    svg.dataset.rangeNum = String(rangeNum);
    return svg;
  }
  if (svg) svg.remove();

  svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('class', 'target-svg-root');
  svg.dataset.profileId = ts.profileId || '';
  svg.dataset.rangeNum = String(rangeNum);
  svg.setAttribute('preserveAspectRatio', 'xMidYMid meet');
  svg.setAttribute('viewBox', `0 0 ${ts.svgSize} ${ts.svgSize}`);

  const face = document.createElementNS('http://www.w3.org/2000/svg', 'g');
  face.setAttribute('class', 'target-face');
  face.setAttribute('data-style', ts.profileId || 'issf-original');
  const img = document.createElementNS('http://www.w3.org/2000/svg', 'image');
  img.setAttribute('href', resolveTargetUrl(rangeNum));
  img.setAttributeNS('http://www.w3.org/1999/xlink', 'href', resolveTargetUrl(rangeNum));
  img.setAttribute('x', '0');
  img.setAttribute('y', '0');
  img.setAttribute('width', String(ts.svgSize));
  img.setAttribute('height', String(ts.svgSize));
  img.setAttribute('preserveAspectRatio', 'xMidYMid meet');
  face.appendChild(img);
  const marker = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
  marker.setAttribute('cx', String(ts.centerX));
  marker.setAttribute('cy', String(ts.centerY));
  marker.setAttribute('r', String(ts.targetDiameterMm / 2));
  marker.setAttribute('fill', 'none');
  marker.setAttribute('stroke', 'none');
  marker.setAttribute('pointer-events', 'none');
  face.appendChild(marker);
  svg.appendChild(face);

  const shotsGroup = document.createElementNS('http://www.w3.org/2000/svg', 'g');
  shotsGroup.setAttribute('class', 'target-shots');
  svg.appendChild(shotsGroup);
  wrapper.appendChild(svg);
  return svg;
}

function upsertShotCircles(shotsGroup, shots, rangeNum) {
  // Keep the whole shot stack above the target face.
  if (shotsGroup.parentNode && shotsGroup.parentNode.lastElementChild !== shotsGroup) {
    shotsGroup.parentNode.appendChild(shotsGroup);
  }

  let fillG = shotsGroup.querySelector('.target-shots-fill');
  let ringG = shotsGroup.querySelector('.target-shots-ring');
  if (!fillG) {
    fillG = document.createElementNS('http://www.w3.org/2000/svg', 'g');
    fillG.setAttribute('class', 'target-shots-fill');
    shotsGroup.insertBefore(fillG, shotsGroup.firstChild);
  }
  if (!ringG) {
    ringG = document.createElementNS('http://www.w3.org/2000/svg', 'g');
    ringG.setAttribute('class', 'target-shots-ring');
    shotsGroup.appendChild(ringG);
  } else {
    shotsGroup.appendChild(ringG); // outlines always above fills so covered shots keep a visible border
  }

  Array.prototype.slice.call(shotsGroup.children).forEach(function (n) {
    if (n === fillG || n === ringG) return;
    if (n.classList && (n.classList.contains('target-shot-hover-halo') || n.classList.contains('target-shot-hover-label'))) return;
    if (n.tagName && n.tagName.toLowerCase() === 'circle') fillG.appendChild(n);
    else shotsGroup.removeChild(n);
  });

  const compOrder = [];
  const warmOrder = [];
  const compColorAt = [];
  const warmOrdinal = [];
  let compColor = 0;
  let warmN = 0;
  for (let i = 0; i < shots.length; i++) {
    if (shots[i] && shots[i].overlapWarmup) {
      warmOrder.push(i);
      warmOrdinal[i] = warmN++;
    } else {
      compOrder.push(i);
      compColorAt[i] = compColor++;
    }
  }
  const paintOrder = compOrder.concat(warmOrder);
  const lastIdx = compOrder.length ? compOrder[compOrder.length - 1] : (shots.length - 1);
  let warmupPaint = '#c2410c';
  if (warmOrder.length && typeof getComputedStyle === 'function') {
    const v = getComputedStyle(document.documentElement).getPropertyValue('--warmup-accent').trim();
    if (v) warmupPaint = v;
  }

  shots.forEach((s, i) => {
    const pt = dsgToSvg(Number(s.x), Number(s.y), rangeNum);
    const warmupShot = !!(s && s.overlapWarmup);
    const paint = warmupShot ? warmupPaint : colorForShotIndex(compColorAt[i] || 0);
    const fillR = getShotFillRadius(rangeNum);
    const ringR = getShotRingRadius(rangeNum);

    let fill = fillG.querySelector('circle[data-shot-idx="' + i + '"]');
    if (!fill) {
      fill = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
      fill.setAttribute('data-shot-idx', String(i));
      fill.appendChild(document.createElementNS('http://www.w3.org/2000/svg', 'title'));
      fillG.appendChild(fill);
    }
    fill.setAttribute('cx', String(pt.x));
    fill.setAttribute('cy', String(pt.y));
    fill.setAttribute('r', String(fillR));
    fill.setAttribute('fill', paint);
    fill.setAttribute('fill-opacity', warmupShot ? '0.42' : '1');
    // Transparent stroke enlarges the hit target for Zielweg hover/click.
    fill.setAttribute('stroke', 'transparent');
    fill.setAttribute('stroke-width', String(Math.max(fillR * 2.2, getShotPelletRadius(rangeNum))));
    fill.style.cursor = 'pointer';
    const dec = Number(s.decValue);
    if (Number.isFinite(dec)) fill.setAttribute('data-dec-value', String(dec));
    else fill.removeAttribute('data-dec-value');
    fill.classList.toggle('is-warmup-overlap', warmupShot);
    fill.classList.toggle('is-last', i === lastIdx);
    const title = fill.querySelector('title');
    if (title) {
      const prefix = warmupShot ? ('Probe #' + (warmOrdinal[i] + 1)) : ('#' + ((compColorAt[i] || 0) + 1));
      title.textContent = prefix + ': ' + Number(s.decValue).toFixed(1) + ' (T ' + Number(s.distance).toFixed(1) + ')';
    }

    let ring = ringG.querySelector('circle[data-shot-idx="' + i + '"]');
    if (!ring) {
      ring = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
      ring.setAttribute('data-shot-idx', String(i));
      ring.setAttribute('fill', 'none');
      ringG.appendChild(ring);
    }
    ring.setAttribute('cx', String(pt.x));
    ring.setAttribute('cy', String(pt.y));
    ring.setAttribute('r', String(ringR));
    ring.setAttribute('stroke', paint);
    ring.setAttribute('stroke-width', String(getShotStrokeWidth()));
    ring.setAttribute('stroke-opacity', warmupShot ? '0.95' : '1');
    ring.setAttribute('pointer-events', 'none');
    ring.classList.toggle('is-warmup-overlap', warmupShot);
    ring.classList.toggle('is-last', i === lastIdx);
  });

  paintOrder.forEach(function (i) {
    const fill = fillG.querySelector('circle[data-shot-idx="' + i + '"]');
    if (fill) fillG.appendChild(fill);
    const ring = ringG.querySelector('circle[data-shot-idx="' + i + '"]');
    if (ring) ringG.appendChild(ring);
  });

  Array.prototype.slice.call(fillG.querySelectorAll('circle')).forEach(function (c) {
    const idx = parseInt(c.getAttribute('data-shot-idx'), 10);
    if (!Number.isFinite(idx) || idx >= shots.length) fillG.removeChild(c);
  });
  Array.prototype.slice.call(ringG.querySelectorAll('circle')).forEach(function (c) {
    const idx = parseInt(c.getAttribute('data-shot-idx'), 10);
    if (!Number.isFinite(idx) || idx >= shots.length) ringG.removeChild(c);
  });

  wireShotTraceFocus(shotsGroup, rangeNum);
  paintHoverForRange(rangeNum);
}

function renderTarget(container, rangeData, isWarmup, opts) {
  if (!container || !rangeData) return;

  const rangeNum = rangeData.rangeNum;
  const pinFullDisk = !!(opts && opts.pinFullDisk);
  updateTargetContext(rangeNum, rangeData);

  container.querySelectorAll('.target-plot').forEach((el) => el.remove());

  let svg = container.querySelector('svg.target-svg-root');
  const ts = getTargetScale(rangeNum);
  if (svg && svg.dataset.profileId && svg.dataset.profileId !== ts.profileId) {
    svg.remove();
    svg = null;
  }
  if (!svg || !svg.querySelector('.target-face') || !svg.querySelector('.target-shots')) {
    svg = ensureTargetSvg(container, rangeNum);
  }
  const shotsGroup = svg.querySelector('.target-shots');
  if (!shotsGroup) return;
  svg.dataset.viewKey = viewKey(rangeData, rangeNum);

  const key = svg.dataset.viewKey;
  const disp = displayOpts(container, rangeData);
  const shots = shotsForDisplay(rangeData, disp);
  const focusingSeries = !disp.allShotsOverlap && seriesFocusByRange[key] != null;
  const prevLen = prevShotsLengthByRange[key] ?? 0;
  const currentLen = shots.length;
  const warmupFlag = !!(isWarmup != null ? isWarmup : rangeData.isWarmup);
  const wasWarmup = prevIsWarmupByRange[key];
  const shotsCleared = currentLen < prevLen;
  const warmupChanged = wasWarmup !== undefined && wasWarmup !== warmupFlag;

  if (shotsCleared || warmupChanged) {
    resetRangeZoom(key, rangeNum);
  }
  if (currentLen > prevLen && !focusingSeries) {
    pinFullUntilNewShotByRange[key] = false;
  }

  if (currentLen === 0 || (!focusingSeries && pinFullUntilNewShotByRange[key])) {
    if (!userZoomedByRange[key]) {
      zoomStateByRange[key] = fullDiskZoom(rangeNum);
    }
  } else if (!userZoomedByRange[key]) {
    // Game plugins (Autorennen) keep classic Scheibe fidelity: full scoring disk, never ring-8 auto-zoom.
    // Only widen when a shot falls outside the scoring disk.
    if (pinFullDisk) {
      let z = fullDiskZoom(rangeNum);
      if (currentLen > 0) {
        const fitted = computeAutoFit(shots, rangeNum);
        if (viewSpan(fitted, rangeNum) > viewSpan(z, rangeNum)) {
          z = fitted;
        }
      }
      zoomStateByRange[key] = z;
    } else {
      zoomStateByRange[key] = computeAutoFit(shots, rangeNum);
    }
  } else {
    const state = zoomStateByRange[key];
    const latest = shots[shots.length - 1];
    if (latest) {
      const pt = dsgToSvg(Number(latest.x), Number(latest.y), rangeNum);
      if (shotOutsideView(pt, state, rangeNum)) {
        const fitted = computeAutoFit(shots, rangeNum);
        if (viewSpan(fitted, rangeNum) > viewSpan(state, rangeNum)) {
          zoomStateByRange[key] = fitted;
        }
      }
    }
  }
  prevShotsLengthByRange[key] = currentLen;
  prevIsWarmupByRange[key] = warmupFlag;

  if (!zoomStateByRange[key] || zoomStateByRange[key].w == null) {
    zoomStateByRange[key] = fullDiskZoom(rangeNum);
  }
  applyViewBox(svg, zoomStateByRange[key], rangeNum);
  setupZoomHandlers(container, rangeNum);
  upsertShotCircles(shotsGroup, shots, rangeNum);
  container.classList.toggle('series-focus', focusingSeries);
  container.classList.toggle('all-shots-overlap', !!disp.allShotsOverlap);
  container.classList.toggle('warmup', displayIsWarmup(rangeData, disp));
  noteTraceShots(rangeNum, rangeData);
  paintTrace(rangeNum);
}
