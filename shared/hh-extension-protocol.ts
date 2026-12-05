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
