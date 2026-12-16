// target-core-chart.js: last-10 chart, hover and pin of shot trace.
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

const DEFAULT_CHART_COLORS = {
  bar: '#0a7a8c',
  paperBg: '#f7fafc',
  plotBg: '#f7fafc',
  font: '#5a6b7a',
  border: '#b8c6d1'
};

function getChartColors() {
  const styles = getComputedStyle(document.documentElement);
  const pick = (name, fallback) => {
    const v = styles.getPropertyValue(name).trim();
    return v || fallback;
  };
  return {
    bar: pick('--accent', DEFAULT_CHART_COLORS.bar),
    paperBg: pick('--panel', DEFAULT_CHART_COLORS.paperBg),
    plotBg: pick('--panel', DEFAULT_CHART_COLORS.plotBg),
    font: pick('--muted', DEFAULT_CHART_COLORS.font),
    border: pick('--line', DEFAULT_CHART_COLORS.border)
  };
}

/** Series-relative Y range so tight high scores still use the full plot height. */
function computeValueRange(last10Values, rangeNum) {
  const ts = getTargetScale(rangeNum);
  const maxVal = ts.last10Max != null ? ts.last10Max : 10.9;
  if (!last10Values || last10Values.length === 0) return [0, maxVal];
  const vals = last10Values.map(Number).filter((n) => !Number.isNaN(n));
  if (vals.length === 0) return [0, maxVal];
  let minV = Math.min(...vals);
  let maxV = Math.max(...vals);
  const padding = 0.15;
  if (minV === maxV) {
    minV = Math.max(0, minV - 0.5);
    maxV = Math.min(maxVal, maxV + 0.5);
  } else {
    const span = maxV - minV;
    minV = Math.max(0, minV - padding * span);
    maxV = Math.min(maxVal, maxV + padding * span);
  }
  if (maxV <= minV) maxV = Math.min(maxVal, minV + 0.5);
  return [minV, maxV];
}

function liveRangeData(rangeNum) {
  if (!lastLiveData || !lastLiveData.ranges) return null;
  return lastLiveData.ranges.find(function (r) {
    return r.rangeNum === rangeNum;
  }) || null;
}

/** Map a last-10 bar index to the shot currently drawn on the scheibe (−1 if that bar is not on the disk). */
function chartBarToShotIndex(rangeNum, barIdx, rangeData, host) {
  if (barIdx == null || !Number.isFinite(barIdx) || barIdx < 0) return -1;
  const src = rangeData || liveRangeData(rangeNum);
  if (!src) return barIdx;
  const disp = displayOpts(host, src);
  const shots = shotsForDisplay(src, disp);
  const values = last10ForDisplay(src, disp);
  if (!shots.length) return -1;
  if (values.length === shots.length) {
    return barIdx < shots.length ? barIdx : -1;
  }
  const shotIdx = barIdx - (values.length - shots.length);
  if (shotIdx < 0 || shotIdx >= shots.length) return -1;
  return shotIdx;
}

/** Inverse of chartBarToShotIndex for chart highlight while a scheibe shot is focused. */
function shotIndexToChartBar(rangeNum, shotIdx, rangeData, host) {
  if (shotIdx == null || !Number.isFinite(shotIdx) || shotIdx < 0) return null;
  const src = rangeData || liveRangeData(rangeNum);
  if (!src) return shotIdx;
  const disp = displayOpts(host, src);
  const shots = shotsForDisplay(src, disp);
  const values = last10ForDisplay(src, disp);
  if (!shots.length || shotIdx >= shots.length) return null;
  if (values.length === shots.length) {
    return shotIdx < values.length ? shotIdx : null;
  }
  const barIdx = shotIdx + (values.length - shots.length);
  if (barIdx < 0 || barIdx >= values.length) return null;
  return barIdx;
}

/** Pellet hover → chart hover → pin → live (−1). */
function focusedShotIndex(rangeNum, rangeData, host) {
  const pellet = hoverShotIdxByRange[rangeNum];
  if (pellet != null && Number.isFinite(pellet) && pellet >= 0) return pellet;
  const barIdx = hoverBarIdxByRange[rangeNum];
  if (barIdx != null) {
    const fromChart = chartBarToShotIndex(rangeNum, barIdx, rangeData, host);
    if (fromChart >= 0) return fromChart;
  }
  const pinned = pinnedShotIdxByRange[rangeNum];
  if (pinned != null && Number.isFinite(pinned) && pinned >= 0) return pinned;
  return -1;
}

function clearShotTraceFocus(rangeNum) {
  if (!Number.isFinite(rangeNum)) return;
  delete hoverShotIdxByRange[rangeNum];
  delete hoverBarIdxByRange[rangeNum];
  delete pinnedShotIdxByRange[rangeNum];
}

function setShotHover(rangeNum, shotIdx) {
  if (!Number.isFinite(rangeNum)) return;
  const next = (shotIdx == null || !Number.isFinite(shotIdx) || shotIdx < 0) ? undefined : shotIdx;
  if (hoverShotIdxByRange[rangeNum] === next) return;
  if (next == null) delete hoverShotIdxByRange[rangeNum];
  else hoverShotIdxByRange[rangeNum] = next;
  paintHoverForRange(rangeNum);
}

function toggleShotTracePin(rangeNum, shotIdx) {
  if (!Number.isFinite(rangeNum) || !Number.isFinite(shotIdx) || shotIdx < 0) return;
  if (pinnedShotIdxByRange[rangeNum] === shotIdx) delete pinnedShotIdxByRange[rangeNum];
  else pinnedShotIdxByRange[rangeNum] = shotIdx;
  delete hoverShotIdxByRange[rangeNum];
  delete hoverBarIdxByRange[rangeNum];
  paintHoverForRange(rangeNum);
}

function hoverValueLabel(barIdx, value) {
  const n = Number(value);
  const val = Number.isFinite(n) ? n.toFixed(1) : '–';
  return '#' + (barIdx + 1) + ': ' + val;
}

function forEachRangeHost(rangeNum, fn) {
  if (!Number.isFinite(rangeNum)) return;
  document.querySelectorAll(
    '.range-panel[data-range="' + rangeNum + '"], .classic-range-view[data-range="' + rangeNum + '"], ' +
    '.crc-view[data-range="' + rangeNum + '"], #shooter-plugin-view'
  ).forEach(function (el) {
    if (el.id === 'shooter-plugin-view') {
      if (!window.SRDisplay || SRDisplay.display !== 'shooter' || Number(SRDisplay.rangeNum) !== Number(rangeNum)) {
        return;
      }
    }
    fn(el);
  });
}

function ensureShotHoverOverlay(shotsGroup) {
  let halo = shotsGroup.querySelector('.target-shot-hover-halo');
  if (!halo) {
    halo = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
    halo.setAttribute('class', 'target-shot-hover-halo');
    halo.setAttribute('fill', 'none');
    halo.setAttribute('pointer-events', 'none');
    halo.setAttribute('visibility', 'hidden');
    shotsGroup.appendChild(halo);
  }
  let label = shotsGroup.querySelector('.target-shot-hover-label');
  if (!label) {
    label = document.createElementNS('http://www.w3.org/2000/svg', 'text');
    label.setAttribute('class', 'target-shot-hover-label');
    label.setAttribute('text-anchor', 'middle');
    label.setAttribute('dominant-baseline', 'central');
    label.setAttribute('pointer-events', 'none');
    label.setAttribute('visibility', 'hidden');
    shotsGroup.appendChild(label);
  }
  shotsGroup.appendChild(halo);
  shotsGroup.appendChild(label);
  return { halo: halo, label: label };
}

function paintShotHoverOnGroup(shotsGroup, rangeNum, shotIdx) {
  if (!shotsGroup) return;
  const on = shotIdx != null && shotIdx >= 0;
  shotsGroup.classList.toggle('chart-hover', on);
  shotsGroup.querySelectorAll('.target-shots-fill circle, .target-shots-ring circle').forEach(function (c) {
    const i = parseInt(c.getAttribute('data-shot-idx'), 10);
    c.classList.toggle('is-hover', on && i === shotIdx);
  });
  if (!on) {
    const halo = shotsGroup.querySelector('.target-shot-hover-halo');
    const label = shotsGroup.querySelector('.target-shot-hover-label');
    if (halo) halo.setAttribute('visibility', 'hidden');
    if (label) {
      label.setAttribute('visibility', 'hidden');
      label.textContent = '';
    }
    return;
  }
  const overlay = ensureShotHoverOverlay(shotsGroup);
  const fill = shotsGroup.querySelector('.target-shots-fill circle[data-shot-idx="' + shotIdx + '"]');
  if (!fill) {
    overlay.halo.setAttribute('visibility', 'hidden');
    overlay.label.setAttribute('visibility', 'hidden');
    overlay.label.textContent = '';
    return;
  }
  const cx = parseFloat(fill.getAttribute('cx'));
  const cy = parseFloat(fill.getAttribute('cy'));
  const r = parseFloat(fill.getAttribute('r')) || 2.25;
  const z = zoomStateByRange[viewKeyFromSvg(shotsGroup.ownerSVGElement, rangeNum)];
  const span = z && z.w ? z.w : (getTargetScale(rangeNum).svgSize || 200);
  const fontSize = Math.max(2.2, span * 0.055);
  overlay.halo.setAttribute('cx', String(cx));
  overlay.halo.setAttribute('cy', String(cy));
  overlay.halo.setAttribute('r', String(r + Math.max(0.35, span * 0.012)));
  overlay.halo.setAttribute('stroke-width', String(Math.max(0.25, span * 0.008)));
  overlay.halo.setAttribute('visibility', 'visible');
  const title = fill.querySelector('title');
  overlay.label.textContent = title && title.textContent
    ? title.textContent.replace(/\s*\(T.*\)$/, '')
    : hoverValueLabel(shotIdx, null);
  overlay.label.setAttribute('x', String(cx));
  let labelY = cy - r - fontSize * 0.45;
  const viewTop = z && z.y != null ? z.y : 0;
  if (labelY < viewTop + fontSize) labelY = cy + r + fontSize * 0.95;
  overlay.label.setAttribute('y', String(labelY));
  overlay.label.setAttribute('font-size', String(fontSize));
  overlay.label.setAttribute('stroke-width', String(fontSize * 0.12));
  overlay.label.setAttribute('visibility', 'visible');
}

function paintChartBarHover(container, barIdx) {
  if (!container) return;
  const hovering = barIdx != null && Number.isFinite(barIdx) && barIdx >= 0;
  container.classList.toggle('is-hovering', hovering);
  container.querySelectorAll('[data-shot-idx]').forEach(function (el) {
    const i = parseInt(el.getAttribute('data-shot-idx'), 10);
    el.classList.toggle('is-hover', hovering && i === barIdx);
  });
  let tip = container.querySelector('.last10-value-tip');
  if (!tip) {
    tip = document.createElement('div');
    tip.className = 'last10-value-tip';
    container.appendChild(tip);
  }
  if (!hovering) {
    tip.hidden = true;
    return;
  }
  const bar = container.querySelector('rect.last10-bar[data-shot-idx="' + barIdx + '"]');
  if (!bar) {
    tip.hidden = true;
    return;
  }
  const title = bar.querySelector('title');
  tip.textContent = title ? title.textContent : hoverValueLabel(barIdx, null);
  const x = parseFloat(bar.getAttribute('x')) + parseFloat(bar.getAttribute('width')) / 2;
  tip.style.left = x + 'px';
  tip.style.top = '2px';
  tip.hidden = false;
}

function paintHoverForRange(rangeNum) {
  if (!Number.isFinite(rangeNum)) return;
  forEachRangeHost(rangeNum, function (host) {
    const data = host._paintedRange || liveRangeData(rangeNum);
    const shotIdx = focusedShotIndex(rangeNum, data, host);
    const barIdx = shotIdx < 0
      ? hoverBarIdxByRange[rangeNum]
      : shotIndexToChartBar(rangeNum, shotIdx, data, host);
    host.querySelectorAll('.target-shots').forEach(function (g) {
      paintShotHoverOnGroup(g, rangeNum, shotIdx);
      g.classList.toggle('trace-pinned', pinnedShotIdxByRange[rangeNum] != null && shotIdx === pinnedShotIdxByRange[rangeNum]);
    });
    host.querySelectorAll('.last10-chart-wrap').forEach(function (wrap) {
      paintChartBarHover(wrap, barIdx != null ? barIdx : null);
    });
  });
  paintTrace(rangeNum);
}

function setChartHover(rangeNum, barIdx) {
  if (!Number.isFinite(rangeNum)) return;
  const next = (barIdx == null || !Number.isFinite(barIdx) || barIdx < 0) ? undefined : barIdx;
  if (hoverBarIdxByRange[rangeNum] === next) return;
  if (next == null) delete hoverBarIdxByRange[rangeNum];
  else hoverBarIdxByRange[rangeNum] = next;
  paintHoverForRange(rangeNum);
}

function wireLast10ChartHover(container, rangeNum) {
  if (!container) return;
  container.dataset.rangeNum = Number.isFinite(rangeNum) ? String(rangeNum) : '';
  if (container.dataset.hoverWired === '1') return;
  container.dataset.hoverWired = '1';
  container.addEventListener('pointermove', function (ev) {
    const n = parseInt(container.dataset.rangeNum, 10);
    const hit = ev.target.closest('[data-shot-idx]');
    if (hit && container.contains(hit)) {
      const idx = parseInt(hit.getAttribute('data-shot-idx'), 10);
      setChartHover(n, Number.isFinite(idx) ? idx : null);
    } else {
      setChartHover(n, null);
    }
  });
  container.addEventListener('pointerleave', function () {
    setChartHover(parseInt(container.dataset.rangeNum, 10), null);
  });
}

function shotCircleFromEvent(ev, root) {
  const hit = ev.target && ev.target.closest && ev.target.closest('circle[data-shot-idx]');
  if (!hit || (root && !root.contains(hit))) return null;
  // Rings are decorative; fills (and CRC promoted last-shot fills) carry the hit target.
  if (hit.closest && hit.closest('.target-shots-ring')) return null;
  return hit;
}

/** Hover/click a scheibe shot to replay its archived Zielweg (pin sticks until next tap/shot). */
function wireShotTraceFocus(shotsGroup, rangeNum) {
  if (!shotsGroup || !Number.isFinite(rangeNum)) return;
  shotsGroup.dataset.rangeNum = String(rangeNum);
  if (shotsGroup.dataset.traceFocusWired === '1') return;
  shotsGroup.dataset.traceFocusWired = '1';
  shotsGroup.addEventListener('pointermove', function (ev) {
    const n = parseInt(shotsGroup.dataset.rangeNum, 10);
    const hit = shotCircleFromEvent(ev, shotsGroup);
    if (hit) {
      const idx = parseInt(hit.getAttribute('data-shot-idx'), 10);
      setShotHover(n, Number.isFinite(idx) ? idx : null);
    } else {
      setShotHover(n, null);
    }
  });
  shotsGroup.addEventListener('pointerleave', function () {
    setShotHover(parseInt(shotsGroup.dataset.rangeNum, 10), null);
  });
  shotsGroup.addEventListener('click', function (ev) {
    const n = parseInt(shotsGroup.dataset.rangeNum, 10);
    const hit = shotCircleFromEvent(ev, shotsGroup);
    if (!hit) return;
    const idx = parseInt(hit.getAttribute('data-shot-idx'), 10);
    if (!Number.isFinite(idx)) return;
    ev.preventDefault();
    ev.stopPropagation();
    toggleShotTracePin(n, idx);
  });
}

function renderLast10Chart(container, last10Values, rangeNum, rangeData) {
  if (!container) return;
  if (rangeData) container.dataset.viewKey = viewKey(rangeData, rangeNum);
  const colors = getChartColors();
  const shotColors = getShotOrderColors();
  const values = (last10Values || []).map(Number).filter((n) => !Number.isNaN(n));
  const [yMin, yMax] = computeValueRange(last10Values, rangeNum);
  const ySpan = Math.max(0.01, yMax - yMin);

  // Match viewBox to the laid-out size so labels are not stretched by preserveAspectRatio=none.
  const rect = container.getBoundingClientRect();
  const W = Math.max(120, Math.round(rect.width) || 200);
  const H = Math.max(40, Math.round(rect.height) || 56);
  const padL = 28;
  const padR = 6;
  const padT = 6;
  const padB = 16;
  const plotW = W - padL - padR;
  const plotH = H - padT - padB;
  const slotW = plotW / 10;
  const fontSize = Math.max(9, Math.round(H * 0.16));

  let svg = container.querySelector('svg.last10-svg');
  if (!svg) {
    Array.prototype.slice.call(container.children).forEach(function (child) {
      if (!child.classList || !child.classList.contains('last10-value-tip')) child.remove();
    });
    svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('class', 'last10-svg');
    svg.setAttribute('role', 'img');
    svg.setAttribute('aria-label', 'Letzte Schüsse');
    container.appendChild(svg);
  }
  svg.setAttribute('viewBox', `0 0 ${W} ${H}`);
  svg.setAttribute('preserveAspectRatio', 'none');

  const sig = [W, H, yMin.toFixed(3), yMax.toFixed(3), values.join(','), shotColors.join(',')].join('|');
  const skipPaint = container.dataset.chartSig === sig && svg.childElementCount > 0;
  if (!skipPaint) {
    container.dataset.chartSig = sig;
    const yToSvg = (v) => padT + plotH - ((v - yMin) / ySpan) * plotH;
    // Baseline at yMin of the zoomed scale (may be > 0 when scores are clustered high).
    const baselineY = yToSvg(yMin);
    let html = '';
    html += `<line x1="${padL}" y1="${baselineY}" x2="${W - padR}" y2="${baselineY}" stroke="${colors.border}" stroke-width="1"/>`;
    for (let i = 0; i < 10; i++) {
      const v = values[i];
      if (v == null || Number.isNaN(v)) continue;
      const barH = Math.max(1, ((v - yMin) / ySpan) * plotH);
      const x = padL + i * slotW + slotW * 0.15;
      const w = slotW * 0.7;
      const y = yToSvg(v);
      const fill = shotColors[i % shotColors.length] || colors.bar;
      const tip = hoverValueLabel(i, v);
      html += `<rect class="last10-bar" data-shot-idx="${i}" x="${x}" y="${y}" width="${w}" height="${barH}" fill="${fill}"><title>${tip}</title></rect>`;
    }
    for (let i = 1; i <= 10; i++) {
      const x = padL + (i - 0.5) * slotW;
      html += `<text x="${x}" y="${H - 3}" text-anchor="middle" fill="${colors.font}" font-size="${fontSize}" pointer-events="none">${i}</text>`;
    }
    html += `<text x="3" y="${padT + fontSize}" fill="${colors.font}" font-size="${fontSize}" pointer-events="none">${yMax.toFixed(1)}</text>`;
    html += `<text x="3" y="${padT + plotH}" fill="${colors.font}" font-size="${fontSize}" pointer-events="none">${yMin.toFixed(1)}</text>`;
    for (let i = 0; i < 10; i++) {
      const v = values[i];
      if (v == null || Number.isNaN(v)) continue;
      const tip = hoverValueLabel(i, v);
      html += `<rect class="last10-hit" data-shot-idx="${i}" x="${padL + i * slotW}" y="${padT}" width="${slotW}" height="${plotH + padB}" fill="transparent"><title>${tip}</title></rect>`;
    }
    svg.innerHTML = html;
  }

  wireLast10ChartHover(container, rangeNum);
  if (Number.isFinite(rangeNum)) paintHoverForRange(rangeNum);
}
