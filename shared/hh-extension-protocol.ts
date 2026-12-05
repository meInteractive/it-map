export const hhExtensionDevOrigin = 'https://m-dev.startmobile.us';
export const hhExtensionPing = 'itmap:hh-extension:ping';
export const hhExtensionPong = 'itmap:hh-extension:pong';
export const hhExtensionProtocol = 1;

export function isHHExtensionNonce(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9-]{36}$/.test(value);
}
