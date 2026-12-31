// In-memory web port of nodespot for `npm run dev:mock` (docs/API.md "Web port"). Dev only.
type Ctx = {
  m: string; p: string; url: URL; body: any; user: { username: string } | undefined;
  json: (code: number, body?: unknown) => void; err: (code: number, msg: string, c: string) => void;
};

let port = 8080;
let pending = false;

function webPort() {
  return {
    available: true, listen: ':' + port, port, on80: port === 80, canMove: port !== 80,
    reason: port === 80 ? 'already' : '', dropIn: port === 80, previous: ':8080', backPort: 8080,
    ...(pending ? { pending: { deadline: new Date(Date.now() + 60e3).toISOString(), seconds: 60 } } : {}),
  };
}

let httpsOn = true;
export const webPtt = () => pttOn;
let pttOn = process.env.MOCK_PTT === '1'; // Push-to-talk from the browser: off until switched on (MOCK_PTT=1 starts on)

function https(host: string) {
  return {
    enabled: httpsOn, running: httpsOn, listen: ':8443', port: 8443, url: httpsOn ? `https://${host}:8443/` : '',
    ...(httpsOn ? { cert: { source: 'self-signed', names: ['nodespot', 'nodespot.local', 'localhost'], ips: ['127.0.0.1', '192.0.2.10', '::1'],
      notBefore: '2026-12-10T12:00:00Z', notAfter: '2036-12-07T12:00:00Z',
      sha256: 'AB:12:CD:34:EF:56:AB:12:CD:34:EF:56:AB:12:CD:34:EF:56:AB:12:CD:34:EF:56:AB:12:CD:34:EF:56:AB:12' } } : {}),
  };
}

export function handleSvc(c: Ctx): boolean {
  const { m, p } = c;
  if (p === '/audio/ptt') {
    if (m === 'GET') { c.json(200, { enabled: pttOn }); return true; }
    if (m === 'PUT') {
      if (typeof c.body?.enabled !== 'boolean') { c.err(400, 'enabled (true or false) is required', 'bad_request'); return true; }
      pttOn = c.body.enabled; c.json(200, { enabled: pttOn }); return true;
    }
    return false;
  }
  if (p === '/system/https') {
    const host = 'nodespot.local'; // a fixed placeholder name (the mock is reached as localhost)
    if (m === 'GET') { c.json(200, https(host)); return true; }
    if (m === 'PUT') {
      if (typeof c.body?.enabled !== 'boolean') { c.err(400, 'enabled (true or false) is required', 'bad_request'); return true; }
      httpsOn = c.body.enabled; c.json(200, https(host)); return true;
    }
    return false;
  }
  if (p !== '/system/web-port') return false;
  if (m === 'GET') { c.json(200, webPort()); return true; }
  if (m === 'PUT') {
    const a = c.body?.action;
    if (a === 'move') {
      if (port === 80) { c.err(409, 'nodespot already uses port 80', 'already_port80'); return true; }
      port = 80; pending = true;
    } else if (a === 'back') {
      if (port !== 80) { c.err(409, 'nodespot is not on port 80', 'not_port80'); return true; }
      port = 8080; pending = false;
    } else if (a === 'confirm') pending = false;
    else { c.err(400, 'action must be move, back or confirm', 'bad_request'); return true; }
    c.json(200, webPort()); return true;
  }
  return false;
}
