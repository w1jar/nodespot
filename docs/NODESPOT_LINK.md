# nodespot.link: accounts, node directory and secure names

**Tabled by the owner on 2026-12-14. Nothing here is implemented.** This records where the 2026-12-14 discussion ended, so it can be picked up again. It builds on docs/SECURE_ACCESS.md (sections 5 to 9, 11 and 15), and section 7 below lists what it changes there.

## 1. What is wanted

A site at `nodespot.link`, in the spirit of AllStarLink's portal:

- registration of users and their nodes;
- a node directory;
- "My nodes": manage your own nodes from the site;
- QSO logs on the site (SECURE_ACCESS.md section 15);
- browser-trusted HTTPS for every node, with no certificate for users to install.

## 2. Callsigns are not verified

AllStarLink verifies licences because its nodes link to repeaters on the air. **nodespot.link** keys nothing on the air and is not a network, so it does not need to. The DMR networks don't verify callsigns either: they rely on public RadioID numbers, and BrandMeister and TGIF add a hotspot password.

What an account can do is limited to its own nodes and its own log, so someone using another person's callsign gains little. Still open: whether the directory labels callsigns as unverified and how reports and takedowns work (section 8).

## 3. Remote Listen and PTT

If remote control is added, it works like today's browser PTT: network only. Browser audio goes to the network the node is on and never keys the node's radio. **nodespot** is not a repeater link.

- Off by default; the owner turns it on per node.
- The user signs in to the node itself, not to the site. The site never holds node passwords.
- Audio goes through a relay that only forwards encrypted traffic between the browser and the node (end to end); the relay can't read it.

## 4. No cloud-hosted nodespot

A network-only, multi-user **nodespot** running in the cloud was considered and dropped by the owner.

## 5. Names and certificates

### 5.1 Names

Each node is `<random id>.nodes.nodespot.link`. The id is random, not the callsign.

- `nodes.nodespot.link` is a delegated subzone with its own name servers (section 6). Putting node names straight under `nodespot.link` would need records for every node in the Cloudflare zone (200-record limit on the free plan), hence one delegated subzone with the fixed `nodes` label.
- The name has an A record for the node's private address, set when the node checks in. Only private IPv4 is accepted (10/8, 172.16/12, 192.168/16 and 100.64/10); anything else is refused, so the domain can't point a trusted-looking name at a public host.
- Short TTL (about 5 minutes), so an address change shows up quickly. The URL stays the same when the address changes, unlike the dashed-address names of SECURE_ACCESS.md section 5.3.
- The DNS-rebinding problem of SECURE_ACCESS.md section 9.1 still applies: some routers drop public answers that contain private addresses.

### 5.2 Certificates

- One certificate per node, for its exact name. No wildcard is needed, because the name doesn't change with the address.
- The node makes its key and sends only a certificate request (CSR). The key never leaves the node.
- The service runs ACME with DNS-01: it writes the `_acme-challenge` TXT record for that node's name, waits until every name server answers it, asks the CA, and returns the certificate. The node never needs ACME credentials.
- CA order: **Let's Encrypt first**, **ZeroSSL** as fallback (it publishes no rate limits for ACME; needs an EAB key, held by the service only), **Google Trust Services** in reserve (needs an EAB key; limits per customer, per hour). A CAA record on `nodes.nodespot.link` allows all three. Browsers trust all three, so the node doesn't care which one signed.
- Renewal is automatic, uses ARI where the CA supports it, and reads the certificate's own expiry: Let's Encrypt is moving to 45-day certificates.

Why more than one CA: Let's Encrypt allows 50 new certificates per registered domain per week, and every node counts against `nodespot.link`. ARI renewals don't count, so that's about 2,600 new nodes a year, but a burst of sign-ups can hit it. Let's Encrypt's override isn't guaranteed, and the Public Suffix List is not an option (it declines entries meant to get around rate limits). With a fallback CA nothing waits for the override.

Rejected:

- A shared wildcard key (`*.nodes.nodespot.link` copied to every node), from any CA: one compromised node would expose a key that works for every node.
- Paid certificates (RapidSSL and the like) per node: a cost for every node, for no gain over free ACME.
- AWS Certificate Manager: its certificates can't leave AWS, apart from the paid exportable ones, where AWS makes the key.

## 6. Hosting

### 6.1 Earlier plan: Cloudflare Worker and D1

SECURE_ACCESS.md sections 5 to 11 put the service on a Cloudflare Worker with D1. Its limits:

- free DNS: 200 records per zone, so node records can't live on Cloudflare;
- Workers free tier: about 100,000 requests a day, and D1 write limits; the $5 a month plan raises these;
- an audio relay through Durable Objects is billed per message;
- a Worker can't serve DNS on port 53, so the subzone needs separate name servers anyway (Route 53, or own servers).

### 6.2 Current idea: a small VPS

Owner, 2026-12-14: a 1-CPU VPS at about $22 a year is likely enough for a long while.

- It runs the service (sign-up, directory, My nodes, QSO logs, ACME) as one Go binary with SQLite, and the authoritative DNS server for `nodes.nodespot.link`.
- Cloudflare keeps the `nodespot.link` zone on the free plan, delegates `nodes.nodespot.link` to the VPS, and can front the website.
- No Worker limits, no per-query DNS charges, and the code is Go like **nodespot**.

To plan for:

| Topic | Note |
|---|---|
| Second name server | With one server, a VPS outage stops every node name resolving. A second VPS from another provider (about $22 a year more) or a free secondary DNS service that copies the zone. Undecided. |
| Challenge records | Before asking the CA, check that every name server answers the `_acme-challenge` record; the CA checks from several places. |
| DNS abuse | Authoritative only, no recursion, small answers, a per-address answer rate limit, so the server can't be used to flood others. |
| Backups | A nightly copy of the SQLite database off the box. Losing users' logs is the real risk. |
| Bandwidth | Tiny until the Listen/PTT relay; then the plan's monthly transfer decides how many listeners it carries. A separate relay box is an option. |

When the VPS is down: sign-ups, the directory and certificate issuance stop. Issued certificates keep working and renew well before expiry. Names keep resolving if the second name server is up. Local access to a node never depends on any of this.

## 7. Changes to SECURE_ACCESS.md

| SECURE_ACCESS.md | Here |
|---|---|
| Names `192-168-1-50.a1b2c3.n.nodespot.link`, computed by a stateless DNS server | `<id>.nodes.nodespot.link`, an A record stored by the service |
| Per-node wildcard certificate, node runs ACME | Per-node certificate for the exact name; the node sends a CSR, the service runs ACME |
| Worker and D1 on Cloudflare; ns1 on Oracle, ns2 on Google Cloud | One small VPS; a second name server still to choose |
| No user data stored (section 7) | Accounts, callsigns and QSO logs (section 15) |

The finder ideas (section 8) and the settings page (section 9) were not revisited.

## 8. Open questions

| Question | Note |
|---|---|
| Unverified callsigns | Label them as unverified in the directory? How are reports and takedowns handled? |
| Directory listing | Opt-in, or listed by default? |
| Second name server | Second cheap VPS, or a free secondary DNS service? |
| QRZ upload | From the site (it then stores each user's QRZ key) or from the nodes? |
