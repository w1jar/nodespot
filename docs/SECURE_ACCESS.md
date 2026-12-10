# Secure access, Listen and PTT in the browser

Design notes, 2026-12-09. **Planned, not implemented.** Nothing in this document exists in the code yet. It details and supersedes the line "Optional HTTPS: a self-signed certificate generated at install, or a user-supplied certificate" in [DESIGN.md](DESIGN.md) section 3.3, which is also not implemented today: the server speaks plain HTTP only (default `:8080`).

Sizes, limits and prices of third-party services are as understood at the time of writing and must be checked again at setup time.

## 1. Goal and constraints

Two features for the web UI:

- **Listen:** an audio player in the browser that plays what the node hears.
- **PTT:** a push-to-talk button; the browser microphone is transmitted through the node.

Browsers expose the microphone (`getUserMedia`) only in a secure context: HTTPS, or `localhost`. A node on a home network is reached by an IP address or `hostname.local` over plain HTTP, so PTT needs HTTPS. Constraints:

| Constraint | Consequence |
|---|---|
| No certificate warnings for ordinary users | A self-signed certificate alone is not enough for PTT. |
| No root CA for users to install | Rejected by the owner as suspicious. The certificate must chain to a CA the browser already trusts. |
| A node has a private address, often the same as other homes (192.168.1.50) | A public CA will only certify a public DNS name, so the node needs a name under a domain we control that resolves to its private address. |
| Free to run | Free-tier hosting only; the only recurring cost is the domain renewal. |
| One account, no roles | Listen and PTT sit behind the same login as everything else. |

Listen does not need a secure context and works over plain HTTP.

## 2. Phases

| Phase | Content | Needs |
|---|---|---|
| 1 | Listen over plain HTTP | Audio channel (section 3). No certificate. |
| 2 | HTTPS in the server: self-signed fallback and upload-your-own certificate (section 4) | Works with no internet service. |
| 3 | nodespot.link: DNS service and node client for a browser-trusted certificate (sections 5 to 9) | Domain, two DNS hosts, Cloudflare account. |
| 4 | PTT (section 10) | Phase 2 or 3 for a secure context. |

Optional later: Tailscale. `tailscale cert` issues a trusted certificate for a node's `*.ts.net` name, another warning-free route for owners who already use it. Not designed here.

Phases 1 and 2 are independent of nodespot.link. A node without internet access, or an owner who does not want an outside service, can use phase 2 with their own certificate (for example from an internal CA that their browsers already trust) and still get PTT.

## 3. Audio path

### 3.1 Current audio facts

- Node audio is 8 kHz, signed 16-bit, mono PCM in 20 ms frames (`audio.Frame`, `[160]int16`, `internal/native/audio/frame.go`).
- Routing happens in `Engine.Step` (`internal/native/node/step.go`) every 20 ms. `stepRF` sends radio capture frames to `mode.Send`. Network audio from `m.Recv()` passes through gain/AGC, is mixed with tones and the ID, and goes to `Radio.Play`.
- The web server (`cmd/nodespot`) talks to the node daemon (`cmd/nodespot-node`) over a unix socket, `/run/nodespot-node/control.sock`: line-delimited JSON, with `OpSubscribe` streaming events that the server relays to browsers as SSE.
- There is no binary audio channel between server and node yet.
- One WebSocket exists, for the admin terminal (`github.com/coder/websocket`): the page POSTs with the session cookie and CSRF header for a one-time ticket, then opens the socket with `?ticket=`; the upgrade also checks the cookie and `Origin`.

### 3.2 New audio channel

```
Browser  <-- WebSocket (PCM16, 8 kHz) -->  nodespot (web)  <-- audio channel -->  nodespot-node
```

**Server to node.** A second unix socket, `/run/nodespot-node/audio.sock`, with the same ownership and mode as the control socket, carrying binary messages: a 1-byte type, then payload. This keeps the line-delimited JSON control protocol unchanged and avoids base64 audio in JSON. (Alternative: a new `OpAudio` that switches the connection to binary after the reply. Rejected as harder to get right with the existing line reader.)

| Type | Direction | Payload |
|---|---|---|
| `0x01` RX | node to server | 320 bytes: one 20 ms frame, little-endian int16 |
| `0x02` TX | server to node | 320 bytes: one 20 ms frame |
| `0x03` PTT state | both | 1 byte: 0 release, 1 key (server to node); 0 idle, 1 busy, 2 tx, 3 timeout (node to server) |
| `0x04` Busy info | node to server | JSON: talker name and source, for the "Busy" state |

The node only produces RX frames while at least one audio client is connected, so an idle node pays nothing.

**Browser to server.** A WebSocket at `/api/audio` using the same ticket pattern as the terminal: `POST /api/audio/ticket` (cookie plus CSRF header, one-time, 30 seconds, tied to the user and login session), then `wss://host/api/audio?ticket=...` (or `ws://` on HTTP). The upgrade requires the cookie and a matching `Origin`. The CSP already allows the host's `ws://` and `wss://` in `connect-src`. Messages are the same binary format as above. Several listeners are allowed (a small cap, for example 4); at most one may hold PTT.

**Format.** Raw 8 kHz PCM16 is 128 kbit/s plus framing, fine on a LAN or good Wi-Fi, less so over a mobile link. Opus (about 12 kbit/s at 8 kHz) is an option later; the type byte leaves room for a codec field. Not in the first version.

### 3.3 What Listen carries

Listen is what the node hears: network RX from the active mode plus local radio RX, taken after gain/AGC at the point where audio reaches `Radio.Play` (the network side), and radio capture at `stepRF` (the RF side). Tones and the station ID are included; the mix is the same as what goes to the radio. When the node transmits PTT audio from the browser, the listener hears no echo of their own voice (the TX tap is not mixed back to the originating client).

### 3.4 Browser side

- Playback: a `ScriptProcessorNode` pulls 2048-sample blocks from a ring buffer (2 s capacity). Incoming 8 kHz frames go through a streaming linear resampler to the audio context rate before they are written to the ring, so frames join without a step. Playback starts once 250 ms is buffered, and that is the jitter buffer target. On underrun (less than one block plus 5 ms is left), the remaining audio fades out over 5 ms, then the output is silence; playback stops and waits until 250 ms has refilled, then fades back in over 5 ms. On overrun (more than 600 ms buffered), the block fades out over 5 ms, the oldest audio is dropped back to 250 ms, and playback resumes at once. Underruns and overruns (trims) are counted in the listen stats line, shown when `localStorage.listenDebug` is set. `ScriptProcessorNode` works over plain HTTP, where an `AudioWorklet` needs a secure context. An `AudioWorklet` can replace it once the page is served over HTTPS (see the later sections of this doc).
- Capture: `getUserMedia({audio: {echoCancellation: true, noiseSuppression: true, channelCount: 1}})`, downsampled to 8 kHz in a worklet with a low-pass filter, packed into 20 ms frames.
- Expected end-to-end latency 0.3 to 0.5 s (jitter buffer, WebSocket, node buffering).
- Browsers require a user gesture before audio plays, so Listen is off by default and starts from a click.

## 4. HTTPS in the server (phase 2)

### 4.1 Certificates

| Source | Behaviour |
|---|---|
| Self-signed fallback | Generated once on first need and kept (`/var/lib/nodespot/tls/`, key mode 0600, owner `nodespot`). SANs: the hostname, `hostname.local`, and the node's current IPv4 addresses. Regenerated only when the SANs no longer cover the current names or addresses, or on expiry (long lifetime, for example 10 years, since it is not publicly trusted anyway). |
| Uploaded | Settings, Secure access: upload a PEM certificate chain and private key. Validated (key matches certificate, not expired, chain parses) before it replaces the current one. Replaces the self-signed one; deleting it falls back to the self-signed one. |
| nodespot.link | Section 7. Takes precedence over the self-signed one when enabled and valid. |

The certificate is loaded through `tls.Config.GetCertificate`, so a renewed or replaced certificate takes effect without restarting the server. The key never goes through `nodespot-helper`; the `nodespot` user owns the files.

### 4.2 Listeners

HTTP keeps running alongside HTTPS, so a broken certificate never locks the owner out.

| Listener | Default |
|---|---|
| HTTP | the existing port (default 8080) |
| HTTPS | 443 where the systemd drop-in grants `CAP_NET_BIND_SERVICE` (the same mechanism DESIGN.md section 3.3 uses for port 80, with the same 60 s revert timer if the new address cannot be opened); otherwise 8443 |

Session cookies stay `Secure` and `HttpOnly` as now; cookies are per origin, so an HTTP session and an HTTPS session are separate logins. Nothing relies on cookies shared between subdomains.

### 4.3 What users see

- With the self-signed certificate the browser shows a warning that the user must click through once per browser. That is acceptable as a fallback and is documented as such; it is not the recommended path for PTT.
- On the HTTP page, the PTT button is disabled with the text "PTT needs HTTPS" and a link to the secure page (the nodespot.link URL if set up, otherwise `https://<host>:<port>/`).

## 5. nodespot.link: overview (phase 3)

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

## 6. ACME and certificates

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

## 7. Service API and data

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

Entries with no check-in for 30 days are deleted (scheduled Worker). The Worker never stores callsigns or any other user data.

## 8. Finder page and "Open secure page"

**Finder at `https://nodespot.link`:**

- **On this network:** nodes whose last check-in came from the visitor's public IPv4. Only the name, the link and the last-seen time are shown. Because of carrier-grade NAT, strangers can share a public IP, so a visitor may see another household's node id and private address; that small leak is accepted, and nothing but the name, link and last seen is exposed. Opening a node still needs its login.
- **Recently opened:** the node's HTTP page has an "Open secure page" button that goes to `https://nodespot.link/go?id=a1b2c3`. The finder stores the node in `nodespot.link`'s `localStorage` and redirects to the node's current secure URL. Users should bookmark `nodespot.link`, not the node, because the node URL changes whenever its IP changes (a DHCP reservation in the router is recommended and documented).

"On this network" only works if the browser and the node reach the Worker from the same public address. `nodespot.link` therefore has **no AAAA record**, and Cloudflare's proxy, which adds AAAA records, must have IPv6 compatibility turned off for this zone, so both browser and node reach it over IPv4.

## 9. Node client and settings

Settings, Secure access (new section):

| Setting | Behaviour |
|---|---|
| Use nodespot.link (toggle) | On: registers (if no id yet), obtains the certificate, starts HTTPS with it, checks in. Off: stops checking in and keeps the node's registration only until it expires (30 days) unless the owner chooses "Delete registration". |
| Certificate | Upload certificate and key (section 4); shows source, SANs, expiry. |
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

## 10. PTT and Listen behaviour (phase 4, with phase 1 for Listen)

### 10.1 Routing

- **Listen** is the RX tap described in section 3.3.
- **PTT** browser audio enters the engine where radio capture enters (`stepRF`), as a source "Web" alongside the radio. It therefore reaches whatever mode is active, including digital modes through the existing vocoder path.
- A setting, "Also transmit on the local radio" (default on for analog modes, off otherwise), controls whether the browser audio also goes to `Radio.Play`/PTT.

### 10.2 Rules

| Rule | Detail |
|---|---|
| Busy lockout | A key request is refused while an RF carrier is present or a network talker is active. The browser gets state Busy and the talker name. |
| TX timeout | Same as the radio, default 180 s. At the limit the node unkeys and reports `timeout`; the user must release and press again. |
| Dead-man release | The node unkeys when the audio WebSocket closes, or when no audio or heartbeat has arrived for 1 s (heartbeat every 250 ms while keyed). |
| One talker | Only one browser may hold PTT; a second gets Busy. |
| Heard list | The talker is shown as "Web" in the heard list and in the now-calling card. |
| Auth | Same login as the rest of the UI; one account, no roles. Keying requires the WebSocket ticket described in section 3.2. |

### 10.3 UI

- **Status bar:** a Listen toggle (headphones icon), a volume control and a small level meter. Off by default because of browser autoplay rules.
- **Channel strip:** a PTT button next to the now-calling card. On desktop it is hold-to-talk (also the spacebar while the page has focus and no text field is focused). On phones it is tap-to-toggle, with the TX timeout as the safety net.
- Pressing PTT turns Listen on.

| State | Look | Behaviour |
|---|---|---|
| Idle | Grey | Press to key. |
| Busy | Disabled, shows the talker | Cannot key. |
| TX | Red pulse, mic level, countdown to the TX timeout | Release to unkey. |
| Unavailable | Disabled with tooltip | No microphone permission, or "PTT needs HTTPS" (with a link to the secure page). |

## 11. Hosting the DNS servers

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
- The service stores no user data beyond the table in section 7. Public IPv4 addresses are kept only for "On this network" and deleted with the entry.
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
| Node client location | `nodespot-node` or the web server. The web server owns HTTPS and the listener, which favours it. |
| Node id length and format | 6 hex characters is about 16 million values; sized with a collision check at registration. |
| Echo and feedback | Whether Listen should auto-mute while the same browser holds PTT (likely yes). |
| Browsers and private network access | Chromium restricts requests from public pages to private addresses (Private Network Access). Navigation to the node is unaffected, but the finder's probe of the node must be tested. |

## 14. Order of work

1. Audio channel: node-side tap and socket, server WebSocket and ticket, browser ScriptProcessorNode player, Listen toggle in the status bar (phase 1).
2. HTTPS in the server: self-signed generation, upload, `GetCertificate`, second listener, systemd drop-in for 443, "PTT needs HTTPS" placeholder (phase 2).
3. Request a Let's Encrypt rate limit override for `nodespot.link` once new registrations approach 50 a week (takes a few weeks).
4. Register the DNS hosts: ns1 and ns2, glue and NS records on Cloudflare, `cmd/nodespot-dns`.
5. Worker and D1: register, check-in, ACME challenge store, expiry job, finder and `/go`.
6. Node client: registration, ACME with DNS-01, renewal, check-in, Settings, Secure access (phase 3).
7. PTT: engine source, rules, UI states, heard-list "Web" (phase 4).
8. Documentation: MANUAL, API.md (new endpoints), DESIGN.md section 3.3 updated to point here.
