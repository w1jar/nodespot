# QSO log sync between nodes

Status: first version on `try/qso-sync` (2026-12-11), built without a design review at the owner's request ("just implement it, we will amend later"). The owner answered the open questions; one is still open (section 9).

## 1. Goal

Two (or more) nodes on the same network keep one QSO log: a QSO logged, edited or deleted on one node appears on the other within a few minutes. No server outside the nodes; nothing on nodespot.link.

## 2. Roles and pairing

- **Host**: the node that makes a pairing code (Settings > QSO sync > "Make pairing code"). The code is random (20 characters base32, shown in groups of 4), valid 10 minutes, single use, kept in memory only (a restart forgets it). Five wrong codes in a row void it.
- **Client**: the node where the user enters the host's address and the code. The client does all the work: it pushes its own changes to the host and pulls the host's changes. The host only answers.
- Pairing: the client calls `POST /api/qsosync/pair` on the host with the code and its own name. The host answers with a long-lived token (32 random bytes, hex) and its own name; it stores only the SHA-256 of the token. The client stores the token, the host URL and (for HTTPS) the SHA-256 fingerprint of the host's certificate, taken at pairing (trust on first use). Later connections must present the same certificate; a changed certificate stops the sync with an error until the user pairs again.
- A node has at most one host it syncs with (one client pairing) and may itself be host for several clients. Three nodes: B and C both pair with A; changes travel B -> A -> C.
- Unpair on the client forgets the host. Unpair on the host revokes the tokens of all its clients.
- Restoring a backup unpairs QSO sync on that node, both ways: its host-side paired clients and its own pairing are forgotten (`qsosync.ForgetPairings`, called from `cmd/nodespot/main.go` after the restore). The nodes pair again. A node that was paired to the restored one gets an error and has to "unpair and pair again". The QSO log merge of a restore is unchanged.
- Finding the host (discovery): while a node shows a pairing code it answers a broadcast on UDP port 8443 with its name and web ports (HTTP and HTTPS), never the code. Nothing is answered when no code is shown. The request is padded to 512 bytes, larger than any answer (at most 400 bytes), so the answer cannot be used to amplify traffic. The other node's card sends the broadcast (`POST /api/qsosync/find`, waits about 1.5 s), lists the nodes that answered (https first, a node's own answer left out) and fills the address when one is clicked. The firewalld service "nodespot" opens UDP 8443 too.
- While a code is shown, the node also lists its own address(es) next to it, to type on the other node: each IPv4 interface address (not loopback, not link-local) with the HTTPS port, or the HTTP port when HTTPS is off.
- Address: what the user types. Without a scheme, `https://` is assumed; without a port on https, 8443 (the default HTTPS port of a node whose web port is not 80). `http://` works too (token and log in clear text on the LAN; the UI says so).

## 3. Data (qso.db migration 2)

- `qsos.uid`: a random 32-hex-character id per QSO, the same on every node; unique. Existing QSOs get one in the migration.
- `qsos.seq` and `qso_tombstones(uid, deleted_at, seq)`: a change counter per node. Every change to a QSO (add, edit, end, grid fill, merge, sync apply, delete) gives it the next number: one more than the largest `seq` in `qsos` and `qso_tombstones` together. Marking QSOs exported does not count as a change (exported_at is local to each node).
- `qso_sync_meta(epoch)`: a random id made when the migration runs. A client whose host's epoch changes (a reinstall) starts its cursors over.
- Deleting a QSO leaves a tombstone (its uid and the deletion time) so the delete travels.
- An ADIF import, a backup merge and the move of the old table give new uids (a backup merge keeps the uid of the file unless that uid is already in the log or deleted here: then it is skipped).

## 4. Exchange

- `GET /api/qsosync/changes?since=N&limit=L` (host, token): finished QSOs and tombstones with `seq > N`, ordered by seq, at most L (default and maximum 500), with `next` (the largest seq returned) and `more`, and the host's `epoch`. QSOs in progress are not sent: ending one is a change, so it is sent then.
- `POST /api/qsosync/changes` (host, token): the client's changes, same shape; the host applies them and answers with counts.
- A sync run on the client: push its changes since `pushCursor` (in pages of 500), then pull the host's since `pullCursor` (pages), applying each page in one transaction, and store both cursors after each page. Every 2 minutes, at "Sync now", and 15 seconds after a QSO changes on the client.
- Changes the client applied from the host get new local seq numbers, so the next push sends them back; the host finds nothing newer and skips them. Harmless and simpler than tracking origins.

## 5. Applying a change (both sides, store.ApplySync)

For a QSO from the other node (validated like any QSO; it must have a uid and an end time):
1. A tombstone here with `deleted_at >= updatedAt`: skipped.
2. A QSO here with the same uid: replaced when the other's `updatedAt` is newer (last edit wins), else skipped.
3. Else the same contact here (`qsolog.SameContact`, the import rule): both become one QSO. Its uid becomes the smaller of the two uids (so both nodes pick the same one), and the fields of the newer of the two are kept.
4. Else added.
An added or replaced QSO keeps the other node's `createdAt` and `updatedAt`. Its export state stays this node's own and is not synced, but both nodes offer every QSO for export: a new QSO comes in never exported here (`exported_at` 0); an edit from the other node sets `exported_at = MIN(exported_at, updatedAt - 1)`, so the QSO is due for export again ("Since last export") even if it was exported here before. A QSO never exported stays never exported. How QRZ.com treats the same QSO uploaded from both nodes is not known yet (section 9, question 4).

For a tombstone: the QSO with that uid is deleted here when its `updated_at <= deleted_at` (an edit made here after the delete wins and the tombstone is dropped); the tombstone is kept.

Times: `updatedAt` comes from each node's clock. The OS keeps time with NTP (chrony or timesyncd, switched under Settings, System, Overview: Network time) and newer-edit-wins relies on it; with clocks far apart, "last edit wins" can pick the wrong edit. At every sync the client measures the other node's clock from the HTTP `Date` header (to about a second): `client.clockSkew` is the other node's clock minus this one's, in seconds. From 10 s apart (either way) `client.clockWarning` tells the user to turn on NTP on both nodes under Settings, System, Overview.

## 6. Security

- The sync endpoints take `Authorization: Bearer <token>` instead of a session and give access to the QSO log only (read changes, apply changes). They are rate limited like the login.
- The pairing endpoint needs a valid code; the code is 100 bits random, single use, 10 minutes, voided after 5 wrong tries.
- The client keeps the token in the settings database (it is in backups). A restore unpairs QSO sync on the restored node, so a token or pairing in a backup does not work on another machine.
- Discovery is unauthenticated: a node on the LAN can answer a find request falsely (a wrong name or address). That is why the code still has to be read from the other node's screen (the answer never holds it) and why the https certificate is pinned at pairing. Only a node that shows a code answers at all, and the padded request keeps the answer from amplifying traffic.
- Request bodies are capped (8 MiB) and every QSO is validated with `Normalize` before it is stored.

## 7. API (session, for the UI)

- `GET /api/qsosync`: status (see the UI and docs/API.md), including `host.addresses` while a code is shown and `client.clockSkew` and `client.clockWarning`.
- `POST /api/qsosync/code`: make a pairing code (replaces an unused one).
- `POST /api/qsosync/find`: look for nodes that show a pairing code: `{"nodes": [{"name", "url", "encrypted"}]}` (about 1.5 s; `500 find_failed`).
- `POST /api/qsosync/connect` `{url, code}`: pair with a host and sync once.
- `POST /api/qsosync/sync`: sync now.
- `DELETE /api/qsosync/host`: forget the host (client side).
- `DELETE /api/qsosync/clients`: revoke all clients (host side).

## 8. UI

Settings > QSO sync: this node's status as client (host address, last sync, counts, last error, Sync now, Unpair) or a form (address, code, Connect; a list of the nodes found that show a code, click one to fill the address); the clock warning when the clocks differ; as host: "Make pairing code" (shows the code, its expiry and this node's address(es) under it) and the list of paired clients with their last contact, with "Unpair all".

## 9. Questions for the owner

Answered and done:

1. Finding the other node: discovery, and the address shown with the code (section 2).
2. Sync interval: 2 minutes (and 15 s after a local change), kept.
3. Time: NTP is relied upon; the clock check warns when the clocks differ (section 5).
5. QSOs in progress wait until they are ended (kept).
6. Restore: a restore unpairs QSO sync (done, section 2).
7. The UI under Settings > Station is fine for now.

Open:

4. QRZ.com: both nodes now offer every QSO for export, so the same QSO can be uploaded from both nodes. How QRZ.com treats that (duplicates?) is not known; the owner will test.
