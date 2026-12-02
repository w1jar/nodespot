import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { analogDialHelp, dialHint, dialPlanDmrFields, dialPlanTitle, switchHint, dialPlanBody, dialPlanErrors, dialPlanForm, dialPlanVisible, fieldErrors, parseIds } from './dialplan.ts';
import type { DialPlanInfo, DialPlanRow } from './types.ts';

const rows: DialPlanRow[] = [
  { mode: 'bm', title: 'BrandMeister', code: 9001, defaultCode: 9001, digits: 0, prefix: 0 },
  { mode: 'ysf', title: 'YSF', code: 9004, defaultCode: 9004, digits: 5, prefix: 7 },
  { mode: 'allstar', title: 'ASL', code: 9008, defaultCode: 9008, digits: 6, prefix: 7 },
  { mode: 'echolink', title: 'EchoLink', code: 9009, defaultCode: 9009, digits: 6, prefix: 7 },
];
const info = (plan = {}): DialPlanInfo => ({ plan, modeSwitch: true, announce: true, unlinkTg: 4000, stationId: 1234567, dmr: true, modes: rows });

describe('dial hint', () => {
  it('uses the real number width of the mode', () => {
    assert.equal(dialHint('ysf', 7, 5), 'TG 712345 links reflector 12345. An analog radio keys *712345#.');
    assert.equal(dialHint('p25', '8', 5), 'TG 812345 links talkgroup 12345. An analog radio keys *812345#.');
    assert.equal(dialHint('m17', 7, 5), 'TG 712302 links M17-123 B; letters dial as on a phone keypad (M17-XOR B is 96702). An analog radio keys *712302#.');
    assert.equal(dialHint('allstar', 7, 6), 'TG 7123456 links node 123456. An analog radio keys *7123456#.');
    assert.equal(dialHint('echolink', 12, 6), 'TG 12123456 links node 123456. An analog radio keys *12123456#.');
  });
  it('is empty for a mode that is not dialed or a prefix that is not a number', () => {
    assert.equal(dialHint('bm', 7, 0), '');
    assert.equal(dialHint('ysf', 'x', 5), '');
    assert.equal(dialHint('ysf', '', 5), '');
    assert.equal(dialHint('ysf', 0, 5), '');
  });
  it('says so when the prefix does not fit', () => {
    assert.match(dialHint('allstar', 100, 6), /too long/);
    assert.match(dialHint('ysf', 167, 5), /too long/);
    assert.equal(dialHint('ysf', 166, 5), 'TG 16612345 links reflector 12345. An analog radio keys *16612345#.');
  });
});

describe('dial plan form', () => {
  it('shows defaults as empty boxes and saves only what differs', () => {
    const f = dialPlanForm(info({ unlinkTg: 4100, codes: { ysf: 9100 }, prefixes: { allstar: 8 }, switchIds: [7654321, 7654322] }));
    assert.equal(f.unlinkTg, '4100');
    assert.equal(f.codes.ysf, '9100');
    assert.equal(f.codes.bm, '');
    assert.equal(f.prefixes.allstar, '8');
    assert.equal(f.prefixes.ysf, '');
    assert.equal('bm' in f.prefixes, false);
    assert.equal(f.switchIds, '7654321, 7654322');
    assert.deepEqual(dialPlanBody(dialPlanForm(info()), rows), {});
    assert.deepEqual(dialPlanBody(f, rows), { unlinkTg: 4100, codes: { ysf: 9100 }, prefixes: { allstar: 8 }, switchIds: [7654321, 7654322] });
    assert.deepEqual(dialPlanBody({ ...f, modeSwitch: false }, rows).modeSwitch, false);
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
  it('flags a code out of range, the echo number, a bad ID and a prefix that is too long', () => {
    const x = f(); x.codes.bm = '16777216'; x.codes.ysf = '9990'; x.switchIds = '12 ab'; x.unlinkTg = '0'; x.prefixes.allstar = '100';
    const e = dialPlanErrors(x, rows);
    for (const k of ['codes.bm', 'codes.ysf', 'switchIds', 'unlinkTg', 'prefixes.allstar']) assert.ok(e[k], k);
    assert.equal(e['prefixes.ysf'], undefined);
  });
});

describe('server field errors and visibility', () => {
  it('reads the fields map of a refused save', () => {
    assert.deepEqual(fieldErrors({ fields: { unlinkTg: 'x', bad: 5 } }), { unlinkTg: 'x' });
    assert.deepEqual(fieldErrors(undefined), {});
    assert.deepEqual(fieldErrors({ fields: 'no' }), {});
  });
  it('shows on a DMR hat or a sound-chip radio', () => {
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
    assert.equal(switchHint({ dmr: false, stationId: 0 }), 'Key up and press * then the code, a dial prefix and number, or the unlink code, then #. With this off none of them work.');
    assert.match(switchHint({ dmr: true, stationId: 0 }), /not set yet/);
    assert.doesNotMatch(switchHint({ dmr: true, stationId: 1234567 }), /not set yet/);
  });
  it('keeps the hidden DMR fields as saved on a sound-chip radio', () => {
    const i: DialPlanInfo = { ...info({ unlinkTg: 4100, switchIds: [7654321], prefixes: { ysf: 8 } }), dmr: false, analog: true };
    const f = dialPlanForm(i);
    f.modeSwitch = false;
    assert.deepEqual(dialPlanBody(f, rows), { modeSwitch: false, unlinkTg: 4100, switchIds: [7654321], prefixes: { ysf: 8 } });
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

describe('analog dial help', () => {
  it('is for an analog radio only and names the keys', () => {
    assert.equal(analogDialHelp({ ...info(), analog: false }), null);
    assert.equal(analogDialHelp(null), null);
    const t = analogDialHelp({ ...info(), analog: true }) ?? '';
    assert.match(t, /\*712345#/);
    assert.match(t, /\*7001997#/);
    assert.match(t, /\*791#/);
    assert.match(t, /\*4000#/);
  });
});
