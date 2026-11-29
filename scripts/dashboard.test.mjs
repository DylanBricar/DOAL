import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { createContext, runInContext } from 'node:vm';

const page = readFileSync(new URL('../web/static/index.html', import.meta.url), 'utf8');
const scripts = [...page.matchAll(/<script>([\s\S]*?)<\/script>/g)];

function dashboard() {
  const history = [];
  const notifications = [];
  const elements = new Map();
  const getElementById = id => {
    if (!elements.has(id)) elements.set(id, {});
    return elements.get(id);
  };
  const noop = () => {};
  const context = createContext({
    window: { addEventListener: noop },
    document: { getElementById, querySelectorAll: () => [] },
    setInterval: noop, clearInterval: noop,
  });
  for (const [, script] of scripts) runInContext(script, context);
  // Exercise the dashboard handlers. Capture notifications and skip unrelated rendering.
  Object.assign(context, {
    addHistoryEntry: (_level, title) => history.push(title),
    notifyDesktop: (_title, body) => notifications.push(body),
    updateConnectionUI: noop, updateTorrentSeedTable: noop, updateTorrentFileTable: noop,
    setTrackerStats: noop, drawSpeedChart: noop,
  });
  return { context, history, notifications, getElementById };
}

const started = { type: 'GLOBAL_SEED_STARTED', payload: { client: 'test' } };
const stopped = { type: 'GLOBAL_SEED_STOPPED', payload: {} };
const announced = { type: 'SUCCESSFULLY_ANNOUNCE', payload: { infoHash: 'sample' } };
const speed = totalUploaded => ({ type: 'SEEDING_SPEED_HAS_CHANGED', payload: { totalUploaded } });

test('opening or reconnecting restores state without adding history or notifications', () => {
  const { context, history, notifications } = dashboard();
  context.handleInitialMessages([stopped]);
  for (let i = 0; i < 2; i++) context.handleInitialMessages([started, announced]);
  assert.equal(runInContext('state.seeding', context), true);
  assert.equal(runInContext('state.announcers.sample.infoHash', context), 'sample');
  assert.deepEqual(history, []);
  assert.deepEqual(notifications, []);
});

test('live events still appear in order and duplicate engine states stay quiet', () => {
  const { context, history, notifications } = dashboard();
  for (const event of [started, started, announced, stopped, stopped]) context.handleMessage(event);
  assert.deepEqual(history, ['Seeding démarré', 'Annonce réussie', 'Seeding arrêté']);
  assert.deepEqual(notifications, ['Seeding démarré', 'Seeding arrêté']);
});

test('a zero total replaces a positive value, including after reconnect and stop', () => {
  const { context, getElementById } = dashboard();
  const total = () => getElementById('statTotalUploaded').innerHTML;
  context.handleMessage(speed(4096));
  assert.match(total(), /^4\.0</);
  context.handleMessage(speed(undefined));
  assert.match(total(), /^4\.0</);
  context.handleMessage(speed(0));
  assert.match(total(), /^0\.0</);
  context.handleMessage(speed(4096));
  context.handleInitialMessages([started, speed(0)]);
  assert.match(total(), /^0\.0</);
  context.handleMessage(speed(4096));
  context.handleMessage(stopped);
  assert.match(total(), /^0\.0</);
});

test('the chart and per-torrent display use the same reported samples', () => {
  const { context, getElementById } = dashboard();
  const row = { dataset: { speedHash: 'a' } };
  context.document.querySelectorAll = selector => selector === '[data-speed-hash]' ? [row] : [];
  const sample = {
    type: 'SEEDING_SPEED_HAS_CHANGED',
    payload: { speeds: [
      { infoHash: 'a', bytesPerSecond: 10240 },
      { infoHash: 'b', bytesPerSecond: 20480 },
    ] },
  };
  context.handleMessage(sample);
  assert.match(getElementById('statTotalSpeed').innerHTML, /^30\.0</);
  assert.equal(row.textContent, '↑ 10.0 kB/s');
  assert.equal(runInContext('speedHistory.length', context), 1);
  for (let i = 0; i < 65; i++) context.handleMessage(sample);
  assert.equal(runInContext('speedHistory.length', context), 60);
  assert.equal(runInContext('speedHistory.every(speed => speed === 30720)', context), true);
  context.handleInitialMessages([started, sample]);
  assert.equal(runInContext('speedHistory.length', context), 1);
  context.handleMessage(stopped);
  assert.equal(runInContext('speedHistory.length', context), 0);
});

test('an external save updates a clean window and protects an unsaved draft', () => {
  const { context, getElementById } = dashboard();
  runInContext('state.connected=true', context);
  const snapshot = (revision, hour) => ({
    type: 'CONFIG_HAS_BEEN_LOADED', payload: { revision, config: { scheduleStartHour: hour } },
  });
  const field = getElementById('cfgScheduleStart');
  const notice = getElementById('configConflict');
  context.handleMessage(snapshot('first', 8));
  context.handleMessage(snapshot('second', 9));
  assert.equal(field.value, 9);
  field.value = 12;
  context.markConfigEdited();
  context.handleMessage(snapshot('third', 10));
  context.handleInitialMessages([snapshot('third', 10)]);
  assert.equal(field.value, 12);
  assert.equal(notice.hidden, false);
  assert.equal(getElementById('btnSaveConfig').disabled, true);
  context.loadSavedConfig();
  assert.equal(field.value, 10);
  assert.equal(notice.hidden, true);
  assert.equal(getElementById('btnSaveConfig').disabled, false);
});

test('a server conflict keeps the losing draft and a fresh save uses the latest revision', () => {
  const { context, getElementById } = dashboard();
  const sent = [];
  context.send = (_dest, data) => { sent.push(JSON.parse(data)); return true; };
  context.showToast = () => {};
  runInContext('state.connected=true; stomp={connected:true,send}', context);
  const field = getElementById('cfgScheduleStart');
  context.handleMessage({type:'CONFIG_HAS_BEEN_LOADED', payload:{revision:'one', config:{scheduleStartHour:8}}});
  field.value = 10;
  context.markConfigEdited();
  context.saveConfig();
  assert.equal(sent[0].baseRevision, 'one');
  assert.equal(getElementById('configFields').disabled, true);
  context.handleMessage({type:'CONFIG_SAVE_CONFLICT', payload:{revision:'two', config:{scheduleStartHour:9}}});
  assert.equal(field.value, 10);
  context.saveConfig();
  assert.equal(sent.length, 1);
  context.loadSavedConfig();
  field.value = 11;
  context.markConfigEdited();
  context.saveConfig();
  assert.equal(sent[1].baseRevision, 'two');
  context.handleMessage({type:'CONFIG_HAS_BEEN_LOADED', payload:{revision:'three', config:{scheduleStartHour:11}}});
  context.handleMessage({type:'CONFIG_SAVED'});
  assert.equal(getElementById('configConflict').hidden, true);
  assert.equal(getElementById('configFields').disabled, false);
  assert.equal(field.value, 11);
});
