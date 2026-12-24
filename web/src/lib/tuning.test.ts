import { test } from 'node:test';
import assert from 'node:assert/strict';
import { TUNE_HREF,TUNE_RUNNING_TEXT, TUNE_RUNNING_HAT_TEXT, tuneRunningText, showTuneBanner, tuneLeaveRequest, showTuneRunning, wantsAutosetFocus, MIC_HREF, wantsMicFocus } from './tuning.ts';

const node = (o: { running?: boolean; present?: boolean; needsTuning?: boolean | undefined } = {}) => ({
  running: o.running ?? true,
  radio: { present: o.present ?? true, needsTuning: 'needsTuning' in o ? o.needsTuning : true },
});

test('the reminder shows when the node needs tuning', () => {
  assert.equal(showTuneBanner(node()), true);
});

test('it is hidden once tuned, without a flag, without a radio, or while the node is down', () => {
  assert.equal(showTuneBanner(node({ needsTuning: false })), false);
  assert.equal(showTuneBanner(node({ needsTuning: undefined })), false);
  assert.equal(showTuneBanner(node({ present: false })), false);
  assert.equal(showTuneBanner(node({ running: false })), false);
  assert.equal(showTuneBanner(null), false);
  assert.equal(showTuneBanner(undefined), false);
});

test('Tune now opens the Levels page with the focus flag, which the tab reads', () => {
  const [path, query] = TUNE_HREF.replace(/^#/, '').split('?');
  assert.equal(path, '/settings/sound/levels');
  assert.equal(wantsAutosetFocus(query!), true);
  assert.equal(wantsAutosetFocus(''), false);
  assert.equal(wantsAutosetFocus('x=1&tune'), true);
  assert.equal(wantsAutosetFocus('other=1'), false);
});

test('the running notice shows only while the node says a test runs', () => {
  assert.equal(showTuneRunning({ running: true, radio: { tuneRunning: true } }), true);
  assert.equal(showTuneRunning({ running: true, radio: { tuneRunning: false } }), false);
  assert.equal(showTuneRunning({ running: true, radio: {} }), false);
  assert.equal(showTuneRunning({ running: false, radio: { tuneRunning: true } }), false);
  assert.equal(showTuneRunning(null), false);
  assert.equal(TUNE_RUNNING_TEXT, 'Guided audio test running: transmissions are not passed on');
  assert.equal(tuneRunningText({}), TUNE_RUNNING_TEXT);
  assert.equal(tuneRunningText({ hatMode: 'dmr' }), TUNE_RUNNING_HAT_TEXT);
  assert.match(TUNE_RUNNING_HAT_TEXT, /held back while the sample plays/);
});

test('leaving the page cancels the test with a keepalive DELETE that carries the header and the cookie', () => {
  const { url, init } = tuneLeaveRequest();
  assert.equal(url, '/api/radio/tune');
  assert.equal(init.method, 'DELETE');
  assert.equal(init.keepalive, true);
  assert.equal(init.credentials, 'same-origin');
  assert.equal((init.headers as Record<string, string>)['X-nodespot'], '1');
});

test('The Browser mic link opens the Browser mic page with the mic flag, which the card reads', () => {
  const [path, query] = MIC_HREF.replace(/^#/, '').split('?');
  assert.equal(path, '/settings/sound/mic');
  assert.equal(wantsMicFocus(query!), true);
  assert.equal(wantsAutosetFocus(query!), false);
  assert.equal(wantsMicFocus('tune=1'), false);
  assert.equal(wantsMicFocus(''), false);
});
