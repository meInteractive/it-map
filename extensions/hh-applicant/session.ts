// The authenticated applicant history is a second session signal when HH does
// not render its profile menu on the vacancy. No history content leaves HH.
export async function verifyApplicantSession(): Promise<boolean> {
  const url = 'https://hh.ru/applicant/negotiations';
  try {
    const response = await fetch(url, {
      credentials: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
      signal: AbortSignal.timeout(5000),
    });
    if (!response.ok || response.url !== url ||
        !response.headers.get('content-type')?.toLowerCase().startsWith('text/html')) return false;
    const page = new DOMParser().parseFromString(await response.text(), 'text/html');
    if (page.querySelector('input[autocomplete="current-password"],input[autocomplete="one-time-code"],input[name="captcha"],form[action*="/captcha"],a[data-qa~="mainmenu_loginButton"][href^="/account/login"]')) return false;
    return Array.from(page.querySelectorAll('h1,[role="heading"][aria-level="1"]')).some(
      (heading) => /^(?:мои )?отклики$/iu.test(heading.textContent?.trim().replace(/\s+/g, ' ') ?? ''),
    );
  } catch {
    return false;
  }
}
