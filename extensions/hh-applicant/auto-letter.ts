import { hhExtensionApplicationResult, hhExtensionTakeLetter, isHHExtensionLetter } from '../../shared/hh-extension-protocol';
import { fillLetter } from './letter';
import { inspectVacancy, vacancyID } from './vacancy';

declare const chrome: {
  runtime: {
    sendMessage(message: unknown): Promise<{ vacancyID: string; letter?: string; apply?: boolean; expiresAt: number } | null>;
  };
};

async function observeLetterForm() {
  const vacancy = vacancyID(location.href);
  if (!vacancy) return;
  const id: string = vacancy;
  const draft = await chrome.runtime.sendMessage({ type: hhExtensionTakeLetter });
  if (!draft || draft.vacancyID !== id || !Number.isFinite(draft.expiresAt) || draft.expiresAt <= Date.now()) return;
  if (draft.apply === true) {
    const observed = inspectVacancy(id, false, true);
    await chrome.runtime.sendMessage({
      type: hhExtensionApplicationResult,
      result: observed === 'clicked' ? 'clicked' : 'blocked',
    });
    return;
  }
  if (!isHHExtensionLetter(draft.letter)) return;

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
void observeLetterForm().catch(() => {});
