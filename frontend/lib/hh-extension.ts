import {
  hhExtensionDevOrigin,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
} from '../../shared/hh-extension-protocol';

export function checkHHExtensionConnection(): Promise<boolean> {
  const nonce = crypto.randomUUID();
  return new Promise((resolve) => {
    function finish(connected: boolean) {
      window.clearTimeout(timeout);
      window.removeEventListener('message', receive);
      resolve(connected);
    }
    function receive(event: MessageEvent) {
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        event.data?.type === hhExtensionPong &&
        event.data.nonce === nonce
      ) {
        finish(event.data.protocol === hhExtensionProtocol);
      }
    }
    const timeout = window.setTimeout(() => finish(false), 1500);
    window.addEventListener('message', receive);
    window.postMessage({ type: hhExtensionPing, nonce }, hhExtensionDevOrigin);
  });
}
