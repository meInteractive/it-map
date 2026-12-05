import {
  hhExtensionDevOrigin,
  hhExtensionOpenVacancy,
  hhExtensionOpenWithLetter,
  isHHExtensionLetter,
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

  const { type, vacancyID, letter } = event.data;
  if (
    isHHVacancyID(vacancyID) &&
    (type === hhExtensionOpenVacancy ||
      (type === hhExtensionOpenWithLetter && isHHExtensionLetter(letter)))
  ) {
    const nonce = event.data.nonce;
    void chrome.runtime.sendMessage({
      type,
      vacancyID,
      ...(type === hhExtensionOpenWithLetter ? { letter } : {}),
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
