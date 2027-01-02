import { hhExtensionDraftQuestions, hhExtensionTrace } from '../../shared/hh-extension-protocol';
import { hhExtensionClaimApplication } from '../../shared/hh-extension-protocol';
import { hhExtensionApplicationResult, hhExtensionReserveLetter, hhExtensionTakeLetter, isHHExtensionLetter } from '../../shared/hh-extension-protocol';
import { applicationLetterDialog, canSendLetter, deliveredResume, letterChallenge, letterDialog, letterOpener, writeLetter } from './delivered-letter';
import { fillLetter } from './letter';
import { recordQuestionnaire, isQuestionFillStage, questionFillReport, reserveQuestionSubmit } from './diagnostics';
import { questionnaire, type QuestionDraft } from './questions';
import { inspectVacancy, responseVacancyID, vacancyID } from './vacancy';

declare const chrome: {
  runtime: {
    sendMessage(message: unknown): Promise<unknown>;
  };
};

function trace(stage: string) {
  console.info('[IT Map HH]', stage);
  void chrome.runtime.sendMessage({ type: hhExtensionTrace, stage }).catch(() => {});
}

async function waitForApply(id: string, expiresAt: number) {
  const deadline = Math.min(expiresAt, Date.now() + 12_000);
  let active = true;
  const stop = () => { active = false; };
  window.addEventListener('pagehide', stop, { once: true });
  try {
    while (active && Date.now() < deadline) {
      const state = inspectVacancy(id, false);
      if (state !== 'vacancy_unavailable' && deliveredResume()) return 'already_delivered';
      if (state === 'ready' || state === 'vacancy_unavailable' || state === 'login' || state === 'challenge' || state === 'wrong_page') {
        return state;
      }
      await new Promise((resolve) => window.setTimeout(resolve, 250));
    }
    return active ? inspectVacancy(id, false) : 'wrong_page';
  } finally {
    window.removeEventListener('pagehide', stop);
  }
}

async function fillApplicationQuestions(id: string, submitResponse = false) {
  const deadline = Date.now() + 12_000;
  let active = true;
  const stop = () => { active = false; };
  window.addEventListener('pagehide', stop, { once: true });
  let lastScan: ReturnType<typeof questionnaire> | undefined;
  const stages = new Set<string>();
  const collectStage = (stage: string) => { if (isQuestionFillStage(stage)) stages.add(stage); };
  const report = () => chrome.runtime.sendMessage({ type: questionFillReport, stages: [...stages] });
  try {
    while (active && Date.now() < deadline) {
      stages.clear();
      const scan = questionnaire(id, undefined, undefined, true, collectStage);
      lastScan = scan;
      const { questions } = scan;
      if (!questions.length && scan.issues.some(item => item.reason === 'question_too_long')) {
        await recordQuestionnaire(scan);
        await report();
        return;
      }
      if (questions.length) {
        const reply = await chrome.runtime.sendMessage({ type: hhExtensionDraftQuestions, questions }) as
          { answers?: QuestionDraft[]; model?: string } | null;
        if (active && Array.isArray(reply?.answers)) {
          const result = questionnaire(id, questions, reply.answers, false, collectStage);
          const { filled, manual } = result;
          await recordQuestionnaire(result, reply.model, stages.has('questions_changed') ? 'questions_changed' : undefined);
          if (filled > 0) stages.add('auto_questions_filled');
          if (submitResponse && (filled !== questions.length || manual)) stages.add('questionnaire_submit_not_ready');
          await report().catch(() => {});
          if (submitResponse && filled === questions.length && !manual && active) {
            const stage = await submitQuestionnaire(id, questions, reply.answers, () => active);
            await chrome.runtime.sendMessage({ type: questionFillReport, stages: [stage] });
          }
        } else {
          await recordQuestionnaire(scan, reply?.model, 'draft_failed');
        }
        return;
      }
      await new Promise((resolve) => window.setTimeout(resolve, 300));
    }
    // На карточке анкета появляется лишь у части вакансий.
    if (active && responseVacancyID(location.href) === id) {
      if (lastScan) await recordQuestionnaire(lastScan);
      stages.add('auto_questions_no_supported_fields');
      await report();
    }
  } finally {
    window.removeEventListener('pagehide', stop);
  }
}

async function submitQuestionnaire(id: string, questions: string[], answers: QuestionDraft[], active: () => boolean) {
  const draft = await chrome.runtime.sendMessage({ type: hhExtensionTakeLetter }) as
    { letter?: string; sendLetter?: boolean; expiresAt: number } | null;
  const letter = draft?.sendLetter ? draft.letter : undefined;
  const deadline = Math.min(draft?.expiresAt ?? Infinity, Date.now() + 4_000);
  const valid = () => active() && Date.now() < deadline && responseVacancyID(location.href) === id;
  const letterSelector = 'textarea[name="letter"],textarea[data-qa="vacancy-response-popup-form-letter-input"],' +
    'textarea[placeholder="Сопроводительное письмо" i],textarea[aria-label="Сопроводительное письмо" i]';
  let expanded = false;
  let written = false;

  function readForm() {
    let form: HTMLFormElement | undefined;
    if (valid()) questionnaire(id, questions, answers, true, undefined, (ready) => { form = ready; });
    return form;
  }

  function letterFields(form: HTMLFormElement) {
    return Array.from(form.querySelectorAll<HTMLTextAreaElement>(letterSelector)).filter((field) => field.getClientRects().length > 0);
  }

  function submitButton(form: HTMLFormElement | undefined) {
    if (!form?.matches(':valid')) return;
    const buttons = Array.from(form.querySelectorAll<HTMLButtonElement>('button[type="submit"][data-qa="vacancy-response-submit-popup"]'))
      .filter((button) => button.form === form && button.getClientRects().length > 0 &&
        button.textContent?.trim().replace(/\s+/g, ' ') === 'Откликнуться');
    if (buttons.length !== 1 || !canSendLetter(buttons[0])) return;
    const fields = letterFields(form);
    if (letter ? !written || fields.length !== 1 || fields[0].value !== letter : fields.some((field) => field.value)) return;
    return buttons[0];
  }

  if (draft?.sendLetter && !isHHExtensionLetter(letter)) return 'questionnaire_submit_not_ready';
  while (valid()) {
    const form = readForm();
    if (letter && form && !written) {
      const fields = letterFields(form);
      if (fields.length === 1 && !fields[0].readOnly && !fields[0].matches(':disabled,[aria-disabled="true"]')) {
        if (!writeLetter(fields[0], letter)) return 'questionnaire_submit_not_ready';
        written = true;
      } else if (fields.length === 0 && !expanded) {
        const toggles = Array.from(form.querySelectorAll<HTMLElement>('[data-qa="vacancy-response-letter-toggle"]'))
          .filter((toggle) => toggle.getClientRects().length > 0 && !toggle.matches(':disabled,[aria-disabled="true"]'));
        if (toggles.length === 1) {
          expanded = true;
          toggles[0].click();
        }
      }
    }
    if (submitButton(form)) {
      const reserved = await chrome.runtime.sendMessage({ type: reserveQuestionSubmit, withLetter: Boolean(letter) });
      if (reserved !== true) return 'questionnaire_submit_denied';
      const current = submitButton(readForm());
      if (!current) break;
      current.click();
      return 'questionnaire_submit_clicked';
    }
    await new Promise((resolve) => window.setTimeout(resolve, 150));
  }
  return 'questionnaire_submit_not_ready';
}

async function observeLetterForm() {
  const vacancy = vacancyID(location.href);
  if (!vacancy) return;
  const id: string = vacancy;
  const draft = await chrome.runtime.sendMessage({ type: hhExtensionTakeLetter }) as
    { vacancyID: string; letter?: string; apply?: boolean; sendLetter?: boolean; expiresAt: number } | null;
  if (!draft || draft.vacancyID !== id || !Number.isFinite(draft.expiresAt) || draft.expiresAt <= Date.now()) return;
  if (draft.apply === true) {
    trace('hh_script_ready');
    const state = await waitForApply(id, draft.expiresAt);
    if (state === 'vacancy_unavailable') {
      trace('vacancy_unavailable');
      await chrome.runtime.sendMessage({ type: hhExtensionApplicationResult, result: 'vacancy_unavailable' });
      return;
    }
    if (state === 'already_delivered') {
      trace('already_delivered');
      return;
    }
    if (state !== 'ready' || draft.expiresAt <= Date.now()) {
      trace(state === 'login' ? 'login_required' : state === 'challenge' ? 'challenge' : 'button_missing');
      return;
    }
    trace('ready_to_click');
    const authorized = await chrome.runtime.sendMessage({ type: hhExtensionClaimApplication });
    trace(authorized === true ? 'claim_accepted' : 'claim_denied');
    if (authorized !== true || draft.expiresAt <= Date.now()) return;
    const observed = deliveredResume() ? 'no_button' : inspectVacancy(id, false, true);
    trace(observed === 'clicked' ? 'clicked' : 'action_blocked');
    if (observed === 'clicked') void fillApplicationQuestions(id).catch(() => {});
    void chrome.runtime.sendMessage({
      type: hhExtensionApplicationResult,
      result: observed === 'clicked' ? 'clicked' : 'blocked',
    }).catch(() => {});
    if (observed !== 'clicked' && draft.sendLetter) {
      await chrome.runtime.sendMessage({ type: hhExtensionReserveLetter });
      return;
    }
    if (!draft.sendLetter) {
      if (observed === 'clicked') observeBasicDelivery(id, draft.expiresAt);
      return;
    }
  }
  if (!isHHExtensionLetter(draft.letter)) return;
  if (draft.sendLetter) {
    sendApplicationLetter(id, draft.letter, draft.expiresAt);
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
function observeBasicDelivery(id: string, expiresAt: number) {
  const deadline = Math.min(expiresAt, Date.now() + 12_000);
  const observer = new MutationObserver(check);
  const timeout = window.setTimeout(stop, deadline - Date.now());

  function stop() {
    observer.disconnect();
    window.clearTimeout(timeout);
    window.removeEventListener('pagehide', stop);
  }

  function check() {
    if (Date.now() >= deadline || vacancyID(location.href) !== id || letterChallenge()) {
      stop();
      return;
    }
    if (deliveredResume()) {
      stop();
      trace('resume_delivered');
    }
  }

  window.addEventListener('pagehide', stop, { once: true });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true });
  check();
}

function sendApplicationLetter(id: string, letter: string, expiresAt: number) {
  let stopped = false;
  let opened = false;
  let deliverySeen = false;
  let writtenField: HTMLTextAreaElement | undefined;
  let writtenBeforeDelivery = false;
  const valid = () => vacancyID(location.href) === id && Date.now() < expiresAt && !letterChallenge() &&
    inspectVacancy(id, false) !== 'vacancy_unavailable';
  const observer = new MutationObserver(check);
  const timeout = window.setTimeout(() => { trace("letter_timeout"); stop(); }, expiresAt - Date.now());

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
    const delivered = deliveredResume();
    if (delivered) {
      if (!deliverySeen) {
        deliverySeen = true;
        trace('resume_delivered');
      }
      if (!opened) {
        const opener = letterOpener();
        if (!opener) return;
        opened = true;
        trace('letter_opener_clicked');
        opener.click();
      }
    }
    const form = delivered ? letterDialog() : applicationLetterDialog();
    if (!form) return;
    if (!writtenField) {
      writtenBeforeDelivery = !delivered;
      if (writtenBeforeDelivery) trace('application_letter_dialog');
      if (!writeLetter(form.field, letter)) {
        trace('letter_stopped');
        stop();
        return;
      }
      writtenField = form.field;
      trace('letter_filled');
    }
    if (form.field !== writtenField || form.field.value !== letter) {
      stop();
      return;
    }
    if (!canSendLetter(form.send)) return;
    observer.disconnect();
    void chrome.runtime.sendMessage({ type: hhExtensionReserveLetter }).then((reserved) => {
      const deliveredNow = deliveredResume();
      const current = writtenBeforeDelivery ? applicationLetterDialog() : letterDialog();
      if (reserved === true && !stopped && valid() && deliveredNow !== writtenBeforeDelivery &&
          current && current.field === writtenField &&
          current.field.value === letter && canSendLetter(current.send)) {
        trace(writtenBeforeDelivery ? 'application_letter_submit_clicked' : 'letter_send_clicked');
        current.send.click();
      } else if (!stopped) {
        trace('letter_stopped');
      }
    }).catch(() => {}).finally(stop);
  }

  window.addEventListener('pagehide', stop, { once: true });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true });
  check();
}

if (window.top === window) {
  const responseID = responseVacancyID(location.href);
  if (responseID) void fillApplicationQuestions(responseID, true).catch(() => {});
  else void observeLetterForm().catch(() => {});
}
