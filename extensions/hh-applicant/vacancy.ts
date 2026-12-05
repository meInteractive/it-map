export type VacancyState = 'wrong_page' | 'login' | 'challenge' | 'ready' | 'button_found' | 'no_button' | 'unverified';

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
  if (hasVisible('input[autocomplete="one-time-code"], input[autocomplete="current-password"], a[data-qa~="mainmenu_loginButton"][href^="/account/login"]')) return 'login';

  const signedIn = hasVisible('a[href="/account/logout"], form[action="/account/logout"], [data-qa="mainmenu_applicantProfile"]');
  // HH может показывать несколько экземпляров одной кнопки. Берём первый доступный.
  const action = Array.from(document.querySelectorAll<HTMLElement>('[data-qa~="vacancy-response-link-top"]'))
    .find((element) => visible(element) && !element.matches(':disabled,[aria-disabled="true"]'));
  if (!action) return 'no_button';
  if (focus) {
    action.scrollIntoView({ block: 'center' });
    action.focus();
  }
  return signedIn ? 'ready' : 'button_found';
}
