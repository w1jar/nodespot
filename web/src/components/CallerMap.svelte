<script lang="ts">
  // The Now Calling map (#/map): a full-screen display for a tablet or a monitor. The map starts at the caller talking now, zooms out to hold everyone
  // heard, and follows new callers; a tap on a caller opens Google Maps. The outlines and the city list come from the node itself (src/map, made by
  // scripts/map/build.mjs), so nothing is fetched from the internet. The places and the camera are worked out in lib/callermap.ts.
  import { onMount, tick, untrack } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import { app, clock } from '../lib/store.svelte';
  import { agoShort, durationSec, firstName, forModes, mmss, noModeNote, placeText, sinceSec, sourceLabel, stateName, who } from '../lib/nowcalling';
  import { SOUTH, UNITS, callerKey, clampView, fitView, flight, liveCalls, locate, mapX, mapsUrl, mergeCallers, parsePlaces, spotOf } from '../lib/callermap';
  import type { Places, Point, Spot, View } from '../lib/callermap';
  import { hasSlots } from '../lib/modes';
  import { isSplit, modeOnSlot } from '../lib/hatsplit';
  import type { NowCall } from '../lib/types';
  import worldUrl from '../map/world.json?url';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import Maximize from '@lucide/svelte/icons/maximize';
  import Flag from './Flag.svelte';
  import Logo from './Logo.svelte';

  // ---- The callers: the active mode's only, as in the header's Now Calling strip.
  const split = $derived(isSplit(app.node));
  const active = $derived((split ? [modeOnSlot(app.node, 1), modeOnSlot(app.node, 2)] : [app.node?.active ?? '']).filter(Boolean));
  const nc = $derived(forModes(app.nowcalling, active));
  const slots = (c: NowCall) => split || hasSlots(app.modes.find((m) => m.name === c.kind));
  let callers = $state.raw<NowCall[]>([]);
  $effect(() => {
    const n = nc, on = active;
    untrack(() => { callers = mergeCallers(callers.filter((c) => (on.length ? on.includes(c.kind) : c.kind === 'rf')), n); });
  });
  const live = $derived(callers.filter((c) => c.active));
  // Two calls of one station at once (both slots) are still two cards.
  const cards = $derived(live.length ? (liveCalls(nc).length > live.length ? liveCalls(nc) : live.slice().sort((a, b) => (a.slot ?? 0) - (b.slot ?? 0))) : callers.slice(0, 1));
  const before = $derived(callers.filter((c) => !cards.some((x) => callerKey(x) === callerKey(c))));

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
  /** The town of a caller, else the state or country: what fits in a bubble. */
  const town = (c: NowCall) => (c.city ?? '').trim() || (c.location ?? '').split(',')[0].trim() || stateName(c.state) || (c.country ?? '').trim();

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
    void cards; void before;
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
  let world: { hi: Record<Layer, Tile[]>; lo: Record<Layer, Tile[]>; countries: Name[]; states: Name[]; cities: Name[] } | null = null;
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
    const L = v.k < 2600 ? world.lo : world.hi, s = v.k / UNITS, n0 = Math.floor(v.x - W / 2 / v.k) - 1, n1 = Math.floor(v.x + W / 2 / v.k) + 1;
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
    g.setTransform(dpr, 0, 0, dpr, 0, 0);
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
    const area = (list: Name[], min: number, max: number) => { for (const [n, x, y, w] of list) { const pw = (w / UNITS) * v.k; if (pw > min && pw < max) put(n, sx(x / UNITS), sy(y / UNITS), `600 ${f * 1.05}px system-ui, sans-serif`, false); } };
    if (v.k > 5200) area(world.states, 95, 1500); else area(world.countries, 80, 1300);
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
      const up: Box = [p.x - p.w / 2, p.y - 26 - p.h, p.x + p.w / 2, p.y - 24], down: Box = [up[0], p.y + 24, up[2], p.y + 26 + p.h], flip = hits(up) && !hits(down);
      p.el.classList.toggle('flip', flip); boxes.push(flip ? down : up);
    }
    for (const p of list) { const r = p.on ? 13 : 9; boxes.push([p.x - r, p.y - r, p.x + r, p.y + r]); }
    for (const p of list) if (!p.on) {
      const { x, y, w, h } = p, tag = p.el.lastElementChild as HTMLElement;
      const o = [[14, -h / 2], [-14 - w, -h / 2], [-w / 2, -14 - h], [-w / 2, 14]].find(([a, b]) => { const q: Box = [x + a, y + b, x + a + w, y + b + h]; return q[0] > 4 && q[2] < W - 4 && q[3] < V + 4 && !hits(q, 3); });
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
    if ((e.target as HTMLElement).closest('header, button')) return;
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
  const click = (e: MouseEvent) => { if (moved > 6) { e.preventDefault(); moved = 0; } };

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

  const time = $derived(new Date(clock.now).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }));
  const utc = $derived(new Date(clock.now).toISOString().slice(11, 16));
</script>

<svelte:window onpointermove={move} onpointerup={up} onpointercancel={up} />

<!-- A caller that has a place is a link to it, any other plain text. -->
{#snippet spot(c: NowCall, cls: string, body: import('svelte').Snippet<[NowCall]>, over: boolean)}
  {@const href = mapsUrl(c)}
  <svelte:element this={href ? 'a' : 'div'} class={cls} href={href || undefined} target={href ? '_blank' : undefined} rel={href ? 'noopener' : undefined} data-over-map={over || undefined}>{@render body(c)}</svelte:element>
{/snippet}

{#snippet card(c: NowCall)}
  <div class="top"><span>{#if c.active}<i></i>Now calling{:else}Last call{/if}</span><div>{sourceLabel(c, slots(c))}</div></div>
  <div class="sign" class:long={who(c).length > 8}>{who(c)}</div>
  <div class="time">{c.active ? mmss(durationSec(c, clock.now) ?? 0) : agoShort(sinceSec(c, clock.now))}</div>
  <div class="who">
    {#if firstName(c) && c.kind !== 'allstar'}<b>{firstName(c)}</b>{/if}
    {#if mapsUrl(c)}<div class="pl">{placeText(c)}<Flag cc={c.cc} country={c.country} /></div><div class="go"><span>Google Maps</span><ExternalLink size={15} /></div>
    {:else}<div class="pl">{noModeNote(c) || 'Place unknown'}</div>{/if}
  </div>
{/snippet}

{#snippet earlier(c: NowCall)}
  <div><b>{who(c)}</b><time>{agoShort(sinceSec(c, clock.now))}</time></div>
  <span>{[c.kind === 'allstar' ? '' : firstName(c), [town(c), stateName(c.state)].filter((x, i, a) => x && a.indexOf(x) === i).join(', ') || 'Place unknown'].filter(Boolean).join(' · ')}</span>
{/snippet}

<main class="callermap" data-testid="callermap">
  <h1 class="sr-only">Now Calling map</h1>
  <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
  <div class="map" bind:this={mapEl} onpointerdown={down} onclickcapture={click} ondragstart={(e) => e.preventDefault()}>
    <canvas bind:this={cv} aria-hidden="true"></canvas>
    <div class="pins">
      {#each pins as p (p.key)}
        {@const c = p.calls[0]}
        <a class="pin" class:live={p.on.length > 0} href={mapsUrl(c)} target="_blank" rel="noopener" draggable="false" data-testid="map-pin" aria-label="{[who(c), firstName(c)].filter(Boolean).join(' ')}, {placeText(c)}. Open in Google Maps" {@attach pinEl(p.key)}>
          <i class="ring"></i><i class="ring"></i><i class="dot"></i><span class="hit"></span>
          {#if p.on.length}<div class="bubble">{#each p.on as o (o.id)}<b>{who(o)}</b><span>{[firstName(o), town(o)].filter(Boolean).join(', ')}</span>{/each}</div>
          {:else}<span class="tag">{who(c)}{#if firstName(c)}<small>{firstName(c)}</small>{/if}</span>{/if}
        </a>
      {/each}
    </div>
  </div>
  <header>
    <a class="plate brand" href="#/" data-over-map aria-label="nodespot: back to the Dashboard"><Logo size={24} /><strong>nodespot</strong><span>{callers.length} {callers.length === 1 ? 'caller' : 'callers'} heard</span></a>
    {#if app.conn !== 'live'}<div class="plate" role="status" data-over-map>{app.conn === 'offline' ? 'Offline' : 'Reconnecting…'}</div>{/if}
    <div class="plate clock" data-over-map><div>{time} <span>{utc} UTC</span></div>
      {#if canFull}<button onclick={full} aria-label="Full screen" title="Full screen"><Maximize size={20} /></button>{/if}</div>
  </header>
  {#if held}<button class="follow" onclick={follow} data-over-map>Show all callers</button>{/if}
  <div class="dock" bind:this={dock}>
    <div class="row">
      <section class="band" class:two={cards.length > 1} aria-label="Now calling">
        {#each cards as c (c.id)}{@render spot(c, `call${c.active ? ' on' : ''}`, card, true)}
        {:else}<div class="call" data-over-map><div class="top"><span>Now calling</span></div><div class="who">Nobody heard yet</div></div>{/each}
      </section>
      <div class="credit" data-over-map>{failed ? 'The map did not load' : 'Natural Earth, GeoNames'}</div>
    </div>
    <nav class="before" aria-label="Heard before" data-over-map>
      {#each before as c (callerKey(c))}{@render spot(c, 'cell', earlier, false)}{:else}<p>Earlier callers line up here.</p>{/each}
    </nav>
  </div>
</main>

<style>
  /* The colours are the app's (app.css); the map adds sea, land and line shades. */
  .callermap { --sea: #cfdde9; --land: #f8f9fb; --coast: #a3b5c6; --border: #a9b4c1; --state: #d3dae2; --place: #66738a; --sub: #475264; --live: #b91c1c; --ring: #dc2626;
    position: fixed; inset: 0; z-index: 20; overflow: hidden; background: var(--sea); font-size: 16px; line-height: 1.4; user-select: none; -webkit-user-select: none; }
  :global(html.dark) .callermap { --sea: #0a0e14; --land: #1a2430; --coast: #3a4d64; --border: #41546c; --state: #2a384a; --place: #8192a8; --sub: #a9b6c8; --live: #a11d24; --ring: #f8545c; }
  .callermap :global(*) { min-width: 0; }
  .map { position: absolute; inset: 0; overflow: hidden; touch-action: none; cursor: grab; }
  .map:active { cursor: grabbing; }
  canvas { position: absolute; inset: 0; width: 100%; height: 100%; display: block; }
  .pins { position: absolute; inset: 0; }

  .pin { position: absolute; left: 0; top: 0; width: 0; height: 0; }
  .pin i { position: absolute; border-radius: 50%; }
  .hit { position: absolute; left: -22px; top: -22px; width: 44px; height: 44px; border-radius: 50%; }
  .dot { width: 14px; height: 14px; left: -7px; top: -7px; background: var(--accent); border: 2.5px solid var(--surface); }
  .tag { position: absolute; white-space: nowrap; font: 600 clamp(14px, 1.5vmin, 20px)/1 var(--font-mono); padding: 6px 8px; border-radius: 6px; background: var(--surface); color: var(--fg); border: 1px solid var(--line); }
  .tag small { font: 500 0.86em/1 var(--font-sans); color: var(--muted); margin-left: 6px; }
  .pin.live { z-index: 5; }
  .live .dot { width: 20px; height: 20px; left: -10px; top: -10px; background: var(--ring); border: 3px solid #fff; }
  .ring { display: none; }
  .live .ring { --r: clamp(75px, 11vmin, 130px); display: block; width: calc(var(--r) * 2); height: calc(var(--r) * 2); left: calc(var(--r) * -1); top: calc(var(--r) * -1); pointer-events: none;
    border: 4px solid var(--ring); background: color-mix(in srgb, var(--ring) 32%, transparent); animation: ring 2.1s cubic-bezier(0.2, 0.6, 0.35, 1) infinite; }
  .live .ring + .ring { animation-delay: -1.05s; }
  @keyframes ring { from { transform: scale(0.12); opacity: 1; } 55% { opacity: 0.6; } to { transform: scale(1); opacity: 0; } }
  .bubble { position: absolute; left: 0; bottom: 26px; transform: translateX(-50%); background: var(--live); color: #fff; border-radius: 14px; padding: clamp(10px, 1.4vmin, 18px) clamp(14px, 2vmin, 26px); white-space: nowrap; text-align: center; box-shadow: 0 6px 22px rgb(0 0 0 / 0.35); }
  .bubble::after { content: ''; position: absolute; left: 50%; bottom: -11px; margin-left: -12px; border: 12px solid transparent; border-bottom: 0; border-top-color: var(--live); }
  .pin:global(.flip) .bubble { bottom: auto; top: 26px; }
  .pin:global(.flip) .bubble::after { bottom: auto; top: -11px; border: 12px solid transparent; border-top: 0; border-bottom-color: var(--live); }
  .bubble b { display: block; font: 700 clamp(22px, 3.4vmin, 44px)/1.05 var(--font-mono); }
  .bubble span { display: block; font-size: clamp(15px, 1.9vmin, 24px); margin-top: 3px; }
  .bubble span + b { margin-top: 10px; }

  header { position: absolute; inset: 0 0 auto; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 16px clamp(16px, 2vw, 32px); pointer-events: none; }
  header > * { pointer-events: auto; }
  .plate { background: color-mix(in srgb, var(--surface) 90%, transparent); border-radius: 10px; padding: 8px 14px; display: flex; align-items: center; gap: 10px; min-height: 44px; }
  .brand strong { font-size: 18px; font-weight: 700; }
  .brand span, .clock span { color: var(--muted); font-weight: 500; }
  .clock { font-variant-numeric: tabular-nums; font-size: 18px; font-weight: 600; white-space: nowrap; }
  .plate button { width: 44px; height: 44px; margin: -8px -14px -8px 0; display: grid; place-items: center; }
  .follow { position: absolute; right: clamp(16px, 2vw, 32px); top: 72px; min-height: 44px; padding: 0 18px; border-radius: 10px; background: var(--accent); color: var(--accent-fg); font-weight: 600; }

  /* The card is see-through, over the map; the map's names keep clear of it, so only outlines show behind the text. */
  .dock { position: absolute; inset: auto 0 0; pointer-events: none; }
  .row { display: flex; align-items: flex-end; gap: 12px; padding: 0 clamp(16px, 2vw, 32px) 12px; }
  .band { display: flex; gap: 12px; pointer-events: auto; }
  .credit { margin-left: auto; font-size: 11px; line-height: 1; color: var(--place); white-space: nowrap; }
  .call { container-type: inline-size; width: clamp(340px, 37vw, 660px); display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; column-gap: 16px; padding: clamp(12px, 1.7vh, 20px) clamp(16px, 1.6vw, 28px); border-radius: 14px;
    border: 1px solid color-mix(in srgb, var(--fg) 16%, transparent); background: color-mix(in srgb, var(--surface) 62%, transparent); }
  .top { grid-column: 1/-1; display: flex; justify-content: space-between; gap: 16px; font-size: clamp(14px, min(1.8vh, 3.8cqw), 20px); font-weight: 500; color: var(--sub); white-space: nowrap; }
  .top > * { overflow: hidden; text-overflow: ellipsis; }
  .top span { display: flex; align-items: center; gap: 9px; flex: none; }
  .call.on .top span { color: var(--fg); font-weight: 600; }
  .top i { width: 0.65em; height: 0.65em; border-radius: 50%; background: var(--ring); }
  .sign { font: 700 min(6.8vh, 14cqw, 88px)/1.2 var(--font-mono); letter-spacing: -0.03em; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sign.long { font-size: min(5vh, 11cqw, 64px); line-height: 1.6; }
  .time { font: 500 clamp(15px, 2vh, 22px)/1 var(--font-sans); text-align: right; color: var(--sub); }
  .on .time { font: 500 min(3.7vh, 7.6cqw, 46px)/1 var(--font-mono); letter-spacing: -0.03em; }
  .who { grid-column: 1/-1; display: flex; align-items: center; gap: 0.55em; font-size: clamp(15px, min(2.15vh, 4.4cqw), 25px); line-height: 1.35; white-space: nowrap; }
  .who b { font-weight: 600; flex: none; }
  .pl { overflow: hidden; text-overflow: ellipsis; }
  .go { margin-left: auto; flex: none; display: inline-flex; align-items: center; gap: 5px; font-size: max(14px, 0.8em); color: var(--sub); }

  .before { display: flex; overflow-x: auto; height: 68px; padding: 0 clamp(4px, 1.2vw, 28px); background: color-mix(in srgb, var(--bg) 72%, transparent); border-top: 1px solid color-mix(in srgb, var(--fg) 14%, transparent); scrollbar-width: none; pointer-events: auto; }
  .before > :global(*) { flex: none; display: grid; align-content: center; padding: 10px clamp(12px, 1.4vw, 24px); font-size: 15px; line-height: 1.3; }
  .before > :global(* + *) { border-left: 1px solid color-mix(in srgb, var(--fg) 14%, transparent); }
  .before b { font: 700 19px/1.2 var(--font-mono); }
  .before time { color: var(--sub); margin-left: 10px; font-size: 14px; }
  .before span, .before p { color: var(--sub); white-space: nowrap; }

  @container (max-width: 440px) { .go span { display: none; } }
  @media (max-width: 780px) {
    .brand span, .clock span { display: none; }
    .row { flex-direction: column-reverse; align-items: stretch; gap: 6px; }
    .band { flex-direction: column; gap: 8px; }
    .call { width: min(100%, 460px); }
    .two .call { padding-block: 8px; } .two .top { display: none; } .two .sign { font-size: 30px; } .two .time { font-size: 20px; }
  }
  @media (prefers-reduced-motion: reduce) { .live .ring { animation: none; transform: scale(0.55); opacity: 0.55; } .live .ring + .ring { transform: scale(0.9); opacity: 0.35; } }
</style>
