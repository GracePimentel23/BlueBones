// public/js/lib/tiles.js
//
// Draws domino tiles (pips, face down, the logo picture) in SVG.

// draws the domino tiles in svg. tiles are horizontal and centered on 0,0
// with A on the left half and B on the right. whatever uses it moves and
// rotates it with a transform

export const NS = 'http://www.w3.org/2000/svg';
export const L = 64; // long side
export const S = 32; // short side

const PIP_R = 3.5;
// 4 point sparkle centered at 0,0, looks the same rotated any quarter turn
const SPARKLE = 'M0 -3.4 Q0.55 -0.55 3.4 0 Q0.55 0.55 0 3.4 Q-0.55 0.55 -3.4 0 Q-0.55 -0.55 0 -3.4 Z';
const D = 8.6; // pip offset from a half's center

// pip spots inside one half (in units of D)
const LAYOUT = {
  0: [],
  1: [[0, 0]],
  2: [[-1, -1], [1, 1]],
  3: [[-1, -1], [0, 0], [1, 1]],
  4: [[-1, -1], [1, -1], [-1, 1], [1, 1]],
  5: [[-1, -1], [1, -1], [0, 0], [-1, 1], [1, 1]],
  6: [[-1, -1], [0, -1], [1, -1], [-1, 1], [0, 1], [1, 1]],
};

// svgEl makes an svg element with these attributes (svg needs the svg namespace)
export function svgEl(tag, attrs = {}) {
  const n = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
  return n;
}

// gradients + filters every tile uses, only added once per <svg>
export function ensureDefs(svg) {
  if (svg.querySelector('#tile-face')) {
    return;
  } else {
    const defs = svgEl('defs');
    defs.innerHTML = `
    <linearGradient id="tile-face" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color="#ffffff"/>
      <stop offset="1" stop-color="#e8f1ff"/>
    </linearGradient>
    <linearGradient id="tile-back" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#7cb4ff"/>
      <stop offset="1" stop-color="#3a6fe0"/>
    </linearGradient>
    <radialGradient id="pip-grad" cx="0.35" cy="0.35" r="0.75">
      <stop offset="0" stop-color="#5b7fe6"/>
      <stop offset="1" stop-color="#1e3a8a"/>
    </radialGradient>
    <filter id="tile-shadow" x="-30%" y="-30%" width="160%" height="170%">
      <feDropShadow dx="0" dy="2.5" stdDeviation="1.8" flood-color="#1e3a8a" flood-opacity="0.35"/>
    </filter>
    <filter id="glow" x="-50%" y="-50%" width="200%" height="200%">
      <feGaussianBlur stdDeviation="6" result="b"/>
      <feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge>
    </filter>
    <pattern id="back-pattern" width="9" height="9" patternUnits="userSpaceOnUse">
      <circle cx="2.25" cy="2.25" r="1.3" fill="#ffffff" fill-opacity="0.45"/>
      <circle cx="6.75" cy="6.75" r="1.3" fill="#ffffff" fill-opacity="0.45"/>
    </pattern>`;
    svg.prepend(defs);
  }
}

// pips draws the dots for one half of a tile, centered at cx
function pips(value, cx) {
  const g = svgEl('g', { class: 'pips' });
  for (const [dx, dy] of LAYOUT[value] || []) {
    g.append(svgEl('circle', { cx: cx + dx * D, cy: dy * D, r: PIP_R, fill: 'url(#pip-grad)' }));
  }
  return g;
}

// face up tile showing a|b
export function faceTile(a, b) {
  const g = svgEl('g', { class: 'tile-art' });
  g.append(svgEl('rect', {
    x: -L / 2, y: -S / 2, width: L, height: S, rx: 8,
    fill: 'url(#tile-face)', stroke: '#b9d3fb', 'stroke-width': 1.2, filter: 'url(#tile-shadow)',
    class: 'tile-body',
  }));
  g.append(svgEl('line', {
    x1: 0, y1: -S / 2 + 5, x2: 0, y2: S / 2 - 5, stroke: '#c3d8fa', 'stroke-width': 1.6, 'stroke-linecap': 'round',
  }));
  g.append(svgEl('path', { d: SPARKLE, fill: '#6aa5ff' })); // a sparkle where the spinner would be
  g.append(pips(a, -S / 2), pips(b, S / 2));
  return g;
}

// face down tile (opponent's hand, boneyard)
export function backTile() {
  const g = svgEl('g', { class: 'tile-art' });
  g.append(svgEl('rect', {
    x: -L / 2, y: -S / 2, width: L, height: S, rx: 8,
    fill: 'url(#tile-back)', stroke: '#2f5fcf', 'stroke-width': 1, filter: 'url(#tile-shadow)',
  }));
  g.append(svgEl('rect', {
    x: -L / 2 + 3, y: -S / 2 + 3, width: L - 6, height: S - 6, rx: 5.5,
    fill: 'url(#back-pattern)', stroke: '#ffffff', 'stroke-opacity': 0.6, 'stroke-width': 1.2,
  }));
  return g;
}

// random tiles scattered on the login/register pages for decoration
export function drawHero(svg) {
  if (!svg) {
    return;
  } else {
    ensureDefs(svg);
    const tiles = [
      [6, 6, 120, 80, 90, 1.7], [6, 3, 230, 95, -12, 1.7], [3, 1, 300, 170, 70, 1.7],
      [5, 2, 150, 200, 18, 1.7], [4, 4, 260, 245, -80, 1.5], [0, 5, 70, 150, -35, 1.4],
    ];
    for (const [a, b, x, y, r, s] of tiles) {
      const g = faceTile(a, b);
      g.setAttribute('transform', `translate(${x} ${y}) rotate(${r}) scale(${s})`);
      svg.append(g);
    }
  }
}
