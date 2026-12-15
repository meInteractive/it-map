import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import { chromium } from '@playwright/test';
import { moduleFor, render, nav } from './test-support.mjs';

const { VacancyTable } = await moduleFor('frontend/features/vacancies/Vacancies.tsx');
const base = {
  companyName: 'Employer',
  entityType: 'company',
  title: 'Менеджер продукта',
  role: 'Аналитик',
  level: 'Senior',
  telegramSources: [],
  salaryFrom: 100000,
  salaryTo: 200000,
  publishedAt: '2026-12-15',
  url: 'https://hh.ru/vacancy/123',
  relevance: 100,
  relevanceResume: { id: 1, name: 'A', emoji: '🛠️' },
};
const records = [
  {
    ...base,
    id: 3,
    relevance: 87,
    relevanceResume: undefined,
    title: 'ДлинноеНазвание'.repeat(15),
  },
  { ...base, id: 1 },
  {
    ...base,
    id: 2,
    relevance: 0,
    resumeStatuses: ['Откликнулся', 'Отказ', 'Получил ответ'].map((status, i) => ({
      id: i + 1,
      name: String(i),
      emoji: '🛠️',
      status,
    })),
  },
];
const browser = await chromium.launch({
  executablePath: existsSync('/usr/bin/chromium') ? '/usr/bin/chromium' : undefined,
});
try {
  const page = await browser.newPage();
  const css = ['app', 'react']
    .map((s) => readFileSync('frontend/styles/' + s + '.css', 'utf8'))
    .join('\n');
  for (const type of ['company', 'agency', 'channel']) {
    const html = render(VacancyTable, {
      records,
      entities: [{ name: base.companyName, applicationUrl: 'https://example.com/apply' }],
      type,
      context: true,
      admin: true,
      nav,
    });
    assert.doesNotMatch(html, /example\.com\/apply/);
    assert.match(html, /Откликнуться/);
    await page.setContent(
      '<style>' + css + '</style><div class="vacancies-group">' + html + '</div>',
    );
    for (const width of [390, 761, 1024, 1280, 1440, 1920]) {
      await page.setViewportSize({ width, height: 900 });
      const lines = await page.locator('.vacancy-apply').evaluateAll((buttons) =>
        buttons.map((button) => {
          const range = document.createRange();
          range.selectNodeContents(button);
          return range.getClientRects().length;
        }),
      );
      assert.ok(
        lines.length > 0 && lines.every((count) => count === 1),
        JSON.stringify({ type, width, lines }),
      );
      const metrics = await page.locator('tbody tr').evaluateAll((rows) =>
        rows.map((row) => {
          const rect = (sel) => row.querySelector(sel).getBoundingClientRect();
          const score = rect('.vacancy-relevance-button'),
            badge = rect('.vacancy-status-badge');
          return {
            statusGap: Math.min(
              ...Array.from(
                row.querySelectorAll('.vacancy-status-badge'),
                (el) => rect('[data-label="Дата"]').left - el.getBoundingClientRect().right,
              ),
            ),
            gap: badge.left - score.right,
            vertical: badge.top - score.bottom,
            level: score.left - rect('.vacancy-level').right,
            overflow: row.closest('table').getBoundingClientRect().right - innerWidth,
          };
        }),
      );
      for (const m of metrics)
        assert.ok(
          (width <= 760 ? m.vertical >= 0 : m.gap >= 4 && m.level >= 0 && m.statusGap >= 0) &&
            m.overflow <= 1,
          JSON.stringify({ type, width, m }),
        );
    }
  }
  console.log('PASS: колонки уровня, релевантности и отклика на шести ширинах');
} finally {
  await browser.close();
}
