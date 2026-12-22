import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { analogDialHelp, roomHint, wiresxHelp, dialHint, dialPlanDmrFields, dialPlanTitle, switchHint, dialPlanBody, dialPlanErrors, dialPlanForm, dialPlanVisible, fieldErrors, parseIds } from './dialplan.ts';
import type { DialPlanInfo, DialPlanRow } from './types.ts';

const rows: DialPlanRow[] = [
  { mode: 'bm', title: 'BrandMeister', code: 9001, defaultCode: 9001, digits: 0 },
  { mode: 'ysf', title: 'YSF', code: 9004, defaultCode: 9004, digits: 5 },
  { mode: 'allstar', title: 'ASL', code: 9008, defaultCode: 9008, digits: 6 },
  { mode: 'echolink', title: 'EchoLink', code: 9009, defaultCode: 9009, digits: 6 },
];
const info = (plan = {}): DialPlanInfo => ({ plan, modeSwitch: true, announce: true, unlinkTg: 4000, talkTg: 7, stationId: 1234567, dmr: true, modes: rows });

describe('dial hint', () => {
  it('uses the real number width of the mode', () => {
    assert.equal(dialHint('ysf', 5), 'A group call to 12345 links reflector 12345 and talks on it. An analog radio keys *12345#.');
    assert.equal(dialHint('p25', 5), 'A group call to 12345 links talkgroup 12345 and talks on it. An analog radio keys *12345#.');
    assert.equal(dialHint('m17', 5), 'A group call to 12302 links M17-123 B and talks on it; letters dial as on a phone keypad (M17-XOR B is 96702). An analog radio keys *12302#.');
    assert.equal(dialHint('allstar', 6), 'A group call to 123456 links node 123456 and talks on it. An analog radio keys *123456#.');
  });
  it('is empty for a mode that is not dialed', () => {
    assert.equal(dialHint('bm', 0), '');
  });
});

describe('dial plan form', () => {
  it('shows defaults as empty boxes and saves only what differs', () => {
    const f = dialPlanForm(info({ unlinkTg: 4100, codes: { ysf: 9100 }, switchIds: [7654321, 7654322] }));
    assert.equal(f.unlinkTg, '4100');
    assert.equal(f.codes.ysf, '9100');
    assert.equal(f.codes.bm, '');
    assert.equal(f.switchIds, '7654321, 7654322');
    assert.deepEqual(dialPlanBody(dialPlanForm(info()), rows), {});
    assert.deepEqual(dialPlanBody(f, rows), { unlinkTg: 4100, codes: { ysf: 9100 }, switchIds: [7654321, 7654322] });
    assert.deepEqual(dialPlanBody({ ...f, modeSwitch: false }, rows).modeSwitch, false);
  });
  it('has a talk-through talkgroup: 7 is the default, 0 is off and is saved', () => {
    assert.equal(dialPlanForm(info()).talkTg, '');
    assert.equal(dialPlanForm(info({ talkTg: 7 })).talkTg, '');
    assert.equal(dialPlanForm(info({ talkTg: 0 })).talkTg, '0');
    assert.equal(dialPlanForm(info({ talkTg: 8 })).talkTg, '8');
    assert.deepEqual(dialPlanBody(dialPlanForm(info({ talkTg: 0 })), rows), { talkTg: 0 });
    assert.deepEqual(dialPlanBody(dialPlanForm(info({ talkTg: 8 })), rows), { talkTg: 8 });
  });
  it('flags a talk-through talkgroup out of range or equal to the unlink talkgroup', () => {
    const e = (talk: string, unlink = '') => { const x = dialPlanForm(info()); x.talkTg = talk; x.unlinkTg = unlink; return dialPlanErrors(x, rows).talkTg; };
    assert.ok(e('16777216') && e('abc') && e('4000') && e('4100', '4100') && e('9990'));
    assert.equal(e('0'), undefined);
    assert.equal(e('7'), undefined);
    assert.equal(e('4000', '4100'), undefined);
    assert.equal(e(''), undefined);
  });
  it('reads IDs separated by commas or spaces', () => {
    assert.deepEqual(parseIds('1, 2 3,4\n5'), [1, 2, 3, 4, 5]);
    assert.deepEqual(parseIds(' '), []);
    assert.ok(parseIds('12 ab').some(Number.isNaN));
  });
});

describe('dial plan checks', () => {
  const f = () => dialPlanForm(info());
  it('accepts the defaults', () => assert.deepEqual(dialPlanErrors(f(), rows), {}));
  it('flags both rows of a duplicate code', () => {
    const x = f(); x.codes.ysf = '9001';
    const e = dialPlanErrors(x, rows);
    assert.ok(e['codes.ysf'] && e['codes.bm']);
  });
  it('flags a code out of range, the echo number, and a bad ID', () => {
    const x = f(); x.codes.bm = '16777216'; x.codes.ysf = '9990'; x.switchIds = '12 ab'; x.unlinkTg = '0';
    const e = dialPlanErrors(x, rows);
    for (const k of ['codes.bm', 'codes.ysf', 'switchIds', 'unlinkTg']) assert.ok(e[k], k);
  });
});

describe('server field errors and visibility', () => {
  it('reads the fields map of a refused save', () => {
    assert.deepEqual(fieldErrors({ fields: { unlinkTg: 'x', bad: 5 } }), { unlinkTg: 'x' });
    assert.deepEqual(fieldErrors(undefined), {});
    assert.deepEqual(fieldErrors({ fields: 'no' }), {});
  });
  it('shows on a DMR or YSF hat or a sound-chip radio', () => {
    assert.equal(dialPlanVisible({ dmr: true }), true);
    assert.equal(dialPlanVisible({ dmr: false, analog: true }), true);
    assert.equal(dialPlanVisible({ dmr: false }), false);
    assert.equal(dialPlanVisible({ dmr: false, analog: false }), false);
    assert.equal(dialPlanVisible(null), false);
  });
  it('shows the DMR-only fields on a DMR hat only', () => {
    assert.equal(dialPlanDmrFields({ dmr: true }), true);
    assert.equal(dialPlanDmrFields({ dmr: false }), false);
    assert.equal(dialPlanDmrFields(null), false);
  });
  it('words the card for the radio', () => {
    assert.equal(dialPlanTitle({ dmr: true }), 'DMR dial plan');
    assert.equal(dialPlanTitle({ dmr: false }), 'Switch modes from the radio');
    assert.equal(switchHint({ dmr: false, stationId: 0 }), 'Key up and press * then the code, a number to dial, or the unlink code, then #. With this off none of them work.');
    assert.match(switchHint({ dmr: true, stationId: 0 }), /not set yet/);
    assert.doesNotMatch(switchHint({ dmr: true, stationId: 1234567 }), /not set yet/);
  });
  it('keeps the hidden DMR fields as saved on a sound-chip radio', () => {
    const i: DialPlanInfo = { ...info({ unlinkTg: 4100, switchIds: [7654321] }), dmr: false, analog: true };
    const f = dialPlanForm(i);
    f.modeSwitch = false;
    assert.deepEqual(dialPlanBody(f, rows), { modeSwitch: false, unlinkTg: 4100, switchIds: [7654321] });
    assert.deepEqual(dialPlanErrors(f, rows), {});
  });
});

describe('announce mode changes', () => {
  it('is on by default and left out of the saved plan', () => {
    const f = dialPlanForm(info());
    assert.equal(f.announce, true);
    assert.equal('announce' in dialPlanBody(f, rows), false);
  });
  it('saves only an off setting', () => {
    const f = dialPlanForm({ ...info({ announce: false }), announce: false });
    assert.equal(f.announce, false);
    assert.equal(dialPlanBody(f, rows).announce, false);
    assert.equal(dialPlanBody({ ...f, announce: true }, rows).announce, undefined);
  });
});

describe('Wires-X on a YSF hat', () => {
  const ysf: DialPlanInfo = { ...info({ unlinkTg: 4100 }), unlinkTg: 4100, dmr: false, ysf: true };
  it('shows the card with its own words', () => {
    assert.equal(dialPlanVisible(ysf), true);
    assert.equal(dialPlanTitle(ysf), 'Wires-X dial plan');
    assert.match(switchHint(ysf), /callsign/);
    assert.match(wiresxHelp(ysf) ?? '', /4100/);
    assert.equal(wiresxHelp(info()), null);
    assert.equal(wiresxHelp(null), null);
  });
  it('names the room of each kind of mode', () => {
    assert.equal(roomHint('ysf', 5), 'Room 12345 links reflector 12345.');
    assert.equal(roomHint('p25', 5), 'Room 12345 links talkgroup 12345.');
    assert.equal(roomHint('allstar', 6), 'Room 01997 links node 1997.');
    assert.equal(roomHint('bm', 0), 'Room 00091 tunes talkgroup 91.');
    assert.match(roomHint('m17', 5), /M17-123 B/);
    assert.equal(roomHint('echotest', 0), '');
  });
});

describe('analog dial help', () => {
  it('is for an analog radio only and names the keys', () => {
    assert.equal(analogDialHelp({ ...info(), analog: false }), null);
    assert.equal(analogDialHelp(null), null);
    const t = analogDialHelp({ ...info(), analog: true }) ?? '';
    assert.match(t, /\*12345#/);
    assert.match(t, /\*1997#/);
    assert.match(t, /\*91#/);
    assert.match(t, /\*4000#/);
  });
});
