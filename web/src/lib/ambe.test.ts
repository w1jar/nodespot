import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  channels, choiceError, choiceKeys, choiceOf, chooseOne, chooseTwo, deviceOptions, fitPorts, formatServer, followList, freeDevice, localOptions, moveChoice, newEncoder, nextName, nextPort, NONE, parseServer, portText,
  quickRows, quickSetUp, SAME, sameKeys, sameSettings, savedKeys, SERVER, serverPage, settingsError, slotValue, statusOf, statusText, toRow, toSettings, usedBy, vocodersNeeded, withChannels,
} from './ambe.ts';
import type { AmbeDevice, AmbeEncoder, AmbeEncoderStatus, StationAdvanced } from './types';
import type { EncoderRow } from './ambe';

const sw = (name: string, port: number): AmbeEncoder => ({ name, type: 'software', port });
const stick = (name: string, port: number, extra: Partial<AmbeEncoder> = {}): AmbeEncoder => ({ name, type: 'stick', port, device: '/dev/ttyUSB0', ...extra });
const devices: AmbeDevice[] = [{ path: '/dev/ttyAMA0', name: 'Built in', stick: false }, { path: '/dev/ttyUSB0', name: 'Demo stick', stick: true }];

test('next free port and name; a stick with three channels takes three ports', () => {
  assert.equal(nextPort([]), 2460);
  assert.equal(nextPort([sw('a', 2460), stick('b', 2461, { more: [2462, 2463] })]), 2464);
  assert.equal(nextName([sw('Vocoder 1', 2460), sw('Vocoder 3', 2461)], 'software'), 'Vocoder 2');
  assert.equal(nextName([sw('Vocoder 1', 2460)], 'stick'), 'Stick 1');
  assert.deepEqual(newEncoder([sw('Vocoder 1', 2460)], 'stick', '/dev/ttyUSB0'), { name: 'Stick 1', type: 'stick', port: 2461, device: '/dev/ttyUSB0' });
});

test('settings keep only what the type uses; the comparison ignores empty values', () => {
  const s = toSettings(10, [{ ...sw(' a ', 2460), device: '/dev/ttyUSB0', baud: 460800, more: [2470] }, stick('s', 2461, { baud: 0, more: [] })]);
  assert.deepEqual(s.encoders, [{ name: 'a', type: 'software', port: 2460 }, { name: 's', type: 'stick', port: 2461, device: '/dev/ttyUSB0' }]);
  assert.ok(sameSettings(s, { idle: 10, encoders: [toRow(sw('a', 2460)), stick('s', 2461)] }));
  assert.ok(!sameSettings(s, { ...s, encoders: s.encoders.map((e) => ({ ...e, share: true })) }));
  assert.deepEqual(toSettings(10, [{ ...sw('a', 2460), share: false }, { ...sw('b', 2461), share: true }]).encoders.map((e) => e.share), [undefined, true]);
  assert.deepEqual(channels([sw('a', 2470), stick('s', 2460, { more: [2461, 2463] })]), [2470, 2460, 2461, 2463]);
});

test('what keeps the list from being saved', () => {
  assert.equal(settingsError(10, [sw('a', 2460)].map((e) => toRow(e))), '');
  assert.match(settingsError(0, [].map((e) => toRow(e))), /idle/);
  assert.match(settingsError(10, [sw(' ', 2460)].map((e) => toRow(e))), /name/);
  assert.match(settingsError(10, [sw('a', 2460), sw('a', 2461)].map((e) => toRow(e))), /Two/);
  assert.match(settingsError(10, [sw('a', 80)].map((e) => toRow(e))), /port/);
  assert.match(settingsError(10, [stick('s', 65536)].map((e) => toRow(e))), /port/);
  assert.match(settingsError(10, [stick('s', 2460, { device: '' })].map((e) => toRow(e))), /serial port/);
  assert.match(settingsError(10, [toRow({ ...sw('a', 2460), share: true }), toRow(sw('b', 2460))]), /both or neither/);
});

test('the channels of a stick get free ports, and keep them while they can', () => {
  const more = (l: AmbeEncoder[]) => l.map((e) => e.more), three = (e: AmbeEncoder) => (e.device ? 3 : 1), s = stick('s', 2460);
  assert.deepEqual(more(fitPorts([sw('a', 2461), s], undefined, three)), [undefined, [2462, 2463]]);
  assert.deepEqual(more(fitPorts([stick('s', 65535), sw('a', 65534)], undefined, three)), [[65533, 65532], undefined]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2470, 2480] }], undefined, three)), [[2470, 2480]]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2461, 2462] }], undefined, () => 1)), [undefined]);
  assert.deepEqual(more(fitPorts([{ ...s, more: [2461, 2462] }, sw('a', 2462)])), [[2461, 2463], undefined]);
  const moved = stick('s', 2500, { more: [2461, 2462] });
  assert.deepEqual(more(fitPorts([moved])), [[2461, 2462]]);
  assert.deepEqual(more(fitPorts([moved, sw('a', 2501)], moved)), [[2502, 2503], undefined]);
  assert.deepEqual([[2460], [2460, 2461], [2460, 2461, 2462], [2460, 2463, 2464]].map(portText), ['2460', '2460 and 2461', '2460 to 2462', '2460, 2463 and 2464']);
});

test('channels found in a stick while the list is being edited', () => {
  const saved = [stick('S', 2460)], rows = [{ ...toRow(saved[0]!), name: 'renamed' }, toRow(sw('new', 2461), false)];
  assert.equal(withChannels(rows, saved), rows);
  const found = [stick('S', 2460, { more: [2461, 2462] })], got = withChannels(rows, found);
  assert.deepEqual(got.map((r) => [r.name, r.key, r.more]), [['renamed', rows[0]!.key, [2462, 2463]], ['new', rows[1]!.key, undefined]]);
  assert.equal(withChannels(got, found), got);
  // Another serial port is another stick.
  const other = [{ ...rows[0]!, device: '/dev/ttyUSB9' }];
  assert.equal(withChannels(other, found), other);
});

test('serial ports: sticks first, taken ones disabled, a missing saved one stays', () => {
  const a = toRow(stick('A', 2460)), b = toRow(stick('B', 2461, { device: '/dev/ttyUSB9' }));
  const o = deviceOptions([a, b], b, devices, { '/dev/ttyAMA0': 'the MMDVM modem' }, false);
  assert.deepEqual(o.map((x) => [x.value, x.disabled]), [['/dev/ttyUSB0', true], ['/dev/ttyAMA0', true], ['/dev/ttyUSB9', false]]);
  assert.match(o[0]!.label, /used by A/);
  assert.match(o[1]!.label, /MMDVM/);
  assert.equal(deviceOptions([a], a, devices, {}, true).at(-1)!.value, 'auto');
  assert.equal(freeDevice([], devices, {}, false), '/dev/ttyUSB0');
  assert.equal(freeDevice([a], devices, {}, false), '');
  assert.equal(freeDevice([a], devices, {}, true), 'auto');
});

test('status lines are matched by the saved name, one per channel', () => {
  const st = (name: string, channel: number, more: Partial<AmbeEncoderStatus> = {}) => ({ name, channel, channels: 3, ready: true, problem: '', client: '', inUse: false, refused: false, ...more }) as AmbeEncoderStatus;
  const row = { ...toRow(stick('S', 2460)), name: 'renamed' };
  assert.deepEqual(statusOf(row, [st('S', 2), st('x', 1), st('S', 1)]).map((s) => s.channel), [1, 2]);
  assert.deepEqual(statusOf(toRow(stick('S', 2460), false), [st('S', 1)]), []);
  assert.equal(statusText(st('S', 1)).text, 'Ready');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '127.0.0.1:4000' })).text, 'In use by this computer');
  assert.equal(statusText(st('S', 1, { inUse: true, client: '192.0.2.5:4000' })).text, 'In use by 192.0.2.5:4000');
  assert.deepEqual(statusText(st('S', 1, { ready: false, problem: 'no stick' })), { text: 'no stick', tone: 'warn' });
});

test('server address: parse, format and the link', () => {
  assert.deepEqual(parseServer('192.0.2.10:2462'), { host: '192.0.2.10', port: '2462' });
  assert.deepEqual(parseServer('ambe.example.org'), { host: 'ambe.example.org', port: '' });
  assert.deepEqual(parseServer('[2001:db8::1]:2460'), { host: '2001:db8::1', port: '2460' });
  assert.deepEqual(parseServer('2001:db8::1'), { host: '2001:db8::1', port: '' });
  assert.equal(formatServer('ambe.example.org', ''), 'ambe.example.org:2460');
  assert.equal(formatServer('2001:db8::1', '2462'), '[2001:db8::1]:2462');
  const here = { protocol: 'http:', port: '' };
  assert.equal(serverPage('ambe.example.org', here), 'http://ambe.example.org/');
  assert.equal(serverPage('ambe.example.org', { ...here, port: '8080' }), 'http://ambe.example.org:8080/');
  assert.equal(serverPage('2001:db8::1', { protocol: 'https:', port: '8443' }), 'http://[2001:db8::1]:8080/');
  assert.equal(serverPage('a b', here), '');
  assert.equal(serverPage('x/y', here), '');
});


// Two software vocoders and a stick with a port per channel, as the rows of the list.
const rows3 = () => [toRow(sw('A', 2460)), toRow(sw('B', 2461)), toRow(stick('S', 2470, { more: [2471, 2472] }))];

test('the menus: this computer, another server, the same one; what is saved comes back', () => {
  const rows = rows3(), [a, b, s] = rows as [typeof rows[0], typeof rows[0], typeof rows[0]];
  assert.deepEqual(localOptions(rows).map((o) => o.label), ['A', 'B', 'S, channel 1', 'S, channel 2', 'S, channel 3']);
  const cases: [StationAdvanced, string, string][] = [
    [{}, slotValue(a!), slotValue(b!)],
    [{ ambeLocal: 2461 }, slotValue(b!), slotValue(a!)],
    [{ ambeLocal: 2461, vocoder2: 'same' }, slotValue(b!), SAME],
    [{ vocoder2: 'same' }, slotValue(a!), SAME],
    [{ ambeLocal: 2471, vocoder2: 'local', ambeLocal2: 2472 }, slotValue(s!, 1), slotValue(s!, 2)],
    [{ vocoder2: 'server', ambeServer: '192.0.2.10:2462' }, slotValue(a!), SERVER],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460' }, SERVER, SAME],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', ambePort2: 2461 }, SERVER, SERVER],
    [{ vocoder: 'server', ambeServer: '192.0.2.10:2460', vocoder2: 'local', ambeLocal2: 2460 }, SERVER, slotValue(a!)],
    [{ noVocoder: true }, slotValue(a!), slotValue(b!)],
  ];
  for (const [adv, one, two] of cases) {
    const c = choiceOf(adv, rows);
    assert.deepEqual([c.one, c.two], [one, two], JSON.stringify(adv));
    assert.deepEqual(choiceKeys(c, rows), adv, JSON.stringify(adv));
    assert.equal(choiceError(c, rows, true), '', JSON.stringify(adv));
  }
  // Old settings: "usb" is this computer, and a server without a port has the usual one.
  assert.deepEqual(choiceKeys(choiceOf({ vocoder: 'usb', ambeDevice: '/dev/ttyUSB0' }, rows), rows), {});
  assert.deepEqual(choiceKeys(choiceOf({ vocoder: 'server', ambeServer: '192.0.2.10' }, rows), rows), { vocoder: 'server', ambeServer: '192.0.2.10:2460' });
  // One vocoder: both timeslots share it, and nothing needs saying.
  assert.deepEqual([choiceOf({}, [a!]).two, choiceKeys(choiceOf({}, [a!]), [a!])], [SAME, {}]);
  assert.deepEqual([choiceOf({}, []).one, choiceKeys(choiceOf({}, []), [])], ['', {}]);
});

test('the menus follow the list: a new port, a vocoder that goes', () => {
  const rows = rows3(), c = choiceOf({ ambeLocal: 2461 }, rows);
  rows[1]!.port = 2465;
  assert.deepEqual(choiceKeys(c, rows), { ambeLocal: 2465 });
  const left = [rows[0]!, rows[2]!];
  assert.match(choiceError(c, left, true), /timeslot 1/);
  assert.match(choiceError(c, left, false), /this node/);
  assert.equal(choiceError(c, [], false), '');
  // The choice names a port that is not there: nothing is picked in its place.
  assert.equal(choiceOf({ ambeLocal: 2499 }, rows).one, '');
});

test('timeslot 1 takes the vocoder of timeslot 2: they change places', () => {
  const rows = rows3(), c = choiceOf({}, rows), a = slotValue(rows[0]!), b = slotValue(rows[1]!);
  assert.deepEqual([chooseOne(c, b, rows, true).one, chooseOne(c, b, rows, true).two], [b, a]);
  assert.equal(chooseOne(c, slotValue(rows[2]!), rows, true).two, b);
  // One menu for the whole node: nothing is saved about timeslot 2.
  assert.deepEqual(choiceKeys(chooseOne(c, b, rows, false), rows), { ambeLocal: 2461 });
  const srv = { ...chooseOne(c, SERVER, rows, false), host: '192.0.2.10', port: '2462' };
  assert.deepEqual(choiceKeys(srv, rows), { vocoder: 'server', ambeServer: '192.0.2.10:2462' });
});

test('the address and the ports of another server are checked only where they are used', () => {
  const rows = rows3(), c = choiceOf({}, rows), srv = { ...c, one: SERVER, two: SAME };
  assert.match(choiceError(srv, rows, true), /address/);
  assert.match(choiceError({ ...srv, host: 'a b' }, rows, true), /spaces/);
  assert.equal(choiceError({ ...srv, host: '192.0.2.10', port2: 'x' }, rows, true), '');
  assert.match(choiceError({ ...srv, host: '192.0.2.10', two: SERVER, port2: '' }, rows, true), /timeslot 2/);
  assert.match(choiceError({ ...srv, host: '192.0.2.10', port: '70000' }, rows, false), /^The port must/);
});

test('who uses a vocoder of this computer', () => {
  const rows = rows3(), used = (a: StationAdvanced, both: boolean) => rows.map((r) => usedBy(rows, r, choiceOf(a, rows), both));
  assert.deepEqual(used({}, true), ['This node, timeslot 1', 'This node, timeslot 2', '']);
  assert.deepEqual(used({}, false), ['This node', '', '']);
  assert.deepEqual(used({ vocoder2: 'same' }, true), ['This node', '', '']);
  assert.deepEqual(used({ ambeLocal: 2470, vocoder2: 'local', ambeLocal2: 2471 }, true), ['', '', 'This node']);
  assert.deepEqual(used({ vocoder: 'server', ambeServer: 'x' }, true), ['', '', '']);
});

test('the quick set-up: one vocoder, or two where both timeslots are in use', () => {
  assert.deepEqual([vocodersNeeded(undefined), vocodersNeeded({ twoSlots: true })], [1, 2]);
  const fresh = [toRow(sw('Vocoder 1', 2460)), toRow(sw('Vocoder 2', 2461))];
  assert.equal(quickRows(fresh, 1).length, 1);
  assert.deepEqual(quickRows(fresh, 2), fresh);
  const none = quickRows([], 2);
  assert.deepEqual(none.map((r) => [r.name, r.type, r.port]), [['Vocoder 1', 'software', 2460], ['Vocoder 2', 'software', 2461]]);
  // What the owner has made stays, also a second software vocoder that is for others.
  const mine = [toRow({ ...stick('Stick 1', 2460), share: true }), toRow(sw('Mine', 2461)), toRow({ ...sw('Theirs', 2462), share: true })];
  assert.deepEqual(quickRows(mine, 1), mine);
});

test('the quick set-up saves the list and what the timeslots use', () => {
  const quick = (a: StationAdvanced, l: AmbeEncoder[], two: boolean) => { const q = quickSetUp(a, l, two); return [q.encoders.map((r) => r.name).join(), q.keys]; };
  assert.deepEqual(quick({}, [], false), ['Vocoder 1', {}]);
  assert.deepEqual(quick({ noVocoder: true }, [], true), ['Vocoder 1,Vocoder 2', {}]);
  assert.deepEqual(quick({}, [sw('Vocoder 1', 2460), sw('Vocoder 2', 2461)], false), ['Vocoder 1', {}]);
  // A second one for a node that shares its only one; the first choice stays.
  assert.deepEqual(quick({}, [sw('A', 2470)], true), ['A,Vocoder 1', {}]);
  assert.deepEqual(quick({}, [stick('S', 2460)], true), ['S,Vocoder 1', {}]);
  assert.deepEqual(quick({ vocoder2: 'same' }, [sw('A', 2470)], true), ['A', {}]);
  // The vocoder that was chosen is gone.
  assert.deepEqual(quick({ ambeLocal: 2499 }, [sw('A', 2470)], false), ['A', {}]);
  // The stick is for another computer: this node keeps the software one it has.
  const lent = { ...stick('S', 2460), share: true };
  assert.deepEqual(quick({ ambeLocal: 2461 }, [lent, sw('B', 2461)], false), ['S,B', {}]);
  // All it has is for other computers, or it was set to do without: its own ones are added.
  assert.deepEqual(quick({}, [lent], true), ['S,Vocoder 1,Vocoder 2', {}]);
  assert.deepEqual(quick({}, [{ ...sw('Vocoder 1', 2460), share: true }], false), ['Vocoder 1,Vocoder 2', {}]);
  assert.deepEqual(quick({ vocoder: 'none' }, [lent], false), ['S,Vocoder 1', {}]);
  // Another server stays chosen, and the list as it is.
  const srv: StationAdvanced = { vocoder: 'server', ambeServer: '192.0.2.10:2460' };
  assert.deepEqual(quick(srv, [sw('Vocoder 1', 2460), sw('Vocoder 2', 2461)], true), ['Vocoder 1,Vocoder 2', srv]);
});

test('a vocoder is added or removed: the menus follow', () => {
  const rows = rows3(), [a, b, s] = rows as [typeof rows[0], typeof rows[0], typeof rows[0]], v = (r: typeof a, n = 0) => slotValue(r!, n);
  const c = choiceOf({}, rows);
  const pair = (x: { one: string; two: string }) => [x.one, x.two];
  assert.deepEqual(pair(followList(c, rows, [b!, s!])), [v(b), v(s)]);
  assert.deepEqual(pair(followList(c, rows, [a!, s!])), [v(a), v(s)]);
  assert.deepEqual(pair(followList(c, rows, [b!])), [v(b), SAME]);
  assert.deepEqual(pair(followList(c, rows, [])), ['', SAME]);
  assert.deepEqual(pair(followList(choiceOf({}, []), [], [a!])), [v(a), SAME]);
  assert.deepEqual(pair(followList(choiceOf({}, [a!]), [a!], [a!, b!])), [v(a), v(b)]);
  assert.deepEqual(pair(followList(choiceOf({ vocoder2: 'same' }, rows.slice(0, 2)), rows.slice(0, 2), rows)), [v(a), SAME]);
  assert.deepEqual(pair(followList(choiceOf({ vocoder: 'server', ambeServer: 'x' }, [a!]), [a!], [])), [SERVER, SAME]);
  // One menu: the first vocoder of the list.
  assert.deepEqual(choiceKeys(followList(chooseOne(c, v(s), rows, false), rows, [a!, b!], false), [a!, b!]), {});
  // A stick for another computer next to the only one: nothing about timeslots is saved.
  assert.deepEqual(choiceKeys(followList(choiceOf({}, [a!]), [a!], [a!, s!], false), [a!, s!]), {});
  // The list is read again.
  const again = rows3();
  assert.deepEqual(pair(moveChoice(c, rows, again)), [slotValue(again[0]!), slotValue(again[1]!)]);
});

test('timeslot 2 of another server gets a port of its own', () => {
  const rows = rows3(), c = choiceOf({}, rows);
  const both = chooseTwo({ ...chooseOne(c, SERVER, rows, true), port: '2470', port2: '2470' }, SERVER);
  assert.deepEqual([both.port, both.port2], ['2470', '2471']);
  assert.equal(chooseTwo(c, c.one).two, SAME);
});

test('a saved port that is gone is a change once another vocoder is chosen', () => {
  const rows = rows3(), a: StationAdvanced = { ambeLocal: 2499 };
  assert.deepEqual(savedKeys(a, rows), a);
  assert.ok(!sameKeys(savedKeys(a, rows), choiceKeys(chooseOne(choiceOf(a, rows), slotValue(rows[0]!), rows, false), rows)));
  assert.ok(sameKeys({ ambeLocal: 1, vocoder2: 'same' }, { vocoder2: 'same', ambeLocal: 1 }));
});

test('a shared vocoder is for other computers: this node uses it only if it is chosen', () => {
  const lend = (r: EncoderRow): EncoderRow => ({ ...r, share: true });
  const [a, b, s] = rows3().map((r) => r), only = [toRow(stick('Stick 1', 2460))];
  const pair = (x: { one: string; two: string }) => [x.one, x.two];
  // The only one is given away: the node has none, and that can be saved.
  const given = followList(choiceOf({}, only), only, only.map(lend));
  assert.deepEqual([pair(given), choiceKeys(given, only.map(lend)), choiceError(given, only.map(lend), true)], [['', SAME], {}, '']);
  assert.deepEqual(pair(followList(given, only.map(lend), only)), [slotValue(only[0]!), SAME]);
  // With others left the node takes those, by itself.
  const l = [lend(a!), b!, s!], c = followList(choiceOf({}, [a!, b!, s!]), [a!, b!, s!], l);
  assert.deepEqual([pair(c), choiceKeys(c, l)], [[slotValue(b!), slotValue(s!)], {}]);
  assert.deepEqual(pair(choiceOf({}, l)), [slotValue(b!), slotValue(s!)]);
  // Chosen all the same: that is said, and stays when the list changes.
  const chosen = chooseOne(choiceOf({}, l), slotValue(a!), l, false);
  assert.deepEqual(choiceKeys(chosen, l), { ambeLocal: 2460 });
  assert.equal(followList(chosen, l, [...l, toRow(sw('D', 2490))]).one, slotValue(a!));
  // Two software ones next to the stick: the stick is not handed to the other timeslot.
  const own2 = [lend(only[0]!), toRow(sw('V1', 2461)), toRow(sw('V2', 2462))], v = (i: number) => slotValue(own2[i]!);
  assert.deepEqual(pair(chooseOne({ ...choiceOf({}, own2), one: v(0), two: v(1) }, v(1), own2, true)), [v(1), v(2)]);
});

test('None: the node does without, whatever this computer has', () => {
  const rows = rows3(), c = choiceOf({ vocoder: 'none' }, rows);
  assert.deepEqual([c.one, c.two, choiceKeys(c, rows), choiceError(c, rows, true)], [NONE, SAME, { vocoder: 'none' }, '']);
  assert.deepEqual(rows.map((r) => usedBy(rows, r, c, true)), ['', '', '']);
  assert.equal(followList(c, rows, []).one, NONE);
  assert.equal(moveChoice(c, rows, rows3()).one, NONE);
  assert.deepEqual(choiceKeys(chooseOne(c, slotValue(rows[0]!), rows, true), rows), {});
  assert.deepEqual(choiceKeys(chooseOne(choiceOf({ ambeLocal: 2461, vocoder2: 'same' }, rows), NONE, rows, true), rows), { vocoder: 'none' });
});
