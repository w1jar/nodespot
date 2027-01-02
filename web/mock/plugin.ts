// In-memory implementation of docs/API.md for `npm run dev:mock`. Dev only; never part of the build.
// One node, one radio, one active mode. Every callsign, ID, host and number is a placeholder.
import type { Plugin } from 'vite';
import type { IncomingMessage, ServerResponse } from 'node:http';
import { handleBackup, downUntil } from './backup.ts';
import { createSchedules } from './schedules.ts';
import { handleSystem } from './system.ts';
import { webPtt } from './system_svc.ts';
import { handleWifi } from './wifi.ts';
import { firstRunAction, firstRunNow } from './firstrun.ts';
import { handleQso } from './qso.ts';
import { AMBE_MODES, ambeMachine, handleAmbe, handleVocoder, nodeVocoder } from './vocoder.ts';

type Info = { node: string; callsign: string; description: string; location: string };
const places = ['Exampleton, ST', 'Sampleburg, ST', 'Testville, ST', 'Demoton, ST', 'Mockville, ST'];
const descs = ['Hub', 'Repeater 146.520', 'Simplex node', 'Net control', 'Club repeater', 'Linked UHF'];
const NODES: Info[] = ['2000', '1997', '1998', '2001', '2002', '1999'].map((node, i) => ({ node, callsign: 'TEST' + String(i + 1).padStart(2, '0'), description: `${descs[i % descs.length]} (fake)`, location: places[i % places.length] }));
const byNode = new Map(NODES.map((n) => [n.node, n]));
const allstarInfo = (n: string) => byNode.get(n) ?? null;

// ---- Modes. Fields are what the settings forms draw; secrets are never returned, only whether they are set.
type Field = { key: string; label: string; kind: 'text' | 'number' | 'password' | 'bool' | 'select' | 'list'; required?: boolean; secret?: boolean; default?: string; options?: string[]; optionLabels?: Record<string, string>; help?: string; advanced?: boolean; hatOnly?: boolean; stationDefault?: 'callsign' | 'dmrId' | 'nxdnId'; stationSuffix?: string; stationSuffixFrom?: string; hostList?: 'bm' | 'dmr-other' | 'ipsc3-masters'; writeOnly?: boolean };
interface ModeDef { name: string; title: string; targetLabel: string; targetHelp: string; needsHost?: boolean; experimental?: boolean; fields: Field[]; targets: string[] }
const cs = (suffix?: string, required = true): Field => ({ key: 'callsign', label: suffix ? 'EchoLink callsign' : 'Callsign', kind: 'text', required, stationDefault: 'callsign', ...(suffix ? { stationSuffix: suffix, stationSuffixFrom: 'nodetype' } : {}), ...(required ? {} : { advanced: true }) });
const pw = (key: string, label: string, required = true): Field => ({ key, label, kind: 'password', secret: true, required });
const MODES: ModeDef[] = [
  { name: 'allstar', title: 'ASL', targetLabel: 'Node number', targetHelp: 'An ASL node number, for example 2000.', targets: ['2000', '1997', '1998'],
    fields: [{ key: 'node', label: 'Node number', kind: 'text', required: true, default: '1999' }, pw('password', 'Node password'), { key: 'register_always', label: 'Keep ASL registration active even when the mode is turned off', kind: 'bool', default: 'true', help: 'Warning: several nodes registering the same node number conflict, and AllStarLink sends incoming links to whichever registered last. Always use different node numbers (or NNX) on different nodespot instances.' }, { key: 'server', label: 'Registration server', kind: 'text', advanced: true, default: 'register.example.net' }, { key: 'opus', label: 'Opus audio (48 kHz)', kind: 'bool', advanced: true, default: 'true', help: 'Better sound with nodes that support it. Other nodes get the usual µ-law.' }] },
  { name: 'echolink', title: 'EchoLink', targetLabel: 'Callsign or node', targetHelp: 'An EchoLink node number or callsign with -L or -R.', targets: ['N1CALL-L', '123456'],
    fields: [{ key: 'nodetype', label: 'Node type', kind: 'select', default: 'Simplex link (-L)', options: ['Simplex link (-L)', 'Repeater (-R)'], help: 'A node with a radio logs in as CALLSIGN-L (simplex link) or CALLSIGN-R (repeater).' }, cs('-L'), pw('password', 'EchoLink password'), { key: 'location', label: 'Location text', kind: 'text', advanced: true }] },
  { name: 'bm', title: 'BrandMeister', targetLabel: 'Talkgroup', targetHelp: 'A talkgroup number, for example 91.', targets: ['91', '3100', '9'],
    fields: [{ key: 'id', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }, pw('password', 'Hotspot security password'), { key: 'address', label: 'Master server', kind: 'text', required: true, hostList: 'bm', help: 'The BrandMeister master closest to you. Port 54006 unless you type host:port.' }] },
  { name: 'tgif', title: 'TGIF', targetLabel: 'Talkgroup', targetHelp: 'A TGIF talkgroup number.', targets: ['31665', '9'],
    fields: [{ key: 'id', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }, pw('password', 'Hotspot password')] },
  { name: 'beacon', title: 'Beacon', targetLabel: 'Room', targetHelp: 'A Beacon (QSO One) room number, such as 38306 for Worldwide. Room numbers are listed at qso1.net/guides/beacon-rooms. 4000 stops Beacon sending.', targets: ['38306', '38305'],
    fields: [{ key: 'id', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }, { ...pw('password', 'Password'), writeOnly: true, help: 'The password shown under My hotspots on qso1.net, next to the server address. Use one hotspot key per node. The password is never shown again here; a backup holds it only when made with passwords included.' },
      { key: 'address', label: 'Server address', kind: 'text', required: true, help: 'The server address shown under My hotspots on qso1.net after you press No install (openSPOT) and save your DMR ID (the host name only; the port goes below).' },
      { key: 'port', label: 'Server port', kind: 'number', required: true, default: '62031', help: 'The server port shown under My hotspots on qso1.net. Usually 62031.' } ] },
  { name: 'dmr', title: 'DMR (other master)', targetLabel: 'Talkgroup', targetHelp: 'A talkgroup on the master you set up.', targets: ['9', '1'],
    fields: [{ key: 'id', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }, { key: 'address', label: 'Master server', kind: 'text', required: true, hostList: 'dmr-other', help: 'A Homebrew (MMDVM) master, host or host:port (port 62031 when none is given).' }, pw('password', 'Master password', false)] },
  { name: 'ysf', title: 'YSF', targetLabel: 'Reflector', targetHelp: 'A YSF reflector.', needsHost: true, targets: ['YSF-TEST'],
    fields: [cs(), { key: 'suffix', label: 'Suffix', kind: 'text', advanced: true }] },
  { name: 'p25', title: 'P25', targetLabel: 'Talkgroup', targetHelp: 'A P25 reflector talkgroup.', needsHost: true, targets: ['10100'],
    fields: [cs(), { key: 'id', label: 'DMR ID', kind: 'number', required: true, stationDefault: 'dmrId' }] },
  { name: 'nxdn', title: 'NXDN', targetLabel: 'Talkgroup', targetHelp: 'An NXDN reflector talkgroup.', needsHost: true, targets: ['65000'],
    fields: [cs(), { key: 'id', label: 'NXDN ID', kind: 'number', required: true, stationDefault: 'nxdnId' }] },
  { name: 'echotest', title: 'Parrot', targetLabel: 'Target', targetHelp: 'The parrot has no target.', targets: [],
    fields: [{ key: 'codec', label: 'Codec', kind: 'select', options: ['plain', 'ambe', 'imbe', 'codec2', 'gsm', 'ulaw'], default: 'plain', help: 'What the recording goes through before it is played back. Plain is the radio audio unchanged; ambe needs the vocoder.' },
      { key: 'playback_delay_ms', label: 'Playback delay (ms)', kind: 'number', advanced: true, default: '1000' }] },
  { name: 'm17', title: 'M17', targetLabel: 'Reflector and module', targetHelp: 'A reflector and module, for example M17-XXX C.', needsHost: true, targets: ['M17-XXX C'],
    fields: [cs(), { key: 'module', label: 'Module', kind: 'select', options: ['A', 'B', 'C', 'D'], default: 'C' }] },
  { name: 'dstar', title: 'D-Star', targetLabel: 'Reflector', targetHelp: 'A reflector and module, such as "REF001 C", "XRF757 A" or "DCS001 C": REF (DPlus), XRF and XLX (DExtra) and DCS reflectors.', needsHost: true, targets: ['XRF757 A'],
    fields: [cs(), { key: 'node_module', label: 'Node module', kind: 'select', options: ['A', 'B', 'C', 'D'], default: 'B', advanced: true }, { key: 'caller_text', label: 'Show caller names on the radio', kind: 'bool', default: 'true', hatOnly: true, help: "For a D-Star radio on a hat in D-Star mode. The radio shows the caller's first name with the state or province (US and Canada) or the country, as the call's message. It takes the place of the caller's own message; a caller who is not in the lists keeps theirs." }] },
];
const ambeNeeded = (d: ModeDef) => AMBE_MODES.includes(d.name) || (d.name === 'echotest' && (values.echotest?.codec ?? 'plain').toLowerCase() === 'ambe');
const defOf = (n: string) => MODES.find((m) => m.name === n);
const values: Record<string, Record<string, string>> = {
  allstar: { node: '1999', server: 'register.example.net' }, bm: { id: '1234567', address: 'bm-master2.example.net' },
};
const secrets: Record<string, Record<string, boolean>> = { allstar: { password: true }, bm: { password: true }, echolink: { password: true } };
// The station value a field falls back to ("" when the station has none).
const stationVal = (f: Field) => (f.stationDefault && station[f.stationDefault] ? String(station[f.stationDefault]) : '');
// The required fields with no value of their own, no default and no station fallback.
const missingOf = (m: ModeDef) => m.fields.filter((f) => f.required && !(f.secret ? secrets[m.name]?.[f.key] : (values[m.name]?.[f.key] ?? f.default ?? '') !== '') && !stationVal(f));
const isConfigured = (m: ModeDef) => missingOf(m).length === 0;
// What each mode remembers: the last target, or an explicit unlink. It is reconnected when the mode becomes active.
let dialPlan: Record<string, any> = {};
const tunes: Record<string, { target?: string; unlinked?: boolean; slot?: number }> = { bm: { target: '91' } };
// MOCK_BEACON=1: Beacon is set up (made-up server and key) and remembers room 38306, for the manual's picture of the Beacon tuner.
if (process.env.MOCK_BEACON) {
  values.beacon = { id: '1234567', address: 'beacon.example.net' };
  secrets.beacon = { password: true };
  tunes.beacon = { target: '38306' };
}
// MOCK_HAT=1: a duplex MMDVM hat on BrandMeister (Homebrew), the scenario for the README shot of both timeslots. BrandMeister is the
// active mode, TG 91 is static on TS1 and TG 93 dynamic on TS2, favorites are TGs 91-98, and N1CALL is talking on TS2 all the time.
// MOCK_NOVOC=1: the software vocoder is not installed: the speaker button shows its warning and install popover, and on an analog radio the Dashboard its notice.
// MOCK_SPLIT=1: the same hat in Split timeslots: each slot runs its own mode (TS1 empty, TS2 BrandMeister on TG 93; the legacy fields mirror TS2).
const split = process.env.MOCK_SPLIT === '1';
const hat = process.env.MOCK_HAT === '1' || split;
const hatSlots = [{ slot: 1, tg: '91', kind: 'static' as const }, { slot: 2, tg: '93', kind: 'dynamic' as const }];
// MOCK_BM_STATICS=1:3181,1:3125,2:8804 (with MOCK_HAT=1): these statics (slot:talkgroup) in place of TG 91 on TS1, for the pictures of the static pills.
const bmStatics = (process.env.MOCK_BM_STATICS ?? '').split(',').filter(Boolean).map((x) => { const [sl, tg] = x.split(':'); return { slot: +sl, talkgroup: +tg, kind: 'static' as const }; });
if (hat) tunes.bm = { target: '93', slot: 2 };
// Duplex: the talkgroup linked on each slot now (TS1 static, TS2 dynamic). Disconnect on TS2 clears it; a connect with a slot sets it.
const dup: Record<number, string> = { 1: '91', 2: '93' };
if (process.env.MOCK_BM_STATICS) dup[1] = ''; // nothing tuned on TS1: the tile lists its statics
// How the hat's DMR radio reaches the other modes (ModeInfo.radio); with it the mode buttons carry no "RF calls not passed" chip.
const HAT_RADIO: Record<string, string> = { allstar: 'DMR, via vocoder', echolink: 'DMR, via vocoder', p25: 'DMR, transcoded', m17: 'DMR, transcoded', ysf: 'DMR, repacked', nxdn: 'DMR, repacked', echotest: 'DMR, repacked' };
// With the MMDVM hat the DMR networks run on both slots: a target has a timeslot (TS1 or TS2, TS2 by default).
// As the node does: in Split each mode logs in as a simplex hotspot on its one timeslot, so no mode has both slots.
const bothSlots = (name: string) => !split && station.radio.preset === 'mmdvm' && ['bm', 'tgif', 'dmr'].includes(name);

type HostRow = { value: string; name: string; detail?: string; address: string; port: number; password?: string; aliases?: string[] };
// MOCK_NO_HOSTLISTS=1: nothing downloaded yet (the pickers show their notes, the refresh fills the lists in).
let hostListsLoaded = process.env.MOCK_NO_HOSTLISTS !== '1';
let hostListsNext = 0;
const HOSTS_ALL: Record<string, HostRow[]> = {
  bm: [{ value: 'bm-master1.example.net', name: '2001 – Test Land', address: 'bm-master1.example.net', port: 0 }, { value: 'bm-master2.example.net', name: '3104 – United States', address: 'bm-master2.example.net', port: 0 }, { value: 'bm-master3.example.net', name: '3102 – Example Region', address: 'bm-master3.example.net', port: 0 }].sort((a, b) => parseInt(a.name) - parseInt(b.name)),
  'dmr-other': [{ value: '192.0.2.10', name: 'Test master', address: '192.0.2.10', port: 62031, password: 'passw0rd' }, { value: 'dmr2.example.net', name: 'Second master', detail: 'ID 1234', address: 'dmr2.example.net', port: 55555, password: 'secret' }],
  'ipsc3-masters': [{ value: 'ipsc3.example.net:55555', name: 'IPSC3 Example', address: 'ipsc3.example.net', port: 55555, aliases: ['192.0.2.46'] }, { value: 'ipsc3-us.example.net', name: 'IPSC3 US Example', address: 'ipsc3-us.example.net', port: 0, aliases: ['192.0.2.48'] }],
  ysf: [{ value: 'YSF-TEST', name: 'Test reflector', detail: 'Placeholder', address: 'ysf1.example.net', port: 42000 }, { value: 'YSF-DEMO', name: 'Demo reflector', address: 'ysf2.example.net', port: 42000 }],
  p25: [{ value: '10100', name: 'Test talkgroup', address: 'p25.example.net', port: 41000 }],
  nxdn: [{ value: '65000', name: 'Test talkgroup', address: 'nxdn.example.net', port: 41400 }],
  beacontg: [{ value: '38001', name: 'Echo', address: '', port: 0 }, { value: '38305', name: 'Ragchew', address: '', port: 0 }, { value: '38306', name: 'Worldwide', address: '', port: 0 }, { value: '38401', name: 'Example Net', detail: 'Testland', address: '', port: 0 }, { value: '38402', name: 'Demo Room', detail: 'Testland > Demo County', address: '', port: 0 }, { value: '38403', name: 'Night Owls', address: '', port: 0 }],
  dplus: [{ value: 'REF001', name: '', address: '192.0.2.61', port: 0 }, { value: 'REF050', name: '', address: '192.0.2.50', port: 0 }],
  dextra: [{ value: 'XRF757', name: 'Testland, Example Digital Group', address: '192.0.2.57', port: 0 }, { value: 'XRF012', name: '', address: '192.0.2.12', port: 0 }],
  dcs: [{ value: 'DCS001', name: '', address: '192.0.2.101', port: 0 }, { value: 'XLX307', name: 'Testland, Demo County - multiprotocol reflector of the…', detail: 'Testland, Demo County - multiprotocol reflector of the Example Radio Club', address: '192.0.2.37', port: 0 }],
  m17: [{ value: 'M17-XXX C', name: 'Test reflector', address: 'm17.example.net', port: 17000 }, { value: 'M17-YYY A', name: 'Second reflector', address: 'm17b.example.net', port: 17000 }],
};
const HOSTS = new Proxy(HOSTS_ALL, { get: (t, k: string) => (hostListsLoaded ? t[k] : undefined) });
const hostListsStatus = () => {
  const at = hostListsLoaded ? '2026-11-26T06:12:00Z' : '';
  const row = (n: number) => (hostListsLoaded ? { entries: n, updated: at, checked: at } : { entries: 0, error: 'download failed: HTTP 503' });
  return {
    lists: { dmr: row(HOSTS_ALL.bm.length + HOSTS_ALL['dmr-other'].length + 1), ysf: row(HOSTS_ALL.ysf.length), p25: row(HOSTS_ALL.p25.length), nxdn: row(HOSTS_ALL.nxdn.length), m17: row(HOSTS_ALL.m17.length), dplus: row(HOSTS_ALL.dplus.length), dextra: row(HOSTS_ALL.dextra.length), dcs: row(HOSTS_ALL.dcs.length), beacontg: row(HOSTS_ALL.beacontg.length), xlxnames: row(2) },
    ...(hostListsNext > Date.now() ? { nextManual: new Date(hostListsNext).toISOString() } : {}),
    nodelist: { count: 21870, updated: '2026-11-26T04:30:00Z', source: 'download', error: null },
  };
};

// ---- Station and node state.
const station: Record<string, any> & { callsign: string; radio: Record<string, any>; id: Record<string, any>; advanced: Record<string, any> } = { callsign: 'N0CALL', dmrId: 1234567, radio: { frequencyMHz: 146.52, tone: '100.0', squelch: 4, narrow: false, rxVolume: 0.6, txVolume: 0.55, preset: hat ? 'mmdvm' : '', sa818Port: '/dev/ttyUSB0' }, id: { enabled: true, intervalS: 600, wpm: 20, pitchHz: 800, levelDb: -12 }, advanced: { hangMs: 600, modeAgc: true } };
// What the SA818 was last programmed with; unknown until the Program button is used or a module value is saved.
type ProgFilters = { emphasis: boolean; highPass: boolean; lowPass: boolean; at: string };
let programmedFilters = null as ProgFilters | null;
let programmedSA818 = null as { squelch: number; volume: number; tail?: boolean; filters: ProgFilters; at: string } | null;
// Like the node: sends the configured channel squelch, volume (unset: 8), tail (unset: nothing) and filters (unset: emphasis
// off, high-pass and low-pass on), and remembers them.
function programSA818() {
  const r = station.radio, f = r.sa818Filter ?? {};
  const pf: ProgFilters = { emphasis: f.emphasis === true, highPass: f.highPass !== false, lowPass: f.lowPass !== false && !(r.fmAudioHz && !r.narrow), at: iso(now()) };
  programmedFilters = pf;
  programmedSA818 = { squelch: r.squelch ?? 4, volume: r.sa818Volume ?? 8, ...(typeof r.sa818Tail === 'boolean' ? { tail: r.sa818Tail } : {}), filters: pf, at: pf.at };
}
// MOCK_NEXTION=1: the display is an enabled Nextion screen on a USB serial adapter (L3 layout), for the pictures of the display card.
if (process.env.MOCK_NEXTION === '1') station.display = { enabled: true, type: 'nextion', nextion: { port: '/dev/ttyUSB0', baud: 115200, layout: 'l3', brightness: 50, idleBrightness: 20, hangSeconds: 20, clock: true } };
let stationSet = process.env.MOCK_STATION_SETUP !== '1';
if (!stationSet) { station.callsign = ''; delete station.dmrId; }
const radioPresent = process.env.MOCK_NO_RADIO !== '1';
// The audio starts untuned (the dashboard reminder shows); Auto-set, a hand-set receive level or Dismiss clear it. MOCK_TUNED=1 starts tuned.
let audioTuned = process.env.MOCK_TUNED === '1';
// The radio interface presets, as the node lists them. MOCK_NO_RADIO=1 is a node with no USB interface.
const iface = (preset: string, audio: boolean, o: Record<string, unknown>) => ({ preset, audio, pttPin: 0, pttActiveLow: false, cos: 'none', cosActiveLow: false, ctcss: 'none', ctcssActiveLow: false, sa818: false, ...o });
const presets = [
  { name: 'shari-usb', title: 'SHARI USB (Pi3/Pi4)', group: 'SA818 radio board', description: "The SHARI USB boards: the SHARI PiXX (Pi3U, Pi3V, Pi4U and Pi4V) and the SHARI USB. A CM108-family sound chip and an SA818 radio module, programmed over the board's USB serial bridge. PTT on GPIO3, carrier from GPIO2 (volume down) present when high, no CTCSS input, yellow carrier light on GPIO4.", defaults: iface('shari-usb', true, { pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'usb' }) },
  { name: 'shari-pihat', title: 'SHARI PiHat', group: 'SA818 radio board', description: "The SHARI PiHat, the SHARI PiHat Neo and the Unistorm and 52Pi case versions: the same sound chip wiring, with the radio module on the Raspberry Pi's own serial port. The SHARI PiXX boards (Pi3U, Pi3V, Pi4U and Pi4V) are USB boards: pick SHARI USB for them. The Pi's serial port must be switched over once (Prepare serial port, then a restart).", defaults: iface('shari-pihat', true, { pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'uart' }) },
  { name: 'sa818', title: 'Generic SA818 board', group: 'SA818 radio board', description: "Another CM108-family board with an SA818 module. It starts from the SHARI's settings; choose the SA818's serial port and the carrier polarity to match the board.", defaults: iface('sa818', true, { pttPin: 3, cos: 'gpio2', sa818: true, sa818Port: 'auto' }) },
  { name: 'k4h818-usb', title: 'USB (SHARI RevK PiX)', group: 'K4H818 (Experimental)', description: "Experimental. The SHARI RevK PiX USB boards (RevK Pi4, RevK Pi3/5) with a Kits 4 Hams K4H818 radio module instead of the SA818. The module is programmed over the board's USB serial adapter and reset by its DTR line. PTT on GPIO3, carrier (COS) from GPIO2 (volume down), read the same way as on the SHARI boards. The module's tone detect is on GPIO1 (volume up) and is not read by default.", defaults: iface('k4h818-usb', true, { pttPin: 3, cos: 'gpio2', k4h818: true, k4h818Port: 'usb', k4h818Reset: 'dtr' }) },
  { name: 'k4h818-pihat', title: 'PiHat (SHARI RevK PiHat)', group: 'K4H818 (Experimental)', description: "Experimental, untested on hardware. The SHARI RevK PiHat with a Kits 4 Hams K4H818 radio module on the Raspberry Pi's own serial port, reset by GPIO 19. Pins and polarity as for the USB board (PTT GPIO3, COS GPIO2 read as on the SHARI, tone detect on GPIO1 not read by default). The Pi's serial port must be switched over once (Prepare serial port, then a restart).", defaults: iface('k4h818-pihat', true, { pttPin: 3, cos: 'gpio2', k4h818: true, k4h818Port: 'uart', k4h818Reset: 'gpio19' }) },
  { name: 'uri', title: 'USB radio interface (URI-style)', description: 'A CM108 or CM119 USB interface wired to an external radio, such as a URI-style or RA-style board. PTT on GPIO3, carrier from GPIO2 (volume down) present when low, no CTCSS input. Set the frequency and tones on the radio.', defaults: iface('uri', true, { pttPin: 3, cos: 'gpio2', cosActiveLow: true }) },
  { name: 'mmdvm', title: 'MMDVM hat', description: 'An MMDVM_HS hotspot hat on the Pi\'s serial port. It passes calls between a DMR, YSF, NXDN or P25 radio and the active mode, and transmits once the callsign, DMR ID and frequencies are set.', defaults: iface('mmdvm', false, {}) },
  { name: 'none', title: 'None', description: 'No radio. The node links modes with no audio to or from a radio.', defaults: iface('none', false, {}) },
];
const usbChip = radioPresent ? { chip: 'CM108B', usbId: '0d8c:0012', product: 'USB Audio Device' } : {};
// MOCK_PIHAT=1 is a SHARI PiHat: no USB serial bridge, the SA818 on the Pi's serial port, which starts unprepared
// (Prepare serial port then asks for a reboot).
const piHat = process.env.MOCK_PIHAT === '1';
// MOCK_32BIT=1 is a 32-bit (armhf) board: analog radio audio is not supported, the pages show a note (nothing is blocked).
const board32 = process.env.MOCK_32BIT === '1';
const autoName = radioPresent ? (piHat ? 'shari-pihat' : 'shari-usb') : 'none';
// Prepare serial port edits the boot settings (prepared); the next reboot applies them (rebooted), then the port is ready.
// MOCK_NOT_PI=1 makes the computer not a Raspberry Pi.
let serialPrepared = false, serialRebooted = false;
const serialCheck = (probe = false) => {
  const pi = process.env.MOCK_NOT_PI !== '1', ready = serialRebooted && serialPrepared;
  return {
    model: pi ? 'Raspberry Pi Zero 2 W Rev 1.0' : 'Generic x86 PC', pi, device: '/dev/serial0', target: 'ttyS0', exists: ready, group: 'dialout', mode: 'crw-rw----',
    nodeAccess: ready, uartEnabled: serialPrepared, consoleConfigured: !serialPrepared, consoleRunning: !ready && !serialPrepared,
    ...(!ready && !serialPrepared ? { console: 'console=serial0,115200' } : {}), probed: ready && probe, answered: ready && probe,
    ready, prepared: serialPrepared, rebootNeeded: serialPrepared && !ready,
    problems: !pi ? ["The PiHat needs a Raspberry Pi. This computer is not one."] : ready ? [] : serialPrepared ? ['The Pi needs a restart to finish switching the serial port.'] : ['Something else is using the serial port (a login screen). Press Prepare serial port to switch it over.'],
  };
};
const canonical = (n: string) => (n === 'shari' ? 'shari-usb' : n);
/** The settings the saved station would run with (the mock applies a save at once). */
const resolved = (): Record<string, any> => {
  const r = station.radio as Record<string, any>;
  const name = canonical(r.preset || autoName);
  const d = (presets.find((x) => x.name === name) ?? presets[presets.length - 1]!).defaults as Record<string, any>;
  if (!d.audio) return { ...d };
  return { ...d, pttPin: r.pttGpio || d.pttPin, pttActiveLow: r.pttActiveLow ?? d.pttActiveLow, cos: r.cosSource || d.cos, cosActiveLow: r.cosActiveLow ?? d.cosActiveLow, ctcss: r.ctcssSource || d.ctcss, ctcssActiveLow: r.ctcssActiveLow ?? d.ctcssActiveLow, sa818: r.sa818 ?? d.sa818, sa818Port: r.sa818Port && r.sa818Port !== 'auto' ? r.sa818Port : d.sa818Port,
    ...(d.k4h818 ? { k4h818Port: r.k4h818?.port && r.k4h818.port !== 'auto' ? r.k4h818.port : d.k4h818Port, k4h818Reset: r.k4h818?.reset && r.k4h818.reset !== 'auto' ? r.k4h818.reset : d.k4h818Reset } : {}) };
};
// The K4H818 (k4h818 presets): Program and Read answer with made-up module values.
let k4Programmed: Record<string, any> | null = null, k4Last: Record<string, any> | null = null;
const k4Settings = () => {
  const k = ((station.radio as Record<string, any>).k4h818 ?? {}) as Record<string, any>;
  const vols: Record<number, [number, number]> = { 30: [12, 13] };
  const [v1, v2] = vols[k.volume ?? 30] ?? [12, 13];
  const f = k.filters ?? {};
  return { rxKHz: Math.round((k.rxMHz ?? 0) * 1000), txKHz: Math.round((k.txMHz || k.rxMHz || 0) * 1000), rxTone: k.rxTone, txTone: k.txTone, rxSte: !!k.rxSte, txSte: !!k.txSte,
    squelch: k.squelch ?? 5, volume1: v1, volume2: v2, txGain: k.txGain ?? 11,
    filters: { emphasis: f.emphasis !== false, voiceHighPass: f.voiceHighPass !== false, voiceLowPass: f.voiceLowPass !== false, toneLowPass: f.toneLowPass !== false, toneHighPass: f.toneHighPass !== false, rssiLowPass: f.rssiLowPass !== false } };
};
const k4Session = (program: boolean) => {
  const at = new Date().toISOString();
  const s = program ? k4Settings() : (k4Programmed?.settings ?? k4Settings());
  if (program) k4Programmed = { at, settings: s };
  k4Last = { firmware: '1.5.13', readBack: {}, settings: s, programmed: program, at };
  return k4Last;
};
// The MMDVM hat (mmdvm preset): an idle dual hat; Prepare the Pi flips piPrepared.
let modemReopens = 0, piPrepared = false, i2cPrepared = false;
// The receive tuner (POST /api/radio/modem/rxtune): active ~2 s after Start, listens, finds the handheld at the saved offset (0), then the rest of the hat mode's range in 21 steps, low to high (~17 s, a V-shaped BER curve; nothing decoded far from its middle), then suggests the middle: DMR ±500 Hz, +300 Hz; the other modes ±1000 Hz, +600 Hz.
const RXT_KEYS: Record<string, string> = { dmr: 'dmrRxOffsetHz', ysf: 'ysfRxOffsetHz', nxdn: 'nxdnRxOffsetHz', p25: 'p25RxOffsetHz', dstar: 'dstarRxOffsetHz' };
const rxtMode = () => { const h = String((station.radio.mmdvm as Record<string, any> | undefined)?.hatMode ?? 'dmr'); return h in RXT_KEYS ? h : 'dmr'; };
let rxt: { t0: number; done?: boolean } | null = null;
const rxtoff = () => rxt !== null && !rxt.done;
const rxTune = () => {
  const mmdvm = (station.radio as Record<string, any>).preset === 'mmdvm';
  const mm = station.radio.mmdvm as Record<string, any> | undefined;
  const mode = rxtMode(), span = mode === 'dmr' ? 500 : 1000, mid = span * 0.6;
  const RXT_OFFSETS = [0, ...Array.from({ length: 21 }, (_, i) => -span + (i * span) / 10).filter((o) => o !== 0)];
  const saved = Number(mm?.[RXT_KEYS[mode]] ?? 0);
  const base = { mode, spanHz: span, offsetHz: saved, savedHz: saved, colorCode: 1, p25Nac: Number(mm?.p25Nac ?? 0x293), measured: 0, planned: RXT_OFFSETS.length, keyed: false };
  if (!mmdvm) return { ...base, active: false, unavailable: 'The radio preset is not an MMDVM hat.' };
  if (!rxt) return { ...base, active: false };
  const t = (Date.now() - rxt.t0) / 1000;
  if (t < 2) return { ...base, active: false };
  const common = { ...base, active: true, rxFreqHz: 433500000, until: new Date(rxt.t0 + 900e3).toISOString() };
  if (t < 3) return { ...common, state: 'opening' };
  if (t < 5) return { ...common, state: 'listening' };
  const n = Math.min(RXT_OFFSETS.length, Math.floor((t - 5) / 0.8));
  const points = RXT_OFFSETS.slice(0, n).map((o, i) => { const d = Math.abs(o - mid) * (500 / span); return d > 450 ? { offsetHz: o, ber: 1, bursts: 0, deaf: true } : { offsetHz: o, ber: Math.min(0.4, 0.006 + d / 4000 + ((i * 7) % 5) / 1000), bursts: 25 }; });
  const last = points[points.length - 1];
  if (n < RXT_OFFSETS.length) {
    const at = RXT_OFFSETS[n], deaf = Math.abs(at - mid) * (500 / span) > 450;
    return { ...common, state: 'measuring', measured: n, points, offsetHz: deaf ? 0 : at, keyed: !deaf, ...(deaf ? { undecodedHz: at } : last && !last.deaf ? { liveBer: last.ber } : {}) };
  }
  return { ...common, state: 'done', measured: n, points, offsetHz: mid, result: { offsetHz: mid, loHz: mid - 100, hiHz: mid + 100, bestHz: mid, bestBer: 0.006 } };
};
const mockModem = () => {
  const on = (station.radio as Record<string, any>).preset === 'mmdvm';
  const tuning = on && rxtoff() && Date.now() - rxt!.t0 > 2000;
  const base = { ...(tuning ? { tuning: true } : {}), configured: on, running: on && !tuning, connected: on && !tuning, device: '/dev/serial0', baud: 115200, detectOnly: true, duplexCapable: false, duplex: true,
    flags: { raw: 0, tx: false, rxOverflow: false, txOverflow: false, adcOverflow: false, dacOverflow: false, lockout: false, carrierDetect: false },
    rxOverflows: 0, txOverflows: 0, space: [0, 0], reopens: modemReopens, naks: 0 };
  if (!on) return base;
  return { ...base, protocol: 1, description: 'MMDVM_HS-v1.6.1 20231115 14.7456MHz dual ADF7021 FW by AUTHORS. GitID #7e16099', board: 'MMDVM_HS', firmware: '1.6.1',
    buildDate: '2023-11-15', duplexCapable: true, modes: ['dstar', 'dmr', 'ysf', 'p25', 'nxdn', 'pocsag', 'm17'], state: 'idle', space: [10, 25], lastStatus: new Date().toISOString(),
    ...(talker && (mockRF() || !active) ? { rxState: 'receiving', rxCall: { slot: 2, src: talker.id ?? 3100001, dst: 91, since: talker.since, quality: rfQualityNow() } } : {}),
    lastRxCall: { slot: 2, src: 3100001, dst: 91, since: iso(now() - 300e3), end: iso(now() - 295.8e3), quality: { bursts: 71, ber: 0.008, loss: 0 } } };
};
const started = new Date(Date.now() - 5 * 3600e3).toISOString();
let active = hat ? 'bm' : 'allstar', target = hat ? '93' : '2000', state: 'idle' | 'connecting' | 'connected' | 'error' = 'connected', since = new Date(Date.now() - 1800e3).toISOString();
// MOCK_DSTAR=1: D-Star is the active mode, linked to the made-up REF001 C with read/write access (the status detail "REF001 C · read/write", as the node reports it).
// MOCK_DSTAR=ro: the same link, but the reflector lets the node listen only ("REF001 C · receive only", receiveOnly).
// MOCK_DSTAR=named: linked to XRF757 A, a reflector with a name in the lists.
const dstarRec = { on: false, calls: 0 };
const voiceRec = { on: false, calls: 0 };
const dstarRO = process.env.MOCK_DSTAR === 'ro';
if (process.env.MOCK_DSTAR === '1' || dstarRO) { active = 'dstar'; target = 'REF001 C'; tunes.dstar = { target: 'REF001 C' }; }
if (process.env.MOCK_DSTAR === 'named') { active = 'dstar'; target = 'XRF757 A'; tunes.dstar = { target: 'XRF757 A' }; }
// MOCK_AMBE=server: another AMBE server is set (192.0.2.10, ports 2460 and 2461). MOCK_AMBE=usb: see vocoder.ts.
if (process.env.MOCK_AMBE === 'server') Object.assign(station.advanced, { vocoder: 'server', ambeServer: '192.0.2.10:2460', ambePort2: 2461 });
// MOCK_AMBE=servers: an AMBE server for each timeslot.
if (process.env.MOCK_AMBE === 'servers') Object.assign(station.advanced, { vocoder: 'server', ambeServer: '192.0.2.10:2460', ambeServer2: '192.0.2.11:2460' });
// MOCK_LINKDOWN=1: the DMR mode stands in for an IPSC3 connection ("IPSC3 US") tuned to TG 517, whose link on the server has timed out (linkDown).
// MOCK_LINKDOWN=1: an IPSC3 tile whose TG 91 link timed out; MOCK_LINKDOWN=up: the same link up, counting down to the drop.
const linkMock = process.env.MOCK_LINKDOWN ?? '';
const linkDownMock = linkMock === '1', linkUpMock = linkMock === 'up';
// With it the dmr connection is an IPSC3 one: its master is picked from the IPSC3 servers, as the node gives it.
if (linkMock) { const d = MODES.find((x) => x.name === 'dmr'); for (const f of d?.fields ?? []) if (f.hostList === 'dmr-other') f.hostList = 'ipsc3-masters'; }
if (linkMock) { active = 'dmr'; target = '91'; const d = MODES.find((x) => x.name === 'dmr'); if (d) d.title = 'IPSC3 US'; }
// One mode runs in the background (the default, non-hat mock): BrandMeister stays connected on TG 91 (its pin lights up) while AllStar is active; N1CALL talks on it for 6 s of every 30 s.
const bgMode = () => (!hat && !split && active !== 'bm' && active !== 'echotest' ? 'bm' : '');
let bgTalking = false;
const bgStatus = (name: string) => ({ mode: name, title: defOf(name)!.title, active: false, state: 'connected', target: { id: '91' }, since: iso(now() - 900e3), ...(bgTalking ? { talker: enrich({ callsign: 'N1CALL', name: 'Sam Example', place: 'Shelbyville, XX', id: CALLERS.find((x) => x.callsign === 'N1CALL')?.id }, name) } : {}) });
let nodeRunning = true, ptt = false, cos = false;
// The test tone (POST /api/radio/tone): keyed until the timer ends it or DELETE stops it.
let testTone: ReturnType<typeof setTimeout> | null = null;
// Split: what runs on each slot (TS2 is also the legacy active/target/state above).
// MOCK_SPLIT_TS1=ysf: YSF runs on TS1 too, with a talker on it, so the Now calling bar shows a call on each slot.
const sp: Record<number, { mode: string; target: string; state: 'connecting' | 'connected' }> = { 1: process.env.MOCK_SPLIT_TS1 === 'ysf' ? { mode: 'ysf', target: 'US-WolfDen', state: 'connected' } : { mode: '', target: '', state: 'connected' }, 2: { mode: 'bm', target: '93', state: 'connected' } };
let talker: { callsign: string; name: string; place: string; id?: number; since: string } | null = null;

interface Call { callsign: string; name: string; place: string; country?: string; cc?: string; id?: number; mode: string; target: string; node?: string; desc?: string }
const CALLERS: Call[] = [
  { callsign: 'TEST01', name: 'Pat Example', place: 'Exampleton, ST', mode: 'allstar', target: '2000', node: '2000', desc: 'Hub (fake)' },
  { callsign: 'TEST02', name: 'Sam Example', place: 'Sampleburg, ST', mode: 'allstar', target: '1997', node: '1997', desc: 'Repeater (fake)' },
  { callsign: 'N0CALL', name: 'Pat Example', place: 'Springfield, XX', id: 1234567, mode: 'bm', target: '91' },
  { callsign: 'N1CALL', name: 'Sam Example', place: 'Shelbyville, XX', id: 1234568, mode: 'bm', target: hat ? '94' : '3100' },
  { callsign: 'N1CALL', name: 'Sam Example', place: 'Shelbyville, XX', mode: 'ysf', target: 'YSF-TEST' },
  { callsign: 'N0CALL', name: 'Pat Example', place: 'Springfield, XX', mode: 'm17', target: 'M17-XXX C' },
  { callsign: 'N1CALL-L', name: 'Sam Example', place: 'Shelbyville, XX', mode: 'echolink', target: 'N1CALL-L' },
  { callsign: 'N1CALL', name: 'Sam Example', place: 'Shelbyville, XX', mode: 'dstar', target: 'XRF757 A' },
  // A BrandMeister talker the network sends with only its DMR ID; the server's lookup (RADIOID below) fills the rest.
  { callsign: '', name: '', place: '', id: 1234567, mode: 'bm', target: '91' },
];
// What the server's talker lookup (radioid by DMR ID, then hamdb) answers. Fills only empty fields; AllStar is untouched.
const RADIOID: Record<number, { callsign: string; name: string; place: string }> = { 1234567: { callsign: 'N0CALL', name: 'Pat Example', place: 'Springfield, XX' }, 1234568: { callsign: 'N1CALL', name: 'Sam Example', place: 'Shelbyville, XX' } };
// The country and its code of a made-up place (keyed by the place as stored, "City, ST"): Springfield is in Germany, so the pictures show two flags. Like the server, enrich() then gives the talker the full place, "City, ST, Country".
const COUNTRY: Record<string, { country: string; cc: string }> = { 'Shelbyville, XX': { country: 'United States', cc: 'US' }, 'Springfield, XX': { country: 'Germany', cc: 'DE' } };
const enrich = <T extends { callsign: string; name: string; place: string; id?: number }>(t: T, mode: string): T => {
  const r = mode !== 'allstar' && mode !== 'echotest' && t.id ? RADIOID[t.id] : undefined;
  const u = r ? { ...t, callsign: t.callsign || r.callsign, name: t.name || r.name, place: t.place || r.place } : t;
  return mode !== 'allstar' && mode !== 'echotest' && COUNTRY[u.place] ? { ...u, ...COUNTRY[u.place], place: `${u.place}, ${COUNTRY[u.place].country}` } : u;
};
// MOCK_TALKER=remote keeps a talker on the active mode (the ID-only one on BrandMeister); MOCK_TALKER=local keys the
// local station (radio.rxActive; with nothing linked also radio.rxNotLinked). MOCK_TALKER=none: nobody talks. Unset: a talker for 8 s of every 30 s.
const mockTalker = process.env.MOCK_TALKER ?? '';
// MOCK_TALKER=rf (with MOCK_HAT=1): the talker is an RF call heard on the hat (via 'rf'), with a received quality that moves.
const mockRF = () => hat && mockTalker === 'rf';
const rfQualityNow = () => { const s = Math.max(1, Math.round((now() - Date.parse(talker?.since ?? since)) / 1000)); return { bursts: s * 17, ber: 0.004 + (s % 4) * 0.002, loss: s > 4 ? 0.01 : 0 }; };
/** MOCK_RX=1: the radio is receiving all the time (the live level bars move and cos is set). */
const mockRx = process.env.MOCK_RX === '1';

// The EchoLink directory: loaded while EchoLink is the active mode (it logs in then), or always with MOCK_ECHO_DIR=1.
const ECHO_DIR = [
  { node: 1997, callsign: 'N0CALL-L', location: 'Exampleton, ST', status: 'online', kind: 'link' },
  { node: 9999, callsign: '*ECHOTEST*', location: 'Test server', status: 'online', kind: 'conference' },
  { node: 2001, callsign: 'N1CALL-R', location: 'Sampleburg, ST 146.520', status: 'busy', kind: 'repeater' },
  { node: 2002, callsign: '*TEST*', location: 'Test conference', status: 'online', kind: 'conference' },
  { node: 1998, callsign: 'N1CALL', location: 'Testville, ST', status: 'online', kind: 'user' },
];
const echoSearch = (q: string, limit: number) => {
  if (active !== 'echolink' && process.env.MOCK_ECHO_DIR !== '1') return { loaded: false, results: [] };
  const t = q.trim().toUpperCase().replace(/^\*+|\*+$/g, ''), digits = /^\d+$/.test(t);
  if (!t) return { loaded: true, updated: '2026-11-27T06:00:00Z', results: [] };
  const rank = (e: (typeof ECHO_DIR)[number]) => { const c = e.callsign.replace(/^\*+|\*+$/g, ''), n = String(e.node);
    return c === t || (digits && n === t) ? 0 : c.startsWith(t) ? 1 : digits && n.startsWith(t) ? 2 : c.includes(t) ? 3 : t.length >= 3 && e.location.toUpperCase().includes(t) ? 4 : -1; };
  const results = ECHO_DIR.map((e) => [rank(e), e] as const).filter(([r]) => r >= 0).sort((a, b) => a[0] - b[0] || a[1].callsign.localeCompare(b[1].callsign)).slice(0, limit).map(([, e]) => e);
  return { loaded: true, updated: '2026-11-27T06:00:00Z', results };
};

// Hidden modes (an app setting). MOCK_HIDDEN=p25,nxdn starts with some hidden.
let hiddenModes: string[] = (process.env.MOCK_HIDDEN ?? '').split(',').map((x) => x.trim()).filter(Boolean).sort();
let modeOrder: string[] = [];
// The mode row (an app setting): null is a node from before 1.5.0 (every mode that is not hidden shows). MOCK_EMPTY=1 is a new node with no modes added.
let addedModes: string[] | null = process.env.MOCK_EMPTY === '1' ? [] : null;
const talkKeys = { holdToTalk: false, spaceHolds: true };
let listenMoved = process.env.MOCK_LISTEN_MOVED === '1'; // an upgrade from 1.8: the Dashboard's note about Listen
const settingsJSON = () => ({ hiddenModes, modeOrder, addedModes, webPtt: webPtt(), ...talkKeys, listenMoved });
interface HeardRow { mode: string; callsign: string; name: string; place: string; id?: number; target: string; start: number; end?: number; via?: string; ber?: number; loss?: number }
const heard: HeardRow[] = CALLERS.slice(0, 6).map((c, i) => ({ mode: c.mode, callsign: c.callsign, name: c.name, place: c.place, id: c.id, target: c.target, start: Date.now() - (i + 1) * 420e3, end: Date.now() - (i + 1) * 420e3 + (4 + i) * 1000 }));
// One finished RF call on the hat, with its received quality (made-up ID).
if (hat) heard.push({ mode: 'rf', callsign: '', name: '', place: '', id: 3100001, target: '91', start: Date.now() - 300e3, end: Date.now() - 295.8e3, via: 'rf', ber: 0.008, loss: 0 });
const now = () => Date.now();
const iso = (t: number) => new Date(t).toISOString();

// The AGC targets by the active mode's path, as the node picks them: -25 for vocoder modes and to the radio, -22 for ASL and EchoLink;
// a fixed level set in Advanced (the AGC target) applies as it is in every mode, and the level offsets (-6 to 6) move the pick.
const levelsNow = () => {
  const path = ['bm', 'dmr', 'tgif', 'beacon', 'ysf', 'nxdn', 'p25', 'm17'].includes(active) ? 'vocoder' : active === 'echolink' ? 'echolink' : 'analog';
  const clamp = (v: number) => Math.min(-6, Math.max(-40, v));
  const oldRx = Number(station.advanced.rxAgcTargetDb ?? 0), oldTx = Number(station.advanced.txAgcTargetDb ?? 0);
  return {
    path,
    rxTargetDb: oldRx !== 0 ? clamp(oldRx) : clamp((path === 'vocoder' ? -25 : -22) + Number(station.advanced.rxLevelDb ?? 0)),
    txTargetDb: oldTx !== 0 ? clamp(oldTx) : clamp(-25 + Number(station.advanced.txLevelDb ?? 0)),
    rxOverride: oldRx !== 0, txOverride: oldTx !== 0,
  };
};
// MOCK_HAT: a quiet DMR radio on a hat. The node judges each transmission against the fixed target (-38 dBov), 3 dB either way is fine.
// Other stations' median (here -37.9 dBov from 7 calls) is only shown for comparison.
const HAT_REF = -38;
const hatHistory = () => [-42.4, -43.1, -41.8, -37.2, -42.9].map((p56Db, i) => ({
  at: iso(now() - [20e3, 75e3, 140e3, 300e3, 520e3][i]), p56Db, speechSec: [4.6, 3.2, 5.1, 2.8, 6.0][i], deltaDb: +(p56Db - HAT_REF).toFixed(1),
  verdict: p56Db - HAT_REF > 3 ? 'hot' : p56Db - HAT_REF < -3 ? 'quiet' : 'ok',
}));
// The station memory: station.radio.mmdvm.levelerMemoryOn false turns it off; "Clear memory" empties it (12 stations to begin with).
let hatMemory = 12;
const memoryOn = () => ((station.radio.mmdvm as Record<string, any> | undefined)?.levelerMemoryOn ?? true) !== false;
const outLevel = () => Number((station.radio.mmdvm as Record<string, any> | undefined)?.outLevelDb ?? 0);
const levelerOn = () => ((station.radio.mmdvm as Record<string, any> | undefined)?.levelerOn ?? true) !== false;
// The leveler's target loudness and the Radio volume (radio.mmdvm.levelerTargetDb, voiceLevelDb), and Play sample: it plays for 4 s.
const mmdvmOf = () => (station.radio.mmdvm as Record<string, any> | undefined) ?? {};
const hatSettings = () => ({ levelerTargetDb: Number(mmdvmOf().levelerTargetDb ?? -38), voiceLevelDb: Number(mmdvmOf().voiceLevelDb ?? 0), outLevelDb: Number(mmdvmOf().outLevelDb ?? 0) });
let hatSampleUntil = 0;
const hatSamplePlaying = () => now() < hatSampleUntil;
const hatSampleBlocker = () => mmdvmOf().rfPower === 0 ? { code: 'tx', message: 'The node cannot send the sample to your radio. RF power is 0 (Settings > Radio), so the hat listens only.' }
  : hatSamplePlaying() ? { code: 'busy', message: 'The sample is already playing.' } : undefined;
const hatLastRx = () => ({ at: hatHistory()[0].at, durationMs: 5200, peakDb: -14.1, speechDb: -43, agcGainDb: 0, outDb: -43, agcAtMax: false, clipped: 0, p56Db: -42.4, p56Activity: 0.8, p56OutDb: -42.4, source: 'dmr' });
const inputLevel = () => {
  const t = Date.now() / 1000, rx = cos || mockRx, on = rx || Math.sin(t / 3) > 0.2;
  // The receive level and gain move the meter, as on a real radio.
  const gain = 20 * Math.log10(Math.max(0.05, Number(station.radio.rxVolume ?? 0.6)) / 0.6) + Number(station.advanced.rxGainDb ?? 0);
  const peakDb = on ? Math.min(0, -14 + gain + 4 * Math.sin(t * 2.3) + Math.random() * 2) : -90;
  return { peakDb, rmsDb: on ? peakDb - 9 : -90, cos: rx, ...(hat ? { lastRx: hatLastRx(), hat: { targetDb: HAT_REF, othersDb: -37.9, othersCalls: 7, levelerOn: levelerOn(), outLevelDb: outLevel(), ownDb: -42.5, outSuggestDb: 4.5, memoryOn: memoryOn(), memoryStations: hatMemory, okDb: 3, minSpeechSec: 2, vocoder: 'ok', history: hatHistory(), trend: 'quiet', levelerTargetDb: hatSettings().levelerTargetDb, ...(hatSamplePlaying() ? { samplePlaying: true } : {}), ...(hatSampleBlocker() ? { sampleBlocker: hatSampleBlocker() } : {}) } } : radioPresent ? { lastRx: lastRx() } : {}), levels: levelsNow() };
};
// The mock sound chip: capture has 36 positions with a 1 dB scale, playback 152 positions in 0.5 dB steps (like a CM108's controls).
const CAP_STEPS = 35, PLAY_STEPS = 151;
const capStep = () => Math.round(Math.min(1, Math.max(0, Number(station.radio.rxVolume ?? 0.6))) * CAP_STEPS);
const capDb = (k: number) => k - 12;
const playStep = () => Math.round(Math.min(1, Math.max(0, Number(station.radio.txVolume ?? 0.55))) * PLAY_STEPS);
const playDb = (k: number) => (k - PLAY_STEPS) * 0.5;
// The last transmission as the node would summarize it: the speech level follows the capture step (and the static gain), the AGC
// adds what it can toward -22 dBFS up to its maximum, and the peak clips near the top.
// MOCK_HOT=1: a radio that is far too loud with the mic boost (22 dB) on, which Auto-set then turns off.
const HOT = process.env.MOCK_HOT === '1';
const lastRx = () => {
  const agcOn = station.advanced.radioAgc !== false, max = Number(station.advanced.agcMaxDb ?? 18);
  const speechDb = Math.min(-3, -52 + capStep() + Number(station.advanced.rxGainDb ?? 0) + (HOT ? (station.radio.rxBoost ? 40 : 18) : 0));
  const peakDb = Math.min(0, speechDb + 16);
  const gain = agcOn ? Math.max(-20, Math.min(max, -22 - speechDb)) : 0;
  return { at: iso(now() - 12e3), durationMs: 4200, peakDb, speechDb, agcGainDb: gain, outDb: Math.min(speechDb + gain, -3), agcAtMax: agcOn && gain >= max - 0.5, clipped: peakDb >= -1 ? 37 : 0, p56Db: Math.round((speechDb - 1) * 10) / 10, p56Activity: 0.62, p56OutDb: Math.round(Math.min(speechDb - 1 + gain, -3) * 10) / 10 };
};
// Receive auto-set: waits 3 s for a transmission, measures 3 s, then picks the lowest step whose speech reaches the AGC's floor.
let auto: { t0: number; applied?: boolean; result?: Record<string, unknown> } | null = null;
const autoStatus = () => {
  if (!auto) return { state: 'idle' };
  if (process.env.MOCK_AUTOSET_FAIL === '1') return now() - auto.t0 < 3e3 ? { state: 'waiting' } : { state: 'failed', error: 'No transmission heard in 15 seconds. Key up the radio and talk, then try again.' };
  const dt = now() - auto.t0;
  if (dt < 3e3) return { state: 'waiting' };
  if (dt < 6e3) return { state: 'measuring' };
  if (HOT && !auto.applied && station.radio.rxBoost) {
    if (dt < 9e3) return { state: 'measuring', again: true };
    station.radio.rxBoost = false; station.radio.rxVolume = 0;
    auto.applied = true; audioTuned = true; auto.result = { step: 0, steps: CAP_STEPS, db: capDb(0), speechDb: -34, peakDb: -18, boostOff: true };
  }
  if (!auto.applied) {
    const max = Number(station.advanced.agcMaxDb ?? 18), floor = -22 - max + 6, step = Math.min(CAP_STEPS, Math.max(0, Math.ceil(floor + 52)));
    station.radio.rxVolume = step / CAP_STEPS;
    auto.applied = true; audioTuned = true; auto.result = { step, steps: CAP_STEPS, db: capDb(step), speechDb: -52 + step, peakDb: -36 + step };
  }
  return { state: 'done', result: auto.result };
};
// The guided Audio Tune test: a clickable stand-in for the node's. Listen first, then Talk: take 1 is too short (to show a retry); takes 2 and 3 are good (MOCK_TUNE_OFFMIC=1 makes the last one far off).
type HatSet = { levelerTargetDb: number; voiceLevelDb: number; outLevelDb: number };
type MockTune = { state: string; reason?: string; t0: number; take: number; takes: Record<string, unknown>[]; playing?: string; playback?: string; refAnswers: number; refComfortable: boolean; sugTx: number; previous?: Record<string, unknown>; undone?: boolean; mt?: number; hat?: boolean; talked?: boolean; out?: ReturnType<typeof hatOutResult>; trial?: HatSet; hatPrev?: HatSet; edge?: string };
let tune: MockTune | null = null;
const TUNE_ROWS = [
  { codec: 'ambe', modes: ['BrandMeister', 'DMR', 'TGIF', 'YSF', 'NXDN'], path: 'vocoder', shift: 2.4 },
  { codec: 'imbe', modes: ['P25'], path: 'vocoder', shift: 1.1 },
  { codec: 'codec2', modes: ['M17'], path: 'vocoder', shift: -0.8 },
  { codec: 'gsm', modes: ['EchoLink'], path: 'echolink', shift: 0.3 },
  { codec: 'ulaw', modes: ['AllStarLink'], path: 'analog', shift: 0.1 },
];
const tuneSettings = () => {
  const a = station.advanced;
return { rxLevelDb: Number(a.rxLevelDb ?? 0), txLevelDb: Number(a.txLevelDb ?? 0), ...(a.levelTrimDb ? { levelTrimDb: { ...a.levelTrimDb } } : {}), rxAgcTargetDb: Number(a.rxAgcTargetDb ?? 0), txAgcTargetDb: Number(a.txAgcTargetDb ?? 0), ...(a.levelTunedAt ? { levelTunedAt: String(a.levelTunedAt) } : {}) };
};
// MOCK_HAT: the guided Listen test of the hat. Too quiet raises the target loudness (up to -30 dBov), then the Radio volume back to 0;
// too loud lowers the target to -38 dBov, then the Radio volume (down to -24 dB). The first change is 3 dB, later ones 1 dB.
const hatTuneNext = (cur: HatSet, v: string, answers: number) => {
  const step = answers > 0 ? 1 : 3, n = { ...cur };
  if (v === 'quiet') { const up = Math.min(step, Math.max(-30 - cur.levelerTargetDb, 0)); n.levelerTargetDb += up; n.voiceLevelDb = Math.min(cur.voiceLevelDb + step - up, Math.max(cur.voiceLevelDb, 0)); }
  if (v === 'loud') { const down = Math.min(step, Math.max(cur.levelerTargetDb + 38, 0)); n.levelerTargetDb -= down; n.voiceLevelDb = Math.max(cur.voiceLevelDb - (step - down), Math.min(cur.voiceLevelDb, -24)); }
  return n;
};
const setHatSettings = (h: HatSet) => {
  const mm: Record<string, any> = { ...mmdvmOf(), levelerTargetDb: h.levelerTargetDb, voiceLevelDb: h.voiceLevelDb, outLevelDb: h.outLevelDb };
  if (mm.outLevelDb === 0) delete mm.outLevelDb;
  if (mm.levelerTargetDb === -38) delete mm.levelerTargetDb;
  if (mm.voiceLevelDb === 0) delete mm.voiceLevelDb;
  station.radio.mmdvm = mm as any;
};
// The Talk of the hat: the node measures what the radio sends. Takes arrive every 2.5 s: a good one, a short one, then good ones
// (MOCK_TUNE_OFFMIC=1 makes the result far off). Three usable takes end the step.
const HAT_TAKES = [{ sec: 4.8, db: -42.4 }, { sec: 1.4, db: -41 }, { sec: 5.1, db: -41.6 }, { sec: 4.4, db: -43.1 }];
const hatTakes = (t: MockTune) => {
  const n = Math.min(Math.floor((now() - t.t0) / 2500), HAT_TAKES.length), off = process.env.MOCK_TUNE_OFFMIC === '1';
  return HAT_TAKES.slice(0, n).map((k, i) => {
    const db = off ? k.db - 12 : k.db;
    return k.sec < 2 ? { n: i + 1, usable: false, message: `Too short: I heard ${k.sec} s of speech and need 2.`, speechSec: k.sec }
      : { n: i + 1, usable: true, message: `Heard ${k.sec} s at ${db.toFixed(1)} dBov.`, p56Db: db, speechSec: k.sec };
  });
};
const hatOutResult = (takes: ReturnType<typeof hatTakes>) => {
  const l = takes.filter((k) => k.usable).map((k) => k.p56Db as number);
  const level = Math.round((l.reduce((a, b) => a + b, 0) / l.length) * 10) / 10, diff = Math.round((level - HAT_REF) * 10) / 10;
  const suggestDb = Math.max(-12, Math.min(6, Math.round((HAT_REF - level) * 2) / 2)), far = Math.abs(diff) > 6;
  return { levelDb: level, targetDb: HAT_REF, diffDb: diff, suggestDb, tooFar: far,
    message: far ? `You're ${Math.abs(Math.round(diff))} dB ${diff < 0 ? 'quieter' : 'louder'} than the target. Change your radio's mic gain one step, then talk again.` : Math.abs(diff) < 1 ? "You're on target." : `You're ${Math.abs(Math.round(diff))} dB ${diff < 0 ? 'quieter' : 'louder'} than the target. The outgoing level will make up for it.` };
};
const hatTuneStatus = (t: MockTune) => {
  if (t.playing && now() - (t.mt ?? 0) > 4e3) t.playing = undefined;
  const cur = hatSettings(), talk = ['taking', 'results', 'summary', 'applied'].includes(t.state) && t.talked;
  let takes = talk ? hatTakes(t) : [];
  if (t.state === 'taking' && takes.filter((k) => k.usable).length >= 3) { t.state = 'results'; t.out = hatOutResult(takes); t.trial = { ...(t.trial ?? cur), outLevelDb: t.out.suggestDb }; }
  if (t.out && t.state !== 'taking') takes = takes.slice(0, takes.findIndex((k, i) => takes.slice(0, i + 1).filter((x) => x.usable).length >= 3) + 1);
  const usable = takes.filter((k) => k.usable).length;
  return { state: t.state, hat: true, take: Math.min(takes.length + 1, 5), takesNeeded: 3, minSpeechSec: 2, speechSec: 0, recording: false, takes, inDb: 0, inPeakDb: 0, refAgc: true,
    refAnswers: t.refAnswers, refComfortable: t.refComfortable, refNextStepDb: t.refAnswers > 0 ? 1 : 3, ...(t.edge ? { refEdge: t.edge } : {}),
    ...(t.playing ? { playing: 'ambe', playback: 'reference' } : {}),
    ...(t.talked && t.state !== 'reference' ? { parrot: true } : {}),
    ...(t.state === 'taking' ? { notice: usable === 0 ? 'Talk for about 5 seconds in your normal voice.' : undefined } : {}),
    ...(t.out && t.state !== 'taking' ? { hatOut: t.out } : {}),
    ...(t.state === 'applied' ? { hatCurrent: cur, ...(t.hatPrev ? { hatPrevious: t.hatPrev } : {}), ...(t.undone ? { undone: true } : {}) } : { hatCurrent: cur, hatSuggested: t.trial }) };
};
const tuneBlocker = () => hat ? (!levelerOn() ? { code: 'leveler', message: "The test sets the auto-leveler's target loudness. Turn the leveler on first." } : hatSampleBlocker())
  : !radioPresent ? { code: 'no-radio', message: 'This node has no radio to test.' }
  : !active ? { code: 'no-mode', message: 'Pick a mode first. The test needs a mode to measure.' }
  : ['connected', 'connecting'].includes(state) && target ? { code: 'linked', message: 'Disconnect from the network first: the test would be heard on it.' } : undefined;
const REF_PATHS = TUNE_ROWS.map((r) => ({ codec: r.codec, modes: r.modes }));
const tuneStatus = () => {
  const adv0 = station.advanced, agc0 = adv0.modeAgc !== false;
  const base = { takesNeeded: 2, minSpeechSec: 2, speechSec: 0, refPaths: REF_PATHS, refNextStepDb: 3 };
  if (tune?.hat) return hatTuneStatus(tune);
  if (!tune) { const b = tuneBlocker(); if (hat) return { ...base, hat: true, state: 'idle', take: 0, takesNeeded: 0, recording: false, takes: [], inDb: 0, inPeakDb: 0, refAgc: true, refAnswers: 0, refComfortable: false, ...(b ? { blocker: b } : {}) }; return { ...base, state: 'idle', take: 0, recording: false, takes: [], inDb: 0, inPeakDb: 0, refAgc: agc0, refAnswers: 0, refComfortable: false, ...(b ? { blocker: b } : {}) }; }
  const t = tune, dt = now() - t.t0;
  // The takes arrive by themselves: listening from 1.5 s, done at 4.5 s. Two good ones end the talk step.
  if (t.state === 'taking' && dt > 4.5e3) {
    const n = t.takes.length + 1, short = n === 1, off = process.env.MOCK_TUNE_OFFMIC === '1' && n === 3;
    t.takes.push(short ? { n, usable: false, reason: 'short', message: 'Too short: I heard 0.9 seconds of speech and need 2.', p56Db: -31, peakDb: -22, speechSec: 0.9 }
      : { n, usable: true, message: 'Good: 4.2 seconds of speech.', p56Db: off ? -35 : n === 2 ? -27.4 : -26.9, peakDb: -9, speechSec: 4.2 });
    t.t0 = now();
    if (t.takes.filter((k) => k.usable).length >= 2) { t.state = 'measuring'; t.mt = now(); }
  }
  if (t.state === 'measuring' && now() - (t.mt ?? 0) > 2e3) t.state = 'results';
  const adv = station.advanced, agc = adv.modeAgc !== false;
  const usable = t.takes.filter((k) => k.usable);
  const inDb = usable.length ? Math.round(usable.reduce((s, k) => s + Number(k.p56Db), 0) / usable.length * 10) / 10 : 0;
  const spread = usable.length >= 2 ? Math.abs(Number(usable[0].p56Db) - Number(usable[1].p56Db)) : 0;
  const rows = ['results', 'summary', 'applied'].includes(t.state) ? TUNE_ROWS.map((r) => {
    const trim = agc ? Math.max(-6, Math.min(6, Math.round(-r.shift * 2) / 2)) : 0;
    return { codec: r.codec, modes: r.modes, path: r.path, available: true, agc, targetDb: -25, sentDb: Math.round((-25 + r.shift) * 10) / 10, sentPeakDb: -7.5, diffDb: Math.round(r.shift * 10) / 10, codecShiftDb: r.shift, trimDb: trim, expectedDb: Math.round((-25 + r.shift + trim) * 10) / 10 };
  }) : undefined;
  const trims: Record<string, number> = {};
  for (const r of rows ?? []) if (r.trimDb) trims[r.codec] = r.trimDb;
  const cur = t.state === 'applied' && t.previous ? t.previous : tuneSettings();
  const sug = { ...tuneSettings(), txLevelDb: t.sugTx, levelTrimDb: Object.keys(trims).length ? trims : undefined, rxAgcTargetDb: 0, txAgcTargetDb: 0 };
  if (t.playing && now() - (t.mt ?? 0) > 4e3) { t.playing = undefined; t.playback = undefined; }
  const recording = t.state === 'taking' && dt > 1.5e3;
  return {
    ...base, state: t.state, ...(t.reason ? { reason: t.reason } : {}), take: Math.min(usable.length + 1, 2),
    recording, speechSec: recording ? Math.round(Math.min(4.2, (dt - 1.5e3) / 1e3 * 1.4) * 10) / 10 : 0, takes: t.takes, inDb, inPeakDb: -9,
    ...(usable.length >= 2 && ['results', 'summary'].includes(t.state) && spread > 6 ? { offMic: true, spreadDb: Math.round(spread * 10) / 10 } : {}),
    ...(rows ? { rows } : {}), ...(t.playing ? { playing: t.playing, playback: t.playback } : {}),
    refAgc: agc, refAnswers: t.refAnswers, refComfortable: t.refComfortable, refNextStepDb: t.refAnswers === 0 ? 3 : 1.5,
    current: cur, suggested: t.state === 'applied' ? tuneSettings() : sug,
    ...(Number(adv.txAgcTargetDb ?? 0) !== 0 ? { clearsTxOverride: true } : {}), ...(Number(adv.rxAgcTargetDb ?? 0) !== 0 ? { clearsRxOverride: true } : {}),
    ...(t.previous ? { previous: t.previous } : {}), ...(t.undone ? { undone: true } : {}),
  };
};
const nodeJSON = () => ({
  callsign: station.callsign || undefined, started,
  vocoder: nodeVocoder(station.advanced, hat),
  echoTest: { at: iso(now() - 30e3), frames: 160, durationMs: 3200, peakDb: -9.4, rmsDb: -21.8, voicedFrames: 142, clipped: 0, p56Db: -22.6, p56Activity: 0.7 },
  radio: { ...(process.env.MOCK_NOVOC && (station.radio as Record<string, any>).preset === 'mmdvm' ? { vocoderMissing: true } : {}), present: radioPresent && resolved().audio, level: (({ lastRx: _l, levels: _v, hat: _h, ...l }) => l)(inputLevel() as any), ...(hat ? { lastRx: hatLastRx(), hatTrend: 'quiet', hatMode: rxtMode(), duplex: true, kind: 'mmdvm', modem: process.env.MOCK_MODEM || 'ready' } : radioPresent ? { lastRx: lastRx() } : {}), ptt, cos: cos || mockRx, needsTuning: radioPresent && resolved().audio && !audioTuned, preset: resolved().preset, ...usbChip, detected: radioPresent, sa818: resolved().sa818, ...(testTone ? { testTone: true } : {}), ...(tune && ['taking', 'measuring', 'results', 'reference', 'summary'].includes(tune.state) ? { tuneRunning: true } : {}), ...(mockTalker === 'local' && active ? { rxActive: true, ...(!hat && active !== 'echotest' && !(modeStatus(active) as any).target ? { rxNotLinked: true } : {}) } : {}), ...((talker && (mockRF() || !active)) || (hat && mockTalker === 'local' && active) ? { rfQuality: rfQualityNow() } : {}) },
  active: active || undefined, since: active ? since : undefined,
  mode: active ? modeStatus(active) : undefined,
  ...(split ? { split: true, slots: [1, 2].map((n) => ({ slot: n, ...(sp[n].mode ? { active: sp[n].mode, since, mode: slotStatus(n) } : {}) })) } : {}),
  ...(bgMode() ? { background: [(({ mode, state, talker, target }) => ({ mode, state, ...(talker ? { talker } : {}), ...(target ? { target } : {}) }))(bgStatus(bgMode()) as any)] } : {}),
  id: hat ? { kind: 'cw-hat', enabled: !!(station.radio.mmdvm as Record<string, any> | undefined)?.cwId, owed: false, last: iso(now() - 240e3) } : { enabled: station.id.enabled, owed: false, last: iso(now() - 240e3) },
  configured: stationSet, running: nodeRunning && !ambeMachine.only, ...(nodeRunning && !ambeMachine.only ? {} : { error: ambeMachine.only ? 'the node is not running' : 'dial unix /run/nodespot-node/control.sock: connect: no such file or directory' }),
  setupNeeded: !stationSet && !ambeMachine.only, ...(ambeMachine.only ? { ambeOnly: true } : {}),
  // MOCK_REFUSED=1: node 1998 refused our link 2 min after we registered; the warning stays for ~8 more minutes (computed per request).
  ...(process.env.MOCK_REFUSED === '1' ? { refusedOut: { node: '1998', cause: 'link rejected', registered: iso(now() - 120e3), at: iso(now()), until: iso(now() + 480e3) } } : {}),
});
function slotStatus(n: number) {
  const x = sp[n], d = defOf(x.mode)!;
  return { mode: x.mode, title: d.title, active: true, state: x.target ? x.state : 'ready', ...(x.target ? { target: { id: x.target, slot: n } } : {}), ...(x.target && x.mode === 'bm' ? { detail: 'Dynamic' } : {}), since,
    ...(n === 2 && talker ? { talker: enrich({ callsign: talker.callsign, name: talker.name, place: talker.place, id: talker.id, since: talker.since }, x.mode) } : {}),
    // MOCK_SPLIT_TS1=ysf: the TS1 talker of the Now calling bar (ts1Call) is on the slot's status too, so its card shows the caller.
    ...(n === 1 && mockTalker !== 'none' && ts1Call() ? { talker: { callsign: 'N1CALL', name: 'Sam Example', place: `Shelbyville, XX, ${COUNTRY['Shelbyville, XX'].country}`, ...COUNTRY['Shelbyville, XX'], since: iso(now() - 12e3) } } : {}) };
}
function modeStatus(name: string) {
  const d = defOf(name)!, on = name === active;
  return {
    mode: name, title: d.title, active: on, state: !on ? 'idle' : state === 'idle' ? 'ready' : state, ...(on && name === 'dstar' && target.startsWith('REF') ? { detail: target + (dstarRO ? ' · receive only' : ' · read/write'), ...(dstarRO && state === 'connected' ? { receiveOnly: true } : {}) } : {}),
    ...(on && target ? { target: { id: target, ...(linkMock && name === 'dmr' ? { name: 'WorldWide' } : {}), ...(name === 'allstar' ? { name: allstarInfo(target)?.callsign } : {}), ...(name === 'dstar' ? { name: HOSTS_ALL.dextra.find((h) => target.startsWith(h.value))?.name } : {}), ...(bothSlots(name) ? { slot: tunes[name]?.slot ?? 2 } : {}) } } : {}), ...(on ? { since } : {}), ...(on && state === 'error' ? { error: `link to ${target}: iax2: call rejected by node ${target}: No authority found (cause code 50)` } : {}),
    ...(on && hat && !split && name === 'bm' ? { slots: hatSlots.map((h) => ({ slot: h.slot, ...(dup[h.slot] ? { target: { id: dup[h.slot], slot: h.slot } } : {}), state: state === 'idle' || !dup[h.slot] ? 'ready' : state, ...(process.env.MOCK_MAP === '1' ? mapTalker(h.slot) : talker && h.slot === 2 && dup[2] ? { talker: { ...enrich({ callsign: talker.callsign, name: talker.name, place: talker.place, id: talker.id, since: talker.since }, name), target: dup[2], ...(mockRF() ? { via: 'rf', slot: 2 } : {}) } } : {}) })) } : {}),
    ...(on && talker ? { talker: { ...enrich({ callsign: talker.callsign, name: talker.name, place: talker.place, id: talker.id, since: talker.since }, name), ...(target ? { target } : {}), ...(mockRF() ? { via: 'rf', slot: 2 } : {}) } } : {}),
    ...(on && linkDownMock && name === 'dmr' && target ? { linkDown: [{ slot: 0, tg: Number(target) }] } : {}),
    ...(on && linkUpMock && name === 'dmr' && target ? { linkUp: [{ slot: 2, tg: Number(target), until: iso(now() + 72e3), seconds: 88 }] } : {}),
    ...(on && name === 'allstar' && target ? { link: { codec: 'opus', rxVoiceFull: 4, rxVoiceMini: 1250, txVoice: 0, vnakSent: 0, vnakRecv: 0, retransmits: 0, parseErrors: 0, dropped: 0, gaps: 0 } } : {}),
    ...(name === 'allstar' || name === 'echolink' ? { registration: { registered: isConfigured(d), ready: isConfigured(d), dnsOk: true, publicIp: '203.0.113.7', lastSuccess: iso(now() - 600e3) } } : {}),
  };
}
const modeList = () => MODES.map((d) => ({
  name: d.name, title: d.title, targetLabel: d.targetLabel, targetHelp: d.targetHelp, needsHost: d.needsHost, ...(ambeNeeded(d) ? { needsAmbe: true } : {}), ...(d.experimental ? { experimental: true } : {}),
  fields: d.fields, settings: { values: Object.fromEntries(Object.entries(values[d.name] ?? {})) }, secretsSet: secrets[d.name] ?? {},
  configured: isConfigured(d), ...(missingOf(d).length ? { missing: missingOf(d).map((f) => f.key) } : {}), saved: !!values[d.name] || !!secrets[d.name],
  ...(hat && d.name === 'dstar' && rxtMode() !== 'dstar' ? { radioWarning: 'D-Star plays in the browser only. The hat in DMR mode does not transmit it.' } : {}),
  ...(hat ? { hat: true } : {}),
  ...(hat && HAT_RADIO[d.name] && !(d.name === 'dstar' && rxtMode() === 'dstar') ? { radio: HAT_RADIO[d.name], ...(HAT_RADIO[d.name].endsWith('repacked') ? {} : { hatVocoder: true, needsAmbe: true }) } : {}),
  ...(linkMock && d.name === 'dmr' ? { statics: [{ slot: 2, group: 3100 }] } : {}), // the IPSC3 server's call channel
  ...(hat && d.name === 'bm' ? { connection: 'homebrew', lastSlots: hatSlots.map((h) => ({ id: h.tg, slot: h.slot })) } : {}),
  ...(bothSlots(d.name) ? { slots: [1, 2], slot: tunes[d.name]?.slot ?? 2 } : {}), ...(tunes[d.name]?.unlinked ? { unlinked: true } : {}), ...(tunes[d.name]?.target ? { last: { id: tunes[d.name].target, ...(bothSlots(d.name) ? { slot: tunes[d.name].slot ?? 2 } : {}) } } : {}), active: split ? d.name === sp[1].mode || d.name === sp[2].mode : d.name === active, ...(d.name === bgMode() ? { background: true } : {}), status: d.name === bgMode() ? bgStatus(d.name) : split && (d.name === sp[1].mode || d.name === sp[2].mode) ? slotStatus(d.name === sp[2].mode ? 2 : 1) : modeStatus(d.name),
}));

// ---- Favorites.
let favs: { id: number; mode: string; target: string; label: string; group: string; position: number; pinned: boolean; pinPosition?: number; slot?: number }[] = [
  { id: 1, mode: 'allstar', target: '2000', label: 'Main hub', group: 'Hubs', position: 0, pinned: true },
  { id: 12, mode: 'allstar', target: '1997', label: 'Test net', group: 'Hubs', position: 2, pinned: false },
  { id: 13, mode: 'allstar', target: '1998', label: 'Test repeater', group: 'Hubs', position: 3, pinned: true },
  { id: 14, mode: 'allstar', target: '2001', label: 'Test link', group: 'Hubs', position: 4, pinned: false },
  { id: 15, mode: 'allstar', target: '2002', label: 'Unreachable', group: 'Hubs', position: 5, pinned: false },
  { id: 3, mode: 'bm', target: '91', label: 'World-wide', group: 'DMR', position: 0, pinned: true },
  { id: 4, mode: 'bm', target: '3100', label: 'USA', group: 'DMR', position: 1, pinned: false },
  { id: 10, mode: 'bm', target: '92', label: 'Test TS1', group: 'DMR', position: 2, pinned: false, slot: 1 },
  { id: 11, mode: 'bm', target: '93', label: 'Test TS2', group: 'DMR', position: 3, pinned: false, slot: 2 },
  { id: 5, mode: 'ysf', target: 'YSF-TEST', label: 'Test reflector', group: '', position: 0, pinned: false },
  { id: 6, mode: 'm17', target: 'M17-XXX C', label: 'M17 test', group: '', position: 0, pinned: true },
  { id: 7, mode: 'echolink', target: 'N1CALL-L', label: 'N1CALL-L', group: '', position: 0, pinned: false },
  { id: 8, mode: 'tgif', target: '31665', label: 'TGIF test', group: '', position: 0, pinned: false },
  { id: 9, mode: 'p25', target: '10100', label: 'P25 test', group: '', position: 0, pinned: false },
];
if (hat) {
  // TGs 91-98 on BrandMeister, with placeholder names; 91 and 92 on TS1, the rest on TS2.
  const names = ['Worldwide', 'Region 1', 'Region 2', 'Local net A', 'Local net B', 'Tech talk', 'Rag chew', 'Test'];
  favs = [...favs.filter((f) => f.mode !== 'bm'), ...names.map((label, i) => ({ id: 20 + i, mode: 'bm', target: String(91 + i), label, group: '', position: i, pinned: i === 0, slot: i < 2 ? 1 : 2 }))];
}
// The Pinned row has its own order across modes; at the start it is the order the list was shown in (mode, position).
[...favs].filter((f) => f.pinned).sort((a, b) => a.mode.localeCompare(b.mode) || a.position - b.position).forEach((f, i) => { f.pinPosition = i; });
const pinEnd = () => favs.reduce((n, f) => (f.pinned ? Math.max(n, (f.pinPosition ?? 0) + 1) : n), 0);
let nextFav = 30;
const sortedFavs = () => [...favs].sort((a, b) => a.mode.localeCompare(b.mode) || a.group.localeCompare(b.group) || a.position - b.position).map((f) => ({ ...f, pinPosition: f.pinned ? f.pinPosition ?? 0 : 0, info: f.mode === 'allstar' ? allstarInfo(f.target) : null }));

// ---- Now calling (the lookup strip). A call with a country (enrich() made its place "City, ST, Country") sends city, state and country like the server, so the bar reads the place once; any other sends only its location.
const callOf = (c: Call, active_: boolean, start: number, end?: number) => ({ id: `${c.mode}-${c.callsign}-${start}`, kind: c.mode, call: c.callsign, name: c.name, ...(c.cc ? { city: c.place.split(', ')[0], state: c.place.split(', ')[1], country: c.country, cc: c.cc } : { location: c.place }), ...(c.id ? { dmrId: String(c.id) } : {}), ...(c.node ? { node: c.node, desc: c.desc } : {}), target: c.target, start: iso(start), ...(end ? { end: iso(end) } : {}), active: active_ });
const callFor = (h: HeardRow): Call => enrich({ callsign: h.callsign, name: h.name, place: h.place, id: h.id, mode: h.mode, target: h.target }, h.mode);
// Split with MOCK_SPLIT_TS1=ysf: a YSF talker on TS1 all the time (every call in Split carries its hat slot).
const ts1Call = () => (split && process.env.MOCK_SPLIT_TS1 === 'ysf' && sp[1].mode === 'ysf' ? { ...callOf({ callsign: 'N1CALL', name: 'Sam Example', place: `Shelbyville, XX, ${COUNTRY['Shelbyville, XX'].country}`, ...COUNTRY['Shelbyville, XX'], mode: 'ysf', target: sp[1].target }, true, now() - 12e3), slot: 1 } : null);
const nowCalling = () => {
  if (process.env.MOCK_MAP === '1') return mapCalling();
  const n = nowCalling0(), t1 = ts1Call();
  if (!t1) return n;
  return n.current ? { ...n, calls: [t1, n.current] } : { ...n, current: t1 };
};
// MOCK_MAP=1: made-up callers at real places for the Now Calling map (#/map), a new one every 11 s, two at once now and then, one with no known place.
const mapPeople: [string, string, string, string, string, string][] = [
  ['N0CALL', 'Pat', 'Springfield', 'Illinois', 'United States', 'US'], ['N4CALL', 'Sam', 'Nashville', 'Tennessee', 'United States', 'US'], ['N5CALL', 'Alex', 'Denver', 'Colorado', 'United States', 'US'],
  ['VE1CALL', 'Robin', 'Halifax', 'Nova Scotia', 'Canada', 'CA'], ['', '', '', '', '', ''], ['N8CALL', 'Chris', 'Tampa', 'Florida', 'United States', 'US'], ['G4CALL', 'Jo', 'Leeds', 'England', 'United Kingdom', 'GB'], ['JA3CALL', 'Ken', 'Osaka', '', 'Japan', 'JP'],
];
const mapT0 = now() - 1000;
const mapCalling = () => {
  const n = Math.floor((now() - mapT0) / 11000), all = [];
  for (let i = Math.max(0, n - 10); i <= n; i++) {
    const [call, first, city, state, country, cc] = mapPeople[i % mapPeople.length], pair = i % mapPeople.length === 6, at = mapT0 + i * 11000 - (pair ? 4000 : 0), end = at + (i % mapPeople.length === 5 ? 13000 : 8000), on = now() < end;
    if (at <= now()) all.push({ id: `map-${i}`, kind: active, call, first, city, state, country, cc, dmrId: String(1234560 + (i % mapPeople.length)), target: pair ? '235' : '91', slot: pair ? 2 : 1, start: iso(at), ...(on ? {} : { end: iso(end) }), active: on });
  }
  const live = all.filter((c) => c.active);
  return { current: live[live.length - 1] ?? null, ...(live.length > 1 ? { calls: live } : {}), recent: all.filter((c) => !c.active).reverse().slice(0, 10) };
};
/** The map's caller on a slot of the hat, as that slot's talker, so the tiles and the pins agree with the map. */
const mapTalker = (slot: number) => {
  const n = mapCalling(), c = (n.calls ?? (n.current ? [n.current] : [])).find((x) => x.slot === slot);
  return c ? { talker: { callsign: c.call, name: c.first, id: Number(c.dmrId), since: c.start, target: c.target } } : {};
};
const nowCalling0 = () => ({
  // With no mode selected an RF call (the MMDVM hat) shows as "via RF" and is not passed on.
  current: talker ? (active ? { ...callOf(enrich({ callsign: talker.callsign, name: talker.name, place: talker.place, id: talker.id, mode: active, target }, active), true, Date.parse(talker.since)), ...(hat && active === 'bm' ? { slot: 2 } : {}) }
    : { ...callOf({ callsign: '', name: '', place: '', id: talker.id, mode: 'rf', target: '91' }, true, Date.parse(talker.since)), via: 'rf', slot: 2, noMode: true }) : null,
  recent: heard.filter((h) => h.end).sort((a, b) => b.start - a.start).slice(0, 10).map((h) => ({ ...callOf(callFor(h), false, h.start, h.end), ...(split ? { slot: h.mode === sp[1].mode ? 1 : 2 } : {}) })),
});
const heardJSON = () => [...heard].sort((a, b) => b.start - a.start).map((h) => enrich(h, h.mode)).map((h) => ({ mode: h.mode, callsign: h.callsign, name: h.name, place: h.place, ...(h.id ? { id: h.id } : {}), target: h.target, start: iso(h.start), ...(h.via ? { via: h.via } : {}), ...(h.ber !== undefined ? { ber: h.ber, loss: h.loss ?? 0 } : {}), ...(h.end ? { end: iso(h.end), durationNs: (h.end - h.start) * 1e6 } : {}) }));

// ---- Radio levels (the sound chip) and the caller lookup lists.
const level = (on: boolean) => ({ RMSDb: on ? -24 + Math.random() * 6 : -60, PeakDb: on ? -12 + Math.random() * 4 : -55, Active: on, Clipped: 0, Frames: 480 });
// The mock's sound chip has a microphone boost control.
const radioLevels = () => ({ CaptureVolume: station.radio.rxVolume, PlaybackVolume: station.radio.txVolume, CaptureSteps: CAP_STEPS, CaptureStep: capStep(), CaptureDb: capDb(capStep()), PlaybackSteps: PLAY_STEPS, PlaybackStep: playStep(), PlaybackDb: playDb(playStep()), BoostAvailable: true, Boost: !!station.radio.rxBoost, Rx: level(cos), Tx: level(ptt), DroppedRx: 0, DroppedTx: 0, Xruns: 0 });
let userList = { enabled: true, entries: 183204, nxdnEntries: 4812, updated: iso(now() - 86400e3), checked: iso(now() - 3600e3), size: 9.4e6, busy: false };
let hamdb = { enabled: true, cached: 0, today: 0, dailyMax: 5000 };

// Sign-in. Default: nodespot's own account, admin / pass. MOCK_LINUX=1 (also with MOCK_FIRSTRUN and MOCK_SETUP): the Linux user
// nodespot / raspberry1. MOCK_SETUP=1: nobody has signed in yet (needed). Five wrong passwords are rate limited.
const linuxLogin = process.env.MOCK_LINUX === '1' || process.env.MOCK_SETUP === '1' || !!process.env.MOCK_FIRSTRUN;
const account = { id: 1, username: linuxLogin ? 'nodespot' : 'admin', linux: linuxLogin };
let accountPassword = linuxLogin ? 'raspberry1' : 'pass';
let wrongLogins = 0;
let setupNeeded = process.env.MOCK_SETUP === '1' || !!process.env.MOCK_FIRSTRUN;
// Simulated update: apply runs ~6s, then the "server" restarts (SSE streams close) and reports the new version.
let mockVersion = '2.0.0';
let mockInstance = Math.random().toString(16).slice(2, 10);
let mockChannel: 'stable' | 'beta' = 'stable';
// MOCK_UPDATE=<version>: that version is on offer from the start (the Dashboard's update banner).
const candidate = () => process.env.MOCK_UPDATE || (mockChannel === 'beta' ? '2.1.0~beta.1' : '2.0.1');
let updJob: 'idle' | 'running' | 'succeeded' = 'idle';
let updChecked: string | null = process.env.MOCK_UPDATE ? new Date().toISOString() : null;
let updLater = '';
let restartClients: () => void = () => {};
const upgradable = () => updChecked !== null && mockVersion !== candidate();
const updInfo = () => ({
  os: osInfo(),
  available: true, reason: null, applyReason: null, channel: mockChannel, installed: mockVersion, candidate: updChecked ? candidate() : '', upgradable: upgradable(), job: updJob,
  jobLog: updJob === 'running' ? 'Reading package lists...\nUnpacking nodespot (0.2.0) over (0.1.0) ...' : updJob === 'succeeded' ? 'Setting up nodespot (0.2.0) ...' : '',
  notes: upgradable() ? '- New **Updates** section in Settings\n- Faster dashboard\n\nThanks for testing <script>alert(1)</script>' : null, checked: updChecked,
});
// Simulated OS (apt) updates: a security package, an ordinary package, a reboot-required toggle.
const osAll = [
  { name: 'ffmpeg', from: '7:5.1.5-1', to: '7:5.1.6-1', security: false },
  { name: 'libssl3', from: '3.0.11-1~deb12u1', to: '3.0.13-1~deb12u2', security: true },
  { name: 'linux-image-rpi-v8', from: '6.1.63-1+rpt1', to: '6.1.69-1+rpt1', security: false },
  { name: 'tzdata', from: '2024a-0+deb12u1', to: '2024b-0+deb12u1', security: false },
];
let osChecked: string | null = new Date().toISOString(), osChecking = false, osJob: 'idle' | 'running' | 'succeeded' = 'idle', osApplied = false, osReboot = false;
const osPkgs = () => (osApplied || hat ? [] : osAll);
const osInfo = () => ({
  available: true, reason: null, checkedAt: osChecked, checking: osChecking, error: null, packages: osPkgs(), keptBack: osApplied ? [] : ['raspi-firmware'],
  rebootRequired: osReboot, rebootPkgs: osReboot ? ['linux-image-rpi-v8'] : [], job: osJob,
  jobLog: osJob === 'running' ? 'Reading package lists...\nUnpacking libssl3 (3.0.13-1~deb12u2) over (3.0.11-1~deb12u1) ...' : osJob === 'succeeded' ? 'Setting up libssl3 (3.0.13-1~deb12u2) ...\nSetting up ffmpeg (7:5.1.6-1) ...' : '',
});
const osBadge = () => ({ nodespot: upgradable(), nodespotVersion: upgradable() ? candidate() : '', os: osPkgs().length, security: osPkgs().filter((p) => p.security).length, reboot: osReboot, later: upgradable() && updLater === candidate() });
const system = () => ({ updateAvailable: upgradable(), updateVersion: upgradable() ? candidate() : '', hostname: 'node-demo', cpuTemp: 44 + Math.random() * 6, load: [0.12, 0.1, 0.05].map((x) => x + Math.random() * 0.1), memTotal: 1024e6, memAvailable: 512e6, uptime: 120660 + Math.floor(process.uptime()), node: { running: nodeRunning, mode: active, uptime: nodeRunning ? 18000 : null, error: nodeRunning ? null : 'control socket unreachable' }, version: mockVersion });

export function mockApi(): Plugin {
  const sessions = new Map<string, typeof account>();
  const clients = new Set<{ res: ServerResponse }>();
  const json = (res: ServerResponse, code: number, body?: unknown) => {
    res.statusCode = code;
    if (body !== undefined) { res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify(body)); } else res.end();
  };
  const err = (res: ServerResponse, code: number, msg: string, c: string) => json(res, code, { error: msg, code: c });
  let rawBody = '';
  const readBody = (req: IncomingMessage) => new Promise<any>((ok) => { let d = ''; req.on('data', (c) => (d += c.toString('latin1'))); req.on('end', () => { rawBody = d; try { ok(d ? JSON.parse(d) : {}); } catch { ok({}); } }); });
  const sse = (c: { res: ServerResponse }, ev: string, data: unknown) => c.res.write(`event: ${ev}\ndata: ${JSON.stringify(data)}\n\n`);
  restartClients = () => { clients.forEach((c) => c.res.end()); clients.clear(); };
  const broadcast = (ev: string, f: () => unknown) => clients.forEach((c) => { const d = f(); if (d !== undefined) sse(c, ev, d); });
  const pushNode = () => broadcast('node', () => nodeJSON());
  const stopTone = () => { if (testTone) { clearTimeout(testTone); testTone = null; ptt = false; pushNode(); } };
  const event = (kind: string, extra: Record<string, unknown> = {}) => broadcast('nodeevent', () => ({ kind, mode: active, at: iso(now()), ...extra }));

  // The one active mode: select it, optionally connect a target (a connect takes a moment).
  const selectMode = (mode: string, t?: string, slot?: number) => {
    active = mode; talker = null; cos = false;
    since = iso(now());
    if (mode && t) tunes[mode] = { target: t, ...(bothSlots(mode) ? { slot: slot === 1 ? 1 : slot === 2 ? 2 : tunes[mode]?.slot ?? 2 } : {}) };
    else if (mode && !tunes[mode]?.unlinked && tunes[mode]?.target) t = tunes[mode].target;
    if (hat && !split && mode === 'bm' && t) dup[tunes[mode]?.slot ?? 2] = t;
    if (!mode) { target = ''; state = 'idle'; } else if (t) { target = t; state = 'connecting'; setTimeout(() => { if (active === mode && target === t) { state = mode === 'allstar' && t === '2002' ? 'error' : 'connected'; since = iso(now()); pushNode(); event('state', { state }); } }, 1200); } else if (mode === 'echotest') { target = ''; state = 'connected'; } else { target = ''; state = 'idle'; }
    pushNode();
  };
  const sched = createSchedules({
    current: () => ({ mode: active, target: state === 'idle' ? '' : target }),
    link: (mode, t) => selectMode(mode, t),
    unlink: () => { target = ''; state = 'idle'; talker = null; pushNode(); },
    modes: () => MODES.map((m) => m.name),
    broadcast, pushNode,
  });

  return {
    name: 'nodespot-mock',
    // MOCK_INSECURE=1: the page acts as plain http, so push-to-talk shows "PTT needs HTTPS" (also ?insecure=1).
    transformIndexHtml: () => (process.env.MOCK_INSECURE === '1' ? [{ tag: 'script', children: 'window.__MOCK_INSECURE=true', injectTo: 'head-prepend' as const }] : []),
    configureServer(server) {
      let tick = 0;
      setInterval(() => {
        tick++;
        // A talker on the active mode for 8 s of every 30 s, once it is connected.
        const rfOnly = !active && nodeRunning && (station.radio as Record<string, any>).preset === 'mmdvm' && tick % 30 < 8;
        const want = mockTalker !== 'none' && (rfOnly || (active && state === 'connected' && nodeRunning && mockTalker !== 'local' && (mockTalker === 'remote' || mockRF() || (hat && active === 'bm') || tick % 30 < 8)));
        if (rfOnly && !talker) {
          talker = { callsign: '', name: '', place: '', id: 1234567, since: iso(now()) };
          heard.push({ mode: 'rf', callsign: '', name: '', place: '', id: 1234567, target: '91', start: now(), via: 'rf' });
          event('talk_start', { talker });
        } else if (want && !talker) {
          const pool = CALLERS.filter((c) => c.mode === active); const c = hat && active === 'bm' ? CALLERS.find((x) => x.mode === 'bm' && x.callsign === 'N1CALL')! : (mockTalker === 'remote' ? pool[pool.length - 1] : pool[Math.floor(tick / 30) % Math.max(1, pool.length)]) ?? CALLERS[0];
          talker = { callsign: c.callsign, name: c.name, place: c.place, id: c.id, since: iso(now()) }; cos = true;
          heard.push({ mode: active, callsign: c.callsign, name: c.name, place: c.place, id: c.id, target, start: now(), ...(mockRF() ? { via: 'rf' } : {}) });
          event('talk_start', { talker });
        } else if (!want && talker) {
          const h = [...heard].reverse().find((x) => !x.end); if (h) { h.end = now(); if (h.via === 'rf') { Object.assign(h, { ber: 0.008, loss: 0 }); event('rfquality', { text: 'call' }); } }
          const was = talker; talker = null; cos = false;
          event('talk_end', { talker: was });
          heard.splice(0, Math.max(0, heard.length - 100));
        }
        const bgNow = !!bgMode() && Math.floor(now() / 1000) % 30 >= 16 && Math.floor(now() / 1000) % 30 < 22;
        if (bgNow !== bgTalking) {
          bgTalking = bgNow;
          const c = CALLERS.find((x) => x.callsign === 'N1CALL')!;
          if (bgNow) heard.push({ mode: 'bm', callsign: c.callsign, name: c.name, place: c.place, id: c.id, target: '91', start: now() });
          else { const h = [...heard].reverse().find((x) => x.mode === 'bm' && !x.end); if (h) h.end = now(); }
        }
        pushNode();
        broadcast('nowcalling', () => nowCalling());
        if (tick % 10 === 0) broadcast('system', system);
      }, 1000);
      setInterval(() => clients.forEach((c) => c.res.write(': ping\n\n')), 15000);

      server.middlewares.use(async (req, res, next) => {
        const url = new URL(req.url ?? '/', 'http://x');
        if (!url.pathname.startsWith('/api/')) return next();
        if (Date.now() < downUntil) { req.socket.destroy(); return; } // simulated restart after a restore
        res.setHeader('X-nodespot-Instance', mockInstance);
        const p = url.pathname.slice(4), m = req.method ?? 'GET';
        const cookie = /nodespot_session=([^;]+)/.exec(req.headers.cookie ?? '')?.[1];
        const user = cookie ? sessions.get(cookie) : undefined;
        if (m !== 'GET' && req.headers['x-nodespot'] !== '1') return err(res, 403, 'missing X-nodespot header', 'csrf');
        const body = m === 'GET' ? {} : await readBody(req);
        const login = (u: typeof account) => { const tok = Math.random().toString(36).slice(2); sessions.set(tok, u); res.setHeader('Set-Cookie', `nodespot_session=${tok}; Path=/; HttpOnly; SameSite=Strict`); };

        if (p === '/setup/first-run' && m === 'POST') return firstRunAction(body.action) ? json(res, 204) : err(res, 409, 'the first run cannot do that now', 'first_run');
        if (p === '/setup' && m === 'GET') {
          const firstRun = firstRunNow();
          if (firstRun === null) { req.socket.destroy(); return; } // nodespot or the Pi restarting
          return json(res, 200, { needed: setupNeeded, hotspot: process.env.MOCK_HOTSPOT === '1', station: !stationSet, linuxLogin, ...(process.env.MOCK_NOBODY === '1' && setupNeeded ? { nobody: true } : {}), ...(firstRun ? { firstRun } : {}) });
        }
        if (p === '/login' && m === 'POST') {
          if (firstRunNow() !== undefined) return err(res, 409, 'the first run is not over', 'first_run');
          if (wrongLogins >= 5) return err(res, 429, 'too many attempts', 'rate_limited');
          if (body.username !== account.username || body.password !== accountPassword) { wrongLogins++; return err(res, 401, 'invalid username or password', 'bad_credentials'); }
          wrongLogins = 0; setupNeeded = false; login(account); return json(res, 200, account);
        }
        if (p === '/logout') { if (cookie) sessions.delete(cookie); return json(res, 204); }
        if (handleBackup({ m, p, body, raw: rawBody, res, user, restored: () => { if (!stationSet) { stationSet = true; station.callsign = 'N0CALL'; } }, json: (c, b) => json(res, c, b), err: (c, msg, code) => json(res, c, { error: msg, code }), restart: () => restartClients() })) return;
        if (!user) return err(res, 401, 'authentication required', 'unauthorized');
        let mm: RegExpExecArray | null;
        if (handleVocoder({ extra: () => (ambeNeeded(defOf('echotest')!) ? ['echotest'] : []), m, p, user, json: (c, b) => json(res, c, b), err: (c, msg, code) => json(res, c, { error: msg, code }) })) return;
        if (handleAmbe({ m, p, user, body, mmdvm: (station.radio as Record<string, any>).preset === 'mmdvm', changed: pushNode, json: (c, b) => json(res, c, b), err: (c, msg, code) => json(res, c, { error: msg, code }) })) return;
        if (handleQso({ m, p, url, body, raw: rawBody, user, json: (c, b) => json(res, c, b), err: (c, msg, code) => json(res, c, { error: msg, code }), file: (name, mime, text, count) => { res.statusCode = 200; res.setHeader('Content-Type', mime); res.setHeader('Content-Disposition', `attachment; filename="${name}"`); res.setHeader('X-QSO-Count', String(count)); res.end(text); } })) return;
        if (handleWifi({ m, p, url, body, user, json: (c, b) => json(res, c, b), err: (c, msg, code) => json(res, c, { error: msg, code }) })) return;
        if (handleSystem({ m, p, url, body, user, json: (c, b) => { if (p === '/audio/ptt' && m === 'PUT') broadcast('settings', () => settingsJSON()); return json(res, c, b); }, err: (c, msg, code) => json(res, c, { error: msg, code }), file: (name, text) => { res.statusCode = 200; res.setHeader('Content-Type', 'application/gzip'); res.setHeader('Content-Disposition', `attachment; filename="${name}"`); res.end(text); } })) return;

        if (p === '/session') return json(res, 200, user);
        if (p === '/password') {
          if (body.current !== accountPassword) return err(res, 403, 'current password is wrong', 'bad_credentials');
          if (String(body.new ?? '').length < 8) return err(res, 400, 'password must be at least 8 characters', 'bad_request');
          accountPassword = body.new; return json(res, 204);
        }
        if (p === '/events') {
          res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache', Connection: 'keep-alive' });
          const c = { res };
          clients.add(c); req.on('close', () => clients.delete(c));
          sse(c, 'hello', { user, version: mockVersion, instance: mockInstance, settings: settingsJSON(), setupNeeded: !stationSet });
          sse(c, 'node', nodeJSON());
          sse(c, 'nowcalling', nowCalling());
          sse(c, 'updates', osBadge());
          sse(c, 'system', system()); sse(c, 'favorites', sortedFavs()); sse(c, 'schedules', sched.snapshot());
          return;
        }

        // ---- The node: status, modes, station, the one active mode.
        if (p === '/node' && m === 'GET') return json(res, 200, nodeJSON());
        if (p === '/node/reload' && m === 'POST') { return json(res, 200, nodeJSON()); }
        // Both states are a simplex login (BrandMeister keeps statics on one slot). MOCK_BM_WRONG=1 (with MOCK_HAT=1): no API key, so TG 91 still sits on TS1 and the list flags it
        // (wrongSlot, "Not delivered"); nothing is moved, so there is no note. MOCK_BM_MOVED=1 (with MOCK_HAT=1): an API key is set and the node moved the statics to the simplex slot, so the list shows the note.
        const bmHead = { deviceId: 123456701, duplex: false, simplexSlot: 0, fetchedAt: iso(now()), info: { id: 123456701, callsign: 'N0CALL', status: 'Connected', master: 'bm-master2.example.net' } };
        if (p === '/bm' && m === 'GET' && hat && process.env.MOCK_BM_WRONG === '1') return json(res, 200, { ...bmHead, keySet: false,
          subscriptions: [{ slot: 1, talkgroup: 91, kind: 'static', wrongSlot: true }, { slot: 0, talkgroup: 3100, kind: 'static' }] });
        if (p === '/bm' && m === 'GET' && hat && process.env.MOCK_BM_MOVED === '1') return json(res, 200, { ...bmHead, keySet: true,
          subscriptions: [{ slot: 0, talkgroup: 91, kind: 'static' }, { slot: 0, talkgroup: 3100, kind: 'static' }],
          staticsNote: 'BrandMeister moved 2 statics to the simplex slot: TG 91 (TS1), TG 3100 (TS2).' });
        if (p === '/bm' && m === 'GET' && hat) return json(res, 200, { deviceId: 123456701, duplex: true, simplexSlot: 0, keySet: true, fetchedAt: iso(now()), info: { id: 123456701, callsign: 'N0CALL', status: 'Connected', master: 'bm-master2.example.net' },
          subscriptions: hatSlots.filter((h) => (h.kind === 'static' && !bmStatics.length) || (h.kind === 'dynamic' && !!dup[h.slot])).map((h) => ({ slot: h.slot, talkgroup: +(h.kind === 'dynamic' ? dup[h.slot] : h.tg), kind: h.kind, ...(h.kind === 'dynamic' ? { expiresAt: iso(now() + 14 * 60e3) } : {}) })).concat(bmStatics) });
        // The presets of the Add mode forms (internal/native/mode/dv/presets.go).
        if (p === '/connections/presets' && m === 'GET') return json(res, 200, [
          { id: 'freestar', kind: 'freestar', name: 'FreeSTAR', port: 62031 },
          { id: 'ipsc2', kind: 'dmrplus', name: 'DMR+ IPSC2', port: 62031, hostList: 'dmr-other' },
          { id: 'ipsc3-vkdmr', kind: 'ipsc3', name: 'VKDMR', port: 55555, hosts: ['vkdmr.ipsc3.example.net'] },
          { id: 'ipsc3-zl', kind: 'ipsc3', name: 'IPSC3 ZL', port: 55555, hosts: ['zl.ipsc3.example.net'] },
          { id: 'ipsc3-uk', kind: 'ipsc3', name: 'IPSC3 UK', port: 62031, hosts: ['uk.ipsc3.example.net'] },
          { id: 'ipsc3-us', kind: 'ipsc3', name: 'IPSC3 US', port: 62031, hosts: ['us.ipsc3.example.net'] },
          { id: 'ipsc3-freedmr-uk', kind: 'ipsc3', name: 'FreeDMR-UK IPSC3', port: 62031, hosts: ['freedmr-uk.ipsc3.example.net'] },
          { id: 'custom', kind: 'dmrplus', name: 'Custom', hostList: 'dmr-other' },
        ]);
        if (p === '/connections' && m === 'POST') return json(res, 201, { id: 'dmr:k3x9q2', name: String(body.name || 'Connection') });
        if (p === '/modes' && m === 'GET') return json(res, 200, modeList());
        if ((mm = /^\/modes\/([a-z0-9]+)$/.exec(p)) && (m === 'PUT' || m === 'DELETE')) {
          const d = defOf(mm[1]); if (!d) return err(res, 404, 'unknown mode', 'not_found');
          if (m === 'DELETE') { if (active === d.name) selectMode(''); delete values[d.name]; delete secrets[d.name]; delete tunes[d.name]; return json(res, 204); }
          const v: Record<string, string> = (body.values ?? {}) as Record<string, string>;
          const clr = Array.isArray(body.clear) ? (body.clear as string[]) : [];
          const badClear = clr.find((k) => !d.fields.some((f) => f.key === k && f.secret));
          if (badClear) return err(res, 409, `${d.title}: "${badClear}" is not a saved password`, 'node_refused');
          for (const k of clr) delete secrets[d.name]?.[k];
          for (const f of d.fields) {
            if (!(f.key in v)) continue;
            if (f.secret) { if (v[f.key] !== '') (secrets[d.name] ??= {})[f.key] = true; } else (values[d.name] ??= {})[f.key] = String(v[f.key]);
          }
          const miss = d.fields.find((f) => f.required && !f.secret && (values[d.name]?.[f.key] ?? '') === '' && !f.default && !stationVal(f));
          if (miss) return err(res, 400, `${miss.label} is required`, 'bad_request');
          return json(res, 200, modeList());
        }
        if (p === '/station') {
          if (m === 'GET') return json(res, 200, { ...station, singleMode: station.singleMode ?? board32, active: active ? { mode: active, target: target ? { id: target } : undefined } : undefined });
          if (m === 'PUT') {
            if (!/^[A-Za-z0-9/]{3,12}$/.test(String(body.callsign ?? ''))) return err(res, 400, 'enter the station callsign', 'bad_request');
            const ids: [string, number][] = [['dmrId', 16777215], ['nxdnId', 65535]];
            for (const [k, max] of ids) {
              const n = Number(body[k] ?? 0);
              if (!Number.isInteger(n) || n < 0 || n > max) return err(res, 400, `${k === 'dmrId' ? 'DMR' : 'NXDN'} ID must be 1 to ${max}`, 'bad_request');
            }
            station.callsign = String(body.callsign).toUpperCase();
            for (const [k] of ids) { if (body[k]) station[k] = Number(body[k]); else delete station[k]; }
            if (typeof body.singleMode === 'boolean') station.singleMode = body.singleMode; else delete station.singleMode; // unset: the board's default (off on 32-bit)
            if (body.display) station.display = body.display; else delete station.display;
            if (body.radio) {
              for (const k of ['preset', 'pttGpio', 'pttActiveLow', 'cosSource', 'cosActiveLow', 'ctcssSource', 'ctcssActiveLow', 'sa818']) delete (station.radio as Record<string, unknown>)[k];
              const before = JSON.stringify([station.radio.frequencyMHz, station.radio.tone, station.radio.squelch, station.radio.narrow, station.radio.fmAudioHz, station.radio.sa818Volume ?? 8, station.radio.sa818Tail, station.radio.sa818Filter]);
              for (const k of ['sa818Volume', 'sa818Tail', 'sa818Filter', 'narrow', 'fmAudioHz']) delete (station.radio as Record<string, unknown>)[k];
              const vol = body.radio.sa818Volume;
              if (vol !== undefined && (!Number.isInteger(vol) || vol < 1 || vol > 8)) return err(res, 400, 'radio: SA818 volume must be 1 to 8', 'bad_request');
              Object.assign(station.radio, body.radio);
              // Like the node: a changed channel or module value programs the SA818 when the interface has one.
              const after = JSON.stringify([station.radio.frequencyMHz, station.radio.tone, station.radio.squelch, station.radio.narrow, station.radio.fmAudioHz, station.radio.sa818Volume ?? 8, station.radio.sa818Tail, station.radio.sa818Filter]);
              if (before !== after && resolved().sa818 && station.radio.frequencyMHz) programSA818();
            }
            // Like the node: the sent id and advanced replace the saved ones, and the limits are the node's.
            const lim: Record<string, [number, number]> = { hangMs: [1, 10000], txTimeoutS: [1, 1800], rxAgcTargetDb: [-40, -6], txAgcTargetDb: [-40, -6], agcMaxDb: [1, 30], rxGainDb: [-20, 20], txGainDb: [-20, 20], rxLevelDb: [-6, 6], txLevelDb: [-6, 6], rxOnDelayMs: [0, 1000], txOnDelayMs: [0, 1000], txOffDelayMs: [0, 2000], intervalS: [1, 600], tailWindowS: [1, 600], endQuietS: [1, 600], wpm: [5, 60], pitchHz: [200, 2000], levelDb: [-60, -1] };
            for (const o of [body.advanced, body.id]) for (const [k, [lo, hi]] of Object.entries(lim)) {
              const v = o?.[k];
              if (v !== undefined && (typeof v !== 'number' || v < lo || v > hi)) return err(res, 400, `${k} must be ${lo} to ${hi}`, 'bad_request');
            }
            if (body.id?.voiceFile && !String(body.id.voiceFile).startsWith('/')) return err(res, 400, 'ID: voice file must be an absolute path', 'bad_request');
            if (body.id) station.id = { ...body.id };
            if (body.advanced) station.advanced = { ...body.advanced };
            stationSet = true; pushNode(); return json(res, 200, nodeJSON());
          }
        }
        if (p === '/select' && m === 'POST') {
          const mode = String(body.mode ?? '');
          if (mode && !defOf(mode)) return err(res, 400, 'unknown mode', 'bad_request');
          if (mode && !isConfigured(defOf(mode)!)) return err(res, 409, `${defOf(mode)!.title} is not set up yet`, 'not_configured');
          sched.manual(`manual select ${mode || 'idle'} by ${user.username}`);
          if (split && (+body.slot === 1 || +body.slot === 2)) {
            const n = +body.slot, other = sp[n === 1 ? 2 : 1].mode;
            if (mode && mode === other) return err(res, 409, 'on the other slot', 'on_other_slot');
            const t = body.target ? String(body.target) : mode && mode === sp[n].mode ? sp[n].target : mode && tunes[mode]?.target && !tunes[mode]?.unlinked ? tunes[mode].target : '';
            sp[n] = { mode, target: mode ? t : '', state: t ? 'connecting' : 'connected' };
            if (mode && t) tunes[mode] = { target: t, slot: n };
            if (n === 2) selectMode(mode, t || undefined, 2); else pushNode();
            if (mode && t) setTimeout(() => { if (sp[n].mode === mode) { sp[n].state = 'connected'; pushNode(); } }, 1200);
            return json(res, 200, nodeJSON());
          }
          selectMode(mode, body.target ? String(body.target) : undefined, +body.slot || undefined); return json(res, 200, nodeJSON());
        }
        if (p === '/connect' && m === 'POST') {
          if (!active) return err(res, 409, 'pick a mode first', 'no_mode');
          if (!String(body.target ?? '').trim()) return err(res, 400, 'a target is required', 'bad_request');
          sched.manual(`manual connect ${body.target} by ${user.username}`);
          selectMode(active, String(body.target), +body.slot || undefined); return json(res, 200, nodeJSON());
        }
        if (p === '/disconnect' && m === 'POST') {
          sched.manual(`manual disconnect by ${user.username}`);
          if (split && (+body.slot === 1 || +body.slot === 2)) {
            const n = +body.slot; if (sp[n].mode) tunes[sp[n].mode] = { ...tunes[sp[n].mode], unlinked: true }; sp[n].target = '';
            if (n === 2) { target = ''; state = 'idle'; talker = null; } pushNode(); return json(res, 200, nodeJSON());
          }
          if (hat && !split && active === 'bm' && (+body.slot === 1 || +body.slot === 2)) {
            // One slot of BrandMeister on the duplex hat: a dynamic talkgroup is dropped, a static one stays (the answer says so).
            const n = +body.slot;
            if (n === 2) { dup[2] = ''; talker = null; target = dup[1]; } pushNode();
            return json(res, 200, { ...nodeJSON(), ...(n === 1 ? { notice: 'TG 91 is static: remove it in SelfCare.' } : {}) });
          }
          if (active) tunes[active] = { ...tunes[active], unlinked: true };
          if (hat && !split) { dup[2] = ''; dup[1] = '91'; }
          target = ''; state = 'idle'; talker = null; pushNode(); return json(res, 200, nodeJSON());
        }
        if (p === '/heard' && m === 'GET') return json(res, 200, heardJSON().slice(0, +(url.searchParams.get('limit') ?? 50)));
        if (p === '/radio' && (m === 'GET' || m === 'PUT')) {
          if (m === 'PUT') { for (const k of ['rxVolume', 'txVolume']) if (body[k] != null && !(typeof body[k] === 'number' && body[k] >= 0 && body[k] <= 1)) return err(res, 400, `${k} must be 0 to 1`, 'bad_request');
            if (typeof body.rxVolume === 'number') { station.radio.rxVolume = Math.round(body.rxVolume * CAP_STEPS) / CAP_STEPS; audioTuned = true; pushNode(); } if (typeof body.txVolume === 'number') station.radio.txVolume = Math.round(body.txVolume * PLAY_STEPS) / PLAY_STEPS; if (typeof body.rxBoost === 'boolean') station.radio.rxBoost = body.rxBoost; }
          if (!radioPresent) return err(res, 404, 'this node has no radio', 'no_radio');
          return json(res, 200, radioLevels());
        }
        if (p === '/radio/hat/sample' && (m === 'POST' || m === 'DELETE')) {
          if (!hat) return err(res, 404, 'this node has no MMDVM hat', 'node_error');
          if (m === 'POST') { const b = hatSampleBlocker(); if (b) return err(res, 409, `node: ${b.message}`, 'node_refused'); hatSampleUntil = now() + 4e3; }
          else hatSampleUntil = 0;
          pushNode(); return json(res, 200, (inputLevel() as { hat?: unknown }).hat);
        }
        if (p === '/radio/hat/leveler/forget' && m === 'POST') {
          if (!hat) return err(res, 404, 'this node has no MMDVM hat', 'node_error');
          hatMemory = 0; pushNode(); return json(res, 200, (inputLevel() as { hat?: unknown }).hat);
        }
        if (p === '/radio/tuning/dismiss' && m === 'POST') {
          audioTuned = true; pushNode(); return json(res, 200, nodeJSON());
        }
        if (p === '/radio/tune' && (m === 'GET' || m === 'POST' || m === 'DELETE')) {
          if (!radioPresent) return err(res, 404, 'this node has no radio', 'no_radio');
          if (m === 'POST') {
            if (tune && ['taking', 'measuring', 'results', 'reference', 'summary'].includes(tune.state)) return err(res, 409, 'a guided test is already running', 'node_refused');
            const b = tuneBlocker(); if (b) return err(res, 409, `node: ${b.message}`, 'node_refused');
            tune = hat ? { hat: true, state: 'reference', t0: now(), take: 0, takes: [], refAnswers: 0, refComfortable: false, sugTx: 0, trial: hatSettings() }
              : { state: station.advanced.modeAgc !== false ? 'reference' : 'taking', t0: now(), take: 1, takes: [], refAnswers: 0, refComfortable: false, sugTx: Number(station.advanced.txLevelDb ?? 0) };
          }
if (m === 'DELETE') tune = null;
          pushNode(); return json(res, 200, tuneStatus());
        }
        if (p === '/radio/tune/step' && m === 'POST') {
          if (!tune) return err(res, 409, 'node: no guided test is running', 'node_refused');
          const t = tune, a = String(body.action ?? '');
          tuneStatus();
          if (t.hat) {
            const bad = () => err(res, 409, 'node: that is not possible at this step of the test', 'node_refused');
            if (a === 'reference') { if (t.state !== 'reference') return bad(); t.playing = 'ambe'; t.mt = now(); }
            else if (a === 'stop') t.playing = undefined;
            else if (a === 'answer') {
              if (t.state !== 'reference') return bad();
              const v = String(body.verdict), cur = t.trial ?? hatSettings();
              if (v === 'comfortable') { t.refComfortable = true; t.playing = undefined; t.edge = undefined; }
              else if (v === 'quiet' || v === 'loud') {
                const n = hatTuneNext(cur, v, t.refAnswers);
                t.refAnswers++; t.refComfortable = false;
                if (n.levelerTargetDb === cur.levelerTargetDb && n.voiceLevelDb === cur.voiceLevelDb) { t.edge = v === 'quiet' ? 'loudest' : 'quietest'; t.playing = undefined; }
                else { t.trial = n; t.edge = undefined; t.playing = 'ambe'; t.mt = now(); }
              } else return err(res, 400, 'node: the answer must be comfortable, quiet or loud', 'node_refused');
            }
            else if (a === 'next') {
              if (t.state === 'reference') { t.playing = undefined; Object.assign(t, { state: 'taking', talked: true, t0: now(), out: undefined }); }
              else if (t.state === 'results') t.state = 'summary';
              else return bad();
            }
            else if (a === 'redo') { if (t.state !== 'results' && t.state !== 'summary') return bad(); Object.assign(t, { state: 'taking', talked: true, t0: now(), out: undefined, trial: { ...(t.trial ?? hatSettings()), outLevelDb: hatSettings().outLevelDb } }); }
            else if (a === 'undo') { if (t.state !== 'applied' || !t.hatPrev) return bad(); setHatSettings(t.hatPrev); t.undone = true; pushNode(); }
            else return err(res, 409, `node: unknown action "${a}"`, 'node_refused');
            return json(res, 200, tuneStatus());
          }
          if (a === 'play' || a === 'reference') { if (t.state !== (a === 'play' ? 'results' : 'reference')) return err(res, 409, 'node: that is not possible at this step of the test', 'node_refused'); t.playing = String(body.codec); t.playback = a === 'play' ? 'hear' : 'reference'; t.mt = now(); }
          else if (a === 'stop') t.playing = undefined;
          else if (a === 'next') { t.playing = undefined;t.state = t.state === 'results' ? 'summary' : t.state === 'reference' ? 'taking' : t.state; if (t.state === 'taking') t.t0 = now(); }
else if (a === 'redo') { if (!['results', 'summary'].includes(t.state)) return err(res, 409, 'node: that is not possible at this step of the test', 'node_refused'); Object.assign(t, { state: 'taking', t0: now(), take: 1, takes: [], playing: undefined }); }
          else if (a === 'answer') {
            if (t.state !== 'reference') return err(res, 409, 'node: that is not possible at this step of the test', 'node_refused');
            t.playing = undefined;
            const v = String(body.verdict);
            if (v === 'comfortable') t.refComfortable = true;
            else if (v === 'quiet' || v === 'loud') { t.sugTx = Math.max(-6, Math.min(6, t.sugTx + (v === 'quiet' ? 1 : -1) * (t.refAnswers === 0 ? 3 : 1.5))); t.refAnswers++; t.refComfortable = false; }
            else return err(res, 400, 'node: the answer must be comfortable, quiet or loud', 'node_refused');
          }
          else if (a === 'undo') {
            if (t.state !== 'applied' || !t.previous) return err(res, 409, 'node: there is nothing to undo', 'node_refused');
            const prev = t.previous as Record<string, any>;
            station.advanced = { ...station.advanced, rxLevelDb: prev.rxLevelDb || undefined, txLevelDb: prev.txLevelDb || undefined, levelTrimDb: prev.levelTrimDb, levelTunedAt: prev.levelTunedAt, rxAgcTargetDb: prev.rxAgcTargetDb || undefined, txAgcTargetDb: prev.txAgcTargetDb || undefined };
            for (const k of Object.keys(station.advanced)) if (station.advanced[k] === undefined) delete station.advanced[k];
            t.undone = true; pushNode();
          }
          else return err(res, 409, `node: unknown action "${a}"`, 'node_refused');
          return json(res, 200, tuneStatus());
        }
        if (p === '/radio/tune/apply' && m === 'POST') {
          if (!tune || tune.state !== 'summary') return err(res, 409, 'node: that is not possible at this step of the test', 'node_refused');
          if (tune.hat) { tune.hatPrev = hatSettings(); setHatSettings(tune.trial ?? hatSettings()); tune.state = 'applied'; pushNode(); return json(res, 200, tuneStatus()); }
          const sug = (tuneStatus() as Record<string, any>).suggested as Record<string, any>;
          tune.previous = tuneSettings();
          const adv: Record<string, any> = { ...station.advanced, rxLevelDb: sug.rxLevelDb || undefined, txLevelDb: sug.txLevelDb || undefined, levelTrimDb: sug.levelTrimDb, levelTunedAt: new Date(now()).toISOString().slice(0, 19) + 'Z' };
          delete adv.rxAgcTargetDb; delete adv.txAgcTargetDb;
          for (const k of Object.keys(adv)) if (adv[k] === undefined) delete adv[k];
          station.advanced = adv; tune.state = 'applied'; audioTuned = true; pushNode();
          return json(res, 200, tuneStatus());
        }
        if (p.startsWith('/voice/record')) {
          if (p === '/voice/record/zip') { res.setHeader('Content-Type', 'application/zip'); return res.end('PK\x05\x06' + '\0'.repeat(18)); }
          if (m === 'POST') voiceRec.on = p === '/voice/record';
          if (m === 'DELETE') voiceRec.calls = 0;
          else if (m === 'GET' && voiceRec.on) voiceRec.calls++;
          return json(res, 200, { on: voiceRec.on, calls: voiceRec.calls, bytes: voiceRec.calls * 190000, maxBytes: 33554432, files: [] });
        }
        if (p.startsWith('/dstar/record')) { // the D-Star test recorder (test only, to be removed before 1.8.0)
          if (p === '/dstar/record/zip') { res.setHeader('Content-Type', 'application/zip'); return res.end('PK\x05\x06' + '\0'.repeat(18)); }
          if (m === 'POST') dstarRec.on = p === '/dstar/record';
          if (m === 'DELETE') dstarRec.calls = 0;
          else if (m === 'GET' && dstarRec.on) dstarRec.calls++;
          return json(res, 200, { on: dstarRec.on, calls: dstarRec.calls, bytes: dstarRec.calls * 190000, maxBytes: 25165824, files: [] });
        }
        if (p === '/radio/autoset' && (m === 'GET' || m === 'POST' || m === 'DELETE')) {
          if (!radioPresent) return err(res, 404, 'this node has no radio', 'no_radio');
          if (m === 'POST') {
            if (auto && ['waiting', 'measuring'].includes(autoStatus().state)) return err(res, 409, 'an auto-set is already running', 'node_refused');
            auto = { t0: now() };
          }
          if (m === 'DELETE') auto = null;
          const was = audioTuned, st = autoStatus();
          if (audioTuned !== was) pushNode(); // Auto-set just succeeded
          return json(res, 200, st);
        }
        if (p === '/radio/input' && m === 'GET') {
          if (!radioPresent) return err(res, 404, 'this node has no radio', 'no_radio');
          return json(res, 200, inputLevel());
        }
        if (p === '/radio/info' && m === 'GET') {
          const r = resolved();
          const dev = !r.sa818 ? {} : r.sa818Port === 'uart' || ((!r.sa818Port || r.sa818Port === 'auto') && piHat) ? (serialPrepared && serialRebooted ? { sa818Device: '/dev/serial0' } : serialPrepared ? { sa818DeviceError: 'The Pi needs a restart to finish switching the serial port.' } : { sa818DeviceError: "The Pi's serial port is not turned on yet. Press Prepare serial port, then restart the Pi." }) : r.sa818Port?.startsWith('/dev/') ? { sa818Device: r.sa818Port } : { sa818Device: '/dev/ttyUSB0' };
          return json(res, 200, { present: radioPresent && r.audio, detected: radioPresent, ...usbChip, shari: radioPresent, guess: autoName, ...(board32 ? { audioUnsupported: true, audioUnsupportedReason: 'Analog radio interfaces (USB sound cards, SA818 audio, AllStarLink or EchoLink voice through a local radio) are not supported on 32-bit boards. Use a 64-bit OS (Raspberry Pi Zero 2 W or newer) for them. On this board, pick None (radioless): AllStarLink and EchoLink still connect to their networks, but no audio reaches a local radio.' } : {}), serialBridge: radioPresent && !piHat, ...(piHat ? { uart: { device: '/dev/serial0', target: 'ttyS0', exists: false, probed: false, answered: false, reason: "The Pi's serial port is not enabled yet. Press Prepare serial port to turn it on." } } : {}), ...dev, interface: r, preset: station.radio.preset ?? '', presets, resolved: r, ...(programmedFilters ? { sa818Filters: programmedFilters } : {}), ...(programmedSA818 ? { sa818Programmed: programmedSA818 } : {}) });
        }
        if (p === '/radio/sa818/serial' && m === 'GET') {
          return json(res, 200, serialCheck(url.searchParams.get('probe') === '1'));
        }
        if (p === '/radio/sa818/serial/prepare' && m === 'POST') {
          const changes = serialPrepared ? [] : ['Switched off the login screen on the serial port.', "Turned on the Pi's serial port."];
          serialPrepared = true;
          return json(res, 200, { model: 'Raspberry Pi Zero 2 W Rev 1.0', method: 'raspi-config', changes, rebootNeeded: true, reasons: ['The Pi needs a restart to use the new settings.'] });
        }
        if (p === '/radio/modem' && m === 'GET') {
          return json(res, 200, mockModem());
        }
        if (p === '/radio/modem/reset' && m === 'POST') {
          if ((station.radio as Record<string, any>).preset !== 'mmdvm') return err(res, 409, 'node: no MMDVM modem is in use (the radio preset is not mmdvm)', 'node_refused');
          modemReopens++;
          return json(res, 200, mockModem());
        }
        if (p === '/radio/modem/rxtune' && (m === 'GET' || m === 'POST')) {
          if (m === 'POST') {
            const a = body?.action;
            if ((station.radio as Record<string, any>).preset !== 'mmdvm') return err(res, 409, 'node: no MMDVM modem is in use (the radio preset is not mmdvm)', 'node_refused');
            if (a === 'start') { if (!rxtoff()) rxt = { t0: Date.now() }; }
            else if (a === 'again') { if (!rxtoff()) return err(res, 409, 'node: the receive tuner is not running', 'node_refused'); rxt = { t0: Date.now() - 3000 }; }
            else if (a === 'discard') rxt = null;
            else if (a === 'save') {
              if (typeof body?.offsetHz !== 'number') return err(res, 400, 'offsetHz is required', 'bad_request');
              const mm = (station.radio.mmdvm as Record<string, any> | undefined) ?? {};
              station.radio.mmdvm = { ...mm, [RXT_KEYS[rxtMode()]]: Math.round(body.offsetHz) } as any;
              rxt = null;
            } else return err(res, 400, 'unknown action', 'bad_request');
          }
          return json(res, 200, rxTune());
        }
        if (p === '/radio/device-check' && m === 'GET') {
          return json(res, 200, { model: 'Raspberry Pi 4 Model B Rev 1.5', pi: true, device: '/dev/serial0', linkTarget: piPrepared ? 'ttyAMA0' : 'ttyS0', exists: true, owner: 'root', group: piPrepared ? 'nodespot-node' : 'dialout', mode: 'Dcrw-rw----', nodeAccess: piPrepared, uartEnabled: piPrepared, btDisabled: piPrepared, consoleOnUart: !piPrepared, consoleRunning: !piPrepared, rebootNeeded: false, problems: piPrepared ? [] : ['The Pi is not prepared for the hat yet (Prepare the Pi)'], i2c: { model: 'Raspberry Pi 4 Model B Rev 1.5', pi: true, device: '/dev/i2c-1', exists: i2cPrepared, owner: 'root', group: 'i2c', mode: 'Dcrw-rw----', nodeAccess: i2cPrepared, configEnabled: i2cPrepared, address: '0x3c', found: i2cPrepared, rebootNeeded: false, problems: i2cPrepared ? [] : ['I2C is not turned on yet (Prepare I2C)'] }, nextion: { port: 'modem', modem: true, exists: true, hatPresent: true } });
        }
        if (p === '/display' && m === 'GET') {
          const d: Record<string, any> = (station as Record<string, any>).display ?? {};
          return json(res, 200, { enabled: !!d.enabled, running: !!d.enabled, found: !!d.enabled && d.type === 'nextion', testing: false, type: d.type ?? 'oled', mode: 'idle', ...(d.type === 'nextion' ? { port: d.nextion?.port ?? '', baud: d.nextion?.baud ?? 9600, layout: d.nextion?.layout ?? 'standard', nextion: { port: d.nextion?.port ?? '', modem: d.nextion?.port === 'modem', exists: true, hatPresent: true } } : {}) });
        }
        if (p === '/display/test' && m === 'POST') {
          return json(res, 200, { ok: true, seconds: 10 });
        }
        if (p === '/display/prepare' && m === 'POST') {
          const changes = i2cPrepared ? [] : ['Set dtparam=i2c_arm=on in config.txt', 'Added i2c-dev to /etc/modules'];
          i2cPrepared = true;
          return json(res, 200, { changes, rebootNeeded: changes.length > 0 });
        }
        if (p === '/radio/prepare' && m === 'POST') {
          const changes = piPrepared ? [] : ['Removed the serial console (console=serial0,115200) from cmdline.txt', 'Set enable_uart=1 and dtoverlay=disable-bt under [all] in config.txt', 'Stopped and disabled serial-getty@ttyAMA0.service'];
          piPrepared = true;
          return json(res, 200, { model: 'Raspberry Pi 4 Model B Rev 1.5', changes, units: [{ name: 'serial-getty@ttyAMA0.service', present: true, active: changes.length > 0, enabled: changes.length > 0, disabled: changes.length > 0 }, { name: 'hciuart.service', present: false, active: false, enabled: false, disabled: false }], rebootNeeded: changes.length > 0, reasons: changes.length ? ['The boot settings changed'] : [] });
        }
        if (p === '/radio/k4h818' && m === 'GET') {
          const r = resolved();
          return json(res, 200, { available: !!r.k4h818, ...(r.k4h818 ? { device: r.k4h818Port === 'uart' ? '/dev/serial0' : '/dev/ttyUSB0', port: r.k4h818Port, reset: r.k4h818Reset } : {}),
            ...(k4Programmed ? { programmed: k4Programmed } : {}), ...(k4Last ? { last: k4Last } : {}), untested: r.preset === 'k4h818-pihat' });
        }
        if (p === '/radio/k4h818/read' && m === 'POST') {
          if (!resolved().k4h818) return err(res, 409, 'this radio interface has no K4H818', 'node_refused');
          return json(res, 200, k4Session(false));
        }
        if (p === '/radio/program' && m === 'POST') {
          if (resolved().k4h818) { if (!(station.radio as Record<string, any>).k4h818?.rxMHz) return err(res, 409, 'K4H818: no receive frequency set', 'node_refused'); k4Session(true); return json(res, 200, nodeJSON()); }
          programSA818();
          return json(res, 200, nodeJSON());
        }
        if (p === '/radio/tone' && (m === 'POST' || m === 'DELETE')) {
          if (m === 'DELETE') { stopTone(); return json(res, 200, nodeJSON()); }
          const secs = body?.seconds ?? 5;
          if (typeof secs !== 'number' || secs < 1 || secs > 10) return err(res, 400, 'seconds must be 1 to 10', 'bad_request');
          if (!radioPresent) return err(res, 409, 'test tone: this node has no radio', 'node_refused');
          if (testTone) return err(res, 409, 'test tone: the transmitter is already keyed', 'node_refused');
          if (ptt || cos) return err(res, 409, ptt ? 'test tone: the transmitter is already keyed' : 'test tone: the radio is receiving', 'node_refused');
          ptt = true; testTone = setTimeout(() => { testTone = null; ptt = false; pushNode(); }, secs * 1000); pushNode();
          return json(res, 200, nodeJSON());
        }
        if (p === '/hostlists' && m === 'GET') {
          const mode = url.searchParams.get('mode') ?? '';
          const items = HOSTS[mode];
          if (!items) return err(res, 503, 'no_list: the list is not available on this node yet', 'hostlists_unavailable');
          return json(res, 200, { mode, items, etag: 'mock' });
        }
        if (p === '/ipsc3' && m === 'GET') return json(res, 200, { servers: [{ id: 'ipsc3-vkdmr', name: 'VKDMR', hosts: ['vkdmr.ipsc3.example.net'], talkgroups: [{ tg: 1, name: 'World Wide', slot: 1, campTimeout: 90 }, { tg: 5, name: 'News Broadcast', slot: 1, campTimeout: 300 }, { tg: 505, name: 'Example Call Channel', slot: 2, static: true, campTimeout: 90 }, { tg: 530, name: 'Example Listen Only', slot: 1, listenOnly: true, campTimeout: 90 }] }] });
        if (p === '/hostlists/status' && m === 'GET') return json(res, 200, hostListsStatus());
        if (p === '/hostlists/refresh' && m === 'POST') {
          if (hostListsNext > Date.now()) return err(res, 409, 'the lists were refreshed a moment ago', 'hostlists_busy');
          hostListsLoaded = true; hostListsNext = Date.now() + 10 * 60_000;
          return json(res, 200, hostListsStatus());
        }
        if (p === '/system/node-service' && m === 'GET') {
          return json(res, 200, { available: true, service: { unit: 'nodespot-node.service', description: 'nodespot node', active: nodeRunning ? 'active' : 'failed', sub: nodeRunning ? 'running' : 'failed', enabled: 'enabled', since: 'Mon 2026-11-16 08:00:01 UTC' } });
        }
        if (p === '/system/node-service/restart' && m === 'POST') {
          nodeRunning = false; pushNode(); setTimeout(() => { nodeRunning = true; pushNode(); }, 3000);
          return json(res, 202, { ok: true });
        }

        // ---- Caller lookup lists.
        if (p === '/dv/userlist') {
          if (m === 'PUT') userList = { ...userList, enabled: !!body.enabled };
          if (m === 'POST' || p.endsWith('/download')) userList = { ...userList, updated: iso(now()) };
          return json(res, 200, userList);
        }
        if (p === '/dv/userlist/download' && m === 'POST') { userList = { ...userList, updated: iso(now()) }; return json(res, 200, userList); }
        if (p === '/dv/hamdb') {
          if (m === 'PUT') hamdb = { ...hamdb, enabled: !!body.enabled };
          return json(res, 200, hamdb);
        }
        if (p === '/nowcalling' && m === 'GET') return json(res, 200, nowCalling());

        if (p === '/settings' && m === 'GET') return json(res, 200, settingsJSON());
        if (p === '/settings/hidden-modes' && m === 'PUT') {
          if (!Array.isArray(body.hiddenModes)) return err(res, 400, 'hiddenModes: a list of mode names is required', 'bad_request');
          const list = [...new Set((body.hiddenModes as unknown[]).map((x) => String(x).toLowerCase()))].sort();
          if (list.some((x) => !/^[a-z0-9]{1,32}$/.test(x)) || list.length > 32) return err(res, 400, 'hiddenModes: bad mode name', 'bad_request');
          hiddenModes = list; broadcast('settings', () => settingsJSON());
          return json(res, 200, settingsJSON());
        }
        if (p === '/settings/added-modes' && m === 'PUT') {
          if (!Array.isArray(body.addedModes)) return err(res, 400, 'addedModes: a list of mode names is required', 'bad_request');
          const list = [...new Set((body.addedModes as unknown[]).map((x) => String(x).toLowerCase()))];
          if (list.some((x) => !/^[a-z0-9]{1,32}$/.test(x)) || list.length > 64) return err(res, 400, 'addedModes: bad mode name', 'bad_request');
          addedModes = list; broadcast('settings', () => settingsJSON());
          return json(res, 200, settingsJSON());
        }
        if (p === '/settings/listen-moved/dismiss' && m === 'POST') { listenMoved = false; broadcast('settings', () => settingsJSON()); return json(res, 200, settingsJSON()); }
        if (p === '/settings/talk-keys' && m === 'PUT') {
          for (const k of ['holdToTalk', 'spaceHolds'] as const) if (typeof body[k] === 'boolean') talkKeys[k] = body[k];
          broadcast('settings', () => settingsJSON());
          return json(res, 200, settingsJSON());
        }
        if (p === '/settings/mode-order' && m === 'PUT') {
          if (!Array.isArray(body.modeOrder)) return err(res, 400, 'modeOrder: a list of mode names is required', 'bad_request');
          const list = [...new Set((body.modeOrder as unknown[]).map((x) => String(x).toLowerCase()))];
          if (list.some((x) => !/^[a-z0-9]{1,32}$/.test(x)) || list.length > 64) return err(res, 400, 'modeOrder: bad mode name', 'bad_request');
          modeOrder = list; broadcast('settings', () => settingsJSON());
          return json(res, 200, settingsJSON());
        }
        if (p === '/echolink/search' && m === 'GET') {
          const lim = url.searchParams.has('limit') ? Number(url.searchParams.get('limit')) : 50;
          if (!Number.isInteger(lim) || lim < 1) return err(res, 400, 'limit: a positive whole number is required', 'bad_request');
          return json(res, 200, echoSearch(url.searchParams.get('q') ?? '', Math.min(lim, 200)));
        }
        if (p === '/dialplan') {
          // Like the node: the saved plan with defaults omitted, and the effective numbers. A saved plan without talkTg has 7; 0 is off.
          if (m === 'PUT') {
            const unlink = body.unlinkTg ?? 4000, talk = body.talkTg ?? 7;
            const fields: Record<string, string> = {};
            if (!Number.isInteger(unlink) || unlink < 1 || unlink > 16777215) fields.unlinkTg = 'Unlink talkgroup is not valid: use a number from 1 to 16777215';
            if (talk !== 0 && (!Number.isInteger(talk) || talk < 1 || talk > 16777215)) fields.talkTg = 'Talk-through talkgroup is not valid: use a number from 1 to 16777215, or 0 to turn it off';
            else if (talk !== 0 && talk === unlink) fields.talkTg = `Talk-through talkgroup ${talk} is the unlink talkgroup: use another number`;
            if (Object.keys(fields).length) return json(res, 400, { error: Object.values(fields)[0], code: 'invalid', fields });
            dialPlan = { ...body };
            if (dialPlan.talkTg === 7) delete dialPlan.talkTg;
            if (dialPlan.unlinkTg === 4000) delete dialPlan.unlinkTg;
          }
          if (m === 'GET' || m === 'PUT') {
            const DEF_CODES = [9001, 9002, 9003, 9004, 9005, 9006, 9007, 9008, 9009, 9010, 9999];
            const codes = ['bm', 'tgif', 'dmr', 'ysf', 'nxdn', 'p25', 'm17', 'allstar', 'echolink', 'beacon', 'echotest'];
            const titles = ['BrandMeister', 'TGIF', 'DMR+', 'YSF', 'NXDN', 'P25', 'M17', 'ASL', 'EchoLink', 'Beacon', 'Parrot'];
            const digits = [0, 0, 0, 5, 5, 5, 5, 6, 6, 0, 0];
            return json(res, 200, { plan: dialPlan, modeSwitch: dialPlan.modeSwitch !== false, announce: dialPlan.announce !== false, unlinkTg: dialPlan.unlinkTg ?? 4000, talkTg: dialPlan.talkTg ?? 7, stationId: station.dmrId, dmr: station.radio.preset === 'mmdvm', analog: station.radio.preset !== 'mmdvm',
              modes: codes.map((c, i) => ({ mode: c, title: titles[i], code: dialPlan.codes?.[c] ?? DEF_CODES[i], defaultCode: DEF_CODES[i], digits: digits[i] })) });
          }
        }
        if (p === '/updates' || p.startsWith('/updates/')) {
          if (p === '/updates' && m === 'GET') return json(res, 200, updInfo());
          if (p === '/updates/check' && m === 'POST') { updChecked = new Date().toISOString(); broadcast('updates', () => osBadge()); return json(res, 200, updInfo()); }
          if (p === '/updates/channel' && m === 'PUT') {
            if (body.channel !== 'stable' && body.channel !== 'beta') return err(res, 400, 'channel must be "stable" or "beta"', 'bad_request');
            if (updJob === 'running') return err(res, 409, 'an update is already running', 'update_running');
            mockChannel = body.channel; updChecked = new Date().toISOString();
            broadcast('updates', () => osBadge());
            return json(res, 200, updInfo());
          }
          if (p === '/updates/later' && m === 'POST') {
            const v = String(body.version ?? '');
            if (!v || v.length > 100) return err(res, 400, 'version must be 1 to 100 characters', 'bad_request');
            if (!upgradable() || v !== candidate()) return err(res, 409, 'that version is not the update on offer any more', 'not_pending');
            updLater = v; broadcast('updates', () => osBadge());
            return json(res, 200, osBadge());
          }
          if (p === '/updates/apply' && m === 'POST') {
            if (updJob === 'running') return err(res, 409, 'an update is already running', 'update_running');
            updJob = 'running';
            const target = candidate();
            setTimeout(() => { mockVersion = target; updJob = 'succeeded'; restartClients(); }, 6000);
            return json(res, 202, updInfo());
          }
        }
        if (p === '/updates/os/check' && m === 'POST') {
          if (osJob === 'running') return err(res, 409, 'an update is already running', 'update_running');
          osChecking = true; broadcast('updates', () => osBadge());
          setTimeout(() => { osChecking = false; osChecked = new Date().toISOString(); broadcast('updates', () => osBadge()); }, 2500);
          return json(res, 202, updInfo());
        }
        if (p === '/updates/os/apply' && m === 'POST') {
          if (osJob === 'running' || updJob === 'running') return err(res, 409, 'an update is already running', 'update_running');
          osJob = 'running';
          setTimeout(() => { osJob = 'succeeded'; osApplied = true; osReboot = true; osChecked = new Date().toISOString(); broadcast('updates', () => osBadge()); }, 6000);
          return json(res, 202, updInfo());
        }
        if (p === '/system/reboot' && m === 'POST') {
          serialRebooted = true; osReboot = false; broadcast('updates', () => osBadge());
          setTimeout(() => restartClients(), 500);
          return json(res, 202, { ok: true });
        }
        if (p === '/system/restart-nodespot' && m === 'POST') { setTimeout(() => { mockInstance = Math.random().toString(16).slice(2, 10); restartClients(); }, 500); return json(res, 202, { ok: true }); }
        if (p === '/about' && m === 'GET') return json(res, 200, { version: mockVersion, nodeRunning, nodeStarted: started, platform: { os: 'linux', arch: 'arm64', model: 'Raspberry Pi 4 Model B Rev 1.5', distro: 'Debian GNU/Linux 13 (trixie)', kernel: '6.12.0-rpi', hardware: 'SHARI SA818 (placeholder)' } });
        if (p === '/diagnostics' && m === 'GET') {
          res.statusCode = 200; res.setHeader('Content-Type', 'text/plain; charset=utf-8');
          res.setHeader('Content-Disposition', `attachment; filename="nodespot-diagnostics-${new Date().toISOString().slice(0, 10)}.txt"`);
          return res.end(`nodespot diagnostics (mock)\nnodespot: ${mockVersion}\nPassword = <redacted>\n`);
        }
        if (sched.handle(m, p, body, (c, b) => json(res, c, b), (c, msg, code) => err(res, c, msg, code))) return;

        // ---- Favorites: a saved target of one mode.
        if (p === '/favorites/reorder' && m === 'POST') {
          (body.ids as number[]).forEach((id, i) => { const f = favs.find((x) => x.id === id); if (f) f.position = i; });
          broadcast('favorites', sortedFavs); return json(res, 204);
        }
        if (p === '/favorites/pinned-order' && m === 'POST') {
          const ids = body.ids as number[], pinned = favs.filter((f) => f.pinned).map((f) => f.id);
          if (!Array.isArray(ids) || ids.length !== pinned.length || new Set(ids).size !== ids.length || !ids.every((id) => pinned.includes(id))) return err(res, 400, 'ids must list exactly the favorites to order, once each', 'bad_request');
          ids.forEach((id, i) => { favs.find((x) => x.id === id)!.pinPosition = i; });
          broadcast('favorites', sortedFavs); return json(res, 204);
        }
        if (p === '/favorites') {
          if (m === 'GET') { const mode = url.searchParams.get('mode'); return json(res, 200, sortedFavs().filter((f) => !mode || f.mode === mode)); }
          if (m === 'POST') {
            if (!defOf(body.mode ?? '')) return err(res, 400, 'unknown mode', 'bad_request');
            if (!String(body.target ?? '').trim()) return err(res, 400, 'a target is required', 'bad_request');
            const slotOf = (v: unknown) => (+(v as number) === 1 ? 1 : 2);
            if (favs.some((f) => f.mode === body.mode && f.target === body.target && slotOf((f as any).slot) === slotOf(body.slot))) return err(res, 409, 'already a favorite', 'conflict');
            const f = { id: nextFav++, mode: body.mode, target: String(body.target).trim(), label: body.label || String(body.target), group: body.group || '', position: 99, pinned: false, ...(+body.slot === 1 || +body.slot === 2 ? { slot: +body.slot } : {}) } as any;
            favs.push(f); broadcast('favorites', sortedFavs); return json(res, 201, { ...f, info: f.mode === 'allstar' ? allstarInfo(f.target) : null });
          }
        }
        if ((mm = /^\/favorites\/(\d+)$/.exec(p))) {
          const f = favs.find((x) => x.id === +mm![1]); if (!f) return err(res, 404, 'not found', 'not_found');
          if (m === 'PUT') { for (const k of ['target', 'label', 'group'] as const) if (typeof body[k] === 'string') f[k] = body[k]; if (typeof body.pinned === 'boolean') { if (body.pinned && !f.pinned) f.pinPosition = pinEnd(); f.pinned = body.pinned; if (!f.pinned) f.pinPosition = 0; } if (typeof body.slot === 'number') (f as any).slot = body.slot || undefined; broadcast('favorites', sortedFavs); return json(res, 200, { ...f, info: f.mode === 'allstar' ? allstarInfo(f.target) : null }); }
          if (m === 'DELETE') { favs = favs.filter((x) => x !== f); broadcast('favorites', sortedFavs); return json(res, 204); }
        }
        if (p === '/lookup' && m === 'GET') {
          const q = (url.searchParams.get('q') ?? '').toLowerCase(), lim = +(url.searchParams.get('limit') ?? 50);
          return json(res, 200, NODES.filter((n) => n.node.startsWith(q) || [n.callsign, n.description, n.location].some((s) => s.toLowerCase().includes(q))).slice(0, lim));
        }
        if ((mm = /^\/lookup\/(.+)$/.exec(p))) { const i = allstarInfo(decodeURIComponent(mm[1])); return i ? json(res, 200, i) : err(res, 404, 'node not found', 'not_found'); }
        if (p === '/system') return json(res, 200, system());
        return err(res, 404, 'not found', 'not_found');
      });
    },
  };
}
