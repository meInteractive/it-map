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
  hhExtensionVacancyOpened,
  isHHExtensionNonce,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';

import { diagnosticsProbe } from './diagnostics';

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
  const query = new URLSearchParams({ stage });
  try {
    query.set('version', chrome.runtime.getManifest().version);
  } catch {
    // Событие остаётся полезным даже при недоступном контексте расширения.
  }
  if (mode) query.set('mode', mode);
  void fetch('/api/hh-application-commands/' + commandID + '/trace?' + query, {
    method: 'POST', credentials: 'same-origin', keepalive: true,
  }).catch(() => {});
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id === chrome.runtime.id && message?.type === diagnosticsProbe && window.top === window) {
    void chrome.runtime.sendMessage({ type: hhExtensionPing }).then(
      (protocol) => respond(typeof protocol === 'number' ? { protocol } : { runtimeUnavailable: true }),
      () => respond({ runtimeUnavailable: true }),
    );
    return true;
  }
  if (sender.id === chrome.runtime.id && message?.type === hhExtensionDraftQuestions) {
    if (!isHHVacancyID(message.vacancyID) || !Array.isArray(message.questions) || message.questions.length < 1 || message.questions.length > 20 ||
        message.questions.some((question) => typeof question !== 'string' || Array.from(question).length > 10000)) return;
    void (async () => {
      const session = await fetch('/api/session', { credentials: 'same-origin', cache: 'no-store', signal: AbortSignal.timeout(5000) });
      if (!session.ok) return session;
      const { name } = await session.json() as { name?: unknown };
      if (typeof name !== 'string' || !name) throw new Error('session');
      const slot = Number(localStorage.getItem('itmap:resume:v1:' + encodeURIComponent(name)));
      const resumeId = [1, 2, 3].includes(slot) ? slot : 0;
      return fetch('/api/hh/question-drafts', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ questions: message.questions, resumeId, resumeUser: name, vacancyId: message.vacancyID }),
        signal: AbortSignal.timeout(55000),
      });
    })().then(async (response) => {
      if (!response.ok) return { error: 'http', status: response.status, model: (await response.json().catch(() => null) as { model?: unknown } | null)?.model };
      return response.json();
    }).then(respond, () => respond({ error: 'request_failed' }));
    return true;
  }
  if (sender.id !== chrome.runtime.id || !isHHCommandID(message?.commandID) || !isHHVacancyID(message.vacancyID)) return;
  const { commandID, vacancyID, result } = message;
  if (message.type === hhExtensionTrace && isHHTraceStage(message.stage)) {
    trace(commandID, message.stage);
    if (message.stage === 'vacancy_unavailable') {
      window.postMessage({ type: hhExtensionTrace, commandID, stage: message.stage }, hhExtensionDevOrigin);
    }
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

  if (event.data.type === 'itmap-import-hh') return void importResponses(event);
  const { type, vacancyID, letter, commandID } = event.data;
  if (
    isHHVacancyID(vacancyID) && isHHCommandID(commandID) &&
    (type === hhExtensionStartApplication || (type === hhExtensionStartWithLetter && isHHExtensionLetter(letter)))
  ) {
    const nonce = event.data.nonce;
    const mode = type === hhExtensionStartWithLetter ? 'with_letter' : 'without_letter';
    async function startApplication(id: string) {
      recordHandoff(id, 'bridge_received');
      let opened = false;
      let runtimeUnavailable = false;
      try {
        opened = await chrome.runtime.sendMessage({
          type, vacancyID, commandID: id, ...(mode === 'with_letter' ? { letter } : {}),
        }) === true;
      } catch {
        runtimeUnavailable = true;
      }
      window.postMessage({
        type: hhExtensionVacancyOpened, nonce, opened, runtimeUnavailable,
      }, hhExtensionDevOrigin);
      recordHandoff(id, opened ? 'tab_opened' : 'tab_open_failed');
    }
    function recordHandoff(id: string, stage: string) {
      try {
        trace(id, stage, mode);
      } catch {
        // Ошибка сбора диагностики не должна останавливать отклик.
      }
    }
    void startApplication(commandID);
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

  const nonce = event.data.nonce;
  async function replyToPing() {
    let protocol: unknown;
    try {
      protocol = await chrome.runtime.sendMessage({ type: hhExtensionPing });
    } catch {
      // После обновления расширения контекст старого скрипта мог исчезнуть.
    }
    window.postMessage({
      type: hhExtensionPong,
      nonce,
      ...(typeof protocol === 'number' ? { protocol } : { runtimeUnavailable: true }),
    }, hhExtensionDevOrigin);
  }
  void replyToPing();
});

// Номер временной вкладки остаётся внутри расширения.
let reader:number|undefined;
let batch='';
async function importResponses(event:MessageEvent){
 if(event.origin!==hhExtensionDevOrigin||event.source!==window||window.top!==window||event.data?.type!=='itmap-import-hh')return;
 const {nonce,vacancy,requestID}=event.data;
 if(typeof nonce!=='string'||nonce.length!==36||typeof requestID!=='string')return;
 if(vacancy && (nonce!==batch||!reader))return;
 if(!vacancy)batch=nonce;
 const result=await chrome.runtime.sendMessage({type:'itmap-responses',reader,vacancyID:vacancy,startPage:event.data.startPage}).catch(()=>null) as {reader?:number;data?:unknown}|null;
 if(batch!==nonce)return;
 if(!vacancy)reader=result?.reader;
 if(vacancy==='close')reader=undefined;
 window.postMessage({type:'itmap-import-hh-result',requestID,nonce,data:result?.data},hhExtensionDevOrigin);
}
