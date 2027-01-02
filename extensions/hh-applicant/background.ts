import { hhExtensionClaimApplication } from '../../shared/hh-extension-protocol';
import {
  hhExtensionDevOrigin,
  hhExtensionDraftQuestions,
  hhExtensionPing,
  hhExtensionProtocol,
  hhExtensionTrace,
  isHHTraceStage,
  hhExtensionApplicationResult,
  isHHCommandID,
  isHHBrowserResult,
  hhExtensionOpenVacancy,
  hhExtensionOpenWithLetter,
  hhExtensionTakeLetter,
  hhExtensionStartApplication,
  hhExtensionStartWithLetter,
  hhExtensionReserveLetter,
  isHHExtensionLetter,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';
import { diagnosticsKey, isQuestionFillStage, questionFillReport, questionFillStages, reserveQuestionSubmit, type DiagnosticEvent } from './diagnostics';
import { responseVacancyID, vacancyID } from './vacancy';

type Draft = { vacancyID: string; letter?: string; apply?: true; sendLetter?: true; expiresAt: number };
type Receipt = { vacancyID: string; commandID: string; source: number; expiresAt: number; claimed?: true; questionsRequested?: true; questionnaireReserved?: true; withLetter?: true };
type Stored = Draft | Receipt;

declare const chrome: {
  tabs: {
    create(options: { url: string; active?: boolean }): Promise<{ id?: number }>;
    update(id: number, options: { url: string; active: boolean }): Promise<unknown>;
    sendMessage(id: number, message: unknown, options: { frameId: number }): Promise<unknown>;
    remove(id: number): Promise<void>;
    onRemoved: { addListener(listener: (id: number) => void): void };
  };
  storage: {
    local: {
      get(key: string): Promise<Record<string, DiagnosticEvent[] | undefined>>;
      set(value: Record<string, DiagnosticEvent[]>): Promise<void>;
    };
    session: {
      get(key: string): Promise<Record<string, Stored | undefined>>;
      set(value: Record<string, Stored>): Promise<void>;
      remove(key: string): Promise<void>;
    };
  };
  runtime: {
    getManifest(): { version: string };
    onMessage: {
      addListener(listener: (
        message: { startPage?: number; reader?: number; type?: unknown; vacancyID?: unknown; letter?: unknown; commandID?: unknown; result?: unknown; stage?: unknown; questions?: unknown; stages?: unknown; withLetter?: unknown } | null,
        sender: { origin?: string; url?: string; frameId?: number; tab?: { id?: number } },
        respond: (result: unknown) => void,
      ) => true | undefined): void;
    };
  };
};

// Держим письмо только в памяти расширения. При перезапуске service worker
// оно остаётся доступно через storage.session, но не сохраняется на диск.
const keyForTab = (id: number) => 'hh-letter:' + id;
const receiptKey = (id: number) => 'hh-receipt:' + id;
const pendingReads = new Set<number>();
const pendingQuestionRequests = new Set<number>();
chrome.tabs.onRemoved.addListener((id) => {
  void Promise.allSettled([chrome.storage.session.remove(keyForTab(id)), chrome.storage.session.remove(receiptKey(id))]);
});

let diagnosticWrites = Promise.resolve();

function recordDiagnostic(stage: string, commandId?: string) {
  const at = new Date().toISOString();
  diagnosticWrites = diagnosticWrites.then(async () => {
    const log = await chrome.storage.local.get(diagnosticsKey);
    const version = chrome.runtime.getManifest().version;
    const events = log[diagnosticsKey] ?? [];
    await chrome.storage.local.set({
      [diagnosticsKey]: [...events.slice(-199), { at, version, stage, commandId }],
    });
  }).catch(() => {
    // Ошибка локального журнала не влияет на отклик.
  });
}

async function reportOpenStage(vacancy: string, receipt: Pick<Receipt, 'commandID' | 'source'>, stage: string) {
  recordDiagnostic(stage, receipt.commandID);
  try {
    await chrome.tabs.sendMessage(receipt.source, {
      type: hhExtensionTrace, vacancyID: vacancy, commandID: receipt.commandID, stage,
    }, { frameId: 0 });
  } catch {
    // Исходная вкладка могла закрыться. Диагностика не влияет на открытие HH.
  }
}

async function openWithDraft(id: string, draft: Pick<Draft, 'letter' | 'apply' | 'sendLetter'>, receipt?: Pick<Receipt, 'commandID' | 'source'>) {
  if (receipt) void reportOpenStage(id, receipt, 'worker_received');
  let failureStage = 'worker_tab_create_failed';
  let tabID: number | undefined;
  try {
    tabID = (await chrome.tabs.create({ url: 'about:blank', active: false })).id;
    if (tabID == null) {
      if (receipt) void reportOpenStage(id, receipt, failureStage);
      return false;
    }
    failureStage = 'worker_draft_store_failed';
    const expiresAt = Date.now() + 5 * 60_000;
    await chrome.storage.session.set({
      [keyForTab(tabID)]: { vacancyID: id, ...draft, expiresAt },
      ...(receipt ? { [receiptKey(tabID)]: { vacancyID: id, ...receipt, expiresAt, withLetter: draft.sendLetter } } : {}),
    });
    failureStage = 'worker_tab_navigate_failed';
    await chrome.tabs.update(tabID, { url: 'https://hh.ru/vacancy/' + id, active: true });
    return true;
  } catch {
    if (receipt) void reportOpenStage(id, receipt, failureStage);
    if (tabID != null) {
      await Promise.allSettled([
        chrome.storage.session.remove(keyForTab(tabID)),
        chrome.storage.session.remove(receiptKey(tabID)),
        chrome.tabs.remove(tabID),
      ]);
    }
    return false;
  }
}

async function takeLetter(tabID: number, id: string) {
  if (pendingReads.has(tabID)) return null;
  pendingReads.add(tabID);
  try {
    const key = keyForTab(tabID);
    const draft = (await chrome.storage.session.get(key))[key];
    if (!draft || 'commandID' in draft) return null;
    if (draft.vacancyID !== id || draft.expiresAt <= Date.now()) {
      await chrome.storage.session.remove(key);
      return null;
    }
    if (!draft.sendLetter) await chrome.storage.session.remove(key);
    return draft;
  } finally {
    pendingReads.delete(tabID);
  }
}

async function reserveLetter(tabID: number, vacancy: string) {
  if (pendingReads.has(tabID)) return false;
  pendingReads.add(tabID);
  try {
    const key = keyForTab(tabID);
    const draft = (await chrome.storage.session.get(key))[key];
    if (!draft || 'commandID' in draft || !draft.sendLetter || draft.apply ||
        draft.vacancyID !== vacancy || draft.expiresAt <= Date.now()) return false;
    await chrome.storage.session.remove(key);
    return true;
  } finally {
    pendingReads.delete(tabID);
  }
}

async function reserveQuestionnaire(tabID: number, id: string, withLetter: boolean) {
  if (pendingReads.has(tabID)) return false;
  pendingReads.add(tabID);
  try {
    const key = receiptKey(tabID);
    const receipt = (await chrome.storage.session.get(key))[key];
    if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== id ||
        !receipt.claimed || !receipt.questionsRequested || receipt.questionnaireReserved ||
        receipt.expiresAt <= Date.now() || Boolean(receipt.withLetter) !== withLetter) return false;
    if (withLetter) {
      const draftKey = keyForTab(tabID);
      const draft = (await chrome.storage.session.get(draftKey))[draftKey];
      if (!draft || 'commandID' in draft || draft.vacancyID !== id ||
          draft.expiresAt <= Date.now() || !draft.sendLetter || draft.apply) return false;
      await chrome.storage.session.remove(draftKey);
    }
    await chrome.storage.session.set({ [key]: { ...receipt, questionnaireReserved: true } });
    return true;
  } finally {
    pendingReads.delete(tabID);
  }
}

async function claimApplication(tabID: number, vacancy: string) {
  const key = receiptKey(tabID);
  const receipt = (await chrome.storage.session.get(key))[key];
  if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== vacancy || receipt.expiresAt <= Date.now()) return false;
  const authorized = await chrome.tabs.sendMessage(receipt.source, {
    type: hhExtensionClaimApplication,
    vacancyID: vacancy,
    commandID: receipt.commandID,
  }, { frameId: 0 });
  if (authorized !== true) return false;
  await chrome.storage.session.set({ [key]: { ...receipt, claimed: true } });
  const draft = (await chrome.storage.session.get(keyForTab(tabID)))[keyForTab(tabID)];
  if (draft && !('commandID' in draft) && draft.sendLetter && draft.apply) {
    const { apply: _apply, ...continuation } = draft;
    await chrome.storage.session.set({ [keyForTab(tabID)]: continuation });
  }
  return true;
}

async function reportResult(tabID: number, vacancy: string, result: 'clicked' | 'blocked' | 'vacancy_unavailable') {
  const key = receiptKey(tabID);
  const receipt = (await chrome.storage.session.get(key))[key];
  if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== vacancy || receipt.expiresAt <= Date.now()) return false;
  if (result === 'vacancy_unavailable') await chrome.storage.session.remove(keyForTab(tabID));
  const saved = await chrome.tabs.sendMessage(receipt.source, {
    type: hhExtensionApplicationResult,
    vacancyID: vacancy,
    commandID: receipt.commandID,
    result,
  }, { frameId: 0 });
  return saved === true;
}

async function draftApplicationQuestions(tabID: number, vacancy: string, questions: string[]) {
  if (pendingQuestionRequests.has(tabID)) return null;
  pendingQuestionRequests.add(tabID);
  try {
    const key = receiptKey(tabID);
    const receipt = (await chrome.storage.session.get(key))[key];
    if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== vacancy ||
        receipt.expiresAt <= Date.now() || !receipt.claimed || receipt.questionsRequested) return null;
    await chrome.storage.session.set({ [key]: { ...receipt, questionsRequested: true } });
    recordDiagnostic('auto_questions_requested', receipt.commandID);
    const reply = await chrome.tabs.sendMessage(receipt.source, {
      type: hhExtensionDraftQuestions, questions, vacancyID: vacancy,
    }, { frameId: 0 }).catch(() => null) as { answers?: unknown } | null;
    recordDiagnostic(Array.isArray(reply?.answers) ? 'auto_questions_received' : 'auto_questions_failed', receipt.commandID);
    return reply;
  } finally {
    pendingQuestionRequests.delete(tabID);
  }
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.frameId !== 0 || sender.tab?.id == null) return;
  if (message?.type === 'itmap-responses' && sender.origin === hhExtensionDevOrigin) {
    const startPage=message.startPage??1;
    if(!Number.isInteger(startPage)||startPage<1||startPage>10000)return;
    const vacancy = message.vacancyID;
    if (vacancy !== undefined && vacancy !== 'close' && !isHHVacancyID(vacancy)) return;
    void (async () => {
      const reader = vacancy ? message.reader : (await chrome.tabs.create({url: 'about:blank',active:false})).id;
      if (!reader) throw Error();
      if (!vacancy) {
        const url=new URL('https://hh.ru/applicant/negotiations');
        if(startPage>1)url.searchParams.set('page',String(startPage-1));
        await chrome.tabs.update(reader,{url:url.href,active:false});
      }
      for(let i=0;i<30;i++){
        try {
          const data=await chrome.tabs.sendMessage(reader,{type:'itmap-read-hh',vacancy},{frameId:0});
          return {reader,data};
        } catch {
          if(vacancy)break;
          await new Promise(resolve=>setTimeout(resolve,400));
        }
      }
      throw Error();
    })().then(respond,()=>respond({error:true}));
    return true;
  }
  if (message?.type === hhExtensionPing) {
    if (sender.origin === hhExtensionDevOrigin) {
      recordDiagnostic('worker_ping_received');
      respond(hhExtensionProtocol);
    }
    return;
  }
  if (message?.type === questionFillReport) {
    const url = sender.url ?? '';
    const id = responseVacancyID(url) ?? vacancyID(url);
    if (sender.origin !== 'https://hh.ru' || id === null || !Array.isArray(message.stages) ||
        message.stages.length > questionFillStages.length || !message.stages.every(isQuestionFillStage)) return;
    const stages = new Set<string>(message.stages);
    const key = receiptKey(sender.tab.id);
    void chrome.storage.session.get(key).then((stored) => {
      const receipt = stored[key];
      if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== id ||
          !receipt.claimed || receipt.expiresAt <= Date.now()) return false;
      for (const stage of stages) recordDiagnostic(stage, receipt.commandID);
      return true;
    }).then(respond, () => respond(false));
    return true;
  }
  if (message?.type === hhExtensionDraftQuestions) {
    const url = sender.url ?? '';
    const id = responseVacancyID(url) ?? vacancyID(url);
    if (sender.origin !== 'https://hh.ru' || id === null ||
        !Array.isArray(message.questions) || message.questions.length < 1 || message.questions.length > 20 ||
        !message.questions.every((question) => typeof question === 'string' && Array.from(question).length <= 10000 && question.trim())) return;
    void draftApplicationQuestions(sender.tab.id, id, message.questions).then(respond, () => respond(null));
    return true;
  }
  if (message?.type === reserveQuestionSubmit) {
    const id = responseVacancyID(sender.url ?? '');
    if (sender.origin !== 'https://hh.ru' || id === null || typeof message.withLetter !== 'boolean') return;
    void reserveQuestionnaire(sender.tab.id, id, message.withLetter).then(respond, () => respond(false));
    return true;
  }
  if (message?.type === hhExtensionTrace && isHHTraceStage(message.stage)) {
    const id = vacancyID(sender.url ?? '');
    if (sender.origin !== 'https://hh.ru' || id === null) return;
    const tabID = sender.tab.id;
    const stage = message.stage;
    void chrome.storage.session.get(receiptKey(tabID)).then((stored) => {
      const receipt = stored[receiptKey(tabID)];
      if (!receipt || !('commandID' in receipt) || receipt.vacancyID !== id || receipt.expiresAt <= Date.now()) return false;
      recordDiagnostic(stage, receipt.commandID);
      return chrome.tabs.sendMessage(receipt.source, {
        type: hhExtensionTrace, vacancyID: id, commandID: receipt.commandID, stage,
      }, { frameId: 0 });
    }).then((result) => respond(result === true), () => respond(false));
    return true;
  }
  if (message?.type === hhExtensionClaimApplication) {
    const id = vacancyID(sender.url ?? '');
    if (sender.origin !== 'https://hh.ru' || id === null) return;
    void claimApplication(sender.tab.id, id).then(respond, () => respond(false));
    return true;
  }
  if (message?.type === hhExtensionApplicationResult && isHHBrowserResult(message.result)) {
    const id = vacancyID(sender.url ?? '');
    if (sender.origin !== 'https://hh.ru' || id === null) return;
    void reportResult(sender.tab.id, id, message.result).then(respond, () => respond(false));
    return true;
  }
  if (message?.type === hhExtensionTakeLetter || message?.type === hhExtensionReserveLetter) {
    const url = sender.url ?? '';
    const id = vacancyID(url) ?? (message.type === hhExtensionTakeLetter ? responseVacancyID(url) : null);
    if (sender.origin !== 'https://hh.ru' || id === null) return;
    const read = message.type === hhExtensionReserveLetter ? reserveLetter : takeLetter;
    void read(sender.tab.id, id).then(respond, () => respond(null));
    return true;
  }

  if (sender.origin !== hhExtensionDevOrigin || !isHHVacancyID(message?.vacancyID)) return;
  if (message.type === hhExtensionOpenWithLetter && isHHExtensionLetter(message.letter)) {
    void openWithDraft(message.vacancyID, { letter: message.letter }).then(respond, () => respond(false));
    return true;
  }
  if (message.type === hhExtensionStartWithLetter && isHHCommandID(message.commandID) && isHHExtensionLetter(message.letter)) {
    void openWithDraft(message.vacancyID, { apply: true, sendLetter: true, letter: message.letter },
      { commandID: message.commandID, source: sender.tab.id }).then(respond, () => respond(false));
    return true;
  }
  if (message.type === hhExtensionStartApplication && isHHCommandID(message.commandID)) {
    void openWithDraft(message.vacancyID, { apply: true }, { commandID: message.commandID, source: sender.tab.id }).then(respond, () => respond(false));
    return true;
  }
  if (message.type === hhExtensionOpenVacancy) {
    void chrome.tabs.create({ url: 'https://hh.ru/vacancy/' + message.vacancyID })
      .then(() => respond(true), () => respond(false));
    return true;
  }
});
