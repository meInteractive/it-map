export const hhExtensionDevOrigin = 'https://m-dev.startmobile.us';
export const hhExtensionPing = 'itmap:hh-extension:ping';
export const hhExtensionPong = 'itmap:hh-extension:pong';
export const hhExtensionProtocol = 1;

export function isHHExtensionNonce(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9-]{36}$/.test(value);
}

export const hhExtensionOpenVacancy = 'itmap:hh-extension:open-vacancy';
export const hhExtensionVacancyOpened = 'itmap:hh-extension:vacancy-opened';

export function isHHVacancyID(value: unknown): value is string {
  return typeof value === 'string' && /^[1-9][0-9]{0,11}$/.test(value);
}

export const hhExtensionOpenWithLetter = 'itmap:hh-extension:open-with-letter';
export const hhExtensionTakeLetter = 'itmap:hh-extension:take-letter';

export function isHHExtensionLetter(value: unknown): value is string {
  return typeof value === 'string' && value.length <= 20000 && !!value.trim();
}

export const hhExtensionStartApplication = 'itmap:hh-extension:start-application';

export function isHHCommandID(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9]{32}$/.test(value);
}

export const hhExtensionApplicationResult = 'itmap:hh-extension:application-result';

export function isHHBrowserResult(value: unknown): value is 'clicked' | 'blocked' {
  return value === 'clicked' || value === 'blocked';
}

export const hhExtensionStartWithLetter = 'itmap:hh-extension:start-with-letter';
export const hhExtensionReserveLetter = 'itmap:hh-extension:reserve-letter';

export const hhExtensionClaimApplication = 'itmap:hh-extension:claim-application';
