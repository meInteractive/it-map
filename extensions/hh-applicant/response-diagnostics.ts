export const statuses = new Set([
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
// Выполняется в изолированном контексте вкладки. Не копируем содержимое
// страницы, значения атрибутов, CSS-классы, параметры ссылок и идентификаторы.
export function responseDiagnostics(known: string[]) {
  if (
    location.origin !== 'https://hh.ru' ||
    !/^\/applicant\/negotiations\/?$/.test(location.pathname)
  )
    return null;
  const roles = [
    'negotiation',
    'response',
    'vacancy',
    'employer',
    'status',
    'state',
    'chat',
    'message',
    'recommend',
    'pager',
    'captcha',
    'login',
  ];
  const tags = new Set([
    'div',
    'span',
    'a',
    'button',
    'p',
    'main',
    'article',
    'section',
    'li',
    'ul',
    'ol',
    'td',
    'tr',
    'table',
    'strong',
    'h2',
    'h3',
    'time',
    'aside',
    'iframe',
  ]);
  const counts: Record<string, number> = {};
  const samples: Record<string, string[][]> = {};
  const labels = new Set(known);
  const describe = (node: Element) => {
    const tag = tags.has(node.localName) ? node.localName : 'other';
    const qa = (node.getAttribute('data-qa') ?? '').toLowerCase();
    const hints = roles.filter((role) => qa.includes(role));
    if (node.hasAttribute('data-vacancy-id')) hints.push('vacancy-id');
    if (node.matches('a[href*="/vacancy/"]')) hints.push('vacancy-link');
    if (node.matches('[class*="status" i]')) hints.push('status-class');
    return [tag, ...hints].join('.');
  };
  for (const node of document.querySelectorAll(
    'a,[data-qa],[data-vacancy-id],span,div,p,td,strong,iframe,[class*="status" i]',
  )) {
    const features = describe(node).split('.').slice(1);
    if (node.matches('iframe')) features.push('frame');
    if (node.matches('a[href*="vacancyId=" i]')) features.push('vacancy-query');
    if (
      !node.childElementCount &&
      labels.has((node.textContent ?? '').trim().replace(/\s+/g, ' ').toLowerCase())
    )
      features.push('known-status');
    for (const feature of features) {
      counts[feature] = (counts[feature] ?? 0) + 1;
      const paths = (samples[feature] ??= []);
      if (paths.length >= 2) continue;
      const path: string[] = [];
      for (
        let parent: Element | null = node;
        parent && path.length < 9;
        parent = parent.parentElement
      )
        path.unshift(describe(parent));
      if (!paths.some((p) => p.join('/') === path.join('/'))) paths.push(path);
    }
  }
  return { counts, samples };
}
