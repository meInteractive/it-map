import { expect, test } from '@playwright/test';
import { buildSync } from 'esbuild';

const script = buildSync({
  stdin: {
    contents: `import {createRoot} from 'react-dom/client';
      import Settings from './frontend/features/settings/HHKeywordSettings';
      createRoot(document.getElementById('root')).render(<Settings />);`,
    resolveDir: process.cwd(),
    loader: 'tsx',
  },
  bundle: true,
  write: false,
  platform: 'browser',
  jsx: 'automatic',
}).outputFiles[0].text;

test('досрочный поиск использует сохранённые фразы выбранного направления', async ({ page }) => {
  const calls: unknown[] = [];
  await page.route('**/*', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/') return route.fulfill({ contentType: 'text/html', body: '<div id="root"></div>' });
    if (path === '/api/apify/hh-sources') return route.fulfill({ json: { sources: [
      { companyId: 1, companyName: 'CI RSS', enabled: true, supported: true, rssAvailable: true, config: { hhTransport: 'rss' } },
      { companyId: 2, companyName: 'CI Apify', enabled: true, supported: true, rssAvailable: true, config: { hhTransport: 'apify' } },
    ] } });
    if (route.request().method() === 'POST') {
      calls.push(route.request().postDataJSON());
      return route.fulfill({ status: 202, json: { jobId: 'ci' } });
    }
    return route.fulfill({ json: { generation: 'ci', directions: {
      'root-it-manager': { revision: 1, phrases: [] },
      'root-journalist': { revision: 2, phrases: ['репортёр'] },
    } } });
  });
  await page.goto('/');
  await page.addScriptTag({ content: script });
  const journalist = page.locator('article').filter({ has: page.getByRole('heading', { name: 'Журналист' }) });
  await journalist.getByLabel('Компания для досрочного поиска').selectOption('1');
  await expect(journalist.getByRole('option', { name: 'CI Apify' })).toHaveCount(0);
  const start = journalist.getByRole('button', { name: 'Запустить поиск по фразам' });
  await start.click();
  await expect(journalist.getByRole('status')).toHaveText('Поиск поставлен в очередь HH.');
  await expect(start).toBeDisabled();
  expect(calls).toEqual([{ generation: 'ci', direction: 'root-journalist', revision: 2, companyId: 1, requestId: expect.any(String) }]);
});
