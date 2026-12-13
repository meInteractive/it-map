import { test, expect } from '@playwright/test';
import { build } from 'esbuild';

test('Ручной порядок OpenRouter и возврат к рейтингу', async ({ page }) => {
  const ui = await build({
    stdin: {
      contents: `import {createRoot} from 'react-dom/client';import OpenRouter from './frontend/features/settings/OpenRouter';createRoot(document.querySelector('main')).render(<OpenRouter/>);`,
      resolveDir: process.cwd(),
      loader: 'tsx',
    },
    write: false,
    jsx: 'automatic',
    bundle: true,
  });
  let ids = ['a', 'b'],
    manual = false;
  await page.route('**/*', (route) => {
    const req = route.request();
    if (req.url().endsWith('/api/openrouter/priorities')) {
      expect(req.method()).toBe('PUT');
      const body = req.postDataJSON();
      expect(body.expected).toEqual(ids);
      expect(body.manual).toBe(manual);
      manual = body.order.length > 0;
      ids = manual ? body.order : ['a', 'b'];
      return route.fulfill({ json: { ok: true } });
    }
    if (req.url().endsWith('/api/openrouter'))
      return route.fulfill({
        json: {
          configured: true,
          manual_order: manual,
          primary_model_id: ids[0],
          models: ids.map((id, i) => ({ id, name: id, rank: i + 1, context_length: 262144 })),
        },
      });
    return route.fulfill({ contentType: 'text/html', body: '<main></main>' });
  });
  await page.goto('http://localhost/');
  await page.addScriptTag({ content: ui.outputFiles[0].text });
  const b = page.getByLabel('Приоритет модели b');
  await b.selectOption('1', { timeout: 5000 });
  expect(ids).toEqual(['a', 'b']);
  await page.getByText('Сохранить приоритеты').click();
  await expect(page.getByText('Вернуть автоматический рейтинг')).toBeVisible();
  expect(ids).toEqual(['b', 'a']);
  await page.reload();
  await page.addScriptTag({ content: ui.outputFiles[0].text });
  await expect(b).toHaveValue('1');
  await page.getByText('Вернуть автоматический рейтинг').click();
  await expect(b).toHaveValue('2');
});
