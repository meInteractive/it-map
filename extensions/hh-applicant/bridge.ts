import { hhExtensionClaimApplication } from '../../shared/hh-extension-protocol';
import {
  hhExtensionDevOrigin,
  hhExtensionDraftQuestions,
  hhExtensionTrace,
  isHHTraceStage,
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
    getManifest(): { version: string };
  };
};

function trace(commandID: string, stage: string, mode?: 'with_letter' | 'without_letter') {
  console.info('[IT Map HH]', commandID, stage);
  const query = new URLSearchParams({ stage, version: chrome.runtime.getManifest().version });
  if (mode) query.set('mode', mode);
  void fetch('/api/hh-application-commands/' + commandID + '/trace?' + query, {
    method: 'POST', credentials: 'same-origin', keepalive: true,
  }).catch(() => {});
}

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
      if (!response.ok) return { error: 'http', status: response.status };
      return response.json();
    }).then(respond, () => respond({ error: 'request_failed' }));
    return true;
  }
  if (sender.id !== chrome.runtime.id || !isHHCommandID(message?.commandID) || !isHHVacancyID(message.vacancyID)) return;
  const { commandID, vacancyID, result } = message;
  if (message.type === hhExtensionTrace && isHHTraceStage(message.stage)) {
    trace(commandID, message.stage);
    respond(true);
    return;
  }
  const path = message.type === hhExtensionClaimApplication
    ? '/claim?hhVacancyId=' + vacancyID
    : message.type === hhExtensionApplicationResult && isHHBrowserResult(result)
      ? '/browser-result?hhVacancyId=' + vacancyID + '&result=' + result
      : null;
  if (!path) return;
  void fetch('/api/hh-application-commands/' + commandID + path, {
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
    trace(commandID, "bridge_received", type === hhExtensionStartWithLetter ? "with_letter" : "without_letter");
    void chrome.runtime.sendMessage({ type, vacancyID, commandID, ...(type === hhExtensionStartWithLetter ? { letter } : {}) }).then(
      (opened) => {
        trace(commandID, opened === true ? 'tab_opened' : 'tab_open_failed');
        window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: opened === true }, hhExtensionDevOrigin);
      },
      () => {
        trace(commandID, 'tab_open_failed');
        window.postMessage({ type: hhExtensionVacancyOpened, nonce, opened: false }, hhExtensionDevOrigin);
      },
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

  // После обновления расширения старый скрипт может остаться во вкладке.
  async function replyToPing() {
    try {
      const protocol = await chrome.runtime.sendMessage({ type: hhExtensionPing });
      if (protocol !== hhExtensionProtocol) return;
      window.postMessage({
        type: hhExtensionPong,
        nonce: event.data.nonce,
        protocol,
      }, hhExtensionDevOrigin);
    } catch {
      // Контекст расширения мог исчезнуть до ответа фонового процесса.
    }
  }
  void replyToPing();
});
