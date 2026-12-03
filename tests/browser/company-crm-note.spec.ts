import { test, expect, type Page } from '@playwright/test';
import { build } from 'esbuild';

// Проверяются реальные React-формы и API-client; сеть перехвачена синтетически.
const bundle = await build({
  stdin: {
    contents: [
      "import React from 'react';",
      "import { createRoot } from 'react-dom/client';",
      "import Application from './frontend/Application';",
      "createRoot(document.getElementById('root')).render(<Application />);",
    ].join('\n'),
    sourcefile: 'company-crm-fixture.tsx',
    resolveDir: process.cwd(),
    loader: 'tsx',
  },
  bundle: true,
  write: false,
  platform: 'browser',
  format: 'iife',
  jsx: 'automatic',
  plugins: [
    {
      name: 'empty-test-css',
      setup(compiler) {
        compiler.onResolve({ filter: /\.css$/ }, (args) => ({
          path: args.path,
          namespace: 'test-css',
        }));
        compiler.onLoad({ filter: /.*/, namespace: 'test-css' }, () => ({
          contents: '',
          loader: 'js',
        }));
      },
    },
  ],
});
const script = bundle.outputFiles[0].text;
const company = 'CI компания CRM';
type Change = { fromStatus: string; toStatus: string; changedAt: string };
type State = { status: string; comment: string; history: Change[] };
type TestModel = {
  user: 'Alpha' | 'Beta';
  users: Record<'Alpha' | 'Beta', State>;
  writes: { user: string; path: string; body: Record<string, unknown> }[];
  nextFailure?: 'lost_ack' | 'reject';
  holdNextWrite?: Promise<void>;
};

function model(): TestModel {
  const blank = (): State => ({ status: '', comment: '', history: [] });
  return { user: 'Alpha', users: { Alpha: blank(), Beta: blank() }, writes: [] };
}

function entity() {
  return {
    id: 1,
    name: company,
    entityType: 'company',
    rank: 2,
    favorite: false,
    hidden: false,
    offices: [],
    rating: null,
    salaryRangeSource: {},
    middle: [],
    senior: [],
    lead: [],
    head: [],
  };
}

async function fixture(page: Page, data: TestModel) {
  await page.route('**/*', async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;
    const json = (body: unknown, status = 200) =>
      route.fulfill({
        status,
        contentType: 'application/json',
        body: JSON.stringify(body),
      });
    if (req.resourceType() === 'document')
      return route.fulfill({
        status: 200,
        contentType: 'text/html',
        body: '<!doctype html><html><body><main id="root"></main></body></html>',
      });
    if (path === '/api/session') return json({ name: data.user, isAdmin: false });
    if (path === '/api/tasks') return json({ tasks: [], entities: [] });
    if (path === '/api/google-calendar/status')
      return json({ configured: false, connected: false });
    if (path === '/api/companies/list') return json({ companies: [entity()] });
    if (path === '/api/companies/detail') return json({ company: entity() });
    if (path === '/api/applications') return json({ records: [], vacancies: [] });
    if (path === '/api/crm') {
      if (url.searchParams.get('company') !== company)
        return json({ error: 'Имя компании должно быть в query' }, 400);
      const user = data.user;
      if (req.method() === 'GET') return json(data.users[user]);
      if (req.method() !== 'PUT') return json({ error: 'Unsupported method' }, 405);
      const body = req.postDataJSON() as Record<string, unknown>;
      data.writes.push({ user, path: url.pathname + url.search, body });
      if (
        Object.keys(body).sort().join(',') !== 'comment,status' ||
        typeof body.status !== 'string' ||
        typeof body.comment !== 'string'
      )
        return json({ error: 'Нарушен Go PUT /api/crm контракт' }, 400);
      const hold = data.holdNextWrite;
      data.holdNextWrite = undefined;
      if (hold) await hold;
      const mode = data.nextFailure;
      data.nextFailure = undefined;
      if (mode !== 'reject') {
        const current = data.users[user];
        if (current.status !== body.status)
          current.history.unshift({
            fromStatus: current.status,
            toStatus: body.status,
            changedAt: '2026-11-19T00:00:00Z',
          });
        current.status = body.status;
        current.comment = body.comment;
      }
      if (mode) return json({ error: 'CI synthetic response unavailable' }, 503);
      return json(data.users[user]);
    }
    if (path.startsWith('/api/'))
      return json({ error: 'Unexpected API request: ' + path }, 500);
    return route.abort('blockedbyclient');
  });
  await page.goto('/__ci_company_crm_fixture');
  return open(page);
}

async function open(page: Page) {
  await page.addScriptTag({ content: script });
  await page.getByRole('button', { name: 'Список', exact: true }).click();
  await page.getByRole('button', { name: company, exact: true }).click();
  const dialog = page.getByRole('dialog', { name: company, exact: true });
  await dialog.getByRole('tab', { name: 'Отклики' }).click();
  await expect(dialog.getByRole('combobox', { name: 'Статус компании' })).toBeVisible();
  return dialog;
}

test('S11-B03-11/14/15/16: comment/status roundtrip через Go контракт, одно событие истории', async ({
  page,
}) => {
  const data = model();
  let dialog = await fixture(page, data);
  const status = dialog.getByRole('combobox', { name: 'Статус компании' });
  const comment = dialog.getByRole('textbox', { name: 'Комментарий' });
  await comment.fill('Синтетический комментарий');
  await status.selectOption('Откликнулся');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(dialog.getByRole('status', { name: '' })).toContainText('Сохранено');
  expect(data.writes).toHaveLength(1);
  expect(data.writes[0].path).toBe('/api/crm?company=' + encodeURIComponent(company));
  expect(data.writes[0].body).toEqual({
    status: 'Откликнулся',
    comment: 'Синтетический комментарий',
  });
  // Смена/повторное открытие начинается с чистого route, без старого drawer history.
  await page.goto('/__ci_company_crm_fixture');
  dialog = await open(page);
  await expect(dialog.getByRole('combobox', { name: 'Статус компании' })).toHaveValue(
    'Откликнулся',
  );
  await expect(dialog.getByRole('textbox', { name: 'Комментарий' })).toHaveText(
    'Синтетический комментарий',
  );
  await expect(dialog.getByRole('list', { name: 'История статусов компании' }).locator('li')).toHaveCount(1);
  expect(data.users.Alpha.history).toHaveLength(1);
});

test('S11-B03-12/13/20: отказ сохраняет draft, повтор после lost ACK сначала делает GET', async ({
  page,
}) => {
  const data = model();
  data.nextFailure = 'lost_ack';
  const dialog = await fixture(page, data);
  const status = dialog.getByRole('combobox', { name: 'Статус компании' });
  const comment = dialog.getByRole('textbox', { name: 'Комментарий' });
  await status.selectOption('Скрининг');
  await comment.fill('Черновик после потерянного ответа');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(comment).toHaveText('Черновик после потерянного ответа');
  // Playwright click завершается до асинхронного GET→PUT. Дожидаемся
  // фактического исхода синтетического HTTP, а не состояния редактора.
  await expect.poll(() => data.writes.length).toBe(1);
  await expect.poll(() => data.users.Alpha.comment).toBe('Черновик после потерянного ответа');
  expect(data.writes).toHaveLength(1);
  // Результат неизвестен: повтор не должен создавать второй PUT и событие истории.
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(dialog.getByText('Сохранено', { exact: true })).toBeVisible();
  expect(data.writes).toHaveLength(1);
  expect(data.users.Alpha.history).toHaveLength(1);
  // Пустой комментарий считается сохранённым только после подтверждённого PUT.
  const save = dialog.getByRole('button', { name: 'Сохранить', exact: true });
  await expect(save).toBeEnabled();
  await comment.press('Control+a');
  await comment.press('Backspace');
  await expect(comment).toHaveText('');
  await expect(dialog.getByText('Сохранено', { exact: true })).toHaveCount(0);
  expect(data.users.Alpha.comment).not.toBe('');
  await save.click();
  await expect.poll(() => data.users.Alpha.comment).toBe('');
  await expect(dialog.getByText('Сохранено', { exact: true })).toBeVisible();
  expect(data.users.Alpha.status).toBe('Скрининг');
  expect(data.users.Alpha.history).toHaveLength(1);
});

test('S11-B03-13/18/19: отклонённая запись не теряет текст, form guard не позволяет уйти без подтверждения', async ({
  page,
}) => {
  const data = model();
  data.nextFailure = 'reject';
  const dialog = await fixture(page, data);
  const comment = dialog.getByRole('textbox', { name: 'Комментарий' });
  await comment.fill('Несохранённая заметка');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(comment).toHaveText('Несохранённая заметка');
  expect(data.users.Alpha.comment).toBe('');
  page.once('dialog', async (confirmation) => confirmation.dismiss());
  await dialog.getByRole('tab', { name: 'Работодатель' }).click();
  await expect(comment).toBeVisible();
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(dialog.getByText('Сохранено', { exact: true })).toBeVisible();
  expect(data.users.Alpha.comment).toBe('Несохранённая заметка');
});

test('S11-B03-17: два синтетических пользователя имеют разную историю и комментарий', async ({
  page,
}) => {
  const data = model();
  let dialog = await fixture(page, data);
  await dialog.getByRole('combobox', { name: 'Статус компании' }).selectOption('Откликнулся');
  await dialog.getByRole('textbox', { name: 'Комментарий' }).fill('Личная заметка A');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(dialog.getByText('Сохранено', { exact: true })).toBeVisible();
  data.user = 'Beta';
  await page.goto('/__ci_company_crm_fixture');
  dialog = await open(page);
  await expect(dialog.getByRole('combobox', { name: 'Статус компании' })).toHaveValue('');
  await expect(dialog.getByRole('textbox', { name: 'Комментарий' })).toHaveText('');
  await expect(dialog.getByRole('list', { name: 'История статусов компании' })).toHaveCount(0);
  expect(data.users.Alpha.history).toHaveLength(1);
  expect(data.users.Beta.history).toHaveLength(0);
});

test('GO-480: панель MDXEditor и сохранение при переключении режима', async ({ page }) => {
  const data = model();
  data.users.Alpha.comment = 'Черновик с <u>подчёркиванием</u> и ==выделением==.\n\n- [x] Готово';
  let dialog = await fixture(page, data);
  await page.addStyleTag({ path: 'node_modules/@mdxeditor/editor/dist/style.css' });
  await page.addStyleTag({ path: 'frontend/styles/app.css' });
  const editor = dialog.getByRole('group', { name: 'Редактор: Комментарий' });
  const toolbar = editor.getByRole('toolbar');
  const buttons = [
    'Отменить',
    'Повторить',
    'Полужирный',
    'Курсив',
    'Подчёркивание',
    'Встроенный код',
    'Выделить маркером',
    'Зачёркивание',
    'Маркированный список',
    'Нумерованный список',
    'Список задач',
    'Тип блока',
    'Вставить ссылку',
    'Вставить таблицу',
    'Горизонтальная линия',
    'Визуальный редактор',
    'Исходный Markdown',
  ];
  const control = (name: string) =>
    toolbar.locator(`[aria-label=${JSON.stringify(name)}], [title=${JSON.stringify(name)}]`);
  for (const name of buttons) await expect(control(name)).toBeVisible();
  await expect(toolbar.locator('button')).toHaveCount(buttons.length);
  const clipped = await toolbar.evaluate((element) => {
    const bounds = element.getBoundingClientRect();
    return Array.from(element.querySelectorAll('button')).some((button) => {
      const box = button.getBoundingClientRect();
      return box.left < bounds.left - 1 || box.right > bounds.right + 1;
    });
  });
  expect(clipped).toBe(false);
  const visual = editor.getByRole('textbox', { name: 'Комментарий' });
  await expect(visual).toContainText('подчёркиванием');
  await control('Исходный Markdown').click();
  const raw = editor.locator('.mdxeditor-source-editor .cm-content');
  await expect(raw).toContainText('<u>подчёркиванием</u>');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect(dialog.getByText('Сохранено', { exact: true })).toBeVisible();
  expect(data.writes).toHaveLength(0);
  await raw.press('Control+a');
  await page.keyboard.insertText('Обновлено: **полужирный** и ==маркер==.');
  await control('Визуальный редактор').click();
  await expect(visual).toContainText('Обновлено: полужирный и маркер.');
  await dialog.getByRole('button', { name: 'Сохранить', exact: true }).click();
  await expect.poll(() => data.users.Alpha.comment.trimEnd()).toBe('Обновлено: **полужирный** и ==маркер==.');

  await page.goto('/__ci_company_crm_fixture');
  dialog = await open(page);
  await expect(dialog.getByRole('textbox', { name: 'Комментарий' })).toContainText('маркер');
});

test('GO-480: неподдерживаемый HTML сохраняется в исходнике без исполнения', async ({ page }) => {
  const data = model();
  data.users.Alpha.comment = 'Тест\n\n<iframe src="https://example.test/unsafe-markdown"></iframe>';
  const requests: string[] = [];
  await page.route('https://example.test/**', async (route) => {
    requests.push(route.request().url());
    await route.abort();
  });
  const dialog = await fixture(page, data);
  const editor = dialog.getByRole('group', { name: 'Редактор: Комментарий' });
  await editor.getByLabel('Исходный Markdown', { exact: true }).click();
  await expect(editor.locator('.mdxeditor-source-editor .cm-content')).toContainText(
    '<iframe src="https://example.test/unsafe-markdown"></iframe>',
  );
  expect(requests).toEqual([]);
  await expect(editor.locator('iframe')).toHaveCount(0);
});

test('GO-480: форматирование с клавиатуры и кнопкой остаётся в Markdown', async ({ page }) => {
  const data = model();
  const dialog = await fixture(page, data);
  const editor = dialog.getByRole('group', { name: 'Редактор: Комментарий' });
  const visual = editor.getByRole('textbox', { name: 'Комментарий' });
  await visual.fill('Тест формата');
  await visual.press('Control+a');
  await visual.press('Control+b');
  await expect(visual.locator('strong')).toHaveText('Тест формата');
  await editor.getByLabel('Подчёркивание', { exact: true }).click();
  await editor.getByLabel('Исходный Markdown', { exact: true }).click();
  const raw = editor.locator('.mdxeditor-source-editor .cm-content');
  await expect(raw).toContainText('<u>');
  await expect(raw).toContainText('**');
  await expect(raw).toContainText('Тест формата');
});
