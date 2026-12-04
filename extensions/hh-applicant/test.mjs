import assert from 'node:assert/strict';
import { build } from 'esbuild';

const { outputFiles } = await build({
  entryPoints: [new URL('./vacancy.ts', import.meta.url).pathname],
  write: false,
  bundle: true,
  format: 'esm',
});
const { vacancyID, inspectVacancy } = await import(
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
function fixture({ challenge, login, signedIn, actions = [] }) {
  globalThis.document = {
    querySelectorAll: (selector) => {
      if (selector.includes('captcha')) return challenge ? [element] : [];
      if (selector.includes('one-time-code')) return login ? [element] : [];
      if (selector.includes('logout')) return signedIn ? [element] : [];
      return actions;
    },
  };
}

fixture({ challenge: true, signedIn: true, actions: [element] });
assert.equal(inspectVacancy('123', true), 'challenge');
fixture({ login: true, signedIn: true, actions: [element] });
assert.equal(inspectVacancy('123', true), 'login');
fixture({ actions: [element] });
assert.equal(inspectVacancy('123', false), 'button_found');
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
console.log('HH pilot: URL, login, challenge, duplicate controls and focus checks passed');
