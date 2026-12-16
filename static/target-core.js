// target-core.js: shared constants, state, config + live fetch, Masterdisplay helpers.
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

const POLL_INTERVAL_MS = 1000;
/** Slow safety poll while WebSocket is connected (master/shooter gate their own timers). */
const SAFETY_POLL_MS = 20000;

// --- Target scale (DISAG OpticScore vs SVG) ---
// X, Y = shot coordinates (centre 0,0) in DISAG OpticScore units. Distance = Teiler = sqrt(X^2+Y^2).
// DecValue/FullValue come pre-scored from OpticScore (discipline-aware). See target-registry teilerBandDsg.
// LG scale from scoring: teilerBand 25 DSG / 0.25 mm = 100 DSG/mm (±9000 → ±90 mm). SVG viewBox 0 0 200 200, centre 100.
const DSG_COORD_RANGE = 9000;           // max radius from DISAG OpticScore coordinate system
const RANGE_DIAMETER_MM = 200;             // SVG viewBox spans 200 mm (target face centred in frame)
const DSG_PER_MM = 100;                 // rifle default: scoring-verified (25 DSG per 0.1 / 0.25 mm)
// Default mapping for legacy targets: DSG_PER_SVG_UNIT = 100, SVG viewBox 0 0 200 200, centre 100.
const DEFAULT_DSG_PER_SVG_UNIT = 100;
const TARGET_DIAMETER_MM = 45.5;          // ISSF scoring target (sits inside 200 mm range)
const SHOT_DIAMETER_MM = 4.5;            // pellet diameter (mm)
const TEN_RING_DIAMETER_MM = 0.5;        // 10 ring (ISSF)
const DEFAULT_SVG_CENTER = 100;          // viewBox center (100, 100)
const DEFAULT_SVG_VIEW_SIZE = 200;       // default viewBox size for targets
// DISAG OpticScore → SVG (defaults): x_svg = SVG_CENTER + x_dsg/100, y_svg = SVG_CENTER - y_dsg/100
// 1 SVG unit = 1 mm, so pellet radius is simply half diameter.
const SHOT_RADIUS_SVG = SHOT_DIAMETER_MM / 2; // 2.25 mm
/** Default pellet outline width (mm); overridden by config.shotStrokeWidth. */
const DEFAULT_SHOT_STROKE_SVG = 0.1;

// Zoom via SVG viewBox only (target image + shot circles in ONE svg). Never CSS-transform.
// viewBox units = mm = SVG units (1 SVG unit = 1 mm at DSG_PER_MM = 100).
const ONE_RING_SVG = 2.5;           // ISSF ring width (mm)
const RING_8_RADIUS_MM = 5.25;      // ISSF ring 8 outer radius — max zoom-in frames this as outer circle
const AUTO_ZOOM_PAD_FRAC = 0.04;    // default breathing room beyond outermost shot edge
/** Extra pad as a fraction of maxDist; large faces (KK/LP) use a tighter profile value. */
const AUTO_ZOOM_PAD_FRAC_LARGE = 0.015;
const SCORING_DISK_PAD_MM = 4;      // empty/reset: tight frame so the full scoring disk starts large (like yesterday)
/** Tightest allowed viewBox span: ring 8 fills the frame (outer circle). */
const MIN_ZOOM_SPAN_MM = RING_8_RADIUS_MM * 2;
/** Wheel zoom: ln(factor) = normalizedDelta * gain. A 120-unit mouse notch ≈ 5.8%. */
const ZOOM_WHEEL_GAIN = 0.00048;
/** Cap |ln(factor)| so one event cannot skip the useful zoom range. */
const ZOOM_WHEEL_MAX_LN = 0.08;

let lastLiveData = null;
let lastWettkampf = null;
let masterdisplayPluginId = '';

function setMasterdisplayPluginId(id) {
  masterdisplayPluginId = String(id || '');
}

function getMasterdisplayPluginId() {
  return masterdisplayPluginId;
}

let zoomStateByRange = {};   // viewKey -> { x, y, w, h } SVG viewBox
let prevShotsLengthByRange = {};  // viewKey -> number
let prevIsWarmupByRange = {};     // viewKey -> last isWarmup (warmup→competition resets zoom)
let userZoomedByRange = {};  // viewKey -> true if user zoomed via wheel/drag; cleared on target reset
let pinFullUntilNewShotByRange = {}; // dblclick: stay at full disk until another shot arrives
/** Per-session series focus: { index, kind, live, atShotNumber } while reviewing a series. */
let seriesFocusByRange = {};
/** Analyse-only: plot every shot, with Probe shots overlapping the match group. */
let allShotsOverlapByKey = {};
/** Last-10 chart bar index currently hovered (null/undefined = none). */
let hoverBarIdxByRange = {};
/** Scheibe shot index hovered directly (null/undefined = none). */
let hoverShotIdxByRange = {};
/** Shot index whose archived Zielweg is pinned by click/tap. */
let pinnedShotIdxByRange = {};

function viewKey(rangeData, rangeNum) {
  const sid = rangeData && (rangeData.sessionResultId || rangeData.resultId);
  if (sid) return 's:' + sid;
  const n = rangeNum != null ? rangeNum : (rangeData && rangeData.rangeNum);
  return 'r:' + String(n);
}

function viewKeyFromSvg(svg, fallbackRangeNum) {
  if (svg && svg.dataset && svg.dataset.viewKey) return svg.dataset.viewKey;
  return 'r:' + String(fallbackRangeNum);
}

function focusKey(rangeData, rangeNum) {
  return viewKey(rangeData, rangeNum != null ? rangeNum : (rangeData && rangeData.rangeNum));
}

function liveMatchesSessionId(live, id) {
  if (!id) return true;
  if (!live) return false;
  if (String(id) === ('live-' + live.rangeNum)) return true;
  if (live.resultId) return String(live.resultId) === String(id);
  if (live.sessionResultId) return String(live.sessionResultId) === String(id);
  return true;
}

function isFrozenSessionData(rangeData) {
  return !!(rangeData && rangeData.sessionResultLive === false);
}

function isFrozenSessionView(el) {
  if (!el) return false;
  if (el.dataset && el.dataset.sessionResultLive === '0') return true;
  const panel = el.closest && el.closest('.range-panel');
  return !!(panel && panel.dataset && panel.dataset.sessionResultLive === '0');
}

function rememberPaintedRange(host, rangeData) {
  if (!host || !rangeData) return;
  host._paintedRange = rangeData;
  host.dataset.range = String(rangeData.rangeNum || '');
  if (rangeData.sessionResultId) {
    host.dataset.sessionResult = String(rangeData.sessionResultId);
    host.dataset.sessionResultLive = rangeData.sessionResultLive === false ? '0' : '1';
  } else {
    delete host.dataset.sessionResult;
    delete host.dataset.sessionResultLive;
  }
  const panel = host.closest && host.closest('.range-panel');
  if (panel && panel !== host) rememberPaintedRange(panel, rangeData);
}

function rangeDataForRepaint(rangeData) {
  if (!rangeData || isFrozenSessionData(rangeData)) return rangeData;
  const live = liveRangeData(rangeData.rangeNum);
  if (!live) return rangeData;
  if (!liveMatchesSessionId(live, rangeData.sessionResultId)) return rangeData;
  if (rangeData.sessionResultId) {
    return Object.assign({}, live, {
      sessionResultId: rangeData.sessionResultId,
      sessionResultLive: true
    });
  }
  return live;
}

function refreshClassicRangeView(el, live) {
  if (!el) return;
  if (isFrozenSessionView(el)) {
    if (el._paintedRange) renderClassicRangeView(el, el._paintedRange);
    return;
  }
  if (!live) return;
  const host = (el.closest && el.closest('.range-panel')) || el;
  const sid = (el.dataset && el.dataset.sessionResult) || (host.dataset && host.dataset.sessionResult);
  if (sid && !liveMatchesSessionId(live, sid)) return;
  let data = live;
  if (sid) {
    data = Object.assign({}, live, { sessionResultId: sid, sessionResultLive: true });
  }
  renderClassicRangeView(el, data);
}

let config = {
  ranges: 6,
  layoutColumns: 4,
  inactiveRanges: [],
  wettkampfVisible: true,
  shotStrokeWidth: DEFAULT_SHOT_STROKE_SVG,
  footer: {
    currentShotValue: true,
    teiler: true,
    shotNumber: true,
    overallSumInt: true,
    overallSumDecimal: true,
    predictionInt: true,
    predictionDecimal: true,
    seriesSumsInt: true,
    seriesSumsDecimal: true,
    last10Int: true,
    last10Decimal: true
  }
};

/** Plugin config from classic-range (discipline → profile, per-range overrides). */
let pluginTargetConfig = null;
/** Resolved scale + SVG file per range (from SRTargetRegistry when available). */
let targetContextByRange = {};
/** Range currently being rendered (fallback for helpers without rangeNum). */
let activeScaleRangeNum = null;

function setPluginTargetConfig(cfg) {
  pluginTargetConfig = cfg || null;
  targetContextByRange = {};
  // Drop zoom windows so a new profile does not keep the previous face's viewBox.
  zoomStateByRange = {};
  userZoomedByRange = {};
  pinFullUntilNewShotByRange = {};
  document.querySelectorAll('svg.target-svg-root').forEach(function (el) {
    el.remove();
  });
  if (lastLiveData) syncRangeVisibility(lastLiveData);
  else syncRangeVisibility(null);
}

function hideIdleRangesEnabled() {
  const cfg = pluginTargetConfig || {};
  return cfg.hideIdleRanges === true || cfg.hideIdleRanges === 'true';
}

function inactiveRangeSet() {
  const list = (config && config.inactiveRanges) || [];
  const set = {};
  for (let i = 0; i < list.length; i++) set[Number(list[i])] = true;
  return set;
}

function isRangeInactive(num) {
  return !!inactiveRangeSet()[Number(num)];
}

function isCondensedMasterdisplayPlugin(id) {
  return id === 'classic-range-condensed' || id === 'wps';
}

function condensedMasterdisplayApi(id) {
  if (id === 'wps') return window.SRWPS || null;
  if (id === 'classic-range-condensed') return window.SRClassicRangeCondensed || null;
  return null;
}

function wettkampfTileEnabled() {
  return isCondensedMasterdisplayPlugin(masterdisplayPluginId) && config.wettkampfVisible !== false;
}

function isWettkampfPanel(panel) {
  return !!(panel && panel.getAttribute && panel.getAttribute('data-slot') === 'wettkampf');
}

function resolveTargetProfileId(rangeNum, rangeData) {
  const cfg = pluginTargetConfig || {};
  const map = cfg.disciplineTargets || {};
  const family = effectiveFamily(rangeData);
  const fromFamily = family && profileForFamily(map, family);
  if (fromFamily) return fromFamily;
  const profile = profileFromDisciplineMap(map, rangeData);
  if (profile) return profile;
  if (family === 'lp') return 'air_pistol_10m';
  if (family === 'kk') return 'smallbore_50m_prone';
  if (family === 'lg') return 'air_rifle_10m';
  return cfg.defaultTargetProfile || 'air_rifle_10m';
}

/** Monotonic counter: bumped on WS apply so in-flight HTTP polls can discard stale snapshots. */
let liveGen = 0;

function bumpLiveGen() {
  liveGen += 1;
  return liveGen;
}

function getLiveGen() {
  return liveGen;
}

async function fetchConfig() {
  const res = await fetch('/api/config');
  if (res.ok) {
    config = await res.json();
    applyLayout();
    // Stroke width etc. may change — force panel/target resync.
    document.querySelectorAll('#ranges-grid .range-panel').forEach(function (p) {
      delete p.dataset.chromeSig;
    });
    if (lastLiveData) {
      // Legacy full-panel sync only — plugin-hosted stands own chart/footer inside the mount.
      const grid = document.getElementById('ranges-grid');
      (lastLiveData.ranges || []).forEach(function (r) {
        const panel = grid && grid.querySelector('.range-panel[data-range="' + r.rangeNum + '"]');
        if (panel) syncRangePanel(panel, r);
      });
      document.querySelectorAll('.classic-range-view').forEach(function (el) {
        const rangeNum = el.dataset.range || (el.closest('[data-range]') && el.closest('[data-range]').dataset.range);
        const r = (lastLiveData.ranges || []).find(function (x) {
          return String(x.rangeNum) === String(rangeNum);
        });
        refreshClassicRangeView(el, r);
      });
    }
  }
}

async function fetchLive() {
  const res = await fetch('/api/live', { cache: 'no-store' });
  if (!res.ok) return null;
  return res.json();
}
