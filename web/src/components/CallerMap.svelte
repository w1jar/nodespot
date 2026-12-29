<script lang="ts">
  // The Now Calling map (#/map): a full-screen display for a tablet or a monitor. The map starts at the caller talking now, zooms out to hold everyone
  // heard, and follows new callers; a tap on a caller opens the caller details sheet, a tap on a pinned favorite connects it. The outlines and the city list come from the node itself (src/map, made by
  // scripts/map/build.mjs), so nothing is fetched from the internet. The places and the camera are worked out in lib/callermap.ts.
  import { onDestroy, onMount, tick, untrack } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import { app, clock } from '../lib/store.svelte';
  import { agoShort, durationSec, firstName, forModes, mmss, noModeNote, sinceSec, sourceLabel, callerAria, who } from '../lib/nowcalling';
  import { KERCHUNK_MS, SOUTH, UNITS, bubblePlace, cardPlace, clampView, fitView, flight, liveCalls, locate, mapX, mapsUrl, mergeCallers, onSlot, parsePlaces, rowScroll, slotBusy, spotOf, worldSpan } from '../lib/callermap';
  import type { Places, Point, Spot, View } from '../lib/callermap';
  import { favStatusDot, pinDotLinked, pinDotTx, pinOn, pinOnTx, slotView } from '../lib/dashboard';
  import { hasSlots, modeTitle } from '../lib/modes';
  import { pinRow, pinTitle } from '../lib/pinrow.svelte';
  import { doTap, slotUi, tap } from '../lib/slotactions.svelte';
  import { trackBM } from '../lib/bmstate.svelte';
  import { isSplit, modeOnSlot } from '../lib/hatsplit';
  import { auto, bindTile, listen, setArmPtt } from '../lib/listen.svelte';
  import { countdown } from '../lib/ptt';
  import { mapSlot, ptt } from '../lib/ptt.svelte';
  import { tiles } from '../lib/tiles.svelte';
  import { followNow, openCaller } from '../lib/callsheet.svelte';
  import type { Caller } from '../lib/nowcalling';
  import type { NowCall } from '../lib/types';
  import worldUrl from '../map/world.json?url';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import Maximize from '@lucide/svelte/icons/maximize';
  import Moon from '@lucide/svelte/icons/moon';
  import Sun from '@lucide/svelte/icons/sun';
  import { theme, themeLabel, toggleTheme } from '../lib/theme.svelte';
  import AudioMeter from './AudioMeter.svelte';
  import AudioPanel from './AudioPanel.svelte';
  import X from '@lucide/svelte/icons/x';
  import MutedNotice from './MutedNotice.svelte';
  import { audio } from '../lib/audioprefs.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import Flag from './Flag.svelte';
  import HearButton from './HearButton.svelte';
  import Logo from './Logo.svelte';
  import MapTalk from './MapTalk.svelte';
  import NowCallingSheet from './NowCallingSheet.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';

  // ---- The callers: the active mode's only, as in the header's Now Calling strip.
  const split = $derived(isSplit(app.node));
  const active = $derived((split ? [modeOnSlot(app.node, 1), modeOnSlot(app.node, 2)] : [app.node?.active ?? '']).filter(Boolean));
  const nc = $derived(forModes(app.nowcalling, active));
  const slots = (c: NowCall) => split || hasSlots(app.modes.find((m) => m.name === c.kind));
  // With a mode on both timeslots the page shows, and Listen plays, one of them: the switch beside the Listen button picks it, remembered in this browser.
  // Until one was picked it is the slot listened to, else the slot of the first call.
  const two = $derived(tiles.list.filter((m) => m.slot && m.mode).length > 1);
  const SLOT_KEY = 'nodespot-map-slot';
  const saved = (): number => { try { const n = Number(localStorage.getItem(SLOT_KEY)); return n === 1 || n === 2 ? n : 0; } catch { return 0; } };
  let picked = $state(untrack(() => (listen.status !== 'off' && listen.slot > 0 ? listen.slot : saved())));
  $effect(() => { const s = (nc?.current ?? nc?.recent[0])?.slot; if (two && s && !untrack(() => picked)) picked = s; });
  const slot = $derived(two ? picked || 1 : 0);
  function pick(s: number) { picked = s; try { localStorage.setItem(SLOT_KEY, String(s)); } catch { /* storage blocked */ } follow(); if (split) { rowHeld = false; rowGo(); } }
  /** A pinned favorite was connected: the page goes to its timeslot. */
  async function show(done: Promise<number | undefined>) { const s = await done; if (s && s !== slot) pick(s); }
  $effect(() => {
    auto.only = slot;
    // Listen started on the Dashboard without Auto Listen moves along with the switch.
    if (slot && untrack(() => listen.slot > 0 && listen.slot !== slot && !auto.on)) bindTile(slot);
  });
  onDestroy(() => { auto.only = 0; setArmPtt(false); });

  // ---- Push-to-talk (MapTalk), shown while it is on in the settings: on the timeslot shown, else on the tile Listen plays.
  const talkTile = $derived(tiles.list.find((m) => (two ? m.slot === slot : m.slot === listen.slot || listen.slot < 0) && m.mode && !m.idle && !m.uses));
  const talking = $derived(ptt.keyed ? tiles.list.find((m) => m.slot === ptt.slot) : undefined);
  let talkFrom = $state(0);
  $effect(() => { if (ptt.keyed) talkFrom = Date.now(); });
  // Both slots are kept up to date, so the switch shows at once who was on the other one. Slot 0: a radio without timeslots.
  let lists = $state.raw<NowCall[][]>([[], [], []]);
  // The timeslots with a call going on, for the TS1 | TS2 switch: that button turns red, so a call on the slot not shown is seen too.
  let busy = $state.raw<boolean[]>([false, false, false]);
  // A running call goes on the map once it has lasted longer than a kerchunk, timed here from when the page got it (the node's clock may differ).
  // One that was running for a while when the page opened is shown at once.
  let since = new Map<string, number>(), loaded = false, due = $state(0);
  const left = (c: NowCall) => (since.get(c.id) ?? 0) + KERCHUNK_MS - performance.now();
  $effect(() => {
    void due;
    const n = nc, on = active, live = liveCalls(n);
    since = new Map(live.map((c) => [c.id, since.get(c.id) ?? (!loaded && Date.now() - Date.parse(c.start) > KERCHUNK_MS + 1000 ? -KERCHUNK_MS : performance.now())]));
    loaded ||= !!n;
    const wait = live.map(left).filter((ms) => ms > 0);
    const timer = wait.length ? setTimeout(() => { due++; }, Math.min(...wait) + 5) : 0;
    busy = [0, 1, 2].map((s) => s > 0 && slotBusy(n, s, (c) => left(c) <= 0));
    untrack(() => { lists = lists.map((l, s) => mergeCallers(l.filter((c) => (on.length ? on.includes(c.kind) : c.kind === 'rf')), onSlot(n, s), (c) => left(c) <= 0)); });
    return () => clearTimeout(timer);
  });
  const callers = $derived(lists[slot]);
  const top = $derived(callers.find((c) => c.active) ?? callers[0]);
  /** The caller for the details sheet, with the Google Maps link. */
  const caller = (c: NowCall) => { const get = followNow(c, slots(c)), maps = mapsUrl(c); return (): Caller => ({ ...get(), maps }); };

  // ---- The pinned favorites, as in the Dashboard's Pinned row: one tap connects, the dot says what goes on there, on either timeslot; the border says which one the radio is on (red while the node transmits a call to it on the timeslot shown).
  const favs = $derived(pinRow.shown);
  const sources = $derived(slotView(pinRow.sources, slot));
  const needsBM = $derived(pinRow.needsBM);
  $effect(() => { if (needsBM) return trackBM(); });
  // One row, that glides to the favorites of the mode running now, whichever timeslot is shown; in Split to those of the mode on the timeslot shown. A swipe, a drag or the wheel moves it by hand;
  // it goes back 20 s after the last one, as the map does, or when the mode changes.
  const EDGE = 28; // the fade at an end with more favorites, as in the CSS
  let rowEl = $state<HTMLElement>(), rowHeld = $state(false), more = $state.raw({ l: false, r: false });
  let rowAt = 0, rowMode = '', rowOpen: HTMLElement | undefined;
  const runs = $derived(split && slot ? [modeOnSlot(app.node, slot)] : pinRow.running);
  const mode = $derived(runs.join(' '));
  const rowKey = $derived(favs.map((f) => [f.id, f.label || f.target, runs.includes(f.mode), pinOn(f, sources)].join()).join('|'));
  function rowEnds() {
    const e = rowEl;
    if (e) more = { l: e.scrollLeft > 1, r: e.scrollLeft < e.scrollWidth - e.clientWidth - 1 };
  }
  function rowGo(cut = false) {
    const e = rowEl;
    rowEnds();
    if (!e || rowHeld) return;
    const bs = [...e.children] as HTMLElement[], x0 = bs[0]?.offsetLeft ?? 0;
    const to = rowScroll(favs.map((f, i) => ({ l: bs[i].offsetLeft - x0, r: bs[i].offsetLeft - x0 + bs[i].offsetWidth, now: runs.includes(f.mode), on: pinOn(f, sources) })), e.clientWidth, EDGE);
    if (to !== null) e.scrollTo({ left: to, behavior: cut || still.matches ? 'instant' : 'smooth' });
  }
  function rowHold() { if (more.l || more.r) { rowHeld = true; rowAt = Date.now(); } }
  // A mouse wheel turns up and down, the row goes sideways.
  function rowWheel(e: WheelEvent & { currentTarget: HTMLElement }) {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollBy({ left: e.deltaY, behavior: 'instant' });
    rowHold();
  }
  // A mouse drags it; a finger scrolls it without help. The end of a drag is not a tap on the favorite under it.
  let rowDrag: { x: number; left: number } | null = null, rowMoved = false;
  function rowDown(e: PointerEvent & { currentTarget: HTMLElement }) {
    rowMoved = false;
    if (e.pointerType === 'mouse' && e.button === 0 && (more.l || more.r)) rowDrag = { x: e.clientX, left: e.currentTarget.scrollLeft };
  }
  function rowMove(e: PointerEvent) {
    if (!rowDrag || !rowEl || e.pointerType !== 'mouse') return;
    if (!(e.buttons & 1)) { rowDrag = null; return; } // let go outside the window
    const d = e.clientX - rowDrag.x;
    if (Math.abs(d) > 6) rowMoved = true;
    if (rowMoved) { rowEl.scrollTo({ left: rowDrag.left - d, behavior: 'instant' }); rowHold(); }
  }
  const rowClick = (e: MouseEvent) => { if (rowMoved && e.detail) { e.preventDefault(); e.stopPropagation(); } rowMoved = false; };
  $effect(() => {
    void rowKey; const m = mode, e = rowEl;
    untrack(() => {
      if (m !== rowMode) rowHeld = false;
      rowGo(e !== rowOpen); rowMode = m; rowOpen = e;
    });
  });
  $effect(() => { if (clock.now - rowAt > 20000 && !rowDrag && untrack(() => rowHeld)) { rowHeld = false; untrack(() => rowGo()); } });

  // ---- Where they are: one small file per country, loaded when a caller from there is heard.
  const files = import.meta.glob('../map/places/*.txt', { query: '?url&no-inline', import: 'default', eager: true }) as Record<string, string>;
  const loads = new Map<string, Promise<Places | null>>();
  function places(cc: string): Promise<Places | null> {
    const url = files[`../map/places/${cc}.txt`];
    if (!url) return Promise.resolve(null);
    let p = loads.get(cc);
    if (!p) {
      p = fetch(url).then((r) => { if (!r.ok) throw new Error(String(r.status)); return r.text(); }).then(parsePlaces);
      // The node was not reachable: ask again at the next call.
      p.catch(() => loads.delete(cc));
      loads.set(cc, p);
    }
    return p;
  }
  const spotKey = (s: Spot) => `${s.cc}|${s.region}|${s.city}`;
  const found = new SvelteMap<string, Point | null>();
  const pointOf = (c: NowCall): Point | null => { const s = spotOf(c); return (s && found.get(spotKey(s))) || null; };
  $effect(() => {
    for (const c of callers) {
      const s = spotOf(c);
      if (!s || untrack(() => found.has(spotKey(s)))) continue;
      places(s.cc).then((p) => found.set(spotKey(s), p ? (locate(p, s)?.at ?? null) : null), () => {});
    }
  });

  // ---- Pins: one per place, the newest caller on top.
  interface Pin { key: string; at: Point; calls: NowCall[]; on: NowCall[] }
  const pins = $derived.by(() => {
    const by = new Map<string, Pin>();
    for (const c of callers) {
      const at = pointOf(c);
      if (!at) continue;
      const key = `${at.x},${at.y}`, p = by.get(key) ?? { key, at, calls: [], on: [] };
      p.calls.push(c); if (c.active) p.on.push(c);
      by.set(key, p);
    }
    return [...by.values()];
  });
  /** The newest caller on the map who is not talking: that dot has a white ring and a glow, those heard before have neither. */
  const last = $derived(callers.find((c) => !c.active && pointOf(c)));

  // ---- The camera. x, y is the middle of the part above the card, so the view holds still when the card changes height.
  let mapEl: HTMLElement, cv: HTMLCanvasElement, dock: HTMLElement;
  let W = 1, H = 1, V = 1, dpr = 1, dirty = true, frameId = 0;
  let v: View = { x: 0.5, y: 0.38, k: 1 }, fly: { at: (t: number) => View; ms: number; t0: number } | null = null;
  let held = $state(false), heldAt = 0;
  // Antarctica is left out of the map unless somebody calls from there.
  const south = $derived(pins.some((p) => p.at.y > SOUTH));
  const screen = () => ({ w: W, h: H, v: V, south });
  const still = matchMedia('(prefers-reduced-motion: reduce)');
  const redraw = () => { dirty = true; frameId ||= requestAnimationFrame(frame); };
  function go(cut = false) {
    if (held) return;
    const to = fitView(pins.map((p) => p.at), screen());
    if (!to) v = clampView(v, screen());
    else if (cut || still.matches) { v = to; fly = null; }
    else fly = { ...flight(v, to, screen()), t0: performance.now() };
    redraw();
  }
  // The map opens on one caller (the one talking, else the last heard), then flies out to hold them all.
  let shown = '', opened = false;
  $effect(() => {
    const list = pins, key = list.map((p) => p.key).sort().join(' ');
    void top; void favs; void app.pttOn;
    void tick().then(() => {
      measure(); clearDock();
      if (key === shown) { redraw(); return; }
      shown = key;
      if (!opened && list.length) {
        opened = true;
        const first = list.find((p) => p.on.length) ?? list[0];
        v = fitView([first.at], screen()) ?? v;
        redraw();
        if (list.length > 1) setTimeout(() => go(), 1200);
      } else go();
    });
  });
  function clearDock() {
    const n = Math.max(120, H - dock.offsetHeight);
    if (n === V) return;
    v = { ...v, y: v.y + (n - V) / 2 / v.k }; V = n;
    if (shown) go(); else v = clampView(v, screen());
    redraw();
  }
  function resize() {
    W = mapEl.clientWidth || 1; H = mapEl.clientHeight || 1; dpr = Math.min(2, devicePixelRatio || 1);
    cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr);
    V = Math.max(120, H - dock.offsetHeight);
    measure();
    if (opened) go(true); else v = clampView({ x: 0.5, y: 0.38, k: W }, screen());
    rowGo(true);
    redraw();
  }
  function frame(now: number) {
    frameId = 0;
    if (fly) {
      const u = Math.min(1, Math.max(0, now - fly.t0) / fly.ms);
      v = clampView(fly.at(u < 0.5 ? 4 * u ** 3 : 1 - (2 - 2 * u) ** 3 / 2), screen());
      if (u >= 1) fly = null;
      dirty = true;
    }
    if (dirty) { dirty = false; draw(); placePins(); names(); }
    if (fly) frameId ||= requestAnimationFrame(frame);
  }

  // ---- Drawing the map
  type Tile = [number, number, number, number, Path2D];
  type Layer = 'land' | 'lakes' | 'coast' | 'border' | 'state' | 'river';
  type Name = [string, number, number, number];
  let world: { hi: Record<Layer, Tile[]>; lo: Record<Layer, Tile[]>; states: Name[]; cities: Name[] } | null = null;
  let failed = $state(false);
  async function loadWorld() {
    try {
      const r = await fetch(worldUrl);
      if (!r.ok) throw new Error(String(r.status));
      const d = await r.json();
      for (const lev of [d.hi, d.lo]) for (const l of Object.values(lev) as unknown[][][]) for (const t of l) t[4] = new Path2D(t[4] as string);
      world = d; failed = false; redraw();
    } catch { failed = true; }
  }
  // The outlines did not load (the node was restarting): try again when the page is connected again.
  $effect(() => { if (failed && app.conn === 'live') { const t = setTimeout(loadWorld, 3000); return () => clearTimeout(t); } });

  let g: CanvasRenderingContext2D, col: Record<string, string> = {};
  function colours() {
    const s = getComputedStyle(mapEl);
    for (const n of ['sea', 'land', 'coast', 'border', 'state', 'place']) col[n] = s.getPropertyValue(`--${n}`).trim();
    redraw();
  }
  function draw() {
    g.setTransform(dpr, 0, 0, dpr, 0, 0); g.fillStyle = col.sea; g.fillRect(0, 0, W, H);
    if (!world) return;
    const L = v.k < 2600 ? world.lo : world.hi, s = v.k / UNITS, n0 = Math.floor(v.x - W / 2 / v.k) - 1, n1 = Math.floor(v.x + W / 2 / v.k) + 1, [w0, w1] = worldSpan(v, screen());
    g.save(); g.beginPath(); g.rect(w0, 0, w1 - w0, H); g.clip();
    // The part of the map east of the date line is the next copy of the outlines. All the land first, so one copy's land never covers the next one's borders.
    for (const lines of [false, true]) for (let n = n0; n <= n1; n++) {
      const ox = (n - v.x) * v.k + W / 2, oy = -v.y * v.k + V / 2, a = -ox / s, b = (W - ox) / s, c = -oy / s, d = (H - oy) / s;
      g.setTransform(dpr * s, 0, 0, dpr * s, dpr * ox, dpr * oy);
      const each = (l: Layer, f: (p: Path2D) => void) => { for (const t of L[l]) if (t[2] > a && t[0] < b && t[3] > c && t[1] < d && (south || t[1] < (SOUTH - 0.01) * UNITS)) f(t[4]); };
      if (!lines) { g.fillStyle = col.land; each('land', (p) => g.fill(p)); continue; }
      const stroke = (l: Layer, c2: string, w: number) => { g.strokeStyle = c2; g.lineWidth = w / s; each(l, (p) => g.stroke(p)); };
      g.lineJoin = 'round';
      if (v.k > 5000) stroke('river', col.sea, 1.2);
      if (v.k > 1800) stroke('state', col.state, 1.2);
      stroke('border', col.border, 1.3);
      g.fillStyle = col.sea; each('lakes', (p) => g.fill(p));
      stroke('coast', col.coast, 1.1);
    }
    g.restore();
  }

  // Everything with text claims its box, in order: the panels, the bubbles, the pins' labels, then the map's names where there is room.
  type Box = [number, number, number, number];
  let boxes: Box[] = [];
  const hits = (b: Box, pad = 0) => boxes.some((o) => b[0] < o[2] + pad && b[2] > o[0] - pad && b[1] < o[3] + pad && b[3] > o[1] - pad);
  const sx = (x: number) => (mapX(x) - v.x) * v.k + W / 2;
  const sy = (y: number) => (y - v.y) * v.k + V / 2;
  function names() {
    if (!world) return;
    const f = Math.max(12, Math.min(17, Math.min(W, H) / 52));
    g.textBaseline = 'middle'; g.lineJoin = 'round';
    const put = (txt: string, x: number, y: number, font: string, dot: boolean) => {
      if (x < -60 || x > W + 60 || y < 0 || y > H) return;
      g.font = font;
      const w = g.measureText(txt).width, l = dot ? x + 7 : x - w / 2, b: Box = [l - 3, y - f * 0.7, l + w + 3, y + f * 0.7];
      if (b[0] < 2 || b[2] > W - 2 || hits(b, 4)) return;
      boxes.push(b);
      if (dot) { g.beginPath(); g.arc(x, y, 2, 0, 7); g.fillStyle = col.place; g.fill(); }
      g.lineWidth = 3; g.strokeStyle = col.land; g.strokeText(txt, l, y); g.fillStyle = col.place; g.fillText(txt, l, y);
    };
    if (v.k > 5200) for (const [n, x, y, w] of world.states) { const pw = (w / UNITS) * v.k; if (pw > 95 && pw < 1500) put(n, sx(x / UNITS), sy(y / UNITS), `600 ${f * 1.05}px system-ui, sans-serif`, false); }
    if (v.k > 3200) for (const [n, x, y, r] of world.cities) if ((r / UNITS) * v.k > 78) put(n, sx(x / UNITS), sy(y / UNITS), `400 ${f}px system-ui, sans-serif`, true);
  }

  // The pins' elements are Svelte's; their place on the screen is set here, every frame of a flight.
  const els = new Map<string, HTMLElement>();
  const pinEl = (key: string) => (el: HTMLElement) => { els.set(key, el); return () => { if (els.get(key) === el) els.delete(key); }; };
  let sizes = new Map<string, [number, number]>();
  function measure() { sizes = new Map([...els].map(([k, el]) => { const b = el.lastElementChild as HTMLElement; return [k, [b.offsetWidth, b.offsetHeight]]; })); }
  function placePins() {
    boxes = [];
    for (const e of document.querySelectorAll('[data-over-map]')) { const b = e.getBoundingClientRect(); boxes.push([b.left, b.top, b.right, b.bottom]); }
    const list = pins.flatMap((p) => { const el = els.get(p.key), z = sizes.get(p.key); return el && z ? [{ el, on: p.on.length > 0, x: sx(p.at.x), y: sy(p.at.y), w: z[0], h: z[1] }] : []; }).sort((a, b) => +b.on - +a.on);
    for (const p of list) p.el.style.transform = `translate(${p.x}px, ${p.y}px)`;
    for (const p of list) if (p.on) {
      // The bubble stays on the screen: beside the edges it moves over (its arrow stays on the pin, or in the bubble's corner for a pin right at the edge), at the top it goes below the pin.
      const most = Math.max(0, p.w / 2 - 28), dx = Math.min(W - 8 - p.w / 2, Math.max(8 + p.w / 2, p.x)) - p.x, l = p.x + dx - p.w / 2;
      const up: Box = [l, p.y - 26 - p.h, l + p.w, p.y - 24], down: Box = [l, p.y + 24, l + p.w, p.y + 26 + p.h], flip = (up[1] < 4 || hits(up)) && !hits(down);
      p.el.style.setProperty('--dx', `${dx}px`); p.el.style.setProperty('--ax', `${Math.min(most, Math.max(-most, dx))}px`); p.el.classList.toggle('flip', flip); boxes.push(flip ? down : up);
    }
    const R = Math.max(11, Math.min(17, Math.min(W, H) * 0.013)); // the marker's radius, as in the CSS
    for (const p of list) { const r = p.on ? 16 : R + 2; boxes.push([p.x - r, p.y - r, p.x + r, p.y + r]); }
    for (const p of list) if (!p.on) {
      const { x, y, w, h } = p, tag = p.el.lastElementChild as HTMLElement;
      const o = [[R + 6, -h / 2], [-R - 6 - w, -h / 2], [-w / 2, -R - 6 - h], [-w / 2, R + 6]].find(([a, b]) => { const q: Box = [x + a, y + b, x + a + w, y + b + h]; return q[0] > 4 && q[2] < W - 4 && q[3] < V + 4 && !hits(q, 3); });
      tag.style.visibility = o ? 'visible' : 'hidden';
      if (o) { tag.style.left = `${o[0]}px`; tag.style.top = `${o[1]}px`; boxes.push([x + o[0], y + o[1], x + o[0] + w, y + o[1] + h]); }
    }
  }

  // ---- Drag, pinch and wheel. The map goes back to following 20 s after the last touch.
  const ptr = new Map<number, [number, number]>();
  let moved = 0;
  function hold() { held = true; heldAt = Date.now(); fly = null; redraw(); }
  function follow() { held = false; go(); }
  $effect(() => { if (clock.now - heldAt > 20000 && untrack(() => held && !ptr.size)) follow(); });
  function zoom(f: number, x: number, y: number) {
    const b = clampView({ ...v, k: v.k * f }, screen()), d = 1 / v.k - 1 / b.k;
    v = clampView({ x: v.x + (x - W / 2) * d, y: v.y + (y - V / 2) * d, k: b.k }, screen()); hold();
  }
  function down(e: PointerEvent) {
    if (!ptr.size) moved = 0;
    ptr.set(e.pointerId, [e.clientX, e.clientY]);
  }
  function move(e: PointerEvent) {
    const p = ptr.get(e.pointerId);
    if (!p) return;
    const q: [number, number] = [e.clientX, e.clientY];
    moved += Math.hypot(q[0] - p[0], q[1] - p[1]);
    if (ptr.size === 1) { if (moved > 6) { v = clampView({ x: v.x - (q[0] - p[0]) / v.k, y: v.y - (q[1] - p[1]) / v.k, k: v.k }, screen()); hold(); } }
    else if (ptr.size === 2) {
      const o = [...ptr].find(([i]) => i !== e.pointerId)![1];
      zoom(Math.hypot(q[0] - o[0], q[1] - o[1]) / Math.max(10, Math.hypot(p[0] - o[0], p[1] - o[1])), o[0], o[1]);
    }
    ptr.set(e.pointerId, q);
  }
  const up = (e: PointerEvent) => { ptr.delete(e.pointerId); };
  // The end of a drag is not a tap on the caller under it.
  const click = (e: MouseEvent) => { if (moved > 6) { e.preventDefault(); e.stopPropagation(); moved = 0; } };

  // ---- Full screen, and a screen that stays on where the browser allows it (only over https).
  let canFull = $state(!!document.documentElement.requestFullscreen || 'webkitRequestFullscreen' in document.documentElement);
  async function full() {
    const d = document as Document & { webkitFullscreenElement?: Element; webkitExitFullscreen?: () => void }, e = document.documentElement as HTMLElement & { webkitRequestFullscreen?: () => void };
    try {
      if (d.fullscreenElement || d.webkitFullscreenElement) await (d.exitFullscreen ? d.exitFullscreen() : d.webkitExitFullscreen?.());
      else await (e.requestFullscreen ? e.requestFullscreen() : e.webkitRequestFullscreen?.());
    } catch { canFull = false; }
  }

  onMount(() => {
    g = cv.getContext('2d')!;
    colours(); resize(); void loadWorld();
    const ro = new ResizeObserver(resize); ro.observe(mapEl);
    const mo = new MutationObserver(colours); mo.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] });
    const wheel = (e: WheelEvent) => { e.preventDefault(); zoom(Math.exp(-e.deltaY * 0.0016), e.clientX, e.clientY); };
    mapEl.addEventListener('wheel', wheel, { passive: false });
    let lock: WakeLockSentinel | undefined, gone = false;
    const awake = () => { if (!document.hidden) navigator.wakeLock?.request('screen').then((l) => { if (gone) void l.release(); else lock = l; }, () => {}); };
    awake(); document.addEventListener('visibilitychange', awake);
    return () => { gone = true; ro.disconnect(); mo.disconnect(); mapEl?.removeEventListener('wheel', wheel); document.removeEventListener('visibilitychange', awake); void lock?.release(); cancelAnimationFrame(frameId); };
  });

  // The audio panel sets the gain of the timeslot shown, also before Listen is on.
  $effect(() => { mapSlot.slot = slot; return () => { mapSlot.slot = 0; }; });

  // ---- The audio panel, under the header at the left. It closes with its buttons and Esc, not with a press elsewhere: the gain is adjusted while
  // talking with the map's button. Not a <dialog>, which would take Space from push-to-talk.
  let audioOpen = $state(false), headH = $state(76), audioBtn = $state<HTMLButtonElement>();
  function closeAudio() {
    if (document.activeElement?.closest('#map-audio-panel')) audioBtn?.focus({ preventScroll: true }); // keyboard users come back to the button
    audioOpen = false;
  }
  // Esc closes the panel and only that: preventDefault keeps Listen on (ListenKeeper).
  function audioEsc(e: KeyboardEvent) {
    if (!audioOpen || e.key !== 'Escape' || e.defaultPrevented || document.querySelector('dialog[open]')) return;
    e.preventDefault(); e.stopPropagation(); closeAudio();
  }
  // The map's names keep clear of the panel and of the muted warning.
  $effect(() => { void [audioOpen, listen.status, audio.muted, audio.volume]; void tick().then(redraw); });

  const time = $derived(new Date(clock.now).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }));
  const utc = $derived(new Date(clock.now).toISOString().slice(11, 16));
</script>

<svelte:window onkeydown={audioEsc} onpointermove={(e) => { move(e); rowMove(e); }} onpointerup={(e) => { up(e); rowDrag = null; }} onpointercancel={(e) => { up(e); rowDrag = null; }} />

<!-- The whole card opens the details sheet; only its Google Maps link goes elsewhere. -->
{#snippet card(c: NowCall)}
  <button type="button" class="open" aria-label={callerAria(caller(c)())} data-testid="map-card" onclick={() => openCaller(caller(c))}></button>
  <div class="top"><span>{#if c.active}<i></i>Now calling{:else}Last call{/if}</span><div>{sourceLabel(c, slots(c))}</div></div>
  <div class="sign" class:flag={c.cc} style="--n: {who(c).length}"><Flag cc={c.cc} country={c.country} size="var(--s)" /><b>{who(c)}</b></div>
  <div class="time">{c.active ? mmss(durationSec(c, clock.now) ?? 0) : agoShort(sinceSec(c, clock.now))}</div>
  <div class="who">
    {#if firstName(c) && c.kind !== 'allstar'}<b>{firstName(c)}</b>{/if}
    {#if mapsUrl(c)}<div class="pl">{cardPlace(c)}</div><a class="go" href={mapsUrl(c)} target="_blank" rel="noopener" aria-label="Google Maps: {cardPlace(c)}"><span><span class="g">Google&nbsp;</span>Maps</span><ExternalLink size={15} /></a>
    {:else}<div class="pl">{noModeNote(c) || 'Place unknown'}</div>{/if}
  </div>
{/snippet}

<main class="callermap" data-testid="callermap">
  <h1 class="sr-only">Now Calling map</h1>
  <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
  <div class="map" bind:this={mapEl} onpointerdown={down} onclickcapture={click} ondragstart={(e) => e.preventDefault()}>
    <canvas bind:this={cv} aria-hidden="true"></canvas>
    <div class="pins">
      {#each pins as p (p.key)}
        {@const c = p.on[0] ?? p.calls[0]}
        <button type="button" class="pin" class:live={p.on.length > 0} class:last={!!last && p.calls.includes(last)} data-testid="map-pin" aria-label={callerAria(caller(c)())} onclick={() => openCaller(caller(c))} {@attach pinEl(p.key)}>
          <i class="ring"></i><i class="ring"></i><i class="dot"></i><span class="hit"></span>
          {#if p.on.length}<span class="bubble">{#each p.on as o (o.id)}<b>{who(o)}</b>{#if firstName(o)}<span>{firstName(o)}</span>{/if}{#if bubblePlace(o)}<span>{bubblePlace(o)}</span>{/if}{/each}</span>
          {:else}<span class="tag">{who(c)}{#if firstName(c)}<small>{firstName(c)}</small>{/if}</span>{/if}
        </button>
      {/each}
    </div>
  </div>
  <header bind:offsetHeight={headH}>
    <div class="left"><a class="plate logo" href="#/" data-over-map aria-label="nodespot: back to the Dashboard" title="Dashboard"><Logo size={24} /></a>
      <div class="hear" data-over-map><HearButton slot={slot || -1} follow label="Listen" /></div>
      <button type="button" class="levels" bind:this={audioBtn} aria-expanded={audioOpen} aria-controls={audioOpen ? 'map-audio-panel' : undefined} aria-label="Audio levels and devices" title="Audio levels and devices" data-over-map data-testid="map-audio"
        onclick={(e) => { audioOpen = !audioOpen; releaseAfterPointer(e); }}><SlidersHorizontal size={22} aria-hidden="true" /></button>
      {#if two}<div class="slots" role="group" aria-label="Timeslot shown" data-over-map>{#each [1, 2] as s (s)}<button class:busy={busy[s]} aria-pressed={slot === s} aria-label={busy[s] ? `TS${s}, call in progress` : `TS${s}`} onclick={() => pick(s)}><i class={favStatusDot(busy[s], busy[s]).cls}></i>TS{s}</button>{/each}</div>{/if}</div>
    {#if app.conn !== 'live'}<div class="plate conn" role="status" data-over-map>{app.conn === 'offline' ? 'Offline' : 'Reconnecting…'}</div>{/if}
    <div class="plate clock" data-over-map><div>{time} <span>{utc} UTC</span></div>
      <div class="tools"><button onclick={toggleTheme} data-over-map aria-label={themeLabel()} title={themeLabel()}>{#if theme.value === 'dark'}<Moon size={20} />{:else}<Sun size={20} />{/if}</button>
        {#if canFull}<button onclick={full} data-over-map aria-label="Full screen" title="Full screen"><Maximize size={20} /></button>{/if}</div></div>
  </header>
  <!-- Under the header: the muted warning, and below it the audio panel, so neither covers the other or the Listen button. -->
  <div class="under" class:ptt={app.pttOn} style="--top: {headH - 8}px">
    <MutedNotice plate />
    {#if audioOpen}
      <section id="map-audio-panel" class="audio" aria-label="Audio levels and devices" data-over-map data-testid="map-audio-panel">
        <div class="mb-1 flex items-center gap-3"><h2 class="text-base font-semibold">Audio</h2><AudioMeter />
          <button type="button" class="-my-2 -mr-2 grid size-11 shrink-0 place-items-center rounded text-muted hover:text-fg" aria-label="Close the audio panel" title="Close" data-testid="map-audio-close" onclick={closeAudio}><X size={20} aria-hidden="true" /></button></div>
        <AudioPanel idp="map" />
      </section>
    {/if}
  </div>
  {#if held}<button class="follow" onclick={follow} data-over-map>Show all callers</button>{/if}
  <div class="dock" bind:this={dock}>
    <div class="row">
      <section class="band" aria-label="Now calling">
        {#if talking}<div class="call on me" data-over-map data-testid="map-talking">
          <div class="top"><span><i></i>You are talking</span><div>{sourceLabel({ kind: talking.mode, target: talking.cur, slot: talking.slot } as NowCall, !!talking.slot)}</div></div>
          <div class="sign" style="--n: {(app.node?.callsign || 'You').length}"><b>{app.node?.callsign || 'You'}</b></div>
          <div class="time">{mmss(Math.max(0, Math.floor((clock.now - talkFrom) / 1000)))}</div>
          <div class="who"><b>Web</b>{#if ptt.left !== null}<div class="pl">{countdown(ptt.left)} left</div>{/if}</div></div>
        {:else if top}<div class="call {top.active ? 'on' : 'last'}" data-over-map>{@render card(top)}</div>
        {:else}<div class="call" data-over-map><div class="top"><span>Now calling</span></div><div class="sign"><div class="who">Nobody heard yet</div></div><div class="who" aria-hidden="true">&nbsp;</div></div>{/if}
      </section>
      <div class="side">
        {#if app.pttOn}<div class="talkbar"><MapTalk tile={talkTile} /></div>{/if}
        <div class="credit" data-over-map>{failed ? 'The map did not load' : 'Natural Earth, GeoNames'}</div>
        {#if favs.length}<div class="favs" class:l={more.l} class:r={more.r} bind:this={rowEl} onscroll={rowEnds} ontouchmove={rowHold} onwheel={rowWheel} onpointerdown={rowDown} onclickcapture={rowClick} role="group" aria-label="Pinned favorites" data-testid="map-pinned" data-over-map>
          {#each favs as f (f.id)}
            {@const on = pinOn(f, sources)}
            {@const lk = pinDotLinked(f, pinRow.sources)}
            {@const tx = lk && pinDotTx(f, pinRow.sources)}
            {@const dot = favStatusDot(lk, tx)}
            <button type="button" class:on class:tx={pinOnTx(f, sources)} aria-pressed={on} disabled={!!slotUi.busy} title={pinTitle(f)} aria-label="{pinTitle(f)}. {dot.label}" onclick={() => show(tap(f))}>
              <b>{f.label || f.target}</b><span><i class={dot.cls}></i><em>{modeTitle(f.mode, app.modes)}</em></span>
            </button>
          {/each}
        </div>{/if}
      </div>
    </div>
  </div>
</main>
<NowCallingSheet />
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? slotUi.pickMode} options={slotUi.pickOptions} onpick={(n) => { if (slotUi.pickFav) void show(doTap(slotUi.pickFav, n)); }} />

<style>
  /* The colours are the app's (app.css); the map adds sea, land and line shades. */
  .callermap { --sea: #cfdde9; --land: #f8f9fb; --coast: #a3b5c6; --border: #a9b4c1; --state: #d3dae2; --place: #66738a; --sub: #475264; --live: #b91c1c; --ring: #dc2626; --pin: #0369a1;
    position: fixed; inset: 0; z-index: 20; overflow: hidden; background: var(--sea); font-size: 16px; line-height: 1.4; user-select: none; -webkit-user-select: none; }
  :global(html.dark) .callermap { --sea: #0a0e14; --land: #1a2430; --coast: #3a4d64; --border: #41546c; --state: #2a384a; --place: #8192a8; --sub: #a9b6c8; --live: #a11d24; --ring: #f8545c; --pin: #22b8ff; }
  .callermap :global(*) { min-width: 0; }
  .map { position: absolute; inset: 0; overflow: hidden; touch-action: none; cursor: grab; }
  .map:active { cursor: grabbing; }
  canvas { position: absolute; inset: 0; width: 100%; height: 100%; display: block; }
  .pins { position: absolute; inset: 0; }

  .pin { position: absolute; left: 0; top: 0; width: 0; height: 0; }
  .pin i { position: absolute; border-radius: 50%; }
  .hit { position: absolute; left: -22px; top: -22px; width: 44px; height: 44px; border-radius: 50%; }
  .dot { --r: clamp(11px, 1.3vmin, 17px); --c: color-mix(in srgb, var(--pin) 88%, var(--place)); --rim: color-mix(in srgb, var(--pin) 40%, var(--land)); width: calc(var(--r) * 2); height: calc(var(--r) * 2); left: calc(var(--r) * -1); top: calc(var(--r) * -1);
    background: var(--c); border: 3px solid var(--rim); box-shadow: 0 0 0 1px rgb(0 0 0 / 0.35); }
  .last .dot, .live .dot { --rim: #fff; box-shadow: 0 0 0 1px rgb(0 0 0 / 0.35), 0 0 calc(var(--r) * 1.2) calc(var(--r) * 0.3) color-mix(in srgb, var(--c) 55%, transparent); }
  .tag { position: absolute; white-space: nowrap; font: 700 clamp(15px, 2vmin, 26px)/1 var(--font-mono); padding: 7px 10px; border-radius: 6px; background: var(--surface); color: var(--fg); border: 1px solid var(--line); }
  .tag small { font: 500 0.86em/1 var(--font-sans); color: var(--muted); margin-left: 6px; }
  .pin.live { z-index: 5; }
  .live .dot { --r: clamp(12px, 1.4vmin, 18px); --c: var(--ring); }
  .ring { display: none; }
  .live .ring { --r: clamp(75px, 11vmin, 130px); display: block; width: calc(var(--r) * 2); height: calc(var(--r) * 2); left: calc(var(--r) * -1); top: calc(var(--r) * -1); pointer-events: none;
    border: 4px solid var(--ring); background: color-mix(in srgb, var(--ring) 32%, transparent); animation: ring 2.1s cubic-bezier(0.2, 0.6, 0.35, 1) infinite; }
  .live .ring + .ring { animation-delay: -1.05s; }
  @keyframes ring { from { transform: scale(0.12); opacity: 1; } 55% { opacity: 0.6; } to { transform: scale(1); opacity: 0; } }
  .bubble { position: absolute; left: 0; bottom: 26px; transform: translateX(calc(-50% + var(--dx, 0px))); background: var(--live); color: #fff; border-radius: 14px; padding: clamp(10px, 1.4vmin, 18px) clamp(14px, 2vmin, 26px); white-space: nowrap; text-align: center; box-shadow: 0 6px 22px rgb(0 0 0 / 0.35); }
  .bubble::after { content: ''; position: absolute; left: 50%; bottom: -11px; margin-left: calc(-12px - var(--ax, 0px)); border: 12px solid transparent; border-bottom: 0; border-top-color: var(--live); }
  .pin:global(.flip) .bubble { bottom: auto; top: 26px; }
  .pin:global(.flip) .bubble::after { bottom: auto; top: -11px; border: 12px solid transparent; border-top: 0; border-bottom-color: var(--live); }
  .bubble b { display: block; font: 700 clamp(22px, 3.4vmin, 44px)/1.05 var(--font-mono); }
  .bubble span { display: block; max-width: min(22em, 76vw); overflow: hidden; text-overflow: ellipsis; font-size: clamp(15px, 1.9vmin, 24px); margin-top: 3px; }
  .bubble span + b { margin-top: 10px; }

  header { position: absolute; inset: 0 0 auto; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 16px clamp(16px, 2vw, 32px); pointer-events: none; }
  header > * { pointer-events: auto; }
  .left { display: flex; gap: 8px; }
  .plate { background: color-mix(in srgb, var(--surface) 90%, transparent); border-radius: 10px; padding: 8px 14px; display: flex; align-items: center; gap: 10px; min-height: 44px; }
  .clock span { color: var(--muted); font-weight: 500; }
  .clock { font-variant-numeric: tabular-nums; font-size: 18px; font-weight: 600; white-space: nowrap; }
  /* Listen and the timeslots look like buttons: an edge and a lighter fill than the map. The timeslot shown has the blue outline, one with a call turns red. */
  .hear, .slots button, .levels { --edge: color-mix(in srgb, var(--fg) 34%, transparent); border-radius: 10px; background: color-mix(in srgb, var(--fg) 13%, var(--surface)); box-shadow: inset 0 0 0 1px var(--edge), 0 1px 4px rgb(0 0 0 / 0.35); }
  .levels { width: 44px; height: 44px; display: grid; place-items: center; }
  .levels:hover { background: color-mix(in srgb, var(--fg) 21%, var(--surface)); }
  .levels[aria-expanded='true'] { --edge: var(--accent); color: var(--accent); }
  .under { position: absolute; z-index: 10; top: var(--top); left: clamp(16px, 2vw, 32px); width: min(360px, 100vw - 32px); max-height: calc(100% - var(--top) - var(--foot, 12px)); display: flex; flex-direction: column; align-items: flex-start; gap: 8px; pointer-events: none; }
  .under > :global(*) { flex: none; max-width: 100%; pointer-events: auto; }
  .under > .audio { flex: 0 1 auto; min-height: 0; width: 100%; overflow-y: auto; overscroll-behavior: contain; padding: 12px; border-radius: 10px; border: 1px solid var(--line); background: var(--surface); box-shadow: 0 6px 22px rgb(0 0 0 / 0.35); }
  .slots { display: flex; gap: 8px; }
  .slots button { height: 44px; padding: 0 13px; display: flex; align-items: center; gap: 7px; font-weight: 600; }
  .slots button:hover { background: color-mix(in srgb, var(--fg) 21%, var(--surface)); }
  .slots button.busy { --edge: var(--ring); background: color-mix(in srgb, var(--ring) 26%, var(--surface)); }
  .slots button.busy:hover { background: color-mix(in srgb, var(--ring) 36%, var(--surface)); }
  .slots button[aria-pressed='true'] { --edge: var(--accent); }
  .slots i { flex: none; width: 10px; height: 10px; border-radius: 50%; }
  .tools { display: flex; margin: -8px -14px -8px 0; }
  .tools button { width: 44px; height: 44px; display: grid; place-items: center; }
  .follow { position: absolute; right: clamp(16px, 2vw, 32px); top: 72px; min-height: 44px; padding: 0 18px; border-radius: 10px; background: var(--accent); color: var(--accent-fg); font-weight: 600; }

  /* The card is see-through, over the map; the map's names keep clear of it, so only outlines show behind the text. */
  .dock { position: absolute; inset: auto 0 0; pointer-events: none; }
  .row { display: flex; align-items: flex-end; gap: 12px; padding: 0 clamp(16px, 2vw, 32px) max(16px, env(safe-area-inset-bottom)); }
  .band { pointer-events: auto; }
  .side { flex: 1; display: flex; flex-direction: column; align-items: flex-end; gap: 8px; }
  /* Push-to-talk: above the favorites, or below them across the screen where they are stacked. */
  .talkbar { width: min(340px, 100%); }
  /* See-through like the card, in one row that scrolls sideways and fades out at an end with more. */
  .favs { --l: 0px; --r: 0px; display: flex; gap: 8px; max-width: 100%; overflow-x: auto; scrollbar-width: none; pointer-events: auto; }
  .favs.l { --l: 28px; } .favs.r { --r: 28px; }
  .favs.l, .favs.r { mask-image: linear-gradient(90deg, transparent, #000 var(--l), #000 calc(100% - var(--r)), transparent); }
  .favs button { flex: none; min-height: 52px; max-width: 13rem; padding: 7px 17px; border-radius: 10px; text-align: left; line-height: 1.25; border: 1px solid color-mix(in srgb, var(--fg) 16%, transparent); background: color-mix(in srgb, var(--surface) 62%, transparent); }
  .favs button:hover { background: color-mix(in srgb, var(--surface) 80%, transparent); }
  .favs button.on { border-color: var(--accent); }
  .favs button.tx { border-color: color-mix(in srgb, var(--ring) 50%, transparent); } /* as the card (.call.on) */
  .favs button:disabled { opacity: 0.6; }
  .favs b, .favs em { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .favs b { font-size: 16px; font-weight: 600; }
  .favs span { display: flex; align-items: center; gap: 7px; font-size: 13px; color: var(--sub); }
  .favs em { font-style: normal; }
  .favs i { flex: none; width: 10px; height: 10px; border-radius: 50%; }
  .credit { font-size: 11px; line-height: 1; color: var(--place); white-space: nowrap; }
  .call { position: relative; container-type: inline-size; width: clamp(340px, 37vw, 660px); display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; column-gap: 16px; padding: clamp(12px, 1.7vh, 20px) clamp(16px, 1.6vw, 28px); border-radius: 14px;
    border: 1px solid color-mix(in srgb, var(--fg) 16%, transparent); background: color-mix(in srgb, var(--surface) 62%, transparent); }
  /* The card's button lies under its text, which lets every press through; the Google Maps link takes its own. */
  .open { position: absolute; inset: 0; border-radius: 13px; }
  .open:hover { background: color-mix(in srgb, var(--surface) 45%, transparent); }
  .call > :not(.open) { position: relative; pointer-events: none; }
  .top { grid-column: 1/-1; display: flex; justify-content: space-between; gap: 16px; font-size: clamp(14px, min(1.8vh, 3.8cqw), 20px); font-weight: 500; color: var(--sub); white-space: nowrap; }
  .top > * { overflow: hidden; text-overflow: ellipsis; }
  .top span { display: flex; align-items: center; gap: 9px; flex: none; }
  .call.on { border-color: color-mix(in srgb, var(--ring) 50%, transparent); }
  /* Your own transmission from the browser: blue, as the Dashboard's tile. */
  .call.me { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 34%, var(--surface)); }
  .call.me .top i { background: var(--accent); }
  /* Last call: everything on the card is dimmed the same; the small text starts from the full color, so it stays readable. */
  .call.last > :not(.open) { opacity: 0.6; }
  .last .top, .last .time, .last .go { color: var(--fg); }
  .call.on .top span { color: var(--fg); font-weight: 600; }
  .top i { width: 0.65em; height: 0.65em; border-radius: 50%; background: var(--ring); }
  /* --s: the height of the flag and the largest callsign; a long callsign (--n characters) gets smaller, to fit between the flag and the time. */
  .sign { --s: min(6.8vh, 14cqw, 88px); --room: 70cqw; display: flex; align-items: center; gap: 14px; height: calc(var(--s) * 1.2); }
  .sign.flag { --room: 50cqw; }
  .sign b { font: 700 min(var(--s), calc(var(--room) / 0.58 / var(--n)))/1.2 var(--font-mono); letter-spacing: -0.03em; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .time { font: 500 clamp(15px, 2vh, 22px)/1 var(--font-sans); text-align: right; color: var(--sub); }
  .on .time { font: 500 min(3.7vh, 7.6cqw, 46px)/1 var(--font-mono); letter-spacing: -0.03em; }
  .who { grid-column: 1/-1; display: flex; align-items: center; gap: 0.55em; font-size: clamp(15px, min(2.15vh, 4.4cqw), 25px); line-height: 1.35; white-space: nowrap; }
  .who b { font-weight: 600; flex: none; }
  .pl { overflow: hidden; text-overflow: ellipsis; }
  .go { margin-left: auto; flex: none; display: inline-flex; align-items: center; gap: 5px; font-size: max(14px, 0.8em); color: var(--sub); text-decoration: underline; text-underline-offset: 3px; white-space: pre; position: relative; pointer-events: auto; }
  .go::after { content: ''; position: absolute; inset: -14px -16px -14px -10px; }
  .go:hover { color: var(--fg); }

  @container (max-width: 380px) { .go .g { display: none; } }
  @media (max-width: 780px) {
    .clock span { display: none; }
    .row { flex-direction: column; align-items: stretch; gap: 6px; }
    .side { display: contents; } .credit { align-self: flex-end; } .band { order: 1; }
    .favs { order: 2; } .talkbar { order: 3; width: auto; }
    .left { display: contents; } .clock { margin-left: auto; } header { justify-content: flex-start; gap: 8px; }
    .call { width: min(100%, 460px); }
    .under.ptt { --foot: calc(max(16px, env(safe-area-inset-bottom)) + 64px); } /* the talk button stays in reach: the gain is set while talking */
  }
  /* A phone held upright: the time stays in the top row, the theme and full screen buttons are plates of their own under it, then "Show all callers"; the connection's state goes to the second row. */
  @media (max-width: 600px) {
    .conn { order: 1; }
    .clock { position: relative; font-size: 16px; padding: 8px 10px; }
    .tools { position: absolute; right: 0; top: calc(100% + 8px); margin: 0; gap: 8px; }
    .tools button { border-radius: 10px; background: color-mix(in srgb, var(--surface) 90%, transparent); }
    .follow { top: 120px; }
    /* The muted warning keeps clear of the theme and full screen buttons at the right. */
    .under > :global(.muted-plate) { max-width: calc(100% - 100px); }
  }
  /* On its side the pinned favorites are one row beside the card, that scrolls sideways; upright they are one below it. */
  @media (max-height: 500px) and (min-width: 601px) {
    .row { flex-direction: row; align-items: flex-end; gap: 12px; }
    .band { order: 0; }
    .under.ptt { --foot: 12px; }
    .side { display: flex; } .talkbar { order: 0; width: min(340px, 100%); }
    .call { width: clamp(300px, 37vw, 660px); }
  }
  /* A phone: Listen, the audio button, two timeslots and the time stay in one row down to 360px. */
  @media (max-width: 430px) { header { padding-left: 10px; padding-right: 10px; gap: 6px; } .plate.logo { padding: 0 8px; } .clock { font-size: 15px; padding: 8px 6px; } .under { left: 10px; width: min(360px, 100% - 20px); } }
  @media (max-width: 400px) { .slots { gap: 4px; } .slots button { padding: 0 9px; gap: 5px; } }
  @media (max-width: 379px) { .slots { gap: 4px; } .slots button { padding: 0 6px; gap: 4px; } .slots i { width: 8px; height: 8px; } }
  @media (prefers-reduced-motion: reduce) { .live .ring { animation: none; transform: scale(0.55); opacity: 0.55; } .live .ring + .ring { transform: scale(0.9); opacity: 0.35; } }
</style>
