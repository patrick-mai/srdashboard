// target-core-shot.js: shot pellet colors (HSL / palette / repaint).
// Classic script: shares global scope with the other target-core*.js files (load order matters, see index.html).

// Classic Range pellets: rainbow or single-hue shades; sat from --shot-sat (side-menu).
function hslToHex(h, s, l) {
  s /= 100; l /= 100;
  const a = s * Math.min(l, 1 - l);
  const f = (n) => {
    const k = (n + h / 30) % 12;
    return l - a * Math.max(Math.min(k - 3, 9 - k, 1), -1);
  };
  const r = Math.round(f(0) * 255), g = Math.round(f(8) * 255), b = Math.round(f(4) * 255);
  return '#' + [r, g, b].map((x) => x.toString(16).padStart(2, '0')).join('');
}

const SHOT_ORDER_COUNT = 10;
/** Original used s=75 / l=50; softer defaults; sat is live-adjustable. */
const DEFAULT_SHOT_SAT = 48;
const DEFAULT_SHOT_LIGHT = 52;

function readCssNumber(name, fallback) {
  const styles = getComputedStyle(document.documentElement);
  const n = Number(styles.getPropertyValue(name).trim());
  return Number.isFinite(n) ? n : fallback;
}

function readCssRaw(name) {
  const inline = document.documentElement.style.getPropertyValue(name).trim();
  if (inline) return inline;
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

function shotHueAt(i) {
  const idx = ((i % SHOT_ORDER_COUNT) + SHOT_ORDER_COUNT) % SHOT_ORDER_COUNT;
  return (idx / (SHOT_ORDER_COUNT - 1)) * 330;
}

/** 'rainbow' or hue index 0..9 (matches the ten rainbow swatches). */
function getShotColorMode() {
  const raw = readCssRaw('--shot-mode');
  if (!raw || raw === 'rainbow') return 'rainbow';
  const n = Number(raw);
  if (Number.isFinite(n) && n >= 0 && n < SHOT_ORDER_COUNT) return Math.round(n);
  return 'rainbow';
}

/** Ten shot fills: rainbow hues, or light→deep shades of one selected hue. */
function getShotOrderColors() {
  const s = Math.max(0, Math.min(100, readCssNumber('--shot-sat', DEFAULT_SHOT_SAT)));
  const l = Math.max(0, Math.min(100, readCssNumber('--shot-light', DEFAULT_SHOT_LIGHT)));
  const mode = getShotColorMode();
  if (mode === 'rainbow') {
    return Array.from({ length: SHOT_ORDER_COUNT }, (_, i) => hslToHex(shotHueAt(i), s, l));
  }
  const hue = shotHueAt(mode);
  return Array.from({ length: SHOT_ORDER_COUNT }, (_, i) => {
    const t = SHOT_ORDER_COUNT <= 1 ? 1 : i / (SHOT_ORDER_COUNT - 1);
    // Same base hue: pale → deep; slider sets peak saturation.
    const sat = Math.max(0, Math.min(100, s * (0.4 + 0.6 * t)));
    const light = 74 - t * 40;
    return hslToHex(hue, sat, light);
  });
}

/** Swatch preview colours at the current saturation (rainbow order). */
function getShotSwatchColors() {
  const s = Math.max(0, Math.min(100, readCssNumber('--shot-sat', DEFAULT_SHOT_SAT)));
  const l = Math.max(0, Math.min(100, readCssNumber('--shot-light', DEFAULT_SHOT_LIGHT)));
  return Array.from({ length: SHOT_ORDER_COUNT }, (_, i) => hslToHex(shotHueAt(i), s, l));
}

function colorForShotIndex(i) {
  const colors = getShotOrderColors();
  return colors[((i % colors.length) + colors.length) % colors.length];
}

/** Re-paint pellets + last-10 bars after palette (sat / mode) changes. */
function repaintShotColors() {
  document.querySelectorAll('.last10-chart-wrap').forEach(function (wrap) {
    delete wrap.dataset.chartSig;
  });
  if (!lastLiveData || !lastLiveData.ranges) return;
  lastLiveData.ranges.forEach(function (r) {
    document.querySelectorAll('.classic-range-view').forEach(function (el) {
      const host = el.closest('[data-range]');
      const n = el.dataset.range || (host && host.dataset.range);
      if (String(n) !== String(r.rangeNum)) return;
      refreshClassicRangeView(el, r);
    });
  });
}
