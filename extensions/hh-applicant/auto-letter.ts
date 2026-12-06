import { hhExtensionClaimApplication } from '../../shared/hh-extension-protocol';
import { hhExtensionApplicationResult, hhExtensionReserveLetter, hhExtensionTakeLetter, isHHExtensionLetter } from '../../shared/hh-extension-protocol';
import { canSendLetter, deliveredResume, letterChallenge, letterDialog, letterOpener, writeLetter } from './delivered-letter';
import { fillLetter } from './letter';
import { inspectVacancy, vacancyID } from './vacancy';

declare const chrome: {
  runtime: {
    sendMessage(message: unknown): Promise<unknown>;
  };
};

async function observeLetterForm() {
  const vacancy = vacancyID(location.href);
  if (!vacancy) return;
  const id: string = vacancy;
  const draft = await chrome.runtime.sendMessage({ type: hhExtensionTakeLetter }) as
    { vacancyID: string; letter?: string; apply?: boolean; sendLetter?: boolean; expiresAt: number } | null;
  if (!draft || draft.vacancyID !== id || !Number.isFinite(draft.expiresAt) || draft.expiresAt <= Date.now()) return;
  if (draft.apply === true) {
    if (inspectVacancy(id, false) !== 'ready' || deliveredResume()) return;
    const authorized = await chrome.runtime.sendMessage({ type: hhExtensionClaimApplication });
    if (authorized !== true) return;
    const observed = draft.sendLetter && deliveredResume() ? 'no_button' : inspectVacancy(id, false, true);
    void chrome.runtime.sendMessage({
      type: hhExtensionApplicationResult,
      result: observed === 'clicked' ? 'clicked' : 'blocked',
    }).catch(() => {});
    if (observed !== 'clicked' && draft.sendLetter) {
      await chrome.runtime.sendMessage({ type: hhExtensionReserveLetter });
      return;
    }
    if (!draft.sendLetter) return;
  }
  if (!isHHExtensionLetter(draft.letter)) return;
  if (draft.sendLetter) {
    sendAfterDelivery(id, draft.letter, draft.expiresAt);
    return;
  }

  const { letter, expiresAt } = draft;
  let expanded = false;
  const observer = new MutationObserver(check);
  const timeout = window.setTimeout(stop, expiresAt - Date.now());

  function stop() {
    observer.disconnect();
    window.clearTimeout(timeout);
    window.removeEventListener('pagehide', stop);
  }

  function check() {
    if (Date.now() >= expiresAt) {
      stop();
      return;
    }
    const result = fillLetter(id, letter, !expanded);
    if (result === 'expanded') {
      expanded = true;
      // Кнопка может добавить поле синхронно или после перерисовки.
      check();
    } else if (result !== 'waiting') {
      stop();
    }
  }

  window.addEventListener('pagehide', stop, { once: true });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true });
  check();
}
function sendAfterDelivery(id: string, letter: string, expiresAt: number) {
  let stopped = false;
  let opened = false;
  let writtenField: HTMLTextAreaElement | undefined;
  const valid = () => vacancyID(location.href) === id && Date.now() < expiresAt && !letterChallenge();
  const observer = new MutationObserver(check);
  const timeout = window.setTimeout(stop, expiresAt - Date.now());

  function stop() {
    stopped = true;
    observer.disconnect();
    window.clearTimeout(timeout);
    window.removeEventListener('pagehide', stop);
  }

  function check() {
    if (stopped || !valid()) {
      stop();
      return;
    }
    if (!deliveredResume()) return;
    if (!opened) {
      const opener = letterOpener();
      if (!opener) return;
      opened = true;
      opener.click();
    }
    const form = letterDialog();
    if (!form) return;
    if (!writtenField) {
      if (!writeLetter(form.field, letter)) {
        stop();
        return;
      }
      writtenField = form.field;
    }
    if (form.field !== writtenField || form.field.value !== letter) {
      stop();
      return;
    }
    if (!canSendLetter(form.send)) return;
    observer.disconnect();
    void chrome.runtime.sendMessage({ type: hhExtensionReserveLetter }).then((reserved) => {
      const current = letterDialog();
      if (reserved === true && !stopped && valid() && deliveredResume() && current && current.field === writtenField &&
          current.field.value === letter && canSendLetter(current.send)) current.send.click();
    }).catch(() => {}).finally(stop);
  }

  window.addEventListener('pagehide', stop, { once: true });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true });
  check();
}

void observeLetterForm().catch(() => {});
