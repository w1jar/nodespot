# QSO log sync between nodes

Status: first version on `try/qso-sync` (2026-12-11), built without a design review at the owner's request ("just implement it, we will amend later"). Open questions are in section 9.

## 1. Goal

Two (or more) nodes on the same network keep one QSO log: a QSO logged, edited or deleted on one node appears on the other within a few minutes. No server outside the nodes; nothing on nodespot.link.

## 2. Roles and pairing

- **Host**: the node that makes a pairing code (Settings > QSO sync > "Make pairing code"). The code is random (20 characters base32, shown in groups of 4), valid 10 minutes, single use, kept in memory only (a restart forgets it). Five wrong codes in a row void it.
- **Client**: the node where the user enters the host's address and the code. The client does all the work: it pushes its own changes to the host and pulls the host's changes. The host only answers.
- Pairing: the client calls `POST /api/qsosync/pair` on the host with the code and its own name. The host answers with a long-lived token (32 random bytes, hex) and its own name; it stores only the SHA-256 of the token. The client stores the token, the host URL and (for HTTPS) the SHA-256 fingerprint of the host's certificate, taken at pairing (trust on first use). Later connections must present the same certificate; a changed certificate stops the sync with an error until the user pairs again.
- A node has at most one host it syncs with (one client pairing) and may itself be host for several clients. Three nodes: B and C both pair with A; changes travel B -> A -> C.
- Unpair on the client forgets the host. Unpair on the host revokes the tokens of all its clients.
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
An added or replaced QSO keeps the other node's `createdAt` and `updatedAt` and counts as exported here (`exported_at = updatedAt`): "Since last export" offers a QSO only on the node where it was logged or last edited, so QRZ gets it once.

For a tombstone: the QSO with that uid is deleted here when its `updated_at <= deleted_at` (an edit made here after the delete wins and the tombstone is dropped); the tombstone is kept.

Times: `updatedAt` comes from each node's clock. Nodes use NTP; with clocks far apart, "last edit wins" can pick the wrong edit.

## 6. Security

- The sync endpoints take `Authorization: Bearer <token>` instead of a session and give access to the QSO log only (read changes, apply changes). They are rate limited like the login.
- The pairing endpoint needs a valid code; the code is 100 bits random, single use, 10 minutes, voided after 5 wrong tries.
- The client keeps the token in the settings database (it is in backups; restoring a backup on another machine makes that machine the client).
- Request bodies are capped (8 MiB) and every QSO is validated with `Normalize` before it is stored.

## 7. API (session, for the UI)

- `GET /api/qsosync`: status (see the UI and docs/API.md).
- `POST /api/qsosync/code`: make a pairing code (replaces an unused one).
- `POST /api/qsosync/connect` `{url, code}`: pair with a host and sync once.
- `POST /api/qsosync/sync`: sync now.
- `DELETE /api/qsosync/host`: forget the host (client side).
- `DELETE /api/qsosync/clients`: revoke all clients (host side).

## 8. UI

Settings > QSO sync: this node's status as client (host address, last sync, counts, last error, Sync now, Unpair) or a form (address, code, Connect); as host: "Make pairing code" (shows the code and its expiry) and the list of paired clients with their last contact, with "Unpair all".

## 9. Open questions (for the owner)

1. Default address: no scheme means `https://` and port 8443. Should the form instead offer the nodes it can find on the network (mDNS `hostname.local`)?
2. Sync interval 2 minutes (and 15 s after a local change). Fine, or should the host also notify the client?
3. Conflicts: last edit wins by the nodes' clocks. Acceptable?
4. QRZ: a synced QSO counts as exported on the receiving node. Is that the wanted rule (each QSO uploaded from the node where it was logged)?
5. Should the QSO in progress (open) sync too? Now only ended QSOs travel.
6. Pairing is per node pair; a token in a restored backup keeps working on the new machine. Acceptable?
7. The UI is under Settings > Station > QSO sync. Is that the right place, or should it be under the QSO log?
