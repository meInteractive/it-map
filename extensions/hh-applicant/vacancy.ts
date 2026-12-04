export type VacancyState = 'wrong_page' | 'login' | 'challenge' | 'ready' | 'unverified';

export function vacancyID(value: string) {
  try {
    const url = new URL(value);
    if (url.origin !== 'https://hh.ru' || url.username || url.password) return null;
    return /^\/vacancy\/([1-9][0-9]{0,11})\/?$/.exec(url.pathname)?.[1] ?? null;
  } catch {
    return null;
  }
}

// Функция выполняется в изолированном контексте открытой вкладки.
export function inspectVacancy(id: string, focus: boolean): VacancyState {
  if (
    location.origin !== 'https://hh.ru' ||
    (location.pathname !== '/vacancy/' + id && location.pathname !== '/vacancy/' + id + '/')
  ) return 'wrong_page';

  const visible = (element: Element) => element.getClientRects().length > 0;
  const hasVisible = (selector: string) => Array.from(document.querySelectorAll(selector)).some(visible);
  if (hasVisible('[data-qa*="captcha"], input[name="captcha"]')) return 'challenge';
  if (hasVisible('input[autocomplete="one-time-code"], input[autocomplete="current-password"]')) return 'login';

  // Без явного признака входа неизвестное состояние остаётся непроверенным.
  if (!hasVisible('a[href="/account/logout"], form[action="/account/logout"], [data-qa="mainmenu_applicantProfile"]'))
    return 'unverified';
  const actions = Array.from(document.querySelectorAll<HTMLElement>('[data-qa="vacancy-response-link-top"]'))
    .filter((element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]'));
  if (actions.length !== 1) return 'unverified';
  if (focus) {
    actions[0].scrollIntoView({ block: 'center' });
    actions[0].focus();
  }
  return 'ready';
}
