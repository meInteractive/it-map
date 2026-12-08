export type VacancyState = 'wrong_page' | 'vacancy_unavailable' | 'login' | 'challenge' | 'ready' | 'no_button' | 'unverified' | 'applicant_session' | 'history_visible' | 'session_unverified' | 'clicked';

export function vacancyID(value: string) {
  try {
    const url = new URL(value);
    if (url.origin !== 'https://hh.ru' || url.username || url.password) return null;
    return /^\/vacancy\/([1-9][0-9]{0,11})\/?$/.exec(url.pathname)?.[1] ?? null;
  } catch {
    return null;
  }
}

export function responseVacancyID(value: string) {
  try {
    const url = new URL(value);
    if (url.origin !== 'https://hh.ru' || url.username || url.password ||
        !/^\/applicant\/vacancy_response\/?$/.test(url.pathname)) return null;
    const ids = url.searchParams.getAll('vacancyId');
    return ids.length === 1 && /^[1-9][0-9]{0,11}$/.test(ids[0]) ? ids[0] : null;
  } catch {
    return null;
  }
}

export function isNegotiationsPage(value: string) {
  try {
    const url = new URL(value);
    return url.origin === 'https://hh.ru' && !url.username && !url.password &&
      /^\/applicant\/negotiations\/?$/.test(url.pathname);
  } catch {
    return false;
  }
}

// Функция выполняется в изолированном контексте открытой вкладки.
export function inspectVacancy(id: string | null, focus: boolean, apply = false): VacancyState {
  const history = id === null;
  const validPath = history
    ? /^\/applicant\/negotiations\/?$/.test(location.pathname)
    : location.pathname === '/vacancy/' + id || location.pathname === '/vacancy/' + id + '/';
  if (
    location.origin !== 'https://hh.ru' ||
    !validPath
  ) return 'wrong_page';

  const visible = (element: Element) => element.getClientRects().length > 0;
  const hasVisible = (selector: string) => Array.from(document.querySelectorAll(selector)).some(visible);
  if (hasVisible('[data-qa*="captcha"], input[name="captcha"]')) return 'challenge';
  if (!history && Array.from(document.querySelectorAll('h1,h2,p,div,span,[role="alert"]')).some((element) =>
    visible(element) && /^(?:вам недоступна эта вакансия[.!]|вакансия (?:находится в архиве|перенесена в архив)(?:[.!]|$))/iu
      .test(element.textContent?.trim().replace(/\s+/g, ' ') ?? ''),
  )) return 'vacancy_unavailable';
  if (hasVisible('input[autocomplete="one-time-code"], input[autocomplete="current-password"], a[data-qa~="mainmenu_loginButton"][href^="/account/login"]')) return 'login';

  if (history) {
    if (hasVisible(
      '[data-qa="mainmenu_applicantProfile"], ' +
      'a[data-qa~="mainmenu_profile-link"][href="/applicant/profile"], ' +
      'a[data-qa~="mainmenu_profile-link"][href="/applicant/resumes"]',
    )) return 'applicant_session';
    const headings = document.querySelectorAll('h1, [role="heading"][aria-level="1"]');
    const historyVisible = Array.from(headings).some((heading) =>
      visible(heading) && /^(?:мои )?отклики$/iu.test(heading.textContent?.trim().replace(/\s+/g, ' ') ?? ''),
    );
    return historyVisible ? 'history_visible' : 'session_unverified';
  }
  // HH может показывать несколько экземпляров одной кнопки. Берём первый доступный.
  const action = Array.from(document.querySelectorAll<HTMLElement>('[data-qa~="vacancy-response-link-top"]'))
    .find((element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]'));
  if (!action) return 'no_button';
  if (apply) {
    action.click();
    return 'clicked';
  }
  if (focus) {
    action.scrollIntoView({ block: 'center' });
    action.focus();
  }
  return 'ready';
}
