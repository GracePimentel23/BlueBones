// public/js/board.js
//
// The SVG game table: the opponent's hand face down, the line of play, the
// boneyard, and your hand. Lays the line out so it bends to fit the table.
// Each tile is a <g> element that stays in place between redraws, so tiles
// slide with CSS transitions.

// the svg game table: opponent's hand (face down), the line of play, the
// boneyard, and your hand. each tile is one <g> that stays the same between
// renders, so moving it is just a css transform transition. that's how tiles
// slide from your hand to the board, come in from the other side, and fly
// out of the boneyard
import { L, S, svgEl, ensureDefs, faceTile, backTile } from './lib/tiles.js';

const LAYOUTS = {
  wide: {
    W: 1200, H: 740,
    region: { x0: 24, x1: 1176, y0: 128, y1: 568 },
    lineScale: 1.45, // the line starts big and shrinks to fit as it grows
    oppY: 64, oppScale: 0.8,
    handY: 660, handScale: 1.3, handGap: 10, handRowGap: 90,
    bone: { x: 1112, y: 64 },
  },
  tall: {
    W: 640, H: 1010,
    region: { x0: 14, x1: 626, y0: 116, y1: 772 },
    lineScale: 1.3,
    oppY: 58, oppScale: 0.7,
    handY: 880, handScale: 1.2, handGap: 8, handRowGap: 88,
    bone: { x: 584, y: 58 },
  },
};

const DRAG_THRESHOLD = 6;
const DROP_RADIUS = 60;

// has is true if either half of tile t is v
const has = (t, v) => t.a === v || t.b === v;
// isDouble is true for tiles like 6|6, which sit crossways on the line
const isDouble = (t) => t.a === t.b;

// rotation so `inner` touches the previous tile for this heading.
// 0deg = a on the left, 90deg = a on top
function rotFor(heading, inner, outer, t) {
  switch (heading) {
    case 'E': return inner === t.a ? 0 : 180;
    case 'W': return outer === t.a ? 0 : 180;
    case 'S': return inner === t.a ? 90 : -90;
    default: return outer === t.a ? 90 : -90; // N
  }
}

// walk one arm of the line out from the center tile and snake back at the
// edges. right arm turns down, left arm turns up
function walkArm(items, start, bounds, dir, vs) {
  let { x, y, half } = start;
  const out = [];
  const step = (item) => {
    const t = item.t;
    const dbl = isDouble(t);
    const len = dbl ? S : L;
    const fits = dir > 0 ? x + len <= bounds.x1 : x - len >= bounds.x0;
    if (fits) {
      if (dbl) {
        out.push({ id: t.tileId, x: x + dir * S / 2, y, rot: 90 }); // doubles sit crosswise
        half = L / 2;
      } else {
        out.push({ id: t.tileId, x: x + dir * L / 2, y, rot: rotFor(dir > 0 ? 'E' : 'W', item.inner, item.outer, t) });
        half = S / 2;
      }
      x += dir * len;
    } else {
      // corner: vertical tile tucked under (or over) the end of the row
      const cy = y + vs * half + vs * L / 2;
      out.push({ id: t.tileId, x: x - dir * S / 2, y: cy, rot: rotFor(vs > 0 ? 'S' : 'N', item.inner, item.outer, t) });
      y = cy + vs * (L / 2 - S / 2);
      x -= dir * S;
      dir = -dir;
      half = S / 2;
    }
  };
  items.forEach(step);
  // where the next tile would go (for the drop target)
  const probe = { t: { tileId: -1, a: 0, b: 1 }, inner: 0, outer: 1 };
  const before = out.length
  step(probe);
  const next = out.splice(before, 1)[0];
  next.rot = next.rot === 0 || next.rot === 180 ? 0 : 90;
  return { placements: out, next };
}

// layoutLine works out where every board tile goes. the opening tile sits in
// the middle, then the right and left arms are walked out from it (wrapping
// at the edges). also returns the drop zones for the next tile on each end
function layoutLine(board, cfg) {
  const r = cfg.region;
  const cx = (r.x0 + r.x1) / 2;
  const cy = (r.y0 + r.y1) / 2;
  // wrap at the region width based on the full line scale
  const span = (r.x1 - r.x0) / 2 / cfg.lineScale;
  const bounds = { x0: cx - span + 8, x1: cx + span - 8 };

  if (board.length === 0) {
    return { placements: [], zones: { center: { x: cx, y: cy, rot: 0 } }, cx, cy };
  } else {
    const sorted = [...board].sort((p, q) => p.seq - q.seq);
    const center = sorted.find((t) => t.side === 'center') || sorted[0];
    const pair = (t) => (t.flipped ? [t.b, t.a] : [t.a, t.b]);

    const placements = [];
    let halfW, half;
    if (isDouble(center)) {
      placements.push({ id: center.tileId, x: cx, y: cy, rot: 90 });
      halfW = S / 2; half = L / 2;
    } else {
      placements.push({ id: center.tileId, x: cx, y: cy, rot: center.flipped ? 180 : 0 });
      halfW = L / 2; half = S / 2;
    }

    const rightItems = sorted.filter((t) => t.side === 'right').map((t) => ({ t, inner: pair(t)[0], outer: pair(t)[1] }));
    const leftItems = sorted.filter((t) => t.side === 'left').map((t) => ({ t, inner: pair(t)[1], outer: pair(t)[0] }));
    const right = walkArm(rightItems, { x: cx + halfW, y: cy, half }, bounds, +1, +1);
    const left = walkArm(leftItems, { x: cx - halfW, y: cy, half }, bounds, -1, -1);
    placements.push(...right.placements, ...left.placements);
    return {
      placements,
      zones: { left: left.next, right: right.next },
      cx, cy,
      counts: { left: leftItems.length, right: rightItems.length },
    };
  }
}

// scale + shift the line so it always fits, and keep the center tile in the
// middle as long as there's room
function fitLine(line, cfg) {
  const r = cfg.region;
  const all = [...line.placements, ...Object.values(line.zones)];
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const p of all) {
    const vertical = p.rot === 90 || p.rot === -90;
    const hw = (vertical ? S : L) / 2;
    const hh = (vertical ? L : S) / 2;
    minX = Math.min(minX, p.x - hw); maxX = Math.max(maxX, p.x + hw);
    minY = Math.min(minY, p.y - hh); maxY = Math.max(maxY, p.y + hh);
  }
  const rw = r.x1 - r.x0, rh = r.y1 - r.y0;
  const s = Math.min(cfg.lineScale, rw / (maxX - minX), rh / (maxY - minY));
  const rcx = (r.x0 + r.x1) / 2, rcy = (r.y0 + r.y1) / 2;
  let tx = rcx - s * line.cx, ty = rcy - s * line.cy;
  const mx0 = tx + s * minX, mx1 = tx + s * maxX, my0 = ty + s * minY, my1 = ty + s * maxY;
  if (mx0 < r.x0) tx += r.x0 - mx0; else if (mx1 > r.x1) tx -= mx1 - r.x1;
  if (my0 < r.y0) ty += r.y0 - my0; else if (my1 > r.y1) ty -= my1 - r.y1;
  const map = (p) => ({ ...p, x: tx + s * p.x, y: ty + s * p.y, scale: s });
  const zones = {};
  for (const [k, z] of Object.entries(line.zones)) zones[k] = map(z);
  return { placements: line.placements.map(map), zones };
}

export class Board {
  // sets up the svg layers (felt, line frame, turn glows, boneyard, tiles, drop
  // zones, labels) once. onPlay/onDraw/onIllegal are how the board tells
  // game.js what the player did
  constructor(svg, { onPlay, onDraw, onIllegal }) {
    this.svg = svg;
    this.onPlay = onPlay;
    this.onDraw = onDraw;
    this.onIllegal = onIllegal;
    this.state = null;
    this.me = 0;
    this.locked = false;
    this.selected = null;
    this.drag = null;
    this.nodes = new Map(); // key -> { g, target }
    this.layoutName = null;

    ensureDefs(svg);
    this.felt = svgEl('rect', { class: 'felt', rx: 28 });
    this.glowOpp = svgEl('rect', { class: 'turn-glow', rx: 22 });
    this.glowMe = svgEl('rect', { class: 'turn-glow', rx: 22 });
    this.lineFrame = svgEl('rect', { class: 'line-frame', rx: 22 });
    this.boneLayer = svgEl('g', { class: 'boneyard' });
    this.tileLayer = svgEl('g', { class: 'tiles' });
    this.zoneLayer = svgEl('g', { class: 'zones' });
    this.labelLayer = svgEl('g', { class: 'labels' });
    svg.append(this.felt, this.lineFrame, this.glowOpp, this.glowMe, this.boneLayer, this.tileLayer, this.zoneLayer, this.labelLayer);

    this.oppLabel = svgEl('text', { class: 'seat-label', 'text-anchor': 'middle' });
    this.meLabel = svgEl('text', { class: 'seat-label me', 'text-anchor': 'middle' });
    this.labelLayer.append(this.oppLabel, this.meLabel);

    this.buildBoneyard();
    this.bindPointer();
    this.applyLayout();
    window.addEventListener('resize', () => {
      if (this.applyLayout()) this.render();
    });
  }

  // cfg is the size settings for the current layout (wide or tall)
  get cfg() { return LAYOUTS[this.layoutName]; }

  // switch between the wide and tall table depending on screen shape.
  // phones + portrait tablets get the tall one
  applyLayout() {
    const vw = window.innerWidth, vh = window.innerHeight;
    const name = vw < 640 || vh > vw * 1.1 ? 'tall' : 'wide';
    if (name === this.layoutName) {
      return false;
    } else {
      this.layoutName = name;
      const c = this.cfg;
      this.svg.setAttribute('viewBox', `0 0 ${c.W} ${c.H}`);
      this.svg.parentElement.dataset.layout = name;
      Object.entries({ x: 4, y: 4, width: c.W - 8, height: c.H - 8 }).forEach(([k, v]) => this.felt.setAttribute(k, v));
      const r = c.region;
      Object.entries({ x: r.x0 - 6, y: r.y0 - 8, width: r.x1 - r.x0 + 12, height: r.y1 - r.y0 + 16 })
        .forEach(([k, v]) => this.lineFrame.setAttribute(k, v));
      this.boneLayer.setAttribute('transform', `translate(${c.bone.x} ${c.bone.y})`);
      return true;
    }
  }

  // buildBoneyard draws the little stack of face down tiles plus the count.
  // clicking it draws a tile, but only when drawing is allowed
  buildBoneyard() {
    const b = this.boneLayer;
    const hit = svgEl('rect', { x: -48, y: -42, width: 96, height: 84, rx: 14, class: 'bone-hit' });
    b.append(hit);
    [[-6, 6, -8], [4, 0, 6], [-2, -6, -2]].forEach(([dx, dy, r]) => {
      const t = backTile();
      t.setAttribute('transform', `translate(${dx} ${dy}) rotate(${r}) scale(0.82)`);
      b.append(t);
    });
    this.boneText = svgEl('text', { class: 'bone-count', x: 0, y: 36, 'text-anchor': 'middle' });
    b.append(this.boneText);
    b.addEventListener('click', () => {
      if (this.canDraw()) this.onDraw();
    });
  }

  // canDraw: it's my turn, nothing in my hand fits, and the boneyard has tiles.
  // same rule the server uses
  canDraw() {
    const st = this.state;
    return st && st.status === 'active' && this.isMyTurn() && st.you.playableTileIds.length === 0 && st.boneyardCount > 0;
  }

  // isMyTurn is true when the server says it's this player's turn
  isMyTurn() {
    return this.state && this.state.currentTurnUserId === this.me;
  }

  // setState takes a new state from the server and redraws. a selected tile is
  // cleared if it left the hand or it's not my turn anymore
  setState(state, me) {
    this.state = state;
    this.me = me;
    if (this.selected && !state.you.hand.some((t) => t.tileId === this.selected)) this.selected = null;
    if (!this.isMyTurn()) this.selected = null;
    this.render();
  }

  // layout for every tile

  // targets works out where every tile should be right now: board tiles from
  // layoutLine, my hand in centered rows, and the opponent's tiles face down (or
  // face up once the game is over). keyed so the same tile keeps the same node
  targets() {
    const c = this.cfg;
    const st = this.state;
    const out = new Map();
    const playable = new Set(st.you.playableTileIds);
    const myTurn = this.isMyTurn() && st.status === 'active';

    const line = fitLine(layoutLine(st.board, c), c);
    this.zones = line.zones;
    const lastSeq = Math.max(0, ...st.board.map((t) => t.seq));
    const boardById = new Map(st.board.map((t) => [t.tileId, t]));
    for (const p of line.placements) {
      const t = boardById.get(p.id);
      out.set(`t${p.id}`, {
        kind: 'face', a: t.a, b: t.b, x: p.x, y: p.y, rot: p.rot, scale: p.scale,
        cls: t.seq === lastSeq ? 'on-board last' : 'on-board', spawn: 'opp',
      });
    }

    // your hand: vertical tiles in centered rows
    const hand = st.you.hand;
    const tw = S * c.handScale + c.handGap;
    const perRow = Math.max(1, Math.floor((c.W - 40 + c.handGap) / tw));
    const rows = Math.max(1, Math.ceil(hand.length / perRow));
    hand.forEach((t, i) => {
      const row = Math.floor(i / perRow);
      const inRow = Math.min(perRow, hand.length - row * perRow);
      const col = i - row * perRow;
      const x = c.W / 2 + (col - (inRow - 1) / 2) * tw;
      const y = c.handY + (row - (rows - 1) / 2) * c.handRowGap;
      let cls = 'in-hand';
      if (myTurn) cls += playable.has(t.tileId) ? ' playable' : ' dimmed';
      if (this.selected === t.tileId) cls += ' selected';
      if (st.you.openingTileId === t.tileId) cls += ' opening';
      out.set(`t${t.tileId}`, { kind: 'face', a: t.a, b: t.b, x, y, rot: 90, scale: c.handScale, cls, spawn: 'bone', id: t.tileId });
    });

    // opponent: face down while playing, flipped up when the game ends
    const oppTiles = st.opponent.hand || null;
    const n = oppTiles ? oppTiles.length : st.opponent.handCount;
    const ow = Math.min(S * c.oppScale + 6, (c.W - 260) / Math.max(n, 1));
    const ocx = (c.W - 120) / 2;
    for (let i = 0; i < n; i++) {
      const x = ocx + (i - (n - 1) / 2) * ow;
      if (oppTiles) {
        const t = oppTiles[i];
        out.set(`t${t.tileId}`, { kind: 'face', a: t.a, b: t.b, x, y: c.oppY, rot: 90, scale: c.oppScale, cls: 'opp-reveal', spawn: 'here' });
      } else {
        out.set(`o${i}`, { kind: 'back', x, y: c.oppY, rot: 90, scale: c.oppScale, cls: 'opp-tile', spawn: 'bone' });
      }
    }
    this.oppCenter = { x: ocx, y: c.oppY };
    return out;
  }

  // rendering

  // render moves every tile to its target. new tiles fly in from the boneyard
  // or the opponent's side, tiles that are gone fade out, and the css transition
  // does the animation
  render() {
    if (!this.state) {
      return;
    } else {
      const c = this.cfg;
      const st = this.state;
      const targets = this.targets();
      const initial = this.nodes.size === 0; // first paint: no fly-in animations

      for (const [key, node] of this.nodes) {
        if (!targets.has(key) || targets.get(key).kind !== node.kind) {
          this.nodes.delete(key);
          node.g.classList.add('leaving');
          setTimeout(() => node.g.remove(), 320);
        }
      }

      for (const [key, t] of targets) {
        let node = this.nodes.get(key);
        if (!node) {
          const g = svgEl('g', { class: 'tile' });
          const inner = svgEl('g', { class: 'tile-inner' });
          inner.append(t.kind === 'face' ? faceTile(t.a, t.b) : backTile());
          g.append(inner);
          g.dataset.key = key;
          if (t.id) g.dataset.tileId = String(t.id);
          const from = initial ? t : this.spawnPoint(t);
          g.style.transition = 'none';
          g.style.transform = this.transform(from);
          g.style.opacity = from === t ? '0' : '1';
          this.tileLayer.append(g);
          node = { g, kind: t.kind };
          this.nodes.set(key, node);
          g.getBoundingClientRect(); // force the start position before animating
          g.style.transition = '';
        }
        node.target = t;
        node.g.setAttribute('class', `tile ${t.cls}`);
        if (t.id) node.g.dataset.tileId = String(t.id);
        if (!(this.drag && this.drag.key === key && this.drag.moved)) {
          node.g.style.transform = this.transform(t);
          node.g.style.opacity = '1';
        }
      }
      // keep hand tiles on top so a dragged tile doesn't go under the board
      for (const node of this.nodes.values()) {
        if (node.g.classList.contains('in-hand')) this.tileLayer.append(node.g);
      }

      this.renderZones();
      this.renderChrome(c, st);
    }
  }

  // where a new tile starts its animation from
  spawnPoint(t) {
    const c = this.cfg;
    if (t.spawn === 'opp') {
      return { x: this.oppCenter.x, y: this.oppCenter.y, rot: 90, scale: c.oppScale };
    } else if (t.spawn === 'bone') {
      return { x: c.bone.x, y: c.bone.y, rot: 0, scale: 0.8 };
    } else {
      return t;
    }
  }

  // transform turns a position into the css transform string for a tile
  transform(p) {
    return `translate(${p.x}px, ${p.y}px) rotate(${p.rot}deg) scale(${p.scale})`;
  }

  // renderChrome updates everything that isn't a tile: the glow around whoever's
  // turn it is, the name labels, and the boneyard count
  renderChrome(c, st) {
    const active = st.status === 'active';
    const myTurn = active && this.isMyTurn();
    const theirTurn = active && !myTurn;

    const handW = Math.min(c.W - 24, st.you.hand.length * (S * c.handScale + c.handGap) + 60);
    const rows = Math.max(1, Math.ceil(st.you.hand.length / Math.max(1, Math.floor((c.W - 40 + c.handGap) / (S * c.handScale + c.handGap)))));
    const handH = L * c.handScale + 28 + (rows - 1) * c.handRowGap;
    setRect(this.glowMe, c.W / 2 - handW / 2, c.handY - handH / 2, handW, handH);
    this.glowMe.classList.toggle('on', myTurn);

    const oppW = Math.min(c.W - 260, Math.max(st.opponent.handCount, 1) * (S * c.oppScale + 6) + 50);
    const oppH = L * c.oppScale + 22;
    setRect(this.glowOpp, (c.W - 120) / 2 - oppW / 2, c.oppY - oppH / 2, oppW, oppH);
    this.glowOpp.classList.toggle('on', theirTurn);

    this.oppLabel.setAttribute('x', 16 + 0);
    this.oppLabel.setAttribute('text-anchor', 'start');
    this.oppLabel.setAttribute('y', c.oppY - L * c.oppScale / 2 - 6 < 14 ? 16 : c.oppY - L * c.oppScale / 2 - 6);
    this.oppLabel.textContent = theirTurn ? `${st.opponent.username} · thinking…` : st.opponent.username;

    this.meLabel.setAttribute('x', c.W / 2);
    this.meLabel.setAttribute('y', c.H - 10);
    this.meLabel.textContent = myTurn ? 'Your turn' : '';

    this.boneText.textContent = `${st.boneyardCount} left`;
    this.boneLayer.classList.toggle('empty', st.boneyardCount === 0);
    this.boneLayer.classList.toggle('can-draw', this.canDraw());
  }

  // renderZones shows the glowing drop spots for the selected or dragged tile,
  // only on ends it actually fits
  renderZones() {
    this.zoneLayer.replaceChildren();
    const tile = this.activeTile();
    if (!tile || !this.isMyTurn()) {
      return;
    } else {
      for (const side of this.validSides(tile)) {
        const z = this.zones[side];
        if (!z) {
          continue;
        } else {
          const g = svgEl('g', { class: 'zone', 'data-side': side });
          g.style.transform = this.transform(z);
          g.append(svgEl('rect', { x: -L / 2 - 4, y: -S / 2 - 4, width: L + 8, height: S + 8, rx: 8 }));
          const label = svgEl('text', { y: 5, 'text-anchor': 'middle', class: 'zone-label' });
          label.textContent = side === 'center' ? 'play' : side;
          if (z.rot !== 0) label.setAttribute('transform', 'rotate(-90)');
          g.append(label);
          g.addEventListener('click', (e) => {
            e.stopPropagation();
            this.play(tile.tileId, side);
          });
          this.zoneLayer.append(g);
        }
      }
    }
  }

  // activeTile is the tile being dragged, or else the one that's selected
  activeTile() {
    const id = this.drag && this.drag.moved ? this.drag.tileId : this.selected;
    return id ? this.state.you.hand.find((t) => t.tileId === id) : null;
  }

  // quick client side rule checks for feedback (the server checks again anyway)

  // validSides is which ends tile t fits on. before the first move only the
  // opening tile can go in the center
  validSides(t) {
    const st = this.state;
    if (st.board.length === 0) {
      return st.you.openingTileId === t.tileId ? ['center'] : [];
    } else {
      const sides = [];
      if (has(t, st.leftEnd)) sides.push('left');
      if (has(t, st.rightEnd)) sides.push('right');
      return sides;
    }
  }

  // illegalReason is the message shown when a tile can't be played
  illegalReason(t) {
    const st = this.state;
    if (st.status !== 'active') {
      return 'This game is over.';
    } else if (!this.isMyTurn()) {
      return "It's not your turn yet.";
    } else if (st.board.length === 0) {
      const open = st.you.hand.find((h) => h.tileId === st.you.openingTileId);
      return open ? `You have to open with ${open.a}|${open.b}.` : 'You have to open with your highest double.';
    } else {
      return `${t.a}|${t.b} doesn't match either open end (${st.leftEnd} or ${st.rightEnd}).`;
    }
  }

  // input

  // tapTile handles a click on a hand tile: shake if it can't go anywhere, play
  // it if it fits one end, otherwise select it so you can pick the end
  tapTile(tileId) {
    const t = this.state.you.hand.find((h) => h.tileId === tileId);
    if (!t || this.locked) {
      return;
    } else {
      const sides = this.isMyTurn() && this.state.status === 'active' ? this.validSides(t) : [];
      if (sides.length === 0) {
        this.shake(tileId);
        this.onIllegal(this.illegalReason(t));
        return;
      } else if (sides.length === 1) {
        return this.play(tileId, sides[0]);
      } else {
        // fits both ends. if both ends are the same number it doesn't matter which,
        // so just grow the shorter arm
        if (this.state.leftEnd === this.state.rightEnd) {
          const counts = this.state.board.reduce((acc, b) => { acc[b.side] = (acc[b.side] || 0) + 1; return acc; }, {});
          return this.play(tileId, (counts.left || 0) <= (counts.right || 0) ? 'left' : 'right');
        } else {
          this.selected = this.selected === tileId ? null : tileId;
          this.render();
        }
      }
    }
  }

  // play sends the move up to game.js. the opening tile goes with an empty side
  play(tileId, side) {
    if (this.locked) {
      return;
    } else {
      this.selected = null;
      this.onPlay(tileId, side === 'center' ? '' : side);
    }
  }

  // shake wiggles a tile to show it can't be played there
  shake(tileId) {
    const node = this.nodes.get(`t${tileId}`);
    if (!node) {
      return;
    } else {
      const inner = node.g.querySelector('.tile-inner');
      inner.classList.remove('shake');
      inner.getBoundingClientRect();
      inner.classList.add('shake');
    }
  }

  // toSvg turns a mouse/touch position into svg coordinates
  toSvg(evt) {
    const pt = this.svg.createSVGPoint();
    pt.x = evt.clientX;
    pt.y = evt.clientY;
    return pt.matrixTransform(this.svg.getScreenCTM().inverse());
  }

  // bindPointer handles dragging tiles with mouse or touch. a short press is a
  // tap, dropping near a glowing end plays the tile, dropping anywhere else
  // snaps it back to the hand
  bindPointer() {
    const svg = this.svg;
    svg.addEventListener('pointerdown', (e) => {
      const g = e.target.closest('.tile.in-hand');
      if (!g || this.locked || e.button > 0) {
        return;
      } else {
        const p = this.toSvg(e);
        this.drag = { key: g.dataset.key, tileId: Number(g.dataset.tileId), start: p, moved: false, pointerId: e.pointerId };
        svg.setPointerCapture(e.pointerId);
        e.preventDefault();
      }
    });

    svg.addEventListener('pointermove', (e) => {
      const d = this.drag;
      if (!d || d.pointerId !== e.pointerId) {
        return;
      } else {
        const p = this.toSvg(e);
        if (!d.moved && Math.hypot(p.x - d.start.x, p.y - d.start.y) < DRAG_THRESHOLD) {
          return;
        } else {
          const node = this.nodes.get(d.key);
          if (!node) {
            return;
          } else {
            if (!d.moved) {
              d.moved = true;
              node.g.classList.add('dragging');
              node.g.style.transition = 'none';
              this.renderZones();
            }
            node.g.style.transform = this.transform({ x: p.x, y: p.y, rot: 0, scale: 1.15 });
            for (const z of this.zoneLayer.querySelectorAll('.zone')) {
              const zp = this.zones[z.dataset.side];
              z.classList.toggle('hot', Math.hypot(p.x - zp.x, p.y - zp.y) < DROP_RADIUS);
            }
          }
        }
      }
    });

    const finish = (e, cancelled) => {
      const d = this.drag;
      if (!d || d.pointerId !== e.pointerId) {
        return;
      } else {
        this.drag = null;
        const node = this.nodes.get(d.key);
        if (node) {
          node.g.classList.remove('dragging');
          node.g.style.transition = '';
        }
        if (!d.moved) {
          if (!cancelled) this.tapTile(d.tileId);
          return;
        } else {
          const p = this.toSvg(e);
          const t = this.state.you.hand.find((h) => h.tileId === d.tileId);
          let side = null;
          if (t && !cancelled && this.isMyTurn()) {
            for (const s of this.validSides(t)) {
              const zp = this.zones[s];
              if (zp && Math.hypot(p.x - zp.x, p.y - zp.y) < DROP_RADIUS) side = s;
            }
          }
          if (side) {
            this.play(d.tileId, side);
          } else {
            // dropped somewhere else: say why if it was over the line, then snap back
            const overLine = p.y > this.cfg.region.y0 && p.y < this.cfg.region.y1;
            if (t && overLine && !cancelled) {
              const sides = this.isMyTurn() ? this.validSides(t) : [];
              this.onIllegal(sides.length ? 'Drop the tile on a glowing end.' : this.illegalReason(t));
              if (!sides.length) this.shake(d.tileId);
            }
            this.render();
          }
        }
      }
    };
    svg.addEventListener('pointerup', (e) => finish(e, false));
    svg.addEventListener('pointercancel', (e) => finish(e, true));

    // tapping the table clears the selection
    svg.addEventListener('click', (e) => {
      if (this.selected && !e.target.closest('.tile, .zone')) {
        this.selected = null;
        this.render();
      }
    });
  }
}

// setRect sets an svg rect's position and size (never negative)
function setRect(r, x, y, w, h) {
  r.setAttribute('x', x);
  r.setAttribute('y', y);
  r.setAttribute('width', Math.max(0, w));
  r.setAttribute('height', Math.max(0, h));
}
