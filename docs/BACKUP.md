# Backup and restore (format 2)

Goal: download one file from a working node, re-image the SD card, install **nodespot**, upload the file, and end up with the same node: the same station and mode settings, the same SA818 channel, the same **nodespot** account, favorites, schedules and settings.

**nodespot** runs its own node (`nodespot-node`, see [NATIVE_NODE.md](NATIVE_NODE.md)), so a backup no longer holds any Asterisk files.

## What a backup contains

| Part | Source | Archive path | Notes |
|---|---|---|---|
| **nodespot** database | `/var/lib/nodespot/nodespot.db` | `nodespot/nodespot.db` | Always. Favorites per mode, schedules, settings, audit log. Snapshot with `VACUUM INTO`. It also holds the password hash of the node's own account, if it has one. A restore does not use it: who can sign in, and who is signed in, stays as it is on the node. |
| QSO log | `/var/lib/nodespot/qso.db` | `nodespot/qso.db` | Always (manifest `parts.qso`). Every QSO, including one in progress. Snapshot with `VACUUM INTO`. Backups made before **nodespot** 1.4.8 have no such file; their QSOs are inside `nodespot/nodespot.db`. |
| **nodespot** config file | `/etc/nodespot/nodespot.conf` | `nodespot/nodespot.conf` | Always. The web port (`listen` in `[server]`) is not restored: the node keeps its own. |
| Node config | `/etc/nodespot/node.json` | `node/node.json` | When present. Station (callsign, radio, IDs, active mode) and the settings of every mode. The remembered targets (`tune.json`) and the remembered BrandMeister static timeslots (`bmstatics.json`, relearned from BrandMeister at the next duplex login) are not part of the backup. Mode passwords are left out unless the person creating the backup asks for them (`parts.secrets`). The MMDVM modem settings (`station.radio.mmdvm`) are included; a restore always sets their `txHold`, so the hat only listens until you press Save in Settings > Radio. |
| K4H818 settings | `/etc/nodespot/k4h818.json` | not included | Not in backups. It only records what the node last programmed into the K4H818 (experimental). The settings themselves are in `node.json` (`station.radio.k4h818`), so a restored node programs the module again when it starts, or from the radio settings. |
| SA818 settings | `/etc/nodespot/sa818.json` | `node/sa818.json` | When present: what the module was last programmed with (its memory cannot be read back). The restore preview shows it. The channel itself is in the station settings (`node.json`). |
| AMBE server settings | `/var/lib/nodespot-ambe/settings.json` | `node/ambe.json` | Only when they differ from what `node.json` gives (the default, or the vocoder settings of nodespot before 1.9), because versions before 1.9 refuse a backup with this file. A restore without it makes them from `node.json`. |
| Update channel | suite in `/etc/apt/sources.list.d/nodespot.list` | manifest `channel` | Recorded and shown in the preview; not changed by a restore. |

**Not included, and named by the page when the restore is done:** the software AMBE vocoder, if a restored mode needs it and the node does not run it. The page has an **Install** button.

**Not included** (listed on the restore page as "set up separately"): network and WiFi, hostname, timezone, SSH keys and OS user accounts, other software, firewall rules other than **nodespot**'s own.

## File format

`nodespot-backup-<hostname>-<YYYYMMDD-HHMM>.tar.gz`, with `manifest.json` first.

`manifest.json`: `format` (2), `created`, `createdBy`, `nodespotVersion`, `hostname`, `timezone`, `arch`, `osId`, `osCodename`, `osName` (from `/etc/os-release`), `callsign`, `channel`, `parts` (`node`, `sa818`, `secrets`, `qso`), `skipped`, and one entry per file: path, type, size, sha256, owner and group name, mode.

- Format 1 (aslcp 2.x, an Asterisk node) is refused with a message that says to set the node up again.
- A format newer than 2 is refused ("update **nodespot** first").

**Encryption is optional.** An unencrypted backup made with passwords holds every network password of the node in plain text, and the backup of a node with its own **nodespot** account holds that account's password hash. Store it like a password, or encrypt it (see [Encrypted backups](#encrypted-backups)).

## Encrypted backups

"Encrypt the backup" on the backup screen encrypts the whole archive with an encryption password that you choose there and type twice. It does not have to be your node password. It needs 8 to 256 characters (`400 bad_encryption_password` otherwise, before anything is built). The file is then `nodespot-backup-<hostname>-<YYYYMMDD-HHMM>.tar.gz.enc` (`application/octet-stream`).

**The backup can only be restored with this password. If you forget it, the backup cannot be opened**: there is no recovery key and no way around it. A restore asks for the encryption password, which is never compared with your node password. Up to **nodespot** 1.9.1 the encryption password was the signed-in user's password: for such a backup, enter the password you signed in to that node with when you made it.

The password is never stored, logged, audited or put into the archive; the audit entry only says `encrypted: true`.

### Format (version 1)

| Offset | Size | Field |
|---|---|---|
| 0 | 7 | magic `NSBKENC` |
| 7 | 1 | version, `1` (ASCII) |
| 8 | 1 | scrypt log2 N (new backups: 15) |
| 9 | 1 | scrypt r (8) |
| 10 | 1 | scrypt p (1) |
| 11 | 16 | random salt |
| 27 | 7 | random nonce prefix |
| 34 | 16 | password check |
| 50 | | encrypted chunks |

- scrypt(password, salt, N, r, p) gives 48 bytes: the first 32 are the AES-256 key, the last 16 the password check stored in the header (so a wrong password is told apart from a damaged file). A reader refuses parameters outside log2 N 10..20, p 1..4 and more than 256 MiB of scrypt memory.
- The gzip archive is cut into 64 KiB chunks, each sealed with AES-256-GCM (16-byte tag). Every chunk but the last is exactly 64 KiB; the last is shorter (empty when the archive is a multiple of 64 KiB). The nonce of chunk *i* is the prefix, *i* as a 32-bit big-endian number, and a last-chunk byte (1 for the last chunk, else 0); the 50-byte header is the additional data of every chunk. A changed header, a changed, swapped, missing or extra chunk, or a file cut short fails the whole restore; nothing is used from a stream that does not end in an authenticated last chunk.
- The file is the archive size plus 50 bytes plus 16 bytes per started 64 KiB (one more chunk when the size is a multiple of 64 KiB). Encryption streams; neither side holds the backup in memory.
- Code: `internal/backupcrypt`. A newer version byte is refused as `backup_too_new`.

## Creating a backup

Settings, System, Backup and restore. The request body is `{"secrets": true|false, "encrypt": true|false, "password": "..."}` (`password`, the encryption password, only with `encrypt`); audited as `backup.create` with `secrets`, `size` and `encrypted`.

1. The server asks the helper (`backup-create`). The helper reads `node.json` (removing the mode passwords unless `secrets` is set) and `sa818.json` and streams a JSON header plus a tar of those parts over its socket.
2. The server adds `nodespot.db` and `qso.db` (each `VACUUM INTO` a temp file in its private data directory) and `nodespot.conf`, writes `manifest.json` first, gzips and streams it to the HTTP response. Size limit 256 MiB.

## Restoring

### Where

- **Fresh install (the main case):** after the first sign-in, "Set up your station" has a tab "Restore from a backup".
- **Running node:** Settings, System, Backup and restore, Restore.

A restore does not ask for the node password: being signed in is enough.

### Steps

1. **Upload and check.** An encrypted backup (it starts with `NSBKENC`) is decrypted first with its encryption password (multipart field `backupPassword`): the page sees this when the file is picked and asks for it ("Enter encryption password"). Without one the server answers `400 backup_password_required`, a wrong one is `403 bad_backup_password`, a damaged or cut file `400 bad_backup`. The decrypted archive then goes through the same steps as an unencrypted one. The server checks the manifest, every sha256, the paths (only the fixed archive paths above), the sizes and the versions. A different architecture or Debian release is a warning only.
2. **Preview** (the helper runs the restore as a dry run first). The page shows the backup (hostname, date, **nodespot** version, callsign), this node, the number of favorites and schedules, the modes that will be set up, the SA818 channel (bandwidth, RX and TX frequency, tones, squelch), which parts are present, warnings and the "set up separately" checklist.
   - Warning codes: `os_release`, `arch`, `skipped_files`, `no_secrets` (the backup has no passwords), `missing_secrets` (modes restored without their password, see below), `no_node` (the backup has no node config).
3. **Apply** (helper `backup-restore`; no request body):
   1. **Restore SA818 settings** (when the backup has them): this node's `sa818.json` is removed and the backup's is not written. It says what the module of the backed-up node was programmed with, not what this node's module has; with a matching file the node would not program the module.
   2. **Restore node settings.** A blank password in the backup is filled from this node's current config. A mode that still lacks a required password keeps its other settings, is named in `missingSecrets` and reports the password missing (it does not start until it is entered); if it was the active mode, the node starts with no active mode. The result is validated before it is written (0600, owned by `nodespot-node`).
   3. **Restore nodespot.conf**, keeping this node's `listen` port.
   4. **Restart the node** (`systemctl restart nodespot-node`).
   5. The server stages `nodespot.db.restore` (and `qso.db.restore`, when the backup has a QSO log) and restarts itself; on start it swaps the database in (the previous one is kept as `nodespot.db.pre-restore`); migrations have run by then, and this node's users and sessions are already in it. Then it merges the QSO log (below).
4. **Result.** After the restart the page reconnects and shows the health check and the checklist. You stay signed in. Enter the passwords of the modes listed in `missingSecrets` again.

### The QSO log is merged, never replaced

The QSO log is its own database, `qso.db`, and a restore does not swap it. After the restart the QSOs of the backup are **merged** into the node's own log:

- QSOs already on the node are kept, including the ones logged since the backup was made.
- A QSO of the backup that is the same contact as one in the log is skipped. The rule is the one of the ADIF import: same call (ignoring case), start in the same minute, same mode family (all DMR networks are one family; AllStar, EchoLink and FM are one) and, when both have a band, the same band.
- The other QSOs are added with their times, including when they were exported. A QSO that you **deleted after making the backup comes back**; delete it again if you do not want it.
- Only one QSO can be in progress. A QSO that was in progress in the backup is added only when none is in progress on the node; otherwise it is left out and counted as skipped.
- The result (added, duplicates, skipped) is written to the log and to the audit entry `backup.restore.qso`. The staged file is removed after the merge; a merge that fails is retried at the next start.
- A backup from **nodespot** 1.4.7 or earlier has its QSOs in a `qsos` table inside `nodespot.db`. After the swap, the move that every upgrade does (below) merges that table into `qso.db` with the same rules.

### Upgrade from nodespot 1.4.7

At the first start of 1.4.8 the QSOs in the `qsos` table of `nodespot.db` are copied into `qso.db` (in one transaction, with the same duplicate rule, so nothing is added twice) and only after that copy is committed the table is dropped. An interrupted start leaves the table in place and the next start finishes the move. Fresh installs have no such table.

## Hardware notes

- The node keeps its node numbers and passwords, so the old SD card must not be running at the same time (registration would flap between the two).
- The channel in the restored station settings is programmed into the SA818 when the node starts after the restore; the radio tune page can program it again.

## Security

- Only for signed-in users (session and CSRF header); the node password is not asked again. Every backup and restore is audited.
- Mode passwords are only in the file when asked for; the download dialog says so.
- The helper validates the archive again itself (paths, types, sizes, sha256 from the manifest, the node config with the node's own validation) and writes only to the fixed destinations above; it never trusts the server's check.
- Optional encryption with a password of its own (scrypt and AES-256-GCM, see above); the password is never kept.
- Upload size limit 256 MiB (for the archive; an encrypted file may be larger by its overhead); a decompression limit (total size from the manifest, checked while extracting) guards against archive bombs.
