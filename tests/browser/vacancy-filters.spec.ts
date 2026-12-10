import { test, expect, type Page, type Route } from '@playwright/test';
import { build } from 'esbuild';

// Интеграция настоящего React-клиента с контролируемым синтетическим HTTP.
// Серверный период и SQL подтверждаются отдельно существующими Go/interop тестами.
const bundle = await build({
  stdin: {
    contents: [
      "import React from 'react';",
      "import { createRoot } from 'react-dom/client';",
      "import Application from './frontend/Application';",
      "import { visibleVacancy } from './frontend/features/vacancies/model';",
      "window.__ciVacancyVisible = visibleVacancy;",
      "createRoot(document.getElementById('root')).render(<Application />);",
    ].join('\n'),
    sourcefile: 'vacancy-filters-fixture.tsx',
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
const engineering = {
  id: 10, stableKey: 'eng', name: 'Инженерия', parentId: null, sortOrder: 1,
  usageCount: 1, childCount: 1, isLeaf: false, path: 'IT → Инженерия',
  descendantIds: [11],
};
const backend = {
  id: 11, stableKey: 'backend', name: 'Бэкенд', parentId: 10, sortOrder: 1,
  usageCount: 1, childCount: 0, isLeaf: true, path: 'IT → Инженерия → Бэкенд',
  descendantIds: [],
};
const design = {
  id: 20, stableKey: 'design', name: 'Дизайн', parentId: null, sortOrder: 2,
  usageCount: 1, childCount: 0, isLeaf: true, path: 'IT → Дизайн',
  descendantIds: [],
};
const itManager = {
  ...engineering, id: 1, stableKey: 'root-it-manager', name: 'IT Manager',
  childCount: 2, descendantIds: [10, 11, 20],
};
const journalism = {
  ...engineering, id: 30, stableKey: 'root-journalist', name: 'Журналист',
  sortOrder: 2, descendantIds: [31],
};
const reporter = {
  ...backend, id: 31, stableKey: 'reporter', name: 'Репортёр',
  parentId: 30, path: 'Журналист → Репортёр',
};
const engineeringChild = {...engineering, parentId: 1};
const designChild = {...design, parentId: 1};
const roleTree = [itManager, engineeringChild, backend, designChild, journalism, reporter];
const roleCatalog = {
  roles: roleTree,
  tree: [
    {...itManager, children: [{ ...engineeringChild, children: [backend] }, designChild]},
    {...journalism, children: [reporter]},
  ],
  roots: [itManager, journalism],
  leaves: [backend, designChild, reporter],
};
const company = {
  id: 1, name: 'CI работодатель', entityType: 'company',
  rank: 1, favorite: false, hidden: false, offices: [],
};
const agency = {
  id: 2, name: 'CI агентство', entityType: 'agency',
  rank: 2, favorite: false, hidden: false, offices: [],
};
function vacancy(id: number, title: string, owner = company, role = backend) {
  return {
    id, title, companyName: owner.name, entityType: owner.entityType,
    realCompanyName: owner === agency ? 'CI заказчик' : '',
    salaryFrom: null, salaryTo: null, role: role.name, roles: [role],
    level: 'Lead', relevance: null, favorite: false, hidden: false,
    archived: false, publishedAt: '2026-11-19', loadedAt: null,
    createdAt: '2026-11-19 10:00:00', applicationId: null,
    applicationStatus: '', telegramSources: [],
  };
}
const list = (...records: ReturnType<typeof vacancy>[]) => ({
  vacancies: records, roleTree, entities: [company, agency], applicationSummary: [],
});
type Answer = { body: unknown; status?: number };
type Resolver = (period: string) => Promise<Answer> | Answer;
async function respond(route: Route, body: unknown, status = 200) {
  await route.fulfill({
    status, contentType: 'application/json', body: JSON.stringify(body),
  });
}
async function fixture(page: Page, resolver: Resolver) {
  let direction = 'root-it-manager';
  await page.route('**/*', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    if (request.resourceType() === 'document') {
      await route.fulfill({
        status: 200, contentType: 'text/html',
        body: '<!doctype html><html><body><main id="root"></main></body></html>',
      });
      return;
    }
    if (path === '/api/session') return respond(route, { name: 'CI Demo', isAdmin: false });
    if (path === '/api/profile/vacancy-direction') {
      if (request.method() === 'PUT') direction = request.postDataJSON().direction;
      return respond(route, { direction });
    }
    if (path === '/api/session/yandex') return respond(route, {enabled: true, linked: false});
    if (path === '/api/google-calendar/status') return respond(route, {configured: false, connected: false});
    if (path === '/api/profile/resumes') return respond(route, {primary:1, revision:0, legacyRevision:0,items:[{id:1,name:'CI резюме',markdown:''}]});
    if (path === '/api/profile/vacancy-preferences') return respond(route, {markdown:'',revision:0});
    if (path === '/api/profile/portfolio') return respond(route, {portfolioMd:'',revision:0});
    if (path === '/api/vacancy-roles') return respond(route, roleCatalog);
    if (path === '/api/vacancies/list') {
      const answer = await resolver(url.searchParams.get('period') || '');
      return respond(route, answer.body, answer.status);
    }
    if (path.startsWith('/api/'))
      return respond(route, { error: 'Unexpected synthetic request: ' + path }, 500);
    await route.abort('blockedbyclient');
  });
  await page.goto('/vacancies');
  await page.addScriptTag({ content: script });
  await expect(page.getByRole('combobox', { name: 'Дата публикации вакансии' })).toBeVisible();
}

test('S11-B04-04/05: категория включает конечного потомка, снятие роли сохраняет поиск', async ({ page }) => {
  await fixture(page, () => ({
    body: list(vacancy(101, 'CI backend engineer'), vacancy(102, 'CI product designer', company, design)),
  }));
  await expect(page.getByRole('button', { name: 'CI backend engineer', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI product designer', exact: true })).toBeVisible();
  await page.locator('.vacancy-search input').fill('CI');
  await page.getByRole('button', { name: /Роль · Все/ }).click();
  await expect(page.getByRole('checkbox', { name: /IT Manager/ })).toHaveCount(0);
  await expect(page.getByRole('checkbox', { name: 'Бэкенд' })).toHaveCount(0);
  await page.getByRole('checkbox', { name: 'Инженерия' }).check();
  await expect(page.getByRole('button', { name: 'CI backend engineer', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI product designer', exact: true })).toHaveCount(0);
  await page.getByRole('checkbox', { name: /Инженерия/ }).uncheck();
  await expect(page.getByRole('button', { name: 'CI product designer', exact: true })).toBeVisible();
  await expect(page.locator('.vacancy-search input')).toHaveValue('CI');
});

test('S11-B04-06: период пересекается с типом источника, а не сбрасывает его', async ({ page }) => {
  const companyRow = vacancy(201, 'CI вакансия компании');
  const agencyRow = vacancy(202, 'CI вакансия агентства', agency);
  const periods: string[] = [];
  await fixture(page, (period) => {
    periods.push(period);
    return { body: period === 'week' ? list(companyRow) : list(companyRow, agencyRow) };
  });
  await page.getByRole('combobox', { name: 'Дата публикации вакансии' }).selectOption('month');
  await expect(page.getByRole('button', { name: 'CI вакансия компании', exact: true })).toBeVisible();
  const nav = page.locator('[data-section-menu="vacancies"]');
  await nav.locator('.settings-nav-trigger').click();
  await nav.getByRole('button', { name: 'Агентства' }).click();
  await expect(page.getByRole('heading', { name: 'Вакансии агентств' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI вакансия агентства', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI вакансия компании', exact: true })).toHaveCount(0);
  await expect(page.getByRole('combobox', { name: 'Дата публикации вакансии' })).toHaveValue('month');
  expect(periods).toContain('month');
});

test('S11-B04-07: неизвестная роль даёт безопасно пустую выборку', async ({ page }) => {
  await fixture(page, () => ({ body: list(vacancy(301, 'CI backend engineer')) }));
  await expect(page.getByRole('button', { name: 'CI backend engineer', exact: true })).toBeVisible();
  const displayed = await page.evaluate(() => {
    const node = (window as unknown as {
      __ciVacancyVisible: (...args: unknown[]) => boolean;
    }).__ciVacancyVisible;
    const entity = {
      name: 'CI работодатель', entityType: 'company', rank: 1,
      favorite: false, hidden: false, hasVacancies: true,
    };
    const record = {
      id: 301, title: 'CI backend engineer', companyName: entity.name,
      entityType: 'company', roles: [{ id: 11 }], hidden: false,
    };
    const filters = {
      rankTop: true, rankBottom: true, rank101to150: true, rank151to200: true,
      rank201to250: true, rank251to300: true, rankBeyond300: true,
      rankUnranked: true, favorites: 'all', showHidden: false,
      vacanciesOnly: false, applicationsOnly: false,
    };
    const vacancyFilters = {
      levels: [], roleIds: [987654321], favoriteOnly: false, showHidden: false,
    };
    return node(record, 'company', new Map([[entity.name, entity]]), filters, vacancyFilters, '', []);
  });
  expect(displayed).toBe(false);
});

test('S11-B04-08: поздний ответ прошлого периода не подменяет новую выдачу', async ({ page }) => {
  let releaseWeek: () => void = () => {};
  const weekGate = new Promise<void>((resolve) => { releaseWeek = resolve; });
  await fixture(page, async (period) => {
    if (period === 'week') {
      await weekGate;
      return { body: list(vacancy(401, 'CI устаревшая неделя')) };
    }
    return { body: list(vacancy(402, 'CI актуальный месяц')) };
  });
  await page.getByRole('combobox', { name: 'Дата публикации вакансии' }).selectOption('month');
  await expect(page.getByRole('button', { name: 'CI актуальный месяц', exact: true })).toBeVisible();
  const oldResponse = page.waitForResponse((response) =>
    response.url().includes('/api/vacancies/list?period=week') && response.status() === 200);
  releaseWeek();
  await oldResponse;
  await expect(page.getByRole('button', { name: 'CI актуальный месяц', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI устаревшая неделя', exact: true })).toHaveCount(0);
});

test('S11-B04-09/10: ошибка сохраняет фильтры, повтор не добавляет дубликат строк', async ({ page }) => {
  const periods: string[] = [];
  let attempts = 0;
  await fixture(page, (period) => {
    attempts++;
    periods.push(period);
    if (attempts === 1) return { status: 503, body: { error: 'CI временная ошибка чтения' } };
    return {
      body: list(vacancy(501, 'CI восстановленная вакансия'), vacancy(502, 'CI другая')),
    };
  });
  await expect(page.getByRole('alert')).toContainText('CI временная ошибка чтения');
  await page.locator('.vacancy-search input').fill('восстановленная');
  await page.getByRole('button', { name: 'Повторить загрузку' }).click();
  await expect(page.getByRole('button', { name: 'CI восстановленная вакансия', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'CI восстановленная вакансия', exact: true })).toHaveCount(1);
  await expect(page.getByRole('button', { name: 'CI другая', exact: true })).toHaveCount(0);
  await expect(page.locator('.vacancy-search input')).toHaveValue('восстановленная');
  await expect(page.getByRole('combobox', { name: 'Дата публикации вакансии' })).toHaveValue('week');
  expect(periods).toEqual(['week', 'week']);
});

test('направление переключает вакансии и доступные роли, выбор переживает перезагрузку', async ({ page }) => {
  await fixture(page, () => ({body: list(
    vacancy(601, 'CI IT Manager vacancy'),
    vacancy(602, 'CI journalist vacancy', company, reporter),
  )}));
  const direction = page.getByRole('combobox', {name: 'Направление вакансий'});
  await expect(direction).toHaveCount(0);
  await expect(page.getByRole('button', {name: 'CI IT Manager vacancy', exact: true})).toBeVisible();
  await expect(page.getByRole('button', {name: 'CI journalist vacancy', exact: true})).toHaveCount(0);
  await page.getByRole('button', {name: 'Настройки', exact: true}).click();
  await page.getByRole('button', {name: 'Общие', exact: true}).click();
  await expect(page.getByRole('region', {name: 'Яндекс ID'}).getByLabel('Текущий пароль IT Map')).toBeVisible();
  await expect(page.getByRole('link', {name: 'Выйти из аккаунта'})).toBeVisible();
  await expect(direction).toHaveValue('root-it-manager');
  await direction.selectOption('root-journalist');
  await expect(direction).toHaveValue('root-journalist');
  await page.getByRole('button', {name: 'Вакансии', exact: true}).click();
  await expect(page.getByRole('button', {name: 'CI journalist vacancy', exact: true})).toBeVisible();
  await expect(page.getByRole('button', {name: 'CI IT Manager vacancy', exact: true})).toHaveCount(0);
  await page.getByRole('button', {name: 'Роль · Все'}).click();
  await expect(page.getByRole('checkbox', {name: 'Репортёр'})).toBeVisible();
  await expect(page.getByRole('checkbox', {name: /Журналист/})).toHaveCount(0);
  await expect(page.getByRole('checkbox', {name: 'Бэкенд'})).toHaveCount(0);
  await page.reload();
  await page.addScriptTag({ content: script });
  await expect(page.getByRole('button', {name: 'CI journalist vacancy', exact: true})).toBeVisible();
});

test('настройки резюме показывают по одной вкладке', async ({page}) => {
  await fixture(page, () => ({body:list()}));
  await page.getByRole('button', {name:'Настройки', exact:true}).click();
  await page.getByRole('button', {name:'Резюме', exact:true}).click();
  await expect(page.getByRole('tabpanel', {name:'Резюме'})).toBeVisible();
  await page.addStyleTag({path:'frontend/styles/app.css'});
  await page.addStyleTag({path:'frontend/styles/react.css'});
  const panel = page.getByRole('tabpanel', {name:'Резюме'});
  await expect(panel.getByLabel('Редактируемое резюме')).toHaveCSS('border-radius', '10px');
  await expect(panel.getByLabel('Название')).toHaveCSS('height', '42px');
  await expect(panel.getByRole('radio', {name:'Основное резюме'})).toBeChecked();
  const width = await panel.getByLabel('Название').evaluate((input) => input.getBoundingClientRect().right);
  expect(width).toBeLessThanOrEqual(page.viewportSize()!.width);
  await page.getByRole('tab', {name:'Пожелания к вакансии'}).click();
  await expect(page.getByRole('tabpanel', {name:'Пожелания к вакансии'})).toBeVisible();
  await expect(page.getByRole('tabpanel', {name:'Резюме'})).toHaveCount(0);
  await page.getByRole('tab', {name:'Портфолио'}).click();
  await expect(page.getByRole('tabpanel', {name:'Портфолио'})).toBeVisible();
  await expect(page.getByRole('tabpanel', {name:'Пожелания к вакансии'})).toHaveCount(0);
});
