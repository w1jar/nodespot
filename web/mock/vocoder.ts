// The AMBE server and the vocoder install for `npm run dev:mock`: the /api/ambe routes, GET /api/vocoder and POST /api/vocoder/install. Dev only.
// MOCK_AMBE_ONLY=1 starts as a machine that is only an AMBE server; MOCK_AMBE=usb has two sticks, MOCK_AMBE=none no vocoder; MOCK_AMBE_DOWN=1: the server does not run; MOCK_CHIP=1: a chip codes a call.
import type { AmbeSettings, AmbeStatus } from '../src/lib/types.ts';
import { fitPorts, portsOf } from '../src/lib/ambe.ts';
type Ctx = {
  extra?: () => string[]; m: string; p: string; user: { username: string } | undefined;
  json: (code: number, body?: unknown) => void; err: (code: number, msg: string, c: string) => void;
};

/** The modes whose network carries AMBE voice. */
export const AMBE_MODES = ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn'];

// MOCK_NOVOC=1: it is not installed.
let installed = !process.env.MOCK_NOVOC;
let job: '' | 'running' | 'done' = '';
let doneAt = 0;
let startedAt = '';

function status(c: { extra?: () => string[] }) {
  if (job === 'running' && Date.now() >= doneAt) { job = 'done'; installed = true; }
  return { installed, active: installed, needed: [...AMBE_MODES, ...(c.extra?.() ?? [])], supported: true, ...(job ? { job } : {}), ...(job === 'running' ? { jobStarted: startedAt, jobLog: 'Get:1 http://192.0.2.1/debian stable InRelease' } : {}) };
}

export function handleVocoder(c: Ctx): boolean {
  const { m, p } = c;
  if (p !== '/vocoder' && p !== '/vocoder/install') return false;
  if (p === '/vocoder' && m === 'GET') { c.json(200, status(c)); return true; }
  if (p === '/vocoder/install' && m === 'POST') {
    if (installed) { c.json(200, status(c)); return true; }
    if (job !== 'running') { job = 'running'; startedAt = new Date().toISOString(); doneAt = Date.now() + 3000; }
    c.json(202, status(c));
    return true;
  }
  return false;
}

// ---- This machine's AMBE server: made-up serial ports, and encoders that work.
const STICK1 = '/dev/serial/by-id/usb-FTDI_FT230X_Basic_UART_DEMO0001-if00-port0', STICK3 = '/dev/serial/by-id/usb-DVSI_DVstick-33_DEMO0002-if00-port0';
const devices = [
  { path: '/dev/ttyAMA0', name: 'ttyAMA0', stick: false },
  { path: STICK1, name: 'usb-FTDI_FT230X_Basic_UART_DEMO0001-if00-port0 (ttyUSB0)', stick: true },
  { path: STICK3, name: 'usb-DVSI_DVstick-33_DEMO0002-if00-port0 (ttyUSB1)', stick: true },
];
export const ambeMachine = { only: process.env.MOCK_AMBE_ONLY === '1' };
let ambe: AmbeSettings = process.env.MOCK_AMBE === 'usb'
  ? { idle: 10, encoders: [{ name: 'Stick 1', type: 'stick', port: 2460, device: STICK1 }, { name: 'Stick 2', type: 'stick', port: 2461, device: STICK3, baud: 921600 }] }
  : { idle: 10, encoders: process.env.MOCK_AMBE === 'none' ? [] : [1, 2].map((n) => ({ name: `Vocoder ${n}`, type: 'software', port: 2459 + n })) };

const fit = (s: AmbeSettings): AmbeSettings => ({ ...s, encoders: fitPorts(s.encoders, undefined, (e) => (e.device === STICK3 ? 3 : 1)) });
ambe = fit(ambe);

/** What the node of this machine uses (node.vocoder), by the station settings; as Engine.encoderPlaces. */
export function nodeVocoder(adv: Record<string, any>, twoSlots: boolean) {
  const chip = 'AMBE3000R', version = 'V120.E100.XXXX.C106.G514.R009.B0010411.C0020208';
  const all = ambe.encoders.flatMap(portsOf), ch = [...new Set(all)];
  const two2 = adv.vocoder2 === 'local' || adv.vocoder2 === 'server';
  if (adv.vocoder === 'none' && !(twoSlots && two2)) return { none: true, down: true, noVocoder: true, ...(twoSlots ? { twoSlots } : {}) };
  const host = String(adv.ambeServer ?? ''), first = host.includes(':') ? host : `${host}:2460`;
  const there = (port?: number) => ({ kind: 'server', where: port ? first.replace(/:\d+$/, `:${port}`) : first, chip, version });
  const at = (p: number) => {
    const e = ambe.encoders.find((x) => portsOf(x).includes(p)), stick = e?.type === 'stick';
    return { ...(stick ? { kind: 'usb' } : {}), where: `127.0.0.1:${p}`, ...(e && (installed || stick) ? { chip, version } : { down: true }) };
  };
  const extra = { ...(process.env.MOCK_CHIP ? { chipOn: [0] } : {}), ...(adv.noVocoder ? { noVocoder: true } : {}), ...(twoSlots ? { twoSlots } : {}) };
  const remote = adv.vocoder === 'server', p1 = adv.ambeLocal || ch[0] || 0, other = ch.find((p) => p !== p1);
  const one: { where?: string; [k: string]: unknown } = adv.vocoder === 'none' ? { kind: 'none' } : remote ? there() : p1 ? at(p1) : { down: true };
  const two = adv.vocoder2 === 'same' ? undefined : adv.vocoder2 === 'none' ? { kind: 'none', where: '' } : adv.vocoder2 === 'server' || (!adv.vocoder2 && remote) ? (adv.ambeServer2 ? { ...there(), where: String(adv.ambeServer2) } : there(adv.ambePort2))
    : adv.vocoder2 === 'local' ? at(adv.ambeLocal2) : other ? at(other) : undefined;
  return { ...one, ...(twoSlots && two && two.where !== one.where ? { second: two } : {}), ...(!remote && adv.vocoder !== 'none' && !all.includes(p1) ? { none: true } : {}), ...extra };
}

function ambeStatus(mmdvm: boolean): AmbeStatus {
  const uses: Record<string, string> = mmdvm && !ambeMachine.only ? { '/dev/ttyAMA0': 'the MMDVM modem' } : {};
  if (process.env.MOCK_AMBE_DOWN === '1') return { running: false, ambeOnly: ambeMachine.only, uses: {} };
  const encoders = ambe.encoders.flatMap((e) => {
    const software = e.type === 'software', ports = portsOf(e), channels = ports.length;
    const problem = software && !installed ? 'the software vocoder is not installed' : !software && !devices.some((d) => d.path === e.device && d.stick) && e.device !== 'auto' ? 'no AMBE stick answers on this port' : '';
    return Array.from({ length: channels }, (_, i) => {
      const port = ports[i]!, inUse = !problem && !ambeMachine.only && i === 0 && port === 2460;
      return { name: e.name, channel: i + 1, channels, port, software, ready: !problem, problem, device: e.device ?? '', chip: problem ? '' : e.device === STICK1 ? 'AMBE3000F V121.E100.XXXX.C110.G514.R014.A0030608.C0020208' : 'AMBE3000R',
        client: inUse ? '127.0.0.1:40123' : '', since: inUse ? 60000 : 0, quiet: inUse ? 500 : 0, inUse, rate: 'DMR', refused: false, encoded: 0, decoded: 0 };
    });
  });
  return { running: true, ambeOnly: ambeMachine.only, uses, version: '1.9.0', uptime: 93600, settings: ambe, encoders, dropped: 0, software: installed, devices, mayFind: ambeMachine.only, log: [] };
}

export function handleAmbe(c: Ctx & { body: any; mmdvm: boolean; changed: () => void }): boolean {
  const { m, p } = c;
  if (p !== '/ambe' && p !== '/ambe/only') return false;
  const answer = () => c.json(200, ambeStatus(c.mmdvm));
  if (p === '/ambe' && m === 'GET') { status(c); answer(); return true; } // status() ends a finished install
  if (p === '/ambe' && m === 'PUT') {
    const s = c.body as AmbeSettings;
    const names = s.encoders.map((e) => e.name.trim());
    const bad = !(s.idle >= 1 && s.idle <= 3600) ? 'the idle time must be 1 to 3600 seconds'
      : s.encoders.length > 16 ? 'there can be at most 16 vocoders'
        : names.some((n, i) => !n || names.indexOf(n) !== i) ? 'two vocoders have the same name, or one has none'
          : s.encoders.find((e) => e.port < 1024 || e.port > 65535) ? 'the UDP port must be 1024 to 65535'
            : s.encoders.find((e) => e.type === 'stick' && !e.device) ? '"" is not a serial port' : '';
    if (bad) { c.err(400, bad, 'bad_request'); return true; }
    ambe = fit(s); c.changed(); answer(); return true;
  }
  if (p === '/ambe/only' && m === 'PUT') {
    ambeMachine.only = !!c.body.on;
    c.changed(); answer(); return true;
  }
  return false;
}
