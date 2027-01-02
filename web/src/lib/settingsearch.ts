// The "Find a setting" box: every setting by the name it has on its page, the page it is on, and other words people look for.
// The label is what findSetting looks for on the page: the start of a row's name, a heading or a data-find.
import { groups, groupsFor } from '../components/settings/sections.ts';

export interface SettingHit { page: string; label: string }
interface Entry extends SettingHit { words: string }
const on = (page: string, ...rows: (string | [string, string])[]): Entry[] =>
  rows.map((r) => (typeof r === 'string' ? { page, label: r, words: '' } : { page, label: r[0], words: r[1] }));

// On a page a machine that is only an AMBE server has, but not there.
const notOnAmbeOnly = (s: SettingHit) => s.label === 'Node service' || s.label === 'Vocoder' || s.label === 'Record voice';

export const settings: Entry[] = [
  ...on('station/callsign', ['Station callsign', 'call sign'], ['DMR ID', 'radio id ccs7'], 'NXDN ID', ['ESSID', 'hotspot suffix ssid']),
  ...on('station/lookup', ['radioid.net user list', 'names callers database csv'], ['Look up callsigns on hamdb.org', 'names callers hamdb']),
  ...on('station/hostlists', ['Host lists', 'reflectors rooms servers update ysf p25 nxdn']),
  ...on('radio/interface', ['Radio interface', 'preset hardware board hat shari usb sound device no radio headset speaker uci120 opus 48 khz'], ['Advanced: pins and polarity', 'gpio cos ptt ctcss invert'],
    ['Device', 'usb hid sound card'], ['SA818 serial port', 'uart tty'], ['Serial port', 'uart tty mmdvm modem'], ['Baud rate', 'speed serial'], ['Reset GPIO', 'pin'],
    ['Timeslots', 'simplex duplex split ts1 ts2'], ['Squelch (COS) input', 'carrier'], ['Invert PTT', 'polarity'], ['Keep modes running in the background', 'single mode switch']),
  ...on('radio/channel', ['Frequency (MHz)', 'channel simplex sa818'], ['Receive frequency (MHz)', 'rx channel'], ['Transmit frequency (MHz)', 'tx channel'], ['RF power (%)', 'watt'],
    ['Color code', 'colour cc dmr'], ['CTCSS / DCS', 'pl tone subtone'], ['Squelch (0 to 8)', 'sql'], ['FM bandwidth', 'narrow wide channel 12.5 25 khz deviation'], ['TX audio', 'opus bandwidth wide treble 5 5.5 6 khz low-pass'], ['Volume', 'sa818'], ['Tail tone', 'squelch tail'],
    ['MMDVM mode', 'hat mode of the hat dmr ysf p25 nxdn'], ['P25 NAC (hex)', 'network access code'], ['NXDN RAN', 'random access number'], 'Source ID on the air for non-DMR callers',
    ['CW ID on the hat', 'morse identify'], 'CW ID level (%)', ['Radio delay (ms)', 'txdelay'], 'Gap between calls (ms)', ['Experimental modes', 'pocsag m17'],
    ['Receive tone (CTCSS / DCS)', 'pl k4h818'], ['Transmit tone (CTCSS / DCS)', 'pl k4h818'], ['TX gain', 'k4h818 power'], ['Pre/de-emphasis', 'sa818 filter'], ['High-pass', 'removes pl tone sa818 filter hum'], ['Low-pass', 'sa818 filter'],
    ['Receive squelch tail elimination (STE)', 'k4h818'], ['Transmit squelch tail elimination (STE)', 'k4h818'],
    ['Receive offset', 'rxoffset mmdvm modem frequency error tuning ber']),
  ...on('radio/timing', ['Hang time (ms)', 'tail'], ['Transmit timeout (s)', 'tot timer'], 'Receive-on delay (ms)', 'Key-up delay (ms)', 'Transmit-off delay (ms)',
    ['Identify the station', 'id cw morse callsign'], 'ID interval (s)', 'Tail window (s)', 'Final ID after quiet (s)', ['CW speed (WPM)', 'morse'], ['CW pitch (Hz)', 'morse tone'], ['CW level (dBFS)', 'morse volume'],
    ['Voice file', 'wav id announcement']),
  ...on('radio/dial-plan', ['Switch modes from the radio', 'dtmf private call'], ['Announce mode changes', 'voice say'], ['Also allowed to switch', 'dmr ids'], ['Unlink talkgroup', 'disconnect 4000'],
    ['Unlink room', 'disconnect ysf wires-x'], 'Talk-through talkgroup', ['Mode codes', 'dtmf numbers']),
  ...on('radio/display', ['Use the display', 'oled nextion screen'], ['Kind of display', 'oled nextion screen'], ['Speed (baud)', 'nextion'], ['Brightness', 'dim screen'], ['Idle brightness', 'dim nextion'],
    ['Listening hang (seconds)', 'nextion'], ['Show the date and time when idle', 'clock nextion'], ['Chip', 'ssd1306 sh1106 oled'], ['Address', 'i2c oled'], ['I2C bus', 'oled'],
    ['Idle after (minutes)', 'dim off burn-in screen saver'], ['Rotate 180 degrees', 'flip upside down'], ['Invert (dark on light)', 'oled'], ['Layout', 'nextion pages']),
  ...on('vocoders/vocoders', ['Vocoder', 'ambe encoder software stick ambeserver ambe-3000 chip thumbdv dv3000 dvstick md380 timeslot none install'],
    ['AMBE server', 'encoder ambeserver ambe-3000 chip thumbdv dv3000 dvstick md380 stick software network address share'], ['Use this computer only as an AMBE server', 'node radio off'], ['Record voice', 'recorder recording download sound bad audio debug dmr']),
  ...on('sound/levels', ['Network on your radio', 'volume level loudness'], ['Your radio on the network', 'volume level loudness'], ['Sound chip', 'mixer capture playback auto-set volume microphone gain'], ['Mic boost', 'sound chip gain too loud hot rxboost'],
    ['Guided test', 'test tone wizard record'], ['Last transmission', 'meter level check'], ['Radio volume', 'hat dmr'], ['Level incoming network calls', 'leveler agc hat'], ['Target loudness', 'leveler hat'], ["Remember each station's level", 'leveler hat'], ['Outgoing level', 'hat'],
    ['AGC', 'automatic gain control level'], ['Software pre- and de-emphasis', 'flat audio filter'], ['PL filter (receive)', 'high-pass ctcss hum'], ['Brighter Listen audio (emphasis)', 'treble'],
    ['Use one fixed level in every mode', 'agc target dbfs'], ['Maximum gain', 'agc limit'], ['Receive gain', 'db'], ['Transmit gain', 'db'], ['Level details', 'table'], ['Reset levels', 'defaults']),
  ...on('sound/mic', ['Push-to-talk from the browser', 'ptt talk phone'], ['Hold to Talk', 'ptt phone tap click press'], ['SPACE always holds', 'ptt space bar key hold'], ['Browser mic', 'microphone level gain'], ['Auto level', 'agc gain manual level microphone'], ['Browser auto-gain', 'agc microphone'], ['Mic check', 'test record microphone']),
  ...on('network/connection', ['Interfaces', 'ip address ethernet eth0 mac'], ['DNS', 'name server'], ['Default gateway', 'route router']),
  ...on('network/wifi', ['Add a network', 'ssid password wireless wlan'], ['Saved networks', 'ssid priority wireless'], ['Networks in range', 'scan wireless'], ['Setup hotspot', 'access point ap wireless']),
  ...on('network/web', ['Current port', 'web port 80 8080 http'], ['Secure page (HTTPS)', 'ssl tls certificate']),
  ...on('system/overview', ['Hostname', 'computer name'], ['Time zone', 'clock'], ['Network time (NTP)', 'clock'], ['Power', 'reboot restart shut down off']),
  ...on('system/updates', ['Update channel', 'version stable beta upgrade'], ['System packages', 'apt upgrade debian'], ['Install a dev build', 'test version commit']),
  ...on('system/backup', ['Backup', 'export download settings save'], ['Restore', 'import upload settings']),
  ...on('system/services', ['Node service', 'restart start stop'], ['Services', 'cockpit apache ssh'], ['Logs', 'journal errors'], ['Audit log', 'history who changed sign in']),
  ...on('system/diagnostics', ['What is included', 'support report bug bundle'], 'Hide my callsign and public IP address'),
  ...on('system/terminal', ['Browser terminal', 'shell ssh console command line']),
  ...on('system/account', ['New password', 'login change'], ['About', 'version license']),
];

const norm = (s: string) => s.toLowerCase().replace(/[^a-z0-9.]+/g, ' ').trim();
const title = (page: string) => { const [g, t] = page.split('/'), group = groups.find((x) => x.id === g); return `${group?.label} ${group?.tabs.find((x) => x.id === t)?.label}`; };
const index = settings.map((s) => ({ s, label: norm(s.label), all: ` ${norm(`${s.label} ${s.words} ${title(s.page)}`)}` }));

const onlyPages = new Set(groupsFor(true).flatMap((g) => g.tabs.map((t) => `${g.id}/${t.id}`)));

/** The settings that match every word of the query (each word the start of one of theirs), names that match first, short names before long ones. At most 12. */
export function searchSettings(query: string, ambeOnly = false): SettingHit[] {
  const q = norm(query);
  if (!q) return [];
  const words = q.split(' ');
  const rank = (label: string) => (label.startsWith(q) ? 0 : words.every((w) => ` ${label}`.includes(' ' + w)) ? 1 : 2);
  return index.filter((e) => !ambeOnly || (onlyPages.has(e.s.page) && !notOnAmbeOnly(e.s))).filter((e) => words.every((w) => e.all.includes(' ' + w)))
    .map((e, i) => ({ e, i, r: rank(e.label) })).sort((a, b) => a.r - b.r || a.e.label.length - b.e.label.length || a.i - b.i)
    .slice(0, 12).map(({ e }) => ({ page: e.s.page, label: e.s.label }));
}
