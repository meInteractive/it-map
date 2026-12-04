import {
  hhExtensionDevOrigin,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
  isHHExtensionNonce,
} from '../../shared/hh-extension-protocol';

window.addEventListener('message', (event) => {
  if (
    window.top !== window ||
    location.origin !== hhExtensionDevOrigin ||
    event.source !== window ||
    event.origin !== hhExtensionDevOrigin ||
    event.data?.type !== hhExtensionPing ||
    !isHHExtensionNonce(event.data.nonce)
  ) return;

  // Ответ нужен только для диагностики наличия расширения.
  window.postMessage({
    type: hhExtensionPong,
    nonce: event.data.nonce,
    protocol: hhExtensionProtocol,
  }, hhExtensionDevOrigin);
});
