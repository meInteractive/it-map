import assert from 'node:assert/strict';
import { build } from 'esbuild';

const { outputFiles } = await build({
  entryPoints: [new URL('./vacancy.ts', import.meta.url).pathname],
  write: false,
  bundle: true,
  format: 'esm',
});
const { vacancyID, inspectVacancy, isNegotiationsPage } = await import(
  'data:text/javascript;base64,' + Buffer.from(outputFiles[0].text).toString('base64')
);
assert.equal(vacancyID('https://hh.ru/vacancy/123?source=ci'), '123');
for (const value of ['https://hh.ru.example/vacancy/123', 'http://hh.ru/vacancy/123', 'https://hh.ru/vacancy/123/other', 'https://hh.ru/account/login']) {
  assert.equal(vacancyID(value), null);
}
globalThis.location = new URL('https://hh.ru/vacancy/123');
let focused = 0;
const element = {
  getClientRects: () => [1],
  matches: () => false,
  focus: () => focused++,
  scrollIntoView: () => {},
};
function fixture({ challenge, login, signedIn, signedOutLink, headings = [], actions = [] }) {
  globalThis.document = {
    querySelectorAll: (selector) => {
      if (selector.includes('captcha')) return challenge ? [element] : [];
      if (selector.includes('one-time-code')) return login ? [element] : [];
      if (selector.includes('applicantProfile')) return signedIn ? [element] : [];
      if (selector.startsWith('h1,')) return headings;
      if (selector.includes('logout')) return signedOutLink ? [element] : [];
      return actions;
    },
  };
}

fixture({ challenge: true, signedIn: true, actions: [element] });
assert.equal(inspectVacancy('123', true), 'challenge');
fixture({ login: true, signedIn: true, actions: [element] });
assert.equal(inspectVacancy('123', true), 'login');
fixture({ actions: [element] });
assert.equal(inspectVacancy('123', false), 'ready');
fixture({ signedIn: true, actions: [] });
assert.equal(inspectVacancy('123', true), 'no_button');
fixture({ signedIn: true, actions: [element, element] });
assert.equal(inspectVacancy('123', false), 'ready');
fixture({ signedIn: true, actions: [element] });
assert.equal(inspectVacancy('456', true), 'wrong_page');
assert.equal(inspectVacancy('123', false), 'ready');
assert.equal(focused, 0);
assert.equal(inspectVacancy('123', true), 'ready');
assert.equal(focused, 1);
fixture({ signedOutLink: true, actions: [element] });
assert.equal(inspectVacancy('123', false), 'ready');
assert.equal(isNegotiationsPage('https://hh.ru/applicant/negotiations?source=ci'), true);
assert.equal(isNegotiationsPage('https://hh.ru.example/applicant/negotiations'), false);
assert.equal(inspectVacancy(null, true), 'wrong_page');
globalThis.location = new URL('https://hh.ru/applicant/negotiations');
fixture({ signedIn: true, actions: [element] });
assert.equal(inspectVacancy(null, true), 'applicant_session');
assert.equal(focused, 1);
fixture({ signedOutLink: true });
assert.equal(inspectVacancy(null, false), 'session_unverified');
const historyHeading = { ...element, textContent: 'Мои  отклики' };
fixture({ headings: [historyHeading] });
assert.equal(inspectVacancy(null, false), 'history_visible');
fixture({ headings: [{ ...historyHeading, getClientRects: () => [] }] });
assert.equal(inspectVacancy(null, false), 'session_unverified');
fixture({ headings: [historyHeading], login: true });
assert.equal(inspectVacancy(null, false), 'login');

fixture({ challenge: true, signedIn: true });
assert.equal(inspectVacancy(null, false), 'challenge');
fixture({ login: true, signedIn: true });
assert.equal(inspectVacancy(null, false), 'login');
console.log('HH pilot: URL, login, challenge, duplicate controls and focus checks passed');

const vm = await import('node:vm');
const bridge = await build({
  entryPoints: [new URL('./bridge.ts', import.meta.url).pathname],
  write: false,
  bundle: true,
});
const origin = 'https://m-dev.startmobile.us';
const replies = [];
let receive;
const page = {
  addEventListener(type, listener) {
    assert.equal(type, 'message');
    receive = listener;
  },
  postMessage(data, target) {
    replies.push({ data, target });
  },
};
page.top = page;
const nonce = 'f6341541-2df6-4700-be84-3d35718d5436';
const data = { type: 'itmap:hh-extension:ping', nonce };
let bridgeActive = true;
vm.runInNewContext(bridge.outputFiles[0].text, {
  window: page, location: { origin },
  chrome: { runtime: { onMessage: { addListener() {} }, async sendMessage(message) {
    assert.equal(message.type, data.type);
    if (!bridgeActive) throw new Error('Extension context invalidated');
    return 1;
  } } },
});
receive({ origin: 'https://elsewhere.test', source: page, data });
receive({ origin, source: {}, data });
receive({ origin, source: page, data: { ...data, nonce: '' } });
receive({ origin, source: page, data: { ...data, type: 'submit' } });
page.top = {};
receive({ origin, source: page, data });
assert.equal(replies.length, 0);
page.top = page;
bridgeActive = false;
receive({ origin, source: page, data });
await new Promise(setImmediate);
assert.equal(JSON.stringify(replies), JSON.stringify([
  { data: { type: 'itmap:hh-extension:pong', nonce, runtimeUnavailable: true }, target: origin },
]));
replies.length = 0;
bridgeActive = true;
receive({ origin, source: page, data });
await new Promise(setImmediate);
assert.equal(JSON.stringify(replies), JSON.stringify([
  { data: { type: 'itmap:hh-extension:pong', nonce, protocol: 1 }, target: origin },
]));
console.log('HH pilot: dev handshake and origin/frame checks passed');

const background = await build({
  entryPoints: [new URL('./background.ts', import.meta.url).pathname],
  write: false,
  bundle: true,
});
let handle;
const tabs = [];
const outcomes = [];
const stored = {};
const workerStages = [];
let failure;
const closedTabs = [];
const session = {
  async get(key) { return { [key]: stored[key] }; },
  async set(values) {
    if (failure === 'store') throw new Error('Storage unavailable');
    Object.assign(stored, values);
  },
  async remove(key) { delete stored[key]; },
};
vm.runInNewContext(background.outputFiles[0].text, {
  URL,
  chrome: {
    runtime: { onMessage: { addListener(listener) { handle = listener; } } },
    tabs: {
      async create({ url }) {
        if (failure === 'create') throw new Error('Tab creation unavailable');
        tabs.push(url);
        return { id: 8 };
      },
      async update(id, { url }) {
        assert.equal(id, 8);
        if (failure === 'navigate') throw new Error('Tab navigation unavailable');
        tabs.push(url);
      },
      async remove(id) { closedTabs.push(id); },
      async sendMessage(_id, message) {
        if (message.stage) workerStages.push(message.stage);
        return true;
      },
      onRemoved: { addListener() {} },
    },
    storage: { session },
  },
});
const sender = { origin, frameId: 0, tab: { id: 1 } };
const open = { type: 'itmap:hh-extension:open-vacancy', vacancyID: '123' };
const respond = (value) => outcomes.push(value);
for (const invalid of [
  { origin: 'https://elsewhere.test' }, { frameId: 1 }, { tab: undefined },
]) {
  assert.equal(handle(open, { ...sender, ...invalid }, respond), undefined);
}
assert.equal(handle({ ...open, vacancyID: '123/other' }, sender, respond), undefined);
assert.equal(handle(open, sender, respond), true);
await Promise.resolve();
assert.deepEqual(tabs, ['https://hh.ru/vacancy/123']);
assert.deepEqual(outcomes, [true]);

const relayed = [];
vm.runInNewContext(bridge.outputFiles[0].text, {
  window: page,
  location: { origin },
  chrome: { runtime: { onMessage: { addListener() {} }, async sendMessage(message) { relayed.push(message); return true; } } },
});
receive({ origin, source: page, data: { ...open, nonce, commandID: 'ignored' } });
await Promise.resolve();
assert.equal(JSON.stringify(relayed), JSON.stringify([open]));
assert.equal(replies.at(-1).data.type, 'itmap:hh-extension:vacancy-opened');
assert.equal(replies.at(-1).data.opened, true);
console.log('HH pilot: vacancy handoff, background sender checks and canonical URL passed');

const letterScript = await build({
  entryPoints: [new URL('./letter.ts', import.meta.url).pathname],
  write: false,
  bundle: true,
  format: 'esm',
});
const { fillLetter } = await import(
  'data:text/javascript;base64,' + Buffer.from(letterScript.outputFiles[0].text).toString('base64')
);
class TextArea {
  #value = '';
  readOnly = false;
  maxLength = -1;
  events = [];
  get value() { return this.#value; }
  set value(text) { this.#value = text; }
  getClientRects() { return [1]; }
  matches() { return false; }
  dispatchEvent(event) { this.events.push(event.type); }
}
globalThis.HTMLTextAreaElement = TextArea;
globalThis.location = new URL('https://hh.ru/vacancy/123');
const field = new TextArea();
let fields = [field];
let blockers = [];
globalThis.document = { querySelectorAll: (selector) => selector.includes('captcha') ? blockers : fields };
assert.equal(fillLetter('456', 'Письмо'), 'wrong_page');
assert.equal(fillLetter('123', '  '), 'empty');
blockers = [field];
assert.equal(fillLetter('123', 'Письмо'), 'blocked');
blockers = [];
fields = [field, new TextArea()];
assert.equal(fillLetter('123', 'Письмо'), 'field_unavailable');
fields = [field];
field.maxLength = 3;
assert.equal(fillLetter('123', 'Письмо'), 'field_unavailable');
field.maxLength = -1;
assert.equal(fillLetter('123', 'Первый абзац\n\nВторой абзац'), 'filled');
assert.equal(field.value, 'Первый абзац\n\nВторой абзац');
assert.deepEqual(field.events, ['input']);
assert.equal(fillLetter('123', 'Другое письмо'), 'field_occupied');
assert.equal(field.value, 'Первый абзац\n\nВторой абзац');
console.log('HH pilot: cover letter field, target, blockers and non-overwrite checks passed');

let clicked = 0;
fields = [];
const addLetter = {
  textContent: ' Добавить  сопроводительное письмо ',
  getClientRects: () => [1],
  matches: () => false,
  click: () => { clicked++; },
};
globalThis.document.querySelectorAll = (selector) =>
  selector.includes('captcha') ? [] : selector.includes('button') ? [addLetter] : fields;
assert.equal(fillLetter('123', 'Текст', true), 'expanded');
assert.equal(clicked, 1);
addLetter.textContent = 'Отправить отклик';
assert.equal(fillLetter('123', 'Текст', true), 'waiting');
assert.equal(clicked, 1);
fields = [new TextArea()];
assert.equal(fillLetter('123', 'Текст', false), 'filled');

const withLetter = { ...open, type: 'itmap:hh-extension:open-with-letter', letter: 'Черновик' };
assert.equal(await new Promise((resolve) => handle(withLetter, sender, resolve)), true);
assert.deepEqual(tabs.slice(-2), ['about:blank', 'https://hh.ru/vacancy/123']);
const take = { type: 'itmap:hh-extension:take-letter' };
const destination = { origin: 'https://hh.ru', url: tabs.at(-1), frameId: 0, tab: { id: 8 } };
assert.equal(handle(take, { ...destination, origin }, respond), undefined);
assert.equal(await new Promise((resolve) => handle(take, { ...destination, tab: { id: 9 } }, resolve)), null);
const draft = await new Promise((resolve) => handle(take, destination, resolve));
assert.equal(draft.letter, 'Черновик');
assert.equal(await new Promise((resolve) => handle(take, destination, resolve)), null);
console.log('HH pilot: safe expansion and one-time draft handoff passed');

globalThis.location = new URL('https://hh.ru/vacancy/123');
let applicationClicks = 0;
const applyButton = { ...element, click: () => { applicationClicks++; } };
fixture({ login: true, actions: [applyButton] });
assert.equal(inspectVacancy('123', false, true), 'login');
fixture({ signedIn: true, challenge: true, actions: [applyButton] });
assert.equal(inspectVacancy('123', false, true), 'challenge');
fixture({ actions: [applyButton, applyButton] });
assert.equal(inspectVacancy('456', false, true), 'wrong_page');
assert.equal(applicationClicks, 0);
assert.equal(inspectVacancy('123', false, true), 'clicked');
assert.equal(applicationClicks, 1);

const deliveries = [];
let runtimeAvailable = true;
const start = {
  ...open, type: 'itmap:hh-extension:start-application', nonce, commandID: 'a'.repeat(32),
};
vm.runInNewContext(bridge.outputFiles[0].text, {
  window: page, location: { origin }, console, URLSearchParams,
  fetch() { throw new Error('Trace transport failed'); },
  chrome: { runtime: {
    getManifest() { throw new Error('Version unavailable'); },
    onMessage: { addListener() {} },
    sendMessage(message) {
      if (!runtimeAvailable) throw new Error('Extension context invalidated');
      deliveries.push(message);
      return Promise.resolve(true);
    },
  } },
});
receive({ origin, source: page, data: start });
await new Promise(setImmediate);
assert.equal(JSON.stringify(deliveries), JSON.stringify([{ type: start.type, vacancyID: '123', commandID: start.commandID }]));
assert.equal(replies.at(-1).data.opened, true);
runtimeAvailable = false;
receive({ origin, source: page, data: start });
await new Promise(setImmediate);
assert.equal(replies.at(-1).data.opened, false);
assert.equal(replies.at(-1).data.runtimeUnavailable, true);
assert.equal(deliveries.length, 1);
assert.equal(await new Promise((resolve) => handle(deliveries[0], sender, resolve)), true);
assert.equal((await new Promise((resolve) => handle(take, destination, resolve))).apply, true);
assert.equal(await new Promise((resolve) => handle(take, destination, resolve)), null);
console.log('HH pilot: confirmed basic application claim and guarded button click passed');

for (const [step, stage] of [
  ['create', 'worker_tab_create_failed'],
  ['store', 'worker_draft_store_failed'],
  ['navigate', 'worker_tab_navigate_failed'],
]) {
  failure = step;
  assert.equal(await new Promise((resolve) => handle(deliveries[0], sender, resolve)), false);
  assert.deepEqual(workerStages.slice(-2), ['worker_received', stage]);
}
assert.deepEqual(closedTabs, [8, 8]);
