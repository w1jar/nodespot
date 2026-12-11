// In-memory QSO sync for `npm run dev:mock` (docs/QSO_SYNC.md section 7). Dev only. Every name and address is made up.
type Ctx = {
  m: string; p: string; body: any; user: { username: string } | undefined;
  json: (code: number, body?: unknown) => void; err: (code: number, msg: string, c: string) => void;
};
type Counts = { added: number; updated: number; merged: number; deleted: number; skipped: number };
type Client = { clockSkew: number; clockWarning?: string; url: string; hostName: string; encrypted: boolean; lastSync?: string; lastError?: string; last?: { pushed: Counts; pulled: Counts }; syncing: boolean };
type Peer = { id: string; name: string; pairedAt: string; lastSeen?: string };

let client: Client | null = null;
let code: { code: string; expiresAt: string } | undefined;
let peers: Peer[] = [];
let syncUntil = 0;
const ago = (min: number) => new Date(Date.now() - min * 60e3).toISOString();
const rnd = (n: number) => Math.floor(Math.random() * n);
const B32 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';

// MOCK_QSOSYNC=paired starts as a client, =skew as a client whose peer's clock is 75 s ahead, =host starts with two paired nodes.
const pairedMock: Client = { clockSkew: 0, url: 'https://192.0.2.10:8443', hostName: 'N0CALL hilltop', encrypted: true, lastSync: ago(3), last: { pushed: { added: 2, updated: 0, merged: 0, deleted: 0, skipped: 0 }, pulled: { added: 4, updated: 1, merged: 0, deleted: 1, skipped: 0 } }, syncing: false };
if (process.env.MOCK_QSOSYNC === 'paired') client = pairedMock;
if (process.env.MOCK_QSOSYNC === 'skew') client = { ...pairedMock, clockSkew: 75, clockWarning: "The other node's clock is 1m15s ahead of this one's. When a QSO is edited on both, the newer edit wins by these clocks: turn on Network time (NTP) on both nodes under Settings, System, Overview." };
if (process.env.MOCK_QSOSYNC === 'host') peers = [
  { id: 'c1', name: 'N0CALL shack', pairedAt: ago(60 * 24 * 3), lastSeen: ago(2) },
  { id: 'c2', name: 'N0CALL portable', pairedAt: ago(60 * 5), lastSeen: ago(45) },
];

function view() {
  if (client?.syncing && Date.now() >= syncUntil) {
    client = { ...client, syncing: false, lastSync: new Date().toISOString(), lastError: undefined, last: { pushed: { added: rnd(3), updated: rnd(2), merged: 0, deleted: 0, skipped: 0 }, pulled: { added: rnd(4), updated: rnd(2), merged: rnd(2), deleted: 0, skipped: 0 } } };
  }
  if (code && Date.parse(code.expiresAt) <= Date.now()) code = undefined;
  return { client, host: { ...(code ? { code, addresses: ['https://192.0.2.10:8443'] } : {}), clients: peers } };
}

export function handleQsoSync(c: Ctx): boolean {
  const { m, p } = c;
  if (!p.startsWith('/qsosync')) return false;
  if (p === '/qsosync' && m === 'GET') { c.json(200, view()); return true; }
  if (p === '/qsosync/code' && m === 'POST') {
    let s = ''; for (let i = 0; i < 20; i++) s += B32[rnd(32)];
    code = { code: s, expiresAt: new Date(Date.now() + 10 * 60e3).toISOString() };
    c.json(200, code); return true;
  }
  if (p === '/qsosync/find' && m === 'POST') {
    setTimeout(() => c.json(200, { nodes: [{ name: 'node-b', url: 'https://192.0.2.11:8443', encrypted: true }] }), 1200); return true;
  }
  if (p === '/qsosync/connect' && m === 'POST') {
    const url = String(c.body?.url ?? '').trim(), cd = String(c.body?.code ?? '');
    if (!url) { c.err(400, 'enter the address of the other node', 'bad_request'); return true; }
    if (client) { c.err(400, 'this node is already paired; unpair first', 'bad_request'); return true; }
    if (cd.length < 8) { c.err(400, 'the pairing code is too short', 'bad_request'); return true; }
    if (cd === 'WRONGWRONG') { c.err(502, 'the code is wrong or expired', 'sync_failed'); return true; }
    const full = /^https?:\/\//.test(url) ? url : 'https://' + url;
    client = { clockSkew: 0, url: full, hostName: 'N0CALL hilltop', encrypted: full.startsWith('https://'), syncing: true };
    syncUntil = Date.now() + 3000;
    c.json(200, view()); return true;
  }
  if (p === '/qsosync/sync' && m === 'POST') {
    if (!client) { c.err(400, 'this node is not paired', 'bad_request'); return true; }
    client = { ...client, syncing: true }; syncUntil = Date.now() + 3000;
    c.json(200, view()); return true;
  }
  if (p === '/qsosync/host' && m === 'DELETE') { client = null; c.json(200, view()); return true; }
  if (p === '/qsosync/clients' && m === 'DELETE') { peers = []; c.json(200, view()); return true; }
  return false;
}
