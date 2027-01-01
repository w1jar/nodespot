# Secure access, Listen and PTT in the browser

Design notes, written 2026-12-09, updated 2026-12-10 for 1.4.12. **Status:**

| Phase | Status |
|---|---|
| 1 Listen | Implemented (1.4.10, 1.4.11). |
| 2 HTTPS in the server | Implemented (1.4.12): self-signed certificate only. |
| 3 nodespot.link | **Tabled** by the owner on 2026-12-10, not planned for now. The design (sections 5 to 9, 11) is kept for reference. |
| 4 PTT | Implemented (1.4.12), in the shape of section 10. |

**Owner idea, 2026-12-11 (not started):** nodespot.link may come back with user accounts, which would also carry QSO log sync. Section 15 records that idea and what it changes in sections 7 and 12.

**Owner decision, 2026-12-10: no upload of your own certificate, ever.** The server's certificate is always the self-signed one it makes itself. The earlier idea of uploading a certificate (for example from an internal CA) is dropped everywhere in this document.

Sections 1 to 4 and 10 describe what was built (where the code differs from the first plan, the text says what the code does); sections 5 to 9 and 11 are the tabled nodespot.link design (12 and 13 mix both). [DESIGN.md](DESIGN.md) section 3.3 has the short version of the shipped HTTPS.

Sizes, limits and prices of third-party services are as understood at the time of writing and must be checked again at setup time.

## 1. Goal and constraints

Two features for the web UI:

- **Listen:** an audio player in the browser that plays what the node hears.
- **PTT:** a push-to-talk button; the browser microphone is transmitted through the node.

Browsers expose the microphone (`getUserMedia`) only in a secure context: HTTPS, or `localhost`. A node on a home network is reached by an IP address or `hostname.local` over plain HTTP, so PTT needs HTTPS. Constraints (the last ones drove the tabled nodespot.link design):

| Constraint | Consequence |
|---|---|
| No certificate warnings for ordinary users | A self-signed certificate shows a one-time warning, which the user clicks through. It is enough for PTT (the browser treats the page as secure once accepted); a warning-free route is the tabled nodespot.link. |
| No root CA for users to install | Rejected by the owner as suspicious. The certificate must chain to a CA the browser already trusts. |
| A node has a private address, often the same as other homes (192.168.1.50) | A public CA will only certify a public DNS name, so the node needs a name under a domain we control that resolves to its private address. |
| Free to run | Free-tier hosting only; the only recurring cost is the domain renewal. |
| One login, no roles | Listen and PTT sit behind the same login as everything else. |

Listen does not need a secure context and works over plain HTTP.

## 2. Phases

| Phase | Content | Status |
|---|---|---|
| 1 | Listen over plain HTTP: the audio channel (section 3) | Implemented. |
| 2 | HTTPS in the server: a self-signed certificate (section 4). No upload of your own certificate. | Implemented. Works with no internet service. |
| 3 | nodespot.link: DNS service and node client for a browser-trusted certificate (sections 5 to 9) | Tabled. Needs a domain, two DNS hosts and a Cloudflare account. |
| 4 | PTT (section 10) | Implemented. Needs the secure page (phase 2) for the microphone. |

Optional later: Tailscale. `tailscale cert` issues a trusted certificate for a node's `*.ts.net` name, another warning-free route for owners who already use it. Not designed here.

Phases 1 and 2 are independent of nodespot.link. A node without internet access works fully: HTTPS with the self-signed certificate, PTT included. The certificate is never uploaded or replaced by the owner; an owner who wants a certificate their browsers trust has no route for it today (nodespot.link is tabled, Tailscale is not designed).

## 3. Audio path

### 3.1 Current audio facts

- Node audio is 8 kHz, signed 16-bit, mono PCM in 20 ms frames (`audio.Frame`, `[160]int16`, `internal/native/audio/frame.go`).
- Routing happens in `Engine.Step` (`internal/native/node/step.go`) every 20 ms. `stepRF` sends radio capture frames to `mode.Send`. Network audio from `m.Recv()` passes through gain/AGC, is mixed with tones and the ID, and goes to `Radio.Play`.
- The web server (`cmd/nodespot`) talks to the node daemon (`cmd/nodespot-node`) over a unix socket, `/run/nodespot-node/control.sock`: line-delimited JSON, with `OpSubscribe` streaming events that the server relays to browsers as SSE.
- The audio channel of section 3.2 is a separate socket, so the control protocol stays JSON lines.
- Before Listen, one WebSocket existed, for the admin terminal (`github.com/coder/websocket`): the page POSTs with the session cookie and CSRF header for a one-time ticket, then opens the socket with `?ticket=`; the upgrade also checks the cookie and `Origin`.

### 3.2 Audio channel (as built)

```
Browser  <-- WebSocket -->  nodespot (web)  <-- audio.sock -->  nodespot-node
```

**Server to node.** A second unix socket, `/run/nodespot-node/audio.sock`, with the same owner, mode (0660) and peer check as the control socket. It keeps the line-delimited JSON control protocol unchanged and avoids base64 audio in JSON. Messages: type byte, slot byte, payload length (uint16 little-endian), payload (at most 1024 bytes). The socket carries audio both ways:

| Type | Direction | Payload |
|---|---|---|
| `0x01` RX | node to server | 320 bytes: one 20 ms frame, little-endian int16 |
| `0x02` TX | server to node | 320 bytes: one 20 ms frame of browser audio |
| `0x03` KEY | server to node | none: ask to transmit on the slot |
| `0x04` UNKEY | server to node | none: end the transmission |
| `0x05` STATE | node to server | JSON push-to-talk state (section 10.2) |
| `0x06` WIDE | server to node | none: this connection takes `0x07` |
| `0x07` RX, 48 kHz | node to server | 1920 bytes: one 20 ms frame ([OPUS.md](OPUS.md)) |
| `0x08` TX, 48 kHz | server to node | 1920 bytes: one 20 ms frame of browser audio |

The node produces RX frames only while at least one audio connection is open, so an idle node pays nothing. At most 4 connections (`MaxListeners`). Each connection is one possible talker; a connection that closes ends its transmission.

**Browser to server.** A WebSocket at `GET /api/audio/listen?ticket=...`, with the same ticket pattern as the terminal: `POST /api/audio/ticket` (cookie plus `X-nodespot` header, one-time, 30 seconds, tied to the user and login session). The upgrade requires the cookie and a matching `Origin`. The CSP already allows the host's `ws://` and `wss://` in `connect-src`. Messages from the server: binary RX frames (322 bytes: type `1`, slot, 320 bytes of PCM) and text JSON push-to-talk states. Messages from the browser: binary `0x02` TX (322 bytes), `0x03` KEY and `0x04` UNKEY (2 bytes, type and slot); at 48 kHz the audio frames are types `7` and `8` with 1922 bytes; anything longer than that closes the socket. Exact formats are in [API.md](API.md), "Listen in the browser".

**Format.** Raw 8 kHz PCM16 is 128 kbit/s plus framing, fine on a LAN or good Wi-Fi, less so over a mobile link. Opus (about 12 kbit/s at 8 kHz) is an option later. Not in the first version.

### 3.3 What Listen carries

Listen is what the node hears: network RX from the active mode plus local radio RX, taken after gain/AGC at the point where audio reaches `Radio.Play` (the network side), and radio capture at `stepRF` (the RF side). Tones and the station ID are included; the mix is the same as what goes to the radio. Two things as built: Listen does not play what the radio itself receives (your own transmissions), and a browser PTT transmission is not heard on Listen at all, since it goes to the network only and never reaches the radio's audio (section 10).

### 3.4 Browser side

- Playback: a `ScriptProcessorNode` pulls 4096-sample blocks from a ring buffer (2 s capacity). Incoming 8 kHz frames go through a streaming resampler (a windowed-sinc low-pass, 3 ms of delay) to the audio context rate before they are written to the ring, so frames join without a step. Playback starts once 250 ms is buffered, and that is the jitter buffer target. A rest shorter than that is played out when nothing more has come for 250 ms. On underrun (less than one block plus 5 ms is left), the remaining audio fades out over 5 ms, then the output is silence; playback stops and waits until 250 ms has refilled, then fades back in over 5 ms. On overrun (more than 600 ms buffered), the block fades out over 5 ms, the oldest audio is dropped back to 250 ms, and playback resumes at once. Underruns and overruns (trims) are counted in the listen stats line, shown when `localStorage.listenDebug` is set. `ScriptProcessorNode` works over plain HTTP, where an `AudioWorklet` needs a secure context. An `AudioWorklet` can replace it once the page is served over HTTPS (see the later sections of this doc).
- Capture (PTT): `getUserMedia({audio: {echoCancellation: true, noiseSuppression: true, autoGainControl: <Browser mic setting>, channelCount: 1}})`, downsampled to 8 kHz in an `AudioWorklet` (`web/src/lib/pttworklet.js`, possible because PTT needs the secure page anyway) with a low-pass filter, the Browser mic gain applied, packed into 20 ms frames.
- Expected end-to-end latency 0.3 to 0.5 s (jitter buffer, WebSocket, node buffering).
- Browsers require a user gesture before audio plays, so Listen is off by default and starts from a click.

## 4. HTTPS in the server (phase 2)

### 4.1 Certificates

Self-signed only (`internal/tlscert`). There is no upload of your own certificate and no internal-CA route; that was in the first plan and was dropped by the owner on 2026-12-10, for good.

| Property | Behaviour |
|---|---|
| Key and certificate | ECDSA P-256, 10 years. Made on first need and kept under `<datadir>/tls/` (`/var/lib/nodespot/tls/`; `key.pem` mode 0600, `cert.pem`, owner `nodespot`). |
| Names | DNS: the host name, `<host>.local`, `localhost`. Addresses: the host's IPv4 addresses (link-local left out), `127.0.0.1`, `::1`. |
| Renewal | Made again when the names or addresses no longer cover the host, or fewer than 30 days are left. |

The certificate is loaded through `tls.Config.GetCertificate`, so a new one takes effect without restarting the server. The key never goes through `nodespot-helper`; the `nodespot` user owns the files. Settings, Network, Web page shows the address, the certificate's names, expiry and SHA-256 fingerprint (to check the browser's one-time warning) and the on/off switch; API: `GET` and `PUT /api/system/https` ([API.md](API.md)).

### 4.2 Listeners

HTTP keeps running alongside HTTPS and is never redirected, so a broken certificate never locks the owner out.

| Listener | Default |
|---|---|
| HTTP | the existing port (default 8080) |
| HTTPS | 8443; 443 when the web port is 80. `https_listen` in `nodespot.conf` overrides it. The switch is on by default; a listener that cannot start (port in use) is reported on the Secure page and does not affect HTTP. |

Session cookies stay `HttpOnly`; `Secure` is set only on requests that arrived over TLS, and the cookie has its own name over plain HTTP (`nodespot_session_http`), so an HTTP session and an HTTPS session are separate logins. Browsers share cookies between the two on one host and do not let an HTTP page replace a `Secure` cookie, so with one name a login over HTTPS broke every later login over HTTP.

### 4.3 What users see

- The browser shows a warning for the self-signed certificate that the user clicks through once per browser (the fingerprint on the Secure page lets them check it). Documented as such.
- On the HTTP page, the PTT button is greyed with the note "PTT needs HTTPS" and a link to the secure page.

## 5. nodespot.link: overview (phase 3, tabled)

**Tabled by the owner on 2026-12-10; not planned for now.** Sections 5 to 9 and 11 are kept as the design for reference. Nothing here is implemented.

The goal is a certificate that browsers trust for the node's private address, with no CA for users to install. A public CA only issues for a public DNS name, and only after the requester proves control of that name. The design therefore gives every node a public DNS name that resolves to its private IPv4 address, and a per-node Let's Encrypt wildcard certificate obtained with the DNS-01 challenge.

```
Browser --https--> 192-168-1-50.a1b2c3.n.nodespot.link  (resolves to 192.168.1.50, on the LAN)

nodespot.link (Cloudflare)            n.nodespot.link (delegated)
  website, finder page                  ns1 (Oracle Cloud)  ns2 (Google Cloud)
  Worker + D1: register, check-in,      nodespot-dns: stateless, computes
  ACME challenge store, finder          answers from the name
```

### 5.1 Components

| Component | Where | Role |
|---|---|---|
| Zone `nodespot.link` | Cloudflare, free plan | Website, finder page, Worker route, NS and glue records for `n.nodespot.link`. |
| Worker + D1 | Cloudflare free tier, code in `service/worker/` | Service API: registration, check-in, ACME challenge records, finder, `/go` redirect. |
| Subzone `n.nodespot.link` | Own DNS servers `ns1.n.nodespot.link` and `ns2.n.nodespot.link` | Names for nodes. |
| `nodespot-dns` | `cmd/nodespot-dns`, systemd unit on each DNS host | Tiny stateless authoritative server (Go, `github.com/miekg/dns`). |
| Node client | `nodespot-node` or the web server (to be decided in implementation) | Registers, requests certificates, renews, checks in. |

### 5.2 Why a separate stateless DNS server

DNS is the hot path: every page load of every node resolves the name. The service API is rarely used (registration, renewal, an IP change). Putting records for nodes on Cloudflare would hit the free plan's limit of 200 records per zone (zones created since 2024-09-01; 3,500 on Pro and Business) and would couple page loads to the service. Instead the name carries the address and the DNS server computes the answer, so:

- no database, nothing to synchronise between ns1 and ns2;
- long TTL (for example 1 day), because a given name always maps to the same address;
- if the Worker is down, names still resolve; only registration, renewal, check-in and the finder pause. Renewals start weeks before expiry, so an outage of days is harmless.

### 5.3 Name scheme and answer policy

`192-168-1-50.a1b2c3.n.nodespot.link` is an A record for `192.168.1.50`. The label before the node id is the address with dashes.

| Rule | Detail |
|---|---|
| Answered | Private IPv4: 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16; and 100.64.0.0/10 (CGNAT and Tailscale). |
| Not answered | Any other address: NXDOMAIN. This prevents the domain being used to point a trusted-looking name at an arbitrary public host (phishing). |
| Record types | A only. No AAAA (NODATA). IPv6-only LANs are not supported (rare). |
| Wildcard | `*.a1b2c3.n.nodespot.link` is what the certificate covers; the first label is any valid dashed address. The node id label alone (`a1b2c3.n.nodespot.link`) is not answered. |
| TTL | 1 day. |
| ACME names | `_acme-challenge.a1b2c3.n.nodespot.link` TXT: see section 6.2. |

The node id is random (6 hex characters or longer; to be sized so collisions are checked at registration), not the callsign. It is needed because two homes can both use 192.168.1.50, and each node needs its own certificate and key. A vanity name is not offered (see open questions).

## 6. ACME and certificates (tabled)

### 6.1 Per-node wildcard certificate

Each node gets its own Let's Encrypt certificate for `*.a1b2c3.n.nodespot.link` using DNS-01. The private key is generated on the node and never leaves it; the CA sees only the CSR. The node uses `golang.org/x/crypto/acme` or lego.

A shared `*.nodespot.link` certificate distributed to nodes is not allowed: any compromised node would expose a key valid for every node, and the CA would have to revoke it for all of them.

Renewal is fully automatic, started well before expiry (at one third of the lifetime remaining, or earlier). Let's Encrypt is moving towards shorter lifetimes, so the client must not assume a 90-day lifetime; it reads `notAfter` and uses ACME Renewal Information (ARI) where the library supports it. Fallback CAs through ACME (ZeroSSL, Google Trust Services) are configured in order; if the first CA fails, the client tries the next, and the certificate store records which CA issued each certificate.

### 6.2 The DNS-01 challenge record

The stateless DNS server cannot hold the TXT record the CA looks up. Options considered:

| Option | How | Verdict |
|---|---|---|
| A. Query-through | `nodespot-dns` answers `_acme-challenge.<id>.n.nodespot.link` TXT by asking the Worker (`GET /acme/<id>`, authenticated with a shared token, 1 s timeout, short in-memory cache of a few seconds). The Worker keeps the value in D1 with a 10 minute expiry. | **Recommended.** No state in the DNS servers, nothing to push, ns1 and ns2 are identical. |
| B. Push to each server | The Worker pushes the value to an in-memory store on each DNS server. | Needs reachability and retries to two servers; a restart loses values. |
| C. One server holds it | Only ns1 holds challenge values. | The CA queries both name servers; ns2 would fail. Rejected. |
| D. CNAME delegation | `_acme-challenge` CNAME to a zone on a provider with an API. | Reintroduces the record-count limit or another provider. Rejected. |

With option A the flow is:

1. Node calls `POST /acme/set` on the Worker with its node id and secret and the TXT value. The secret authorises setting only that node's own record (`_acme-challenge.<its id>`); there is no other record the node can set.
2. Node tells the CA the challenge is ready.
3. The CA queries ns1 and ns2 (and from several vantage points); each asks the Worker and returns the TXT.
4. Node calls `POST /acme/clear` (or the record expires).

If the Worker is down, the challenge fails and the client retries with backoff over the following hours. A failed renewal does not affect the running certificate.

## 7. Service API and data (tabled)

The Worker exposes (all HTTPS, JSON):

| Endpoint | Auth | Purpose |
|---|---|---|
| `POST /register` | none, rate-limited per public IP | Create a node; returns `id` and a secret (shown once, stored hashed). |
| `POST /checkin` | id + secret | Report the current private IPv4; the Worker records the public IPv4 it sees. |
| `POST /acme/set`, `/acme/clear` | id + secret | Challenge record for that node only. |
| `GET /acme/<id>` | DNS server token | Used by `nodespot-dns`. |
| `GET /` finder, `GET /go?id=a1b2c3` | none | Section 8. |
| `DELETE /node` | id + secret | The owner removes the node. |

Stored per node in D1:

| Field | Note |
|---|---|
| id | Random, public (it appears in the name and in CT logs). |
| secret | Hashed (SHA-256 of a 256-bit random value is sufficient; argon2 is unnecessary for a non-guessable token). |
| private IPv4 | As reported by the node. |
| public IPv4 | As seen by the Worker. |
| last check-in | Timestamp. |

Entries with no check-in for 30 days are deleted (scheduled Worker). The Worker never stores callsigns or any other user data. (With the accounts of section 15 this no longer holds: accounts, callsigns and QSO logs would be stored.)

## 8. Finder page and "Open secure page" (tabled)

**Finder at `https://nodespot.link`:**

- **On this network:** nodes whose last check-in came from the visitor's public IPv4. Only the name, the link and the last-seen time are shown. Because of carrier-grade NAT, strangers can share a public IP, so a visitor may see another household's node id and private address; that small leak is accepted, and nothing but the name, link and last seen is exposed. Opening a node still needs its login.
- **Recently opened:** the node's HTTP page has an "Open secure page" button that goes to `https://nodespot.link/go?id=a1b2c3`. The finder stores the node in `nodespot.link`'s `localStorage` and redirects to the node's current secure URL. Users should bookmark `nodespot.link`, not the node, because the node URL changes whenever its IP changes (a DHCP reservation in the router is recommended and documented).

"On this network" only works if the browser and the node reach the Worker from the same public address. `nodespot.link` therefore has **no AAAA record**, and Cloudflare's proxy, which adds AAAA records, must have IPv6 compatibility turned off for this zone, so both browser and node reach it over IPv4.

## 9. Node client and settings (tabled)

Settings, Secure access (a section that does not exist; the shipped Settings, Network, Web page has only the HTTPS switch and certificate details):

| Setting | Behaviour |
|---|---|
| Use nodespot.link (toggle) | On: registers (if no id yet), obtains the certificate, starts HTTPS with it, checks in. Off: stops checking in and keeps the node's registration only until it expires (30 days) unless the owner chooses "Delete registration". |
| Certificate | Shows source, SANs, expiry. No upload: the owner decided on 2026-12-10 that the certificate is always the self-signed one. |
| Status | Current secure URL (for example `https://192-168-1-50.a1b2c3.n.nodespot.link/`), certificate expiry, last check-in, last renewal result. |

Check-in happens when the node's private IPv4 changes and periodically (for example daily) so the 30-day expiry never triggers. A node whose address changes gets a new secure URL, with the same certificate, because the wildcard covers every dashed address.

Registration needs internet access and a reachable Worker. Offline, the node continues with its existing certificate and HTTP.

### 9.1 Known problems

| Problem | Handling |
|---|---|
| DNS-rebinding protection in routers (FRITZ!Box, pfSense, OpenWrt dnsmasq default) drops public answers that contain private addresses, so the name does not resolve. | The node (and the finder, by a probe image or fetch to the name) detects that its own name does not resolve to its address, shows a hint naming the router's exception setting for `n.nodespot.link`, and keeps serving HTTP. The HTTP page remains the fallback. |
| Certificate Transparency logs publish `*.a1b2c3.n.nodespot.link` | The node id is visible publicly; the IP is not (the wildcard hides the first label). Accepted; the id is not secret and not the callsign. |
| Let's Encrypt: 50 new certificates per registered domain per week across all of `nodespot.link` | Enough for the start (up to 50 new nodes a week). Before it becomes tight, request an override for `nodespot.link` with Let's Encrypt's rate limit adjustment form (https://isrg.formstack.com/forms/rate_limit_adjustment_request; processing takes a few weeks). The fallback CAs (section 6.1) have their own limits. The Public Suffix List is not an option: its guidelines decline entries whose purpose is to get around third-party rate limits such as Let's Encrypt's, and projects with fewer than 2000 stakeholders. |
| IPv6-only LANs | Not supported. |
| DNS answers are public | Anyone can resolve a name to a private address. It reveals only what the name itself says. |

## 10. PTT and Listen behaviour (phase 4, with phase 1 for Listen) (implemented)

Owner decisions (2026-12-10), as built: PTT from the browser goes to the **network only**. It never keys the local radio, never plays on the radio, does not count towards the CW/station ID and does not switch modes. The earlier idea of a setting "Also transmit on the local radio" is dropped. Code: `internal/native/node/webtx.go`, `internal/api/handlers_audio.go` and `handlers_ptt.go`, `web/src/lib/ptt*.ts`, `micCheck.ts`. Formats and states: [API.md](API.md), "Push-to-talk from the browser"; node side: [NATIVE_NODE.md](NATIVE_NODE.md), "Push-to-talk from the browser (webtx)".

### 10.1 Routing

- **Listen** is the RX tap of section 3.3, per Dashboard tile ("Hear in browser").
- **PTT** audio does not enter `stepRF`. `stepWeb` (every 20 ms, in `Step`) hands the browser's frames to the tile's mode `Send` (on a DMR network `SendSlot`, which never cuts into an RF call), after the radio to network AGC, so it reaches the network exactly as the radio's audio does, including digital modes through the vocoder path.
- **Talker:** the station callsign, shown with "Web" (`via: "web"`) in Last heard and as a talker of the mode.
- **Duplex hat:** the transmission uses the tile's slot and talkgroup (in Split, the mode on that slot; a DMR network on both slots sends on that slot's own talkgroup).
- **Leveling:** the browser audio is leveled like the radio's audio: the radio to network AGC of the mode's path while it is on (a fresh AGC per transmission).

### 10.2 Rules

| Rule | Detail |
|---|---|
| Off by default | The switch "Push-to-talk from the browser" (Settings, Sound, Browser mic and PTT; server setting `ptt.web`; `GET`/`PUT /api/audio/ptt`) is enforced by the server: while off, a KEY is answered `denied`/`disabled` and nothing reaches the node; turning it off unkeys a talker at once. |
| Busy | A key request is refused while the slot is busy: a network caller talks on it, the radio receives (carrier, or an RF call on a hat), or a test tone, guided test, auto-set or hat sample runs. State `busy` with `why` `net`, `rf`, `tone` or `other` (another browser; talker `Web`). |
| Denied | `denied` with `why` `mode` (no linked mode), `vocoder` (DMR, YSF or NXDN with no AMBE vocoder that answers), `disabled` or `other`. |
| TX timeout | Same as the radio (`advanced.txTimeoutS`, default 180 s). At the limit the node reports `timeout`; the user must release (UNKEY) and press again. |
| Dead-man release | The node ends it when the WebSocket closes or no audio frame arrives for 1 s. It also ends on a mode change and when a local station keys the radio (the radio has priority). |
| One talker | One browser at a time; a second gets `busy`/`other`. |
| Auth | Same login as the rest of the UI; no roles. The WebSocket needs the one-time ticket of section 3.2. |

Protocol: on the Listen WebSocket the browser sends binary KEY `0x03`, TX `0x02` and UNKEY `0x04` (type, slot, then 320 bytes for TX); the server sends text JSON `{"ptt","slot","talker","why","left"}` with `ptt` one of `tx`, `idle`, `busy`, `denied`, `timeout`, `ended`. Between server and node the same messages travel on `audio.sock` (section 3.2).

### 10.3 UI

- **Dashboard tile, talker row:** the Hear in browser control and, next to it, a microphone button. It is hold-to-talk on a computer, and Space does the same on the tile whose Listen plays; on a touch screen it is tap to start and tap to stop, with the TX timeout as the safety net.
- **Availability:** the button is greyed with a note until everything fits: the switch is on (Settings, Sound, Browser mic and PTT), the page is secure ("PTT needs HTTPS"), the browser has a microphone, **Listen is on for that tile**, and the microphone is not blocked. While transmitting it shows a level and the countdown to the timeout; when busy it shows the talker.
- **Browser mic card** (Settings, Sound, Browser mic and PTT): per browser, kept in that browser's `localStorage` (each device has its own microphone), so there is **no API** for it. A **Browser auto-gain** switch (on by default; the browser's `autoGainControl`; echo cancellation and noise suppression stay on), a **Mic gain** slider (-12 to +12 dB, applied before sending) and a **Mic check** that records 5 seconds on the page without transmitting and says Good, Too quiet, Too loud or "Peaks are clipping: lower by 6 dB" against the node's leveling target (`levels.rxTargetDb` of `GET /api/radio/input`, -22 dBFS by default; with the radio AGC on, 12 dB under it or more is Good and never too loud), with Apply.
- **Known limits:** see [KNOWN_ISSUES.md](KNOWN_ISSUES.md).

## 11. Hosting the DNS servers (tabled)

Recommendation: ns1 on Oracle Cloud Always Free, ns2 on Google Cloud's free tier, so the two servers sit with independent providers and both cost nothing. Free tiers change; each point below is a check at setup time.

| Provider | Instance | Check at setup |
|---|---|---|
| Oracle Cloud (ns1) | Always Free AMD micro VM or Ampere A1 | Egress allowance (generous). Idle Always Free instances can be reclaimed; a DNS server is nearly idle, so upgrade the account to Pay As You Go (the Always Free resources stay free) to avoid that. |
| Google Cloud (ns2) | e2-micro | Free only in us-west1, us-central1 and us-east1; about 1 GB/month free egress (DNS answers are 100 to 200 bytes and TTLs are long, so this is ample); use the standard persistent disk (Balanced is billed, about $3/month). The external IPv4 address may be billed: since February 2024 Google charges $0.005/hour (about $3.65/month) for in-use external IPv4 on VMs, and the free tier page does not say free-tier VMs are exempt. Set a $1 budget alert and check Billing → Reports after a day; if it is charged, either accept it or run ns2 on a second Oracle Always Free VM (losing provider independence). |

Each host needs UDP and TCP port 53 open in the provider firewall (and the host firewall). `nodespot-dns` runs under systemd as an unprivileged user with `CAP_NET_BIND_SERVICE`. It carries no secrets except the token it uses to query the Worker.

Delegation on Cloudflare:

- `ns1.n.nodespot.link` and `ns2.n.nodespot.link` A records (the glue; DNS-only, not proxied);
- NS records for `n.nodespot.link` pointing to both.

Total running cost: the domain renewal.

## 12. Security notes

- The node's private key stays on the node; the service never sees it.
- The per-node secret is shown once and stored hashed; it can set only that node's challenge record and check-in.
- The DNS server answers only RFC1918 and 100.64/10 addresses.
- The service stores no user data beyond the table in section 7 (unless the accounts of section 15 are built). Public IPv4 addresses are kept only for "On this network" and deleted with the entry.
- Rate limits on registration and ACME calls; per-IP limit on the finder.
- HTTP stays available, so a failure of any part of this design (DNS, Worker, CA) degrades to Listen over HTTP, never to a locked-out node.
- The audio WebSocket exposes the receiver audio and the transmitter to a logged-in user. This is the same trust as the existing admin terminal; the single account already controls the node.

## 13. Open questions

| Question | Note |
|---|---|
| Vanity name instead of a random id | Would need uniqueness, moderation (impersonation of callsigns), and a way to prove the callsign. Currently not offered. |
| Opus | Lower bandwidth for mobile links; adds a codec dependency in the browser and server. Later. |
| Tailscale | `tailscale cert` as another warning-free route; later. |
| Public Listen | Whether Listen should ever be allowed without login (a public view). Not planned; would need a per-node toggle, rate limits and legal review of what may be retransmitted. |
| Node client location (only if nodespot.link is revived) | `nodespot-node` or the web server. The web server owns HTTPS and the listener, which favours it. |
| Node id length and format | 6 hex characters is about 16 million values; sized with a collision check at registration. |
| Echo and feedback | Resolved as built: PTT audio goes to the network only and is never played on Listen, so there is no feedback. |
| Browsers and private network access | Chromium restricts requests from public pages to private addresses (Private Network Access). Navigation to the node is unaffected, but the finder's probe of the node must be tested. |

## 14. Order of work

Done (1.4.10 to 1.4.12):

1. Audio channel: node-side tap and `audio.sock`, server WebSocket and ticket, browser `ScriptProcessorNode` player, Hear in browser per tile (phase 1).
2. HTTPS in the server: self-signed generation, `GetCertificate`, second listener (8443, or 443 with web on 80), Settings, Network, Web page (phase 2). Upload of your own certificate was dropped.
3. PTT: engine source (`webtx.go`), rules, UI states, "Web" in Last heard, Browser mic card (phase 4).

Tabled (nodespot.link, owner decision 2026-12-10), in this order if it is ever revived:

4. Request a Let's Encrypt rate limit override for `nodespot.link` once new registrations approach 50 a week (takes a few weeks).
5. Register the DNS hosts: ns1 and ns2, glue and NS records on Cloudflare, `cmd/nodespot-dns`.
6. Worker and D1: register, check-in, ACME challenge store, expiry job, finder and `/go`.
7. Node client: registration, ACME with DNS-01, renewal, check-in, Settings (phase 3).

## 15. Accounts and QSO log on nodespot.link (idea, 2026-12-11)

**Not started.** The owner wants browser-trusted HTTPS (sections 5 to 9) and is considering user accounts on nodespot.link for it. With accounts, QSO log sync between a user's nodes belongs on the site instead of between the nodes. This section records the decisions so far; nothing is implemented, and STATE.md does not track it.

### 15.1 Accounts

- An account owns one or more nodes. A node is linked to an account once (for example with a short code shown on the node and entered on the site), and gets its node id and secret from that (section 7) instead of an anonymous `POST /register`.
- This changes the privacy stance of sections 7 and 12: the service would store an account, its callsign and its QSO logs. The finder (section 8) and the DNS server (section 5) are unaffected.
- Still to design: how users sign in, deleting an account and all its data on request, and backups of the service's database. Losing a user's log is the real risk here, not leaking it.

### 15.2 The QSO log is not secret

Owner decision: logs are public anyway (QRZ shows them), so the site stores them **readable**, not end-to-end encrypted. That allows:

- the log on the web, from any device;
- one upload to QRZ from the site, instead of each node uploading. That also settles the open question of how QRZ treats the same QSO uploaded from two nodes, as long as the nodes' own QRZ upload is off for synced logs;
- plain server-side sync, with no keys for users to lose.

What must be protected is who can **write** to a log: only the account's own nodes (their secrets) and the signed-in user.

### 15.3 Sync

A LAN-only version (two nodes paired directly) was built and then parked by the owner on 2026-12-11: few users run two nodes. It is on branch `parked/qso-sync` (commit 16ce735, CI green, never merged; branched before 1.5.2, so its CHANGELOG lines must move to the then-next release). Its design is `docs/QSO_SYNC.md` on that branch.

Carries over to account-based sync:

- qso.db migration 2: a stable `uid` per QSO, a change number `seq`, deletion records (tombstones) and a log `epoch`;
- the exchange: the client pushes its changes, then pulls the other side's, in pages of up to 500 by change number, keeping a cursor for each direction;
- conflicts: the newer `updatedAt` wins; the same contact logged on two nodes (the ADIF import's rule, `qsolog.SameContact`) is merged into one QSO that keeps the smaller uid; a deletion travels as a tombstone and loses to a later edit;
- open QSOs wait until ended; a node syncs every 2 minutes, within 15 s of a local change, and on Sync now;
- restoring a backup on a node ends its sync (it must link again), and a restored QSO whose uid was deleted comes back with a new uid;
- a clock check from the HTTP `Date` header, warning at 10 s or more and pointing to Network time (NTP) under Settings, System, Overview. Last-edit-wins depends on the clocks.

Not needed with the site as the hub: the pairing code, UDP discovery on port 8443, and certificate pinning on first use (the site has a real certificate). The site, not a node, becomes the server side of the exchange.

### 15.4 LoTW

**Standing owner decision: no LoTW** ("we are not logging to lotw period"). This subsection only records how it would have to work if that ever changes.

LoTW is about proof, not secrecy: each upload is signed with the user's LoTW certificate, so the ARRL knows the QSOs really come from the callsign holder. Logging programs do not sign themselves; they export ADIF and run the ARRL's TQSL program, which holds the certificate, signs and uploads.

If **nodespot** ever uploaded to LoTW, it would do the same:

- TQSL is installed on the node (Debian and Raspberry Pi OS package it as `trustedqsl`), and the user imports their certificate into it once;
- **nodespot** exports the QSOs not yet sent as ADIF and runs TQSL in batch mode, roughly `tqsl -x -d -u -l "<station location>" file.adi` (flags to be checked against the installed version), and reads its result;
- **nodespot** never stores the certificate or its password, and nodespot.link never holds it: a site that could sign as its users would defeat the point of LoTW.

Untested: whether TQSL's batch mode runs on a headless Pi without a display, and how the certificate is imported over SSH. Check that first.
