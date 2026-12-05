import {
  hhExtensionDevOrigin,
  hhExtensionOpenVacancy,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
  hhExtensionVacancyOpened,
  isHHExtensionNonce,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';

declare const chrome: { runtime: { sendMessage(message: unknown): Promise<unknown> } };

window.addEventListener('message', (event) => {
  if (
    window.top !== window ||
    location.origin !== hhExtensionDevOrigin ||
    event.source !== window ||
    event.origin !== hhExtensionDevOrigin ||
    !isHHExtensionNonce(event.data?.nonce)
  ) return;

  if (event.data.type === hhExtensionOpenVacancy && isHHVacancyID(event.data.vacancyID)) {
    const nonce = event.data.nonce;
    void chrome.runtime.sendMessage({
      type: hhExtensionOpenVacancy,
      vacancyID: event.data.vacancyID,
    }).then(
      (opened) => window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: opened === true }, hhExtensionDevOrigin),
      () => window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: false }, hhExtensionDevOrigin),
    );
    return;
  }
  if (event.data.type !== hhExtensionPing) return;

  // Ответ нужен только для диагностики наличия расширения.
  window.postMessage({
    type: hhExtensionPong,
    nonce: event.data.nonce,
    protocol: hhExtensionProtocol,
  }, hhExtensionDevOrigin);
});
