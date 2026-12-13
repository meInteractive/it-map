import { isNegotiationsPage } from './vacancy';

declare const chrome: {
  runtime: {
    id: string;
    onMessage: {
      addListener(
        fn: (
          msg: { type: string; vacancy?: string },
          sender: { id: string },
          respond: (data: unknown) => void,
        ) => true | undefined,
      ): void;
    };
  };
};
const text = (node: Element | null) => node?.textContent?.trim().replace(/\s+/g, ' ') ?? '';
const allowed = new Set<string>();
function number(link: Element | null, kind: string) {
  const href = link?.getAttribute('href');
  if (!href) return '';
  const u = new URL(href, location.origin);
  if (u.protocol !== 'https:' || !/(^|\.)hh\.ru$/.test(u.hostname)) return '';
  const parts = u.pathname.split('/').filter(Boolean);
  return parts.length === 2 && parts[0] === kind && /^[1-9]\d{0,11}$/.test(parts[1])
    ? parts[1]
    : '';
}
async function read(path: string) {
  await new Promise((resolve) => setTimeout(resolve, 500));
  const res = await fetch(path, {
    credentials: 'same-origin',
    redirect: 'error',
    signal: AbortSignal.timeout(12000),
  });
  if (!res.ok) throw Error();
  return new DOMParser().parseFromString(await res.text(), 'text/html');
}
async function list() {
  for (let i = 0; i < 12 && !document.querySelector('a[href*="/vacancy/"]'); i++)
    await new Promise((resolve) => setTimeout(resolve, 250));
  let doc = document;
  const rows: { vacancy: string; status: string }[] = [];
  let skipped = 0;
  for (let page = 0; page < 5; page++) {
    const before = rows.length;
    for (const link of doc.querySelectorAll('a[href*="/vacancy/"]')) {
      const vacancy = number(link, 'vacancy');
      if (!vacancy || allowed.has(vacancy)) continue;
      const card = link.closest(
        '[data-qa="negotiations-item"],[data-qa="negotiation-item"],[data-qa="negotiations-list-item"],[data-qa="negotiation"],tr,article,li',
      );
      if (!card) continue;
      const status = text(card.querySelector('[data-qa*="status"],[data-qa*="response-state"]'));
      if (!status) {
        skipped++;
        continue;
      }
      allowed.add(vacancy);
      rows.push({ vacancy, status: status.slice(0, 100) });
      if (rows.length === 100) return { rows, skipped, limited: true };
    }
    const next = doc.querySelector('a[data-qa="pager-next"],a[rel="next"]')?.getAttribute('href');
    if (!next) return { rows, skipped };
    if (rows.length === before) return { rows, skipped, limited: true };
    const u = new URL(next, location.href);
    if (!isNegotiationsPage(u.href) || page === 4) return { rows, skipped, limited: true };
    try {
      doc = await read(u.pathname + u.search);
    } catch {
      return { rows, skipped, limited: true };
    }
  }
  return { rows, skipped };
}
async function detail(vacancy: string) {
  if (!allowed.has(vacancy)) throw Error();
  const doc = await read('/vacancy/' + vacancy);
  // В рекомендациях на той же странице могут быть другие работодатели.
  const label = doc.querySelector('[data-qa="vacancy-company-name"]');
  const company =
    label?.closest('a[href*="/employer/"]') ??
    label?.querySelector('a[href*="/employer/"]') ??
    doc.querySelector(
      '[data-qa="vacancy-company"] a[href*="/employer/"], .vacancy-company a[href*="/employer/"]',
    );
  const title = text(doc.querySelector('[data-qa="vacancy-title"],h1'));
  const description = doc.querySelector('[data-qa="vacancy-description"],.vacancy-description');
  description?.querySelectorAll('p,li,br,h2,h3').forEach((n) => n.after('\n'));
  const employer = number(company, 'employer');
  if (!employer || !title || !description?.textContent?.trim()) throw Error();
  return {
    title,
    name: text(label ?? company),
    employer,
    description: description.textContent.trim(),
  };
}
chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  if (
    sender.id !== chrome.runtime.id ||
    msg.type !== 'itmap-read-hh' ||
    !isNegotiationsPage(location.href)
  )
    return;
  if (msg.vacancy === 'close') {
    respond({ closed: true });
    window.close();
    return;
  }
  void (msg.vacancy ? detail(msg.vacancy) : list()).then(respond, () => respond({ error: true }));
  return true;
});
