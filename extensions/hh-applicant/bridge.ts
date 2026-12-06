import {
  hhExtensionDevOrigin,
  hhExtensionDraftQuestions,
  hhExtensionApplicationResult,
  isHHBrowserResult,
  hhExtensionOpenVacancy,
  hhExtensionStartApplication,
  hhExtensionStartWithLetter,
  isHHCommandID,
  hhExtensionOpenWithLetter,
  isHHExtensionLetter,
  hhExtensionPing,
  hhExtensionPong,
  hhExtensionProtocol,
  hhExtensionVacancyOpened,
  isHHExtensionNonce,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';

declare const chrome: {
  runtime: {
    sendMessage(message: unknown): Promise<unknown>;
    onMessage: {
      addListener(listener: (message: Record<string, unknown>, sender: { id?: string },
        respond: (result: unknown) => void) => true | undefined): void;
    };
    id: string;
  };
};

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id === chrome.runtime.id && message?.type === hhExtensionDraftQuestions) {
    if (!Array.isArray(message.questions) || message.questions.length < 1 || message.questions.length > 20 ||
        message.questions.some((question) => typeof question !== 'string' || question.length > 1200)) return;
    void fetch('/api/hh/question-drafts', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ questions: message.questions }),
      signal: AbortSignal.timeout(55000),
    }).then(async (response) => {
      if (!response.ok) return null;
      return response.json();
    }).then(respond, () => respond(null));
    return true;
  }
  if (sender.id !== chrome.runtime.id || message?.type !== hhExtensionApplicationResult ||
      !isHHCommandID(message.commandID) || !isHHVacancyID(message.vacancyID) || !isHHBrowserResult(message.result)) return;
  const { commandID, vacancyID, result } = message;
  void fetch('/api/hh-application-commands/' + commandID + '/browser-result?hhVacancyId=' + vacancyID + '&result=' + result, {
    method: 'POST',
    credentials: 'same-origin',
  }).then((response) => respond(response.status === 204), () => respond(false));
  return true;
});

window.addEventListener('message', (event) => {
  if (
    window.top !== window ||
    location.origin !== hhExtensionDevOrigin ||
    event.source !== window ||
    event.origin !== hhExtensionDevOrigin ||
    !isHHExtensionNonce(event.data?.nonce)
  ) return;

  const { type, vacancyID, letter, commandID } = event.data;
  if (
    isHHVacancyID(vacancyID) && isHHCommandID(commandID) &&
    (type === hhExtensionStartApplication || (type === hhExtensionStartWithLetter && isHHExtensionLetter(letter)))
  ) {
    const nonce = event.data.nonce;
    void fetch('/api/hh-application-commands/' + commandID + '/claim?hhVacancyId=' + vacancyID, {
      method: 'POST',
      credentials: 'same-origin',
    }).then((response) => {
      if (response.status !== 204) return false;
      return chrome.runtime.sendMessage({ type, vacancyID, commandID, ...(type === hhExtensionStartWithLetter ? { letter } : {}) });
    }).then(
      (opened) => window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: opened === true }, hhExtensionDevOrigin),
      () => window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: false }, hhExtensionDevOrigin),
    );
    return;
  }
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
