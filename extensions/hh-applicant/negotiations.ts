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
const statuses = new Set([
  'отклик',
  'откликнулся',
  'отправлен',
  'отклик отправлен',
  'отклик доставлен',
  'отклик просмотрен',
  'отклик не просмотрен',
  'не просмотрен',
  'не просмотрено',
  'просмотрен',
  'просмотрено',
  'на рассмотрении',
  'ожидает просмотра',
  'ожидает ответа',
  'приглашение',
  'приглашён',
  'приглашен',
  'приглашение на собеседование',
  'приглашение на интервью',
  'приглашение на вакансию',
  'получен ответ',
  'сообщение',
  'ответ работодателя',
  'тестовое задание',
  'предложение пройти тест',
  'собеседование',
  'интервью',
  'телефонное интервью',
  'скрининг',
  'отказ',
  'отказано',
  'отказ работодателя',
  'отклонён',
  'отклонен',
  'оффер',
  'офер',
  'предложение о работе',
  'в резерве',
  'резерв',
  'нет ответа',
  'без ответа',
]);
const vacancySelector = 'a[href*="/vacancy/"],[data-vacancy-id]';
function vacancyID(node: Element) {
  const id = node.getAttribute('data-vacancy-id') ?? '';
  return /^[1-9]\d{0,11}$/.test(id) ? id : number(node, 'vacancy');
}
const cardSelector =
  '[data-qa="negotiations-item"],[data-qa="negotiation-item"],[data-qa="negotiations-list-item"],[data-qa="negotiation"],tr,article,li';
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
    const labelled = card.querySelectorAll(
      '[data-qa*="status"],[data-qa*="response-state"],[data-qa*="negotiation"][data-qa*="state"],[class*="status" i]',
    );
    const candidates = labelled.length
      ? Array.from(labelled).flatMap((node) => [
          node,
          ...node.querySelectorAll('span,div,p,strong'),
        ])
      : card.querySelectorAll('span,div,p,td,strong');
    const matches = new Set<string>();
    for (const el of candidates) {
      if (
        el.closest(
          'button,nav,[role="button"],[data-qa*="message"],[data-qa*="chat"],[data-qa*="recommend"]',
        )
      )
        continue;
      if (!labelled.length && el.closest('a[href*="/vacancy/"]')) continue;
      const label = text(el).toLowerCase();
      if (statuses.has(label) && (labelled.length || !['сообщение', 'отклик'].includes(label)))
        matches.add(label);
    }
    if (matches.size > 1) break;
    if (matches.size === 1) return [...matches][0];
    if (card === boundary) break;
  }
  return '';
}
function scan(doc: Document) {
  const found = new Map<string, string>();
  for (const link of doc.querySelectorAll(vacancySelector)) {
    if (link.closest('aside,[data-qa*="recommend"],[data-qa*="vacancy-serp"],[data-qa*="similar"]'))
      continue;
    const vacancy = vacancyID(link);
    if (!vacancy || allowed.has(vacancy) || found.get(vacancy)) continue;
    found.set(vacancy, statusOf(link, vacancy));
  }
  return found;
}
async function list() {
  let doc = document;
  const rows: { vacancy: string; status: string }[] = [];
  let skipped = 0;
  for (let page = 0; page < 5; page++) {
    const before = rows.length;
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
    for (const [vacancy, status] of found) {
      if (!status) {
        skipped++;
        continue;
      }
      allowed.add(vacancy);
      rows.push({ vacancy, status });
      if (rows.length === 100) return { rows, skipped, limited: true };
    }
    if (!rows.length) {
      const login = !!doc.querySelector('input[type="password"],[data-qa="login-form"]');
      const challenge = !!doc.querySelector('input[name="captcha"],[data-qa*="captcha"]');
      return {
        rows,
        skipped,
        reason: challenge ? 'challenge' : login ? 'login' : found.size ? 'markup' : 'empty',
      };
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
