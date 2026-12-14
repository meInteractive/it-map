import { statuses } from './response-diagnostics';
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
  if (!URL.canParse(href, location.href)) return '';
  const u = new URL(href, location.href);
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
// Передаём только известные статусы. Текст переписки и названия
// вакансий со страницы истории не покидают вкладку HH.
const vacancySelector = 'a[href*="/vacancy/"],[data-vacancy-id]';
function vacancyID(node: Element) {
  const id = node.getAttribute('data-vacancy-id') ?? '';
  return /^[1-9]\d{0,11}$/.test(id) ? id : number(node, 'vacancy');
}
const cardSelector =
  '[data-qa="negotiations-item"],[data-qa="negotiation-item"],[data-qa="negotiations-list-item"],[data-qa="negotiation"],tr,article,li';
// Пояснение после двоеточия остаётся в браузере. Используем словарь
// статусов, который понимает и предыдущая версия API.
function normalizedStatus(label: string) {
  label = label.replace(/[\u200b-\u200f\ufeff]/g, '').trim();
  const base = label.split(/[:：]/, 1)[0].trim();
  switch (base) {
    case 'ожидание':
      return 'на рассмотрении';
    case 'выход на работу':
      return 'оффер';
    case 'отказ':
    case 'приглашение':
    case 'собеседование':
      return base;
  }
  return statuses.has(label) ? label : '';
}
function statusOf(link: Element, vacancy: string) {
  const boundary = link.closest(cardSelector);
  for (
    let card: Element | null = link;
    card && !card.matches('body,main,html,ul,ol,[role="list"]');
    card = card.parentElement
  ) {
    if (
      Array.from(card.querySelectorAll(vacancySelector)).some((n) => {
        const id = vacancyID(n);
        return id && id !== vacancy;
      })
    )
      break;
    if (card.querySelectorAll('[data-qa*="negotiation"][data-qa*="employer"]').length > 1) break;
    const labelled = card.querySelectorAll(
      '[data-qa*="status"],[data-qa*="response-state"],[data-qa*="negotiation"][data-qa*="state"],[class*="status" i]',
    );
    const candidates = card.querySelectorAll(
      'span,div,p,td,strong,label,button,b,small,mark,em,output,[data-qa]',
    );
    const explicit = new Set<string>();
    const matches = new Set<string>();
    const badges: Element[] = [];
    for (const el of candidates) {
      if (
        el.closest(
          'nav,[role="tablist"],[role="menu"],[aria-pressed],[data-qa*="filter"],[data-qa*="action"],[data-qa*="message"],[data-qa*="chat"],[data-qa*="recommend"]',
        )
      )
        continue;
      const marked = Array.from(labelled).some((node) => node.contains(el));
      if (!marked && el.closest('a[href*="/vacancy/"]')) continue;
      if (badges.some((b) => b.contains(el))) continue;
      const raw = text(el).toLowerCase();
      const label = normalizedStatus(raw);
      if (!label) continue;
      // Не принимаем склеенный текст всей карточки за подпись.
      if (
        el.querySelector(
          'a,button,input,[data-qa*="message"],[data-qa*="chat"],[data-qa*="filter"]',
        )
      )
        continue;
      const button = el.closest('button,[role="button"]');
      if (button) {
        // Подпись внутри кнопки может быть фильтром или действием.
        // Принимаем её только в строке переговоров и без клика.
        if (
          !card.matches('[data-qa*="negotiation"]') &&
          !card.querySelector('[data-qa*="negotiation"][data-qa*="employer"]')
        )
          continue;
        if (
          text(button).toLowerCase() !== raw ||
          ['сообщение', 'отклик', 'откликнулся'].includes(label)
        )
          continue;
      }
      if (marked || !['сообщение', 'отклик'].includes(label)) {
        if (marked) explicit.add(label);
        matches.add(label);
        if (raw.includes(':')) badges.push(el);
      }
    }
    if (explicit.size === 1) return [...explicit][0];
    if (matches.size > 1) break;
    if (matches.size === 1) return [...matches][0];
    if (card === boundary) break;
  }
  return '';
}
const outsideHistory =
  'aside,[data-qa*="recommend"],[data-qa*="vacancy-serp"],[data-qa*="similar"]';
const employerSelector = '[data-qa*="negotiation"][data-qa*="employer"]';
const stopAt = 'body,html,main';
const refusal = (label: string) =>
  ['отказ', 'отказано', 'отказ работодателя', 'отклонён', 'отклонен'].includes(label);

function scan(doc: Document, diagnostics?: Record<string, number>) {
  const found = new Map<string, string>();
  // Индекс ближайших общих контейнеров. Пустая строка означает, что
  // контейнер объединяет несколько вакансий и связывать по нему нельзя.
  const owners = new Map<Element, string>();
  const links = new Map<string, Element[]>();
  for (const link of doc.querySelectorAll(vacancySelector)) {
    if (link.closest(outsideHistory)) continue;
    const id = vacancyID(link);
    if (!id) continue;
    found.set(id, '');
    if (!links.has(id)) links.set(id, []);
    links.get(id)!.push(link);
    for (
      let parent: Element | null = link;
      parent && !parent.matches(stopAt);
      parent = parent.parentElement
    ) {
      owners.set(parent, owners.has(parent) && owners.get(parent) !== id ? '' : id);
    }
  }
  const count = (key: string) => {
    if (diagnostics) diagnostics[key] = (diagnostics[key] ?? 0) + 1;
  };
  const candidates = new Map<string, Set<string>>();
  const nodes = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT);
  while (nodes.nextNode()) {
    const node = nodes.currentNode;
    const el = node.parentElement;
    if (!el || el.closest('style,script,noscript,nav,[data-qa*="chat"],[data-qa*="message"]'))
      continue;
    const raw = (node.textContent ?? '').trim().replace(/\s+/g, ' ').toLowerCase();
    const label = normalizedStatus(raw);
    if (!label) continue;
    if (refusal(label)) count('refusalTexts');
    if (
      el.closest(
        outsideHistory +
          ',a[href*="/vacancy/"],[role="menu"],[role="tablist"],[aria-pressed],[data-qa*="filter"],[data-qa*="employer"],[data-qa*="title"],[hidden],[aria-hidden="true"]',
      ) ||
      ['отклик', 'сообщение', 'откликнулся'].includes(label)
    ) {
      count('excluded');
      continue;
    }
    let card: Element | null = el;
    while (card && !owners.has(card) && !card.matches(stopAt)) card = card.parentElement;
    if (!card || !owners.has(card)) {
      count('noCommonCard');
      continue;
    }
    const id = owners.get(card);
    if (!id) {
      count('multipleVacancies');
      continue;
    }
    // Для разнесённых блоков нужен признак строки HH. Вложенный список
    // внутри ссылки не служит границей всей строки.
    const ownRow = el.closest(
      '[data-qa="negotiations-item"],[data-qa="negotiations-list-item"],[data-qa="negotiation-item"],article,tr',
    );
    if (ownRow && !ownRow.contains(card)) {
      count('outsideRow');
      continue;
    }
    const employer = card.querySelector(employerSelector);
    const row = card.matches('[data-qa*="negotiation"]') || !!employer;
    if (!row) {
      count('noRowMarker');
      continue;
    }
    const button = el.closest('button,[role="button"]');
    if (
      button &&
      card.contains(button) &&
      (button.matches('[data-qa*="action"]') ||
        normalizedStatus(text(button).toLowerCase()) !== label)
    ) {
      count('control');
      continue;
    }
    if (!candidates.has(id)) candidates.set(id, new Set());
    candidates.get(id)!.add(label);
  }
  for (const [id, anchors] of links) {
    const labels = candidates.get(id);
    if (labels?.size === 1) {
      found.set(id, [...labels][0]);
      count('byText');
    } else if (labels?.size) {
      count('ambiguous');
    } else {
      // Старые таблицы HH и статусы, разбитые между несколькими тегами.
      const legacy = new Set(anchors.map((link) => statusOf(link, id)).filter(Boolean));
      if (legacy.size === 1) {
        found.set(id, [...legacy][0]);
        count('byElement');
      }
    }
  }
  return found;
}
function nextLink(doc: Document, current: URL) {
  const page = Number(current.searchParams.get('page') ?? 0);
  const links = Array.from(doc.querySelectorAll('a[href]'));
  const explicit = links.find(
    (link) =>
      link.matches('[data-qa="pager-next"],[rel~="next"]') ||
      /^(дальше|далее|следующая( страница)?)$/i.test(link.getAttribute('aria-label') || text(link)),
  );
  for (const link of explicit ? [explicit, ...links] : links) {
    const href = link.getAttribute('href');
    if (!href || !URL.canParse(href, current)) continue;
    const u = new URL(href, current);
    if (!isNegotiationsPage(u.href)) continue;
    if (u.searchParams.get('page') === String(page + 1)) return u;
  }
}
async function list() {
  let doc = document;
  const rows: { vacancy: string; status: string }[] = [];
  const missing = new Set<string>();
  const seen = new Set<string>();
  let current = new URL(location.href);
  const start = Number(current.searchParams.get('page') ?? 0) + 1;
  let pages = 0;
  function result(limited = false, nextPage?: number) {
    return {
      rows,
      skipped: missing.size,
      limited,
      start,
      pages,
      nextPage,
      reason: missing.size ? 'markup' : 'empty',
    };
  }
  for (let page = 0; page < 5; page++) {
    let found = scan(doc);
    if (page === 0) {
      // HH может сначала показать рекомендации, затем отрисовать историю.
      const deadline = Date.now() + 10000;
      do {
        const ready = Array.from(found.values()).filter(Boolean).length;
        await new Promise((resolve) => setTimeout(resolve, 400));
        found = scan(doc);
        if (ready && ready === Array.from(found.values()).filter(Boolean).length) break;
      } while (Date.now() < deadline);
    }
    const login = doc.querySelector('input[type="password"],[data-qa="login-form"]');
    const challenge = doc.querySelector('input[name="captcha"],[data-qa*="captcha"]');
    if (!found.size && (login || challenge))
      return { ...result(true), reason: challenge ? 'challenge' : 'login' };
    if (page > 0 && !found.size) return result(true, start + page);
    pages++;
    for (const [vacancy, status] of found) {
      if (allowed.has(vacancy)) continue;
      if (!status) {
        missing.add(vacancy);
        continue;
      }
      if (rows.length === 100) return result(true, start + page);
      missing.delete(vacancy);
      allowed.add(vacancy);
      rows.push({ vacancy, status });
    }
    let next = nextLink(doc, current);
    // HH иногда рисует навигацию без ссылок. Проверяем следующую
    // страницу полной выдачи, если встретились новые вакансии.
    if (!next && found.size >= 20 && Array.from(found.keys()).some((id) => !seen.has(id))) {
      next = new URL(current);
      next.searchParams.set('page', String(start + page));
    }
    for (const id of found.keys()) seen.add(id);
    if (!next) return result();
    if (page === 4 || rows.length === 100) return result(true, start + pages);
    try {
      doc = await read(next.pathname + next.search);
      current = next;
    } catch {
      return result(true, start + pages);
    }
  }
  return result();
}
const months =
  'января февраля марта апреля мая июня июля августа сентября октября ноября декабря'.split(' ');
function publicationDay(value: unknown) {
  if (typeof value !== 'string') return;
  const match = value.match(/^(\d{4}-\d{2}-\d{2})(?:T|$)/);
  const ru = value.match(/(?:^|опубликована\s+)(\d{1,2})\s+([а-я]+)\s+(\d{4})\b/i);
  const day =
    match?.[1] ??
    (ru &&
      ru[3] +
        '-' +
        String(months.indexOf(ru[2].toLowerCase()) + 1).padStart(2, '0') +
        '-' +
        ru[1].padStart(2, '0'));
  if (!day || !Number.isFinite(Date.parse(day)) || new Date(day).toISOString().slice(0, 10) !== day)
    return;
  return day;
}

function publicationDate(doc: Document, vacancy: string) {
  // Дата в карточке HH относится к публикации, дата в списке откликов — к переписке.
  for (const el of doc.querySelectorAll(
    '[data-qa="vacancy-creation-time"], .vacancy-creation-time, [data-qa="vacancy-publication-date"], [itemprop="datePosted"]',
  )) {
    if (el.closest('article[data-qa*="serp"],[data-qa*="recommend"]')) continue;
    const day =
      publicationDay(
        el.getAttribute('datetime') ??
          el.getAttribute('content') ??
          el.querySelector('time')?.getAttribute('datetime'),
      ) ?? publicationDay(text(el));
    if (day) return day;
  }
  const dates = new Set<string>();
  for (const script of doc.querySelectorAll('script[type="application/ld+json"]')) {
    try {
      const data = JSON.parse(script.textContent ?? '');
      const entries = Array.isArray(data) ? data : (data?.['@graph'] ?? [data]);
      for (const item of entries) {
        if (item?.['@type'] !== 'JobPosting') continue;
        if (item.url && !new RegExp('/vacancy/' + vacancy + '(?:[/?#]|$)').test(item.url)) continue;
        const day = publicationDay(item.datePosted);
        if (day) dates.add(day);
      }
    } catch {
      /* Некорректная разметка не мешает импорту отклика. */
    }
  }
  return dates.size === 1 ? [...dates][0] : undefined;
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
    publishedAt: publicationDate(doc, vacancy),
  };
}
chrome.runtime.onMessage.addListener((msg, sender, respond) => {
  if (
    sender.id === chrome.runtime.id &&
    msg.type === 'itmap-inspect-responses' &&
    isNegotiationsPage(location.href)
  ) {
    // Только текущая вкладка, без переходов, записи и доступа к карточкам.
    const trace: Record<string, number> = { refusalTexts: 0 };
    const found = scan(document, trace);
    const labels = Array.from(found.values());
    respond({
      vacancies: found.size,
      recognized: labels.filter(Boolean).length,
      refusals: labels.filter(refusal).length,
      ...trace,
    });
    return;
  }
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
