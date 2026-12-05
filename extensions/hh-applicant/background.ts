import {
  hhExtensionDevOrigin,
  hhExtensionOpenVacancy,
  hhExtensionOpenWithLetter,
  hhExtensionTakeLetter,
  hhExtensionStartApplication,
  isHHExtensionLetter,
  isHHVacancyID,
} from '../../shared/hh-extension-protocol';
import { vacancyID } from './vacancy';

type Draft = { vacancyID: string; letter?: string; apply?: true; expiresAt: number };

declare const chrome: {
  tabs: {
    create(options: { url: string; active?: boolean }): Promise<{ id?: number }>;
    update(id: number, options: { url: string; active: boolean }): Promise<unknown>;
    remove(id: number): Promise<void>;
    onRemoved: { addListener(listener: (id: number) => void): void };
  };
  storage: {
    session: {
      get(key: string): Promise<Record<string, Draft | undefined>>;
      set(value: Record<string, Draft>): Promise<void>;
      remove(key: string): Promise<void>;
    };
  };
  runtime: {
    onMessage: {
      addListener(listener: (
        message: { type?: unknown; vacancyID?: unknown; letter?: unknown } | null,
        sender: { origin?: string; url?: string; frameId?: number; tab?: { id?: number } },
        respond: (result: boolean | Draft | null) => void,
      ) => true | undefined): void;
    };
  };
};

// Держим письмо только в памяти расширения. При перезапуске service worker
// оно остаётся доступно через storage.session, но не сохраняется на диск.
const keyForTab = (id: number) => 'hh-letter:' + id;
const pendingReads = new Set<number>();
chrome.tabs.onRemoved.addListener((id) => void chrome.storage.session.remove(keyForTab(id)).catch(() => {}));

async function openWithDraft(id: string, draft: Pick<Draft, 'letter' | 'apply'>) {
  const tab = await chrome.tabs.create({ url: 'about:blank', active: false });
  if (tab.id == null) return false;
  const key = keyForTab(tab.id);
  try {
    await chrome.storage.session.set({ [key]: { vacancyID: id, ...draft, expiresAt: Date.now() + 5 * 60_000 } });
    await chrome.tabs.update(tab.id, { url: 'https://hh.ru/vacancy/' + id, active: true });
    return true;
  } catch {
    await Promise.allSettled([chrome.storage.session.remove(key), chrome.tabs.remove(tab.id)]);
    return false;
  }
}

async function takeLetter(tabID: number, id: string) {
  if (pendingReads.has(tabID)) return null;
  pendingReads.add(tabID);
  try {
    const key = keyForTab(tabID);
    const draft = (await chrome.storage.session.get(key))[key];
    if (!draft) return null;
    await chrome.storage.session.remove(key);
    return draft.vacancyID === id && draft.expiresAt > Date.now() ? draft : null;
  } finally {
    pendingReads.delete(tabID);
  }
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.frameId !== 0 || sender.tab?.id == null) return;
  if (message?.type === hhExtensionTakeLetter) {
    const id = vacancyID(sender.url ?? '');
    if (sender.origin !== 'https://hh.ru' || id === null) return;
    void takeLetter(sender.tab.id, id).then(respond, () => respond(null));
    return true;
  }

  if (sender.origin !== hhExtensionDevOrigin || !isHHVacancyID(message?.vacancyID)) return;
  if (message.type === hhExtensionOpenWithLetter && isHHExtensionLetter(message.letter)) {
    void openWithDraft(message.vacancyID, { letter: message.letter }).then(respond, () => respond(false));
    return true;
  }
  if (message.type === hhExtensionStartApplication) {
    void openWithDraft(message.vacancyID, { apply: true }).then(respond, () => respond(false));
    return true;
  }
  if (message.type === hhExtensionOpenVacancy) {
    void chrome.tabs.create({ url: 'https://hh.ru/vacancy/' + message.vacancyID })
      .then(() => respond(true), () => respond(false));
    return true;
  }
});
