# State

Working notes between sessions; nothing here ships. Read HANDOVER.md (same branch) first.
Only open work lives here. When a release is tagged, drop its notes (CHANGELOG and the PRs are the record) and move any lasting decision to HANDOVER.md as one line.

Updated 2026-12-14 (nodespot.link exploration: decisions so far).

## Releases

- Latest release: v1.7.4 (tagged 2026-12-14 on 8bd8dea, PR #84; promoted to stable by the owner 2026-12-14). Next release: 1.7.5 unless the owner says otherwise.
- Clean-up after the 1.7.4 promote (2026-12-14): Delete releases (glob v1.*) removed the 18 old v1.x pre-releases (their tags kept); Remove from beta (glob 1.*) emptied the beta pool (1.6.5, 1.6.9, 1.6.10, 1.7.0). Left: GitHub pre-release dev-builds only; apt holds 1.6.11, 1.7.1-1.7.4 in stable.

## In progress


- K4H818 follow-up: shipped as experimental in 1.5.2, untested on hardware; waiting for Kits4Hams' developer to try it. docs/K4H818.md section 10 "Next round" holds the open questions and the first-test checklist. Keep branch `try/k4h818`.

## Open questions

- nodespot.link (exploring, discussion only, nothing built; base: docs/SECURE_ACCESS.md, parked branch `parked/qso-sync`). Wanted: AllStarLink-style registration and node directory, "my nodes" management, QSO logs, secure per-node domains.
  - Decided: no callsign verification for now (DMR networks don't verify either). Remote access = network-only Listen/PTT like today's browser PTT (never keys the radio), through a blind end-to-end relay, user signs in to the node itself, off by default. No cloud-hosted nodespot. Node names `<random id>.nodes.nodespot.link` (delegated subzone; Cloudflare can't delegate deeper names otherwise).
  - Certificates: one per node, key made on the node and never leaves it; node sends a CSR, the Worker runs ACME (DNS-01) and returns the cert. Let's Encrypt first, ZeroSSL as fallback (no published ACME limits, EAB key held by the Worker), Google Trust Services in reserve. CAA lists all. No shared wildcard. Reasons: LE caps 50 new certs/week per registered domain (ARI renewals exempt), override not guaranteed; PSL entry not an option (PSL rejects rate-limit workarounds).
  - Open: unverified-callsign label plus takedown process? Directory opt-in or listed by default? Hosting: Cloudflare free or $5 plan; Route 53 or own DNS servers for nodes.nodespot.link? QRZ upload from the site or from nodes?
- Choppy web audio for some callers (owner, 2026-12-13, after v1.6.7): in Listen in the browser, one caller of a QSO is consistently very choppy while the other plays fine. Not investigated yet. Owner: browser only (the radio plays that caller fine); BrandMeister on the DMR hat, TG 91; callsign VU2EHB (owner, 2026-12-13, heard live: consistently choppy with clicks in the browser, perfect on the radio; DMR hat, TS1). Browser listen stats during the QSO: rx/s 50 and played/s 50 on slot 1, at most 1 underrun per 5 s line (at over edges): the browser jitter buffer is NOT the cause. Radio decodes the hat's AMBE itself; the browser gets the node's software decode -> listenPacer -> listenAGC (noise gate at -50 dB, listen.go), so the damage is on that path. First suspect: the listen AGC noise gate fluttering on a quiet/variable caller (choppy + clicks, caller-specific, no underruns). Next time VU2EHB is on (owner will catch him): run nodespot-node with -debug (systemctl edit drop-in adding -debug to ExecStart), grep journal for `listen:` lines (from=, failed/timeouts/lost/cut/dropped) and `hat leveler`, copy /run/nodespot-node/listen-slot1.wav right after his over. WAV choppy = node side; clean = browser side. Side note: slot2 showed a steady 50 rx/s with nobody talking; check why.
- 1.6.7 not yet tested on air (owner keeps open): call hang, first call wins, tuned TG muting statics, keyup restarting the countdown, TGIF (no expiry, mutes, restored at start), DMR+, analog keyup refused with "Tune a talkgroup to talk".

- Multi-mode: a way to turn off a background mode without switching to it first (today: switch to it, then the tile's power button). Owner: fine for now, decide later.
- Multi-mode in Split: owner to think about background modes in Split; for now Split works as before.
- Multi-mode (owner: "leave it as is although it is annoying"): switching to a mode with a call in progress shows the tile green for about a second until the hat reports the call on the air, then red.
