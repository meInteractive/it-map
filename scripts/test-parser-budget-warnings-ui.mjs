import assert from 'node:assert/strict';
import { createElement } from 'react';
import { act, create } from 'react-test-renderer';
import { moduleFor } from './test-support.mjs';

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

async function check(name, { apify, credits, fresh = true, paidAllowed = true }, expected) {
  const { default: Warnings } = await moduleFor(
    'frontend/features/settings/ParserBudgetWarnings.tsx',
  );
  const profiles = {
    free: { configured: true },
    starter: { configured: true },
  };
  const responses = {
    '/api/apify/settings': { enabled: true, paidAllowed, profiles },
    '/api/apify/usage': {
      profiles: {
        free: apify == null ? null : { remainingUsd: apify },
        starter: { remainingUsd: 0.25 },
      },
    },
    '/api/firecrawl/settings': { enabled: true, mode: 'free' },
    '/api/firecrawl/usage?mode=free': {
      mode: 'free',
      fresh,
      budget: credits == null ? null : { remaining: credits, providerUsedEstimate: 800 },
    },
  };
  const requests = [];
  globalThis.fetch = async (url, options) => {
    requests.push([url, options?.method ?? 'GET']);
    return Response.json(responses[url]);
  };
  let root;
  try {
    await act(async () => {
      root = create(createElement(Warnings));
    });
    await act(async () => {});
    assert.equal(requests.length, 4, name);
    assert.ok(requests.every(([, method]) => method === 'GET'), name);
    const warnings = root.root
      .findAllByProps({ role: 'status' })
      .map((node) => node.findByType('strong').children.join(''));
    assert.deepEqual(warnings, expected.map((provider) => `Заканчивается бюджет ${provider}.`), name);
  } finally {
    if (root) await act(async () => root.unmount());
  }
}

await check('оба провайдера', { apify: 0.49, credits: 131 }, ['Apify', 'Firecrawl']);
await check('только Firecrawl', { apify: 0.5, credits: 0, paidAllowed: false }, ['Firecrawl']);
await check('только Apify', { apify: 0, credits: 132, paidAllowed: false }, ['Apify']);
await check('нет актуального остатка', { apify: null, credits: 0, fresh: false, paidAllowed: false }, []);
await check('порог Apify', { apify: 0.5, credits: 132, paidAllowed: false }, []);
console.log('Parser budget warnings: independent providers, strict threshold, zero and stale balances.');
