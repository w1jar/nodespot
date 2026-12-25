# nodespot web UI

Svelte 5 (runes) + Vite + TypeScript + Tailwind CSS v4 single-page app. Talks to the Go server through the HTTP/SSE API in `../docs/API.md`.

## Develop

```sh
npm ci
npm run dev        # Vite on :5173, proxies /api to http://localhost:8080 (the Go server; override with NODESPOT_BACKEND)
npm run dev:mock   # no backend needed: in-memory API + simulated keying (mock/plugin.ts)
npm run check      # svelte-check / TypeScript
```

Mock login: `admin`, password `pass` (nodespot's own account). `MOCK_LINUX=1` signs in with a Linux user instead: `nodespot`, password `raspberry1`. `MOCK_SETUP=1` is a node nobody has signed in to yet (Linux user), and `MOCK_STATION_SETUP=1` one with no callsign. `MOCK_32BIT=1` pretends to be a 32-bit board, so the radio picker shows the 32-bit note. `npm run dev:mock:map` plays made-up callers at real places, for the Now Calling map (`#/map`).

## Build and embed

```sh
npm run build      # outputs web/dist
```

The repository Makefile copies `web/dist` into `internal/webui/dist`, which the Go binary embeds with `go:embed` and serves at `/` (unknown non-`/api` paths fall back to `index.html`). Routing is hash-based (`#/`, `#/settings/<group>` and `#/settings/<group>/<tab>`), so the server needs no route knowledge.

## Layout

- `src/lib/` API client (`api.ts`), SSE + state stores (`store.svelte.ts`), actions, theme, router, toasts.
- `src/components/` pages and widgets (Dashboard, ConnectBar, LinksTable, Favorites, Lookup, ...).
- `src/components/settings/` the Settings area: the shell (a sidebar with the groups and their pages, the current values and the "Find a setting" box; on phones the list comes first, then one page at a time) and `sections.ts`, the one list of groups and pages. A new page is one component plus one line there, and its settings go in `src/lib/settingsearch.ts` for the search. Rows use `.set-rows`, `.set-row` and `SwitchRow.svelte`; `SaveBar.svelte` with `src/lib/draft.ts` names and saves the changes. Old routes (`#/config`, `#/tune`, `#/digital`, `#/backup`, `#/system/...`, `#/updates`) and the flat `#/settings/<id>` links of the first Settings layout are rewritten to their group and tab by `MOVED` and `OLD_IDS` in `src/lib/sysnav.ts`.
- `src/map/` outlines and city lists of the Now Calling map, made by `scripts/map/build.mjs` (run by hand, before a minor release; the header says how). `src/lib/callermap.ts` has the place lookup and the camera.
- `mock/plugin.ts` dev-only Vite plugin, enabled with `VITE_MOCK=1`; never included in the build output.
