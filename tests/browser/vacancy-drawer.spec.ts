import { test, expect, type Page, type Route } from '@playwright/test';
import { build } from 'esbuild';
import type { VacancyDetail } from '../../shared/contracts';

// Настоящие React, Drawer и API-client. HTTP полностью синтетический; без платных вызовов.
const bundle = await build({
  stdin: {
    contents: [
      "import React from 'react';",
      "import { createRoot } from 'react-dom/client';",
      "import Application from './frontend/Application';",
      "createRoot(document.getElementById('root')).render(<Application />);",
    ].join('\n'),
    sourcefile: 'vacancy-drawer-fixture.tsx',
    resolveDir: process.cwd(),
    loader: 'tsx',
  },
  bundle: true,
  write: false,
  platform: 'browser',
  format: 'iife',
  jsx: 'automatic',
  plugins: [{
    name: 'empty-test-css',
    setup(compiler) {
      compiler.onResolve({ filter: /\.css$/ }, (args) => ({
        path: args.path, namespace: 'test-css',
      }));
      compiler.onLoad({ filter: /.*/, namespace: 'test-css' }, () => ({
        contents: '', loader: 'js',
      }));
    },
  }],
});
const script = bundle.outputFiles[0].text;

const employer = {
  name: 'CI работодатель B04', entityType: 'company', rank: 1,
  favorite: false, hidden: false, hasVacancies: true, offices: [],
};
const engineering = {
  id: 11, stableKey: 'backend', name: 'Разработчик', parentId: 10,
  path: 'IT → Разработка → Разработчик', sortOrder: 1,
  usageCount: 1, childCount: 0, isLeaf: true, descendantIds: [],
};
const product = {
  ...engineering, id: 21, stableKey: 'productdev', parentId: 20,
  path: 'IT → Продукт → Разработчик',
};
const retired = {
  ...engineering, id: 31, stableKey: 'retired', parentId: 30,
  path: 'Архив → Прежнее направление → Разработчик',
};
const roots = [
  {
    id: 10, stableKey: 'engineering', name: 'Разработка', parentId: null,
    path: 'IT → Разработка', sortOrder: 1,
    usageCount: 1, childCount: 1, isLeaf: false, descendantIds: [11],
    children: [engineering],
  },
  {
    id: 20, stableKey: 'product', name: 'Продукт', parentId: null,
    path: 'IT → Продукт', sortOrder: 2,
    usageCount: 1, childCount: 1, isLeaf: false, descendantIds: [21],
    children: [product],
  },
];
const catalog = {
  roles: [...roots, engineering, product], tree: roots,
  roots, leaves: [engineering, product],
};
function record(id: number, title: string, assigned = [engineering], description = 'Текст вакансии'): VacancyDetail {
  return {
    id, companyName: employer.name, entityType: 'company',
    realCompanyName: '', title, salaryFrom: null, salaryTo: null,
    role: '', roles: assigned, level: 'Lead', relevance: null,
    favorite: false, hidden: false, archived: false,
    publishedAt: '2026-11-19', loadedAt: null,
    createdAt: '2026-11-19 10:00:00',
    applicationId: null, applicationStatus: '', telegramSources: [],
    revision: 'ci-revision', url: 'https://example.invalid/vacancy/' + id,
    descriptionMd: description, coverLetterSubject: '', coverLetterMd: '',
    coverLetterScope: 'shared',
  };
}
type Data = VacancyDetail;
type DetailResolver = (id: number) => Promise<Data | null> | Data | null;
type FixtureOptions = {
  origin?: string;
  records: Data[];
  detail?: DetailResolver;
  tasksFailure?: boolean;
  roleResponse?: () => Promise<unknown> | unknown;
  admin?: boolean;
  mutations?: { method: string; id: number; body?: unknown }[];
  reads?: number[];
  deleteFailures?: { remaining: number; afterCommit?: boolean };
  flagFailures?: { remaining: number };
};
async function json(route: Route, body: unknown, status = 200) {
  await route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
}
async function fixture(page: Page, options: FixtureOptions) {
  await page.route('**/*', async (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (req.resourceType() === 'document') {
      await route.fulfill({
        status: 200, contentType: 'text/html',
        body: '<!doctype html><html><body><main id="root"></main></body></html>',
      });
      return;
    }
    if (path === '/api/session')
      return json(route, { name: 'CI Drawer', isAdmin: options.admin || false });
    if (path === '/api/vacancies/list')
      return json(route, {
        vacancies: options.records, entities: [employer], applicationSummary: [],
        roleTree: [...roots, engineering, product],
      });
    if (path === '/api/vacancy-roles')
      return json(route, options.roleResponse ? await options.roleResponse() : catalog);
    if (path === '/api/channels') return json(route, { channels: [] });
    if (path === '/api/tasks' && options.tasksFailure)
      return json(route, { error: 'CI задачи недоступны' }, 503);
    if (path === '/api/tasks')
      return json(route, { tasks: [], entities: [] });
    if (/^\/api\/vacancies\/\d+\/state$/.test(path) && req.method() === 'PUT') {
      const id = Number(path.split('/')[3]);
      const row = options.records.find((v) => v.id === id);
      if (!row) return json(route, { error: 'Вакансия не найдена' }, 404);
      const body = req.postDataJSON() as { favorite?: boolean; hidden?: boolean };
      options.mutations?.push({ method: 'PUT', id, body });
      if (options.flagFailures?.remaining) {
        options.flagFailures.remaining--;
        return json(route, { error: 'CI временный отказ личного флага' }, 503);
      }
      if (typeof body.favorite === 'boolean') row.favorite = body.favorite;
      if (typeof body.hidden === 'boolean') row.hidden = body.hidden;
      return json(route, { ok: true });
    }
    if (/^\/api\/vacancies\/\d+$/.test(path)) {
      const id = Number(path.split('/').at(-1));
      if (req.method() === 'DELETE') {
        options.mutations?.push({ method: 'DELETE', id });
        const fail = !!options.deleteFailures?.remaining;
        if (fail && !options.deleteFailures?.afterCommit) {
          options.deleteFailures!.remaining--;
          return json(route, { error: 'CI временный отказ удаления' }, 503);
        }
        const index = options.records.findIndex((v) => v.id === id);
        if (index < 0) return json(route, { error: 'Вакансия не найдена' }, 404);
        const current = options.records[index];
        if (!current.archived && current.applicationId) {
          options.records[index] = { ...current, archived: true };
          if (fail) {
            options.deleteFailures!.remaining--;
            return json(route, { error: 'CI временный отказ удаления' }, 503);
          }
          return json(route, { ok: true, archived: true, companyName: current.companyName });
        }
        options.records.splice(index, 1);
        if (fail) {
          options.deleteFailures!.remaining--;
          return json(route, { error: 'CI временный отказ удаления' }, 503);
        }
        return json(route, {
          ok: true, archived: false, companyName: current.companyName,
          preservedApplication: !!current.applicationId, preservedTask: false,
        });
      }
      options.reads?.push(id);
      const value = options.detail ? await options.detail(id) : options.records.find((r) => r.id === id) ?? null;
      if (!value) return json(route, { error: 'Вакансия не найдена' }, 404);
      return json(route, { vacancy: value, entities: [employer] });
    }
    if (path.startsWith('/api/'))
      return json(route, { error: 'Unexpected request ' + path }, 500);
    await route.abort('blockedbyclient');
  });
  await page.goto((options.origin ?? '') + '/vacancies');
  await page.addScriptTag({ content: script });
  await expect(page.getByRole('heading', { name: 'Вакансии компаний' })).toBeVisible();
}
async function open(page: Page, title: string) {
  await page.getByRole('button', { name: title, exact: true }).click();
  const dialog = page.getByRole('dialog', { name: title, exact: true });
  await expect(dialog).toBeVisible();
  return dialog;
}

test('S11-B04-11/12/20: пустое описание, 404 без предыдущей карточки и возврат фокуса', async ({ page }) => {
  const first = record(101, 'CI первая карточка', [engineering], 'CI старое описание');
  const second = record(102, 'CI пустое описание', [], '');
  const missing = record(103, 'CI неизвестная карточка');
  await fixture(page, {
    records: [first, second, missing],
    detail: (id) => id === 103 ? null : [first, second].find((r) => r.id === id) ?? null,
  });
  let dialog = await open(page, first.title);
  await expect(dialog.getByText('CI старое описание')).toBeVisible();
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  await expect(dialog).toHaveCount(0);
  dialog = await open(page, second.title);
  await expect(dialog.getByText('Полный текст пока не добавлен.')).toBeVisible();
  await expect(dialog.getByText('CI старое описание')).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  const opener = page.getByRole('button', { name: missing.title, exact: true });
  await opener.click();
  const errorDialog = page.getByRole('dialog', { name: 'Вакансия недоступна' });
  await expect(errorDialog.getByRole('alert')).toContainText('Вакансия не найдена');
  await expect(errorDialog.getByText('CI старое описание')).toHaveCount(0);
  await errorDialog.getByRole('button', { name: 'Закрыть' }).click();
  await expect(errorDialog).toHaveCount(0);
  await expect(opener).toBeFocused();
});

test('S11-B04-13: поздний GET закрытой карточки не подменяет следующую', async ({ page }) => {
  const first = record(201, 'CI запоздавшая карточка', [engineering], 'CI текст старой');
  const second = record(202, 'CI новая карточка', [product], 'CI текст новой');
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => { release = resolve; });
  await fixture(page, {
    records: [first, second],
    detail: async (id) => {
      if (id === first.id) await gate;
      return id === first.id ? first : second;
    },
  });
  await page.getByRole('button', { name: first.title, exact: true }).click();
  const pending = page.getByRole('dialog', { name: 'Загрузка вакансии…' });
  await expect(pending).toBeVisible();
  await pending.getByRole('button', { name: 'Закрыть' }).click();
  const dialog = await open(page, second.title);
  await expect(dialog.getByText('CI текст новой')).toBeVisible();
  release();
  await expect(dialog.getByText('CI текст старой')).toHaveCount(0);
  await expect(page.getByRole('dialog', { name: first.title })).toHaveCount(0);
});

test('S11-B04-14: отказ загрузки задач не скрывает остальные вкладки карточки', async ({ page }) => {
  const v = record(301, 'CI вкладки карточки', [engineering], 'CI описание доступно');
  await fixture(page, { records: [v], tasksFailure: true });
  const dialog = await open(page, v.title);
  await dialog.getByRole('tab', { name: 'Задачи' }).click();
  await expect(dialog.getByRole('alert')).toContainText('CI задачи недоступны');
  await expect(dialog.getByRole('tab', { name: 'Описание' })).toBeVisible();
  await expect(dialog.getByRole('tab', { name: 'Инфо' })).toBeVisible();
  await dialog.getByRole('tab', { name: 'Описание' }).click();
  await expect(dialog.getByText('CI описание доступно')).toBeVisible();
});

test('S11-B04-15/16/17: одинаковые имена различаются путями, сохранённая архивная роль видна', async ({ page }) => {
  const engineeringVacancy = record(401, 'CI разработка', [engineering]);
  const productVacancy = record(402, 'CI продукт', [product]);
  const retiredVacancy = record(403, 'CI прежняя роль', [retired]);
  await fixture(page, { records: [engineeringVacancy, productVacancy, retiredVacancy] });
  let dialog = await open(page, engineeringVacancy.title);
  await expect(dialog.getByText(engineering.path)).toBeVisible();
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  dialog = await open(page, productVacancy.title);
  await expect(dialog.getByText(product.path)).toBeVisible();
  await expect(dialog.getByText(engineering.path)).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  dialog = await open(page, retiredVacancy.title);
  await expect(dialog.getByText(retired.path)).toBeVisible();
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  await page.getByRole('button', { name: /Роль · Все/ }).click();
  await expect(page.getByRole('checkbox', { name: retired.name, exact: true })).toHaveCount(2);
  // В дереве выбора присутствуют только две действующие роли с этим именем.
});

test('S11-B04-18: загрузка дерева после клавиатурного открытия не теряет фокус', async ({ page }) => {
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => { release = resolve; });
  const v = record(501, 'CI клавиатура дерева');
  await fixture(page, {
    records: [v],
    roleResponse: async () => { await gate; return catalog; },
  });
  const trigger = page.getByRole('button', { name: /Роль · Все/ });
  await trigger.focus();
  await page.keyboard.press('Enter');
  await expect(trigger).toBeFocused();
  await expect(page.getByText('Загрузка ролей…')).toBeVisible();
  release();
  await expect(page.getByRole('checkbox', { name: 'Разработчик', exact: true })).toHaveCount(2);
  await expect(page.getByRole('checkbox', { name: 'Разработка', exact: true })).toHaveCount(0);
  await expect(trigger).toBeFocused();
});

test('S11-B04-19: после второй карточки с пустыми ролями старый путь не остаётся', async ({ page }) => {
  const first = record(601, 'CI роль назначена', [engineering]);
  const second = record(602, 'CI роль отсутствует', [], '');
  await fixture(page, { records: [first, second] });
  let dialog = await open(page, first.title);
  await expect(dialog.getByText(engineering.path)).toBeVisible();
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  dialog = await open(page, second.title);
  await expect(dialog.getByText(engineering.path)).toHaveCount(0);
  await expect(dialog.getByText('Полный текст пока не добавлен.')).toBeVisible();
});


test('S11-B04-21/22/23: источники без дублей, пустых href и небезопасных схем', async ({ page }) => {
  const v = record(701, 'CI источники');
  v.url = 'https://example.invalid/primary?one=1&two=2';
  v.publicationSources = [
    { candidateId: 20, url: v.url, updatedAt: '' },
    { candidateId: 21, url: 'https://example.invalid/second?x=a%2Fb', updatedAt: '' },
    { candidateId: 22, url: 'https://example.invalid/second?x=a%2Fb', updatedAt: '' },
    { candidateId: 23, url: 'javascript:alert(1)', updatedAt: '' },
  ];
  v.telegramSources = [
    { channelId: 1, channelName: 'CI без URL' },
    { channelId: 2, channelName: 'CI пост', messageUrl: 'https://t.me/ci/24?ref=test' },
    { channelId: 3, channelName: 'CI дубликат', messageUrl: 'https://t.me/ci/24?ref=test' },
  ];
  await fixture(page, { records: [v] });
  const dialog = await open(page, v.title);
  const links = dialog.locator('.vacancy-drawer-primary-actions a.vacancy-source-button');
  await expect(links).toHaveCount(3);
  expect(await links.evaluateAll((items) =>
    items.map((item) => ({
      href: item.getAttribute('href'),
      label: item.textContent?.trim(),
      rel: item.getAttribute('rel'),
    })),
  )).toEqual([
    { href: v.url, label: 'Открыть источник', rel: 'noopener noreferrer' },
    { href: 'https://example.invalid/second?x=a%2Fb', label: 'Дополнительный источник #21', rel: 'noopener noreferrer' },
    { href: 'https://t.me/ci/24?ref=test', label: 'Пост в CI пост', rel: 'noopener noreferrer' },
  ]);
  await dialog.getByRole('tab',{name:'Инфо'}).click();
  const info=dialog.getByRole('region',{name:'Источники вакансии'}).getByRole('link');
  await expect(info).toHaveCount(3);
  await expect(info.first()).toHaveAttribute('href',v.url);
  await expect(info.nth(1)).toHaveAttribute('href',v.publicationSources[1].url);
  await expect(info.last()).toHaveText('Пост в CI пост');
});

test('S11-B04-22/28/29: исчезновение связанных источников и пустые роли безопасны', async ({ page }) => {
  const v = record(702, 'CI без доступных источников', [], '');
  v.url = '';
  v.telegramSources = [{ channelId: 6, channelName: 'CI источник удалён', messageUrl: '' }];
  v.publicationSources = [{ candidateId: 33, url: 'mailto:invalid@example.test', updatedAt: '' }];
  await fixture(page, { records: [v] });
  const dialog = await open(page, v.title);
  await expect(dialog.getByText('Доступных ссылок на источники нет.')).toBeVisible();
  await expect(dialog.locator('.vacancy-drawer-primary-actions a.vacancy-source-button')).toHaveCount(0);
  await expect(dialog.getByText('Полный текст пока не добавлен.')).toBeVisible();
  await dialog.getByRole('tab', { name: 'Инфо' }).click();
  await expect(dialog.getByText('Краткая информация')).toBeVisible();
});

test('S11-B04-26/30: смена личного избранного в карточке обновляет фильтр списка', async ({ page }) => {
  const v = record(703, 'CI флаг в карточке');
  v.favorite = true;
  await fixture(page, { records: [v] });
  await page.getByRole('button', { name: 'Признаки', exact: true }).click();
  await page.getByRole('checkbox', { name: 'Только избранные' }).check();
  const dialog = await open(page, v.title);
  const favorite = dialog.getByRole('button', { name: 'Избранная вакансия' });
  await expect(favorite).toHaveAttribute('aria-pressed', 'true');
  await favorite.click();
  await expect(favorite).toHaveAttribute('aria-pressed', 'false');
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  await expect(page.getByRole('button', { name: v.title, exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Признаки', exact: true }).click();
  await page.getByRole('checkbox', { name: 'Только избранные' }).uncheck();
  await expect(page.getByRole('button', { name: v.title, exact: true })).toBeVisible();
});


test('S11-B05-12/13: отмена удаления не вызывает DELETE; подтверждение закрывает drawer и удаляет строку', async ({ page }) => {
  const v = record(801, 'CI без связей: удаление');
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, { records: [v], admin: true, mutations });
  const dialog = await open(page, v.title);
  const button = dialog.getByRole('button', { name: 'Удалить вакансию «' + v.title + '»' });
  page.once('dialog', (confirmation) => confirmation.dismiss());
  await button.click();
  await expect(dialog).toBeVisible();
  expect(mutations).toHaveLength(0);
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('button', { name: v.title, exact: true })).toHaveCount(0);
  expect(mutations).toEqual([{ method: 'DELETE', id: v.id }]);
});

test('S11-B05-14: временный 503 оставляет карточку, ручной повтор удаляет одну вакансию', async ({ page }) => {
  const v = record(802, 'CI ошибка удаления');
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, { records: [v], admin: true, mutations, deleteFailures: { remaining: 1 } });
  const dialog = await open(page, v.title);
  const button = dialog.getByRole('button', { name: 'Удалить вакансию «' + v.title + '»' });
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog.getByRole('alert')).toContainText('CI временный отказ удаления');
  await expect(dialog).toBeVisible();
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole('button', { name: v.title, exact: true })).toHaveCount(0);
  expect(mutations.map((m) => m.method)).toEqual(['DELETE', 'DELETE']);
});

test('S11-B05-14: ответ 503 после COMMIT архива не допускает случайного второго удаления', async ({ page }) => {
  const v = record(806, 'CI потерянный ответ архивирования');
  v.applicationId = 77;
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  const reads: number[] = [];
  const records = [v];
  await fixture(page, {
    records,
    admin: true,
    mutations,
    reads,
    deleteFailures: { remaining: 1, afterCommit: true },
  });
  const dialog = await open(page, v.title);
  const button = dialog.getByRole('button', { name: 'Удалить вакансию «' + v.title + '»' });
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog.getByRole('alert')).toContainText('CI временный отказ удаления');
  expect(mutations).toHaveLength(1);
  expect(records[0].archived).toBe(true);
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog.getByRole('alert')).toContainText('подтвердите удаление заново');
  expect(mutations).toHaveLength(1);
  expect(reads.filter((id) => id === v.id).length).toBeGreaterThanOrEqual(2);
  expect(records).toHaveLength(1);
});

test('S11-B05-14: ответ 503 после окончательного DELETE сверяется по GET 404', async ({ page }) => {
  const v = record(807, 'CI потерянный ответ окончательного удаления');
  v.applicationId = 77;
  v.archived = true;
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  const reads: number[] = [];
  const records = [v];
  await fixture(page, {
    records,
    admin: true,
    mutations,
    reads,
    deleteFailures: { remaining: 1, afterCommit: true },
  });
  const dialog = await open(page, v.title);
  const button = dialog.getByRole('button', { name: 'Удалить вакансию «' + v.title + '»' });
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog.getByRole('alert')).toContainText('CI временный отказ удаления');
  expect(records).toHaveLength(0);
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog).toHaveCount(0);
  expect(mutations).toEqual([{ method: 'DELETE', id: v.id }]);
  expect(reads.filter((id) => id === v.id).length).toBeGreaterThanOrEqual(2);
});

test('S11-B05-11/15 (частично): linked DELETE архивирует без потери строки и требует отдельного подтверждения', async ({ page }) => {
  const v = record(803, 'CI архив со связанным откликом');
  v.applicationId = 77;
  v.applicationStatus = 'Отправлен';
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, { records: [v], admin: true, mutations });
  const dialog = await open(page, v.title);
  const button = dialog.getByRole('button', { name: 'Удалить вакансию «' + v.title + '»' });
  page.once('dialog', (confirmation) => confirmation.accept());
  await button.click();
  await expect(dialog.getByText('Архив', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: v.title, exact: true })).toBeVisible();
  expect(mutations).toEqual([{ method: 'DELETE', id: v.id }]);
  // Архив остаётся доступен: без отдельной вкладки скрытие строки помешает
  // подтверждённому второму этапу окончательного удаления.
  page.once('dialog', (confirmation) => confirmation.dismiss());
  await button.click();
  expect(mutations).toHaveLength(1);
});

test('S11-B05-16/18: любимый флаг переживает перезапуск UI; отказ не меняет revision', async ({ page }) => {
  const v = record(804, 'CI избранное после reload');
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, {
    records: [v], mutations, flagFailures: { remaining: 1 },
  });
  let dialog = await open(page, v.title);
  const first = dialog.getByRole('button', { name: 'Избранная вакансия' });
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  await first.click();
  await expect(dialog.getByRole('alert')).toContainText('CI временный отказ личного флага');
  await expect(first).toHaveAttribute('aria-pressed', 'false');
  expect(v.revision).toBe('ci-revision');
  await first.click();
  await expect(first).toHaveAttribute('aria-pressed', 'true');
  expect(v.revision).toBe('ci-revision');
  await dialog.getByRole('button', { name: 'Закрыть' }).click();
  await page.reload();
  await page.addScriptTag({ content: script });
  await expect(page.getByRole('heading', { name: 'Вакансии компаний' })).toBeVisible();
  dialog = await open(page, v.title);
  await expect(dialog.getByRole('button', { name: 'Избранная вакансия' }))
    .toHaveAttribute('aria-pressed', 'true');
  expect(mutations.map((m) => m.body)).toEqual([{ favorite: true }, { favorite: true }]);
});

test('S11-B05-19/20: два личных флага перечитываются последовательно; снятие hidden возвращает строку', async ({ page }) => {
  const v = record(805, 'CI смена личных флагов');
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, { records: [v], mutations });
  const dialog = await open(page, v.title);
  const favorite = dialog.getByRole('button', { name: 'Избранная вакансия' });
  const hidden = dialog.getByRole('button', { name: 'Скрытая вакансия' });
  await favorite.click();
  await expect(favorite).toHaveAttribute('aria-pressed', 'true');
  await hidden.click();
  await expect(hidden).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: v.title, exact: true })).toHaveCount(0);
  await hidden.click();
  await expect(hidden).toHaveAttribute('aria-pressed', 'false');
  await expect(favorite).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: v.title, exact: true })).toBeVisible();
  expect(mutations.map((m) => m.body)).toEqual([
    { favorite: true }, { hidden: true }, { hidden: false },
  ]);
  expect(v.revision).toBe('ci-revision');
});

test('быстрый отклик из письма запоминает выбранное резюме и обновляет обе кнопки', async ({ page }) => {
  const vacancy = record(851, 'CI быстрый отклик');
  const creationContext = 'ac1.' + 'A'.repeat(43);
  const requests: unknown[] = [];
  await fixture(page, { records: [vacancy] });
  await page.route('**/api/profile/resumes?view=options', (route) =>
    json(route, { primary: 1, items: [{ id: 1, name: 'CI Resume' }, { id: 2, name: 'CI Product Owner' }] }),
  );
  await page.route('**/api/applications/create-context', (route) =>
    json(route, { creationContext }),
  );
  await page.route('**/api/vacancies/851/apply/create', async (route) => {
    expect(route.request().method()).toBe('POST');
    requests.push(route.request().postDataJSON());
    if (requests.length <= 2) return json(route, { error: 'CI повторите отклик' }, 503);
    vacancy.applicationId = 91;
    return json(route, { ok: true, vacancy });
  });

  await open(page, vacancy.title);
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('tab', { name: 'Письмо' }).click();
  const apply = dialog.getByRole('button', { name: 'Откликнуться' });
  await expect(dialog.getByRole('link', { name: 'Открыть источник' })).toBeVisible();
  await dialog.getByLabel('Резюме').selectOption('2');
  await apply.click();
  await expect(dialog.getByText('CI повторите отклик')).toBeVisible();
  await dialog.getByLabel('Резюме').selectOption('1');
  await apply.click();
  await expect.poll(() => requests.length).toBe(2);
  await dialog.getByLabel('Резюме').selectOption('2');
  await apply.click();
  await expect(dialog.getByRole('button', { name: 'Отклик создан' })).toBeDisabled();
  await expect(page.locator('.vacancy-apply').getByText('Отклик создан')).toBeAttached();
  expect(requests).toHaveLength(3);
  expect(requests[0]).toEqual({
    companyName: vacancy.companyName,
    creationContext,
    resumeId: 2,
    idempotencyKey: expect.stringMatching(/^[a-f0-9-]{36}$/),
  });
  expect(requests[1]).toMatchObject({resumeId: 1});
  expect((requests[1] as {idempotencyKey:string}).idempotencyKey).not.toEqual((requests[0] as {idempotencyKey:string}).idempotencyKey);
  expect(requests[2]).toEqual(requests[0]);
});

test('GO-486: ручной отклик открывает карточку HH без создания записи в CRM', async ({page}) => {
  const v = record(860, 'CI ручной отклик HH');
  v.url = 'https://spb.hh.ru/vacancy/123456?from=ci#anchor';
  v.publicationSources = [
    {candidateId: 1, url: 'https://hh.ru/vacancy/123456', updatedAt: ''},
    {candidateId: 2, url: 'https://hh.ru.example.invalid/vacancy/123456', updatedAt: ''},
  ];
  const mutations: NonNullable<FixtureOptions['mutations']> = [];
  await fixture(page, {records:[v], mutations});
  const dialog = await open(page, v.title);
  const hh = dialog.getByRole('link', {name:'Открыть на HH',exact:true});
  await expect(hh).toHaveCount(1);
  await expect(hh).toHaveAttribute('href','https://hh.ru/vacancy/123456');
  await expect(hh).toHaveAttribute('rel','noopener noreferrer');
  await expect(dialog.getByRole('button', {name:'Отметить отклик в CRM'})).toBeVisible();
  await page.context().route('https://hh.ru/vacancy/123456', (route) =>
    route.fulfill({status:200, contentType:'text/html', body:'<h1>CI HH</h1>'}),
  );
  const popupPromise = page.waitForEvent('popup');
  await hh.click();
  const popup = await popupPromise;
  await expect(popup.getByRole('heading', {name:'CI HH'})).toBeVisible();
  await popup.close();
  expect(mutations).toEqual([]);
  await dialog.getByRole('tab', {name:'Отклик', exact:true}).click();
  await expect(dialog.getByText('После отправки можно отметить отклик в CRM.', {exact:false})).toBeVisible();
});

for (const mode of ['empty', 'saved', 'failed'] as const) {
  test('GO-487: отклик с письмом ' + mode, async ({ page }) => {
    const origin = 'https://m-dev.startmobile.us';
    const vacancy = record(862, 'CI отклик с письмом');
    vacancy.url = 'https://hh.ru/vacancy/123456';
    if (mode === 'saved') vacancy.coverLetterMd = '**Готовое письмо**';
    const commands: unknown[] = [];
    const dispatched: unknown[] = [];
    let generations = 0;
    let confirms = 0;
    await page.exposeFunction('recordHHDispatch', (message: unknown) => dispatched.push(message));
    await page.addInitScript(() => {
      window.addEventListener('message', (event) => {
        if (event.source !== window || event.origin !== location.origin) return;
        if (event.data?.type === 'itmap:hh-extension:ping') {
          window.postMessage({ type: 'itmap:hh-extension:pong', nonce: event.data.nonce, protocol: 1 }, location.origin);
        }
        if (event.data?.type === 'itmap:hh-extension:start-with-letter') {
          void (window as Window & { recordHHDispatch: (message: unknown) => Promise<unknown> }).recordHHDispatch(event.data);
          window.postMessage({ type: 'itmap:hh-extension:vacancy-opened', nonce: event.data.nonce, opened: true }, location.origin);
        }
      });
    });
    page.on('dialog', async (dialog) => {
      confirms++;
      await dialog.dismiss();
    });
    await fixture(page, { records: [vacancy], origin });
    await page.route('**/api/profile/resumes?view=options', (route) =>
      json(route, { primary: 1, items: [{ id: 1, name: 'CI Resume' }, { id: 2, name: 'CI Product Owner' }] }),
    );
    await page.route('**/api/vacancies/862/cover-letter', async (route) => {
      expect(route.request().postDataJSON()).toEqual({ resumeId: 2 });
      expect(commands).toEqual([]);
      generations++;
      if (mode === 'failed') {
        return route.fulfill({
          contentType: 'application/x-ndjson',
          body: JSON.stringify({ type: 'error', error: 'CI ошибка генерации' }) + '\n',
        });
      }
      vacancy.coverLetterMd = '**Созданное письмо**';
      return route.fulfill({
        contentType: 'application/x-ndjson',
        body: JSON.stringify({ type: 'done', letter: { coverLetterMd: vacancy.coverLetterMd } }) + '\n',
      });
    });
    await page.route('**/api/vacancies/862/hh-command', (route) => {
      commands.push(route.request().postDataJSON());
      return json(route, { id: 'a'.repeat(32), hhVacancyId: '123456', status: 'prepared' });
    });
    await page.route('**/api/hh-application-commands/*/trace?*', (route) => route.fulfill({ status: 204 }));
    const dialog = await open(page, vacancy.title);
    await dialog.getByRole('tab', { name: 'Письмо' }).click();
    await dialog.getByLabel('Резюме').selectOption('2');
    const apply = dialog.getByRole('button', { name: 'Откликнуться на HH с письмом' });
    await expect(apply).toBeEnabled();
    await apply.click();
    if (mode === 'failed') {
      await expect(dialog.getByText('CI ошибка генерации')).toBeVisible();
      await expect(dialog.getByText('Готовое письмо не получено.')).toBeVisible();
      expect(commands).toEqual([]);
      expect(dispatched).toEqual([]);
    } else {
      await expect.poll(() => dispatched).toEqual([expect.objectContaining({
        vacancyID: '123456', commandID: 'a'.repeat(32),
        letter: mode === 'saved' ? 'Готовое письмо' : 'Созданное письмо',
      })]);
      expect(commands).toEqual([{ confirmed: true, resumeId: 2 }]);
    }
    expect(generations).toBe(mode === 'saved' ? 0 : 1);
    expect(confirms).toBe(0);
  });
}
