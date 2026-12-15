import { responseDiagnostics, statuses } from './response-diagnostics';
import { recordQuestionnaire, questionnaireKey, diagnosticsKey, diagnosticsProbe, type DiagnosticEvent } from './diagnostics';
import { hhExtensionDevOrigin, hhExtensionDraftQuestions, hhExtensionProtocol } from '../../shared/hh-extension-protocol';
import { questionnaireSnapshot } from './questionnaire-snapshot';
import { questionnaire, type QuestionDraft } from './questions';
import { fillLetter, type LetterFillResult } from './letter';
import { inspectVacancy, isNegotiationsPage, responseVacancyID, vacancyID, type VacancyState } from './vacancy';

declare const chrome: {
  runtime: { getManifest(): { version: string } };
  storage: { local: { get(key: string): Promise<Record<string, DiagnosticEvent[] | undefined>> } };
  tabs: {
    query(query: {active?: boolean; currentWindow?: boolean; url?: string}): Promise<{id?: number; url?: string}[]>;
    sendMessage(id: number, message: { type: typeof diagnosticsProbe }, options: { frameId: number }): Promise<{ protocol?: number; runtimeUnavailable?: boolean } | null>;
    sendMessage(id: number, message: unknown, options: { frameId: number }): Promise<{ answers?: QuestionDraft[]; status?: number; model?: string } | null>;
  };
  scripting: {
    executeScript<Args extends unknown[], Result>(input: {
      target: {tabId: number; documentIds?: string[]};
      func: (...args: Args) => Result;
      args: Args;
    }): Promise<{result?: Result; documentId?: string}[]>;
  };
};

const status = document.querySelector<HTMLParagraphElement>('#status')!;
document.querySelector<HTMLSpanElement>('#version')!.textContent = 'Версия ' + chrome.runtime.getManifest().version;
const form = document.querySelector<HTMLFormElement>('#letter-form')!;
const letter = document.querySelector<HTMLTextAreaElement>('#letter-text')!;
const fill = document.querySelector<HTMLButtonElement>('#fill-letter')!;
const copyResponses = document.querySelector<HTMLButtonElement>('#copy-responses')!;
const snapshotAction = document.querySelector<HTMLButtonElement>('#download-questionnaire')!;
const questionsAction = document.querySelector<HTMLButtonElement>('#draft-questions')!;
type VacancyTab = { tabId: number; vacancyID: string };
let letterTarget: VacancyTab | undefined;
let questionTarget: VacancyTab | undefined;
const fillLabels: Record<LetterFillResult, string> = {
  filled: 'Текст вставлен. Проверьте форму на HH перед отправкой.',
  wrong_page: 'Вкладка изменилась. Откройте нужную вакансию и снова запустите расширение.',
  blocked: 'Завершите вход или проверку на HH.',
  field_unavailable: 'Не удалось вставить текст. Откройте форму письма на HH или вставьте текст вручную.',
  field_occupied: 'Поле уже содержит текст. Проверьте его на HH.',
  waiting: 'Сначала откройте поле сопроводительного письма на HH.',
  expanded: 'Поле письма открыто. Проверьте форму на HH.',
  empty: 'Вставьте текст письма в поле расширения.',
};
const labels: Record<VacancyState, string> = {
  clicked: 'Действие начато. Проверьте результат на HH.',
  vacancy_unavailable: 'HH сообщает, что вакансия недоступна или в архиве.',
  wrong_page: 'Откройте карточку вакансии на hh.ru и снова нажмите на значок расширения.',
  login: 'Завершите вход на HH и откройте расширение заново.',
  challenge: 'HH запросил дополнительную проверку. Завершите её на сайте HH.',
  ready: 'Кнопка отклика найдена. Проверьте, что открыт нужный аккаунт HH.',
  no_button: 'На открытой вакансии не найдена доступная кнопка отклика.',
  applicant_session: 'На странице откликов виден профиль соискателя. Проверьте в меню HH, что открыт нужный аккаунт.',
  history_visible: 'Страница «Мои отклики» открыта. Проверьте в меню HH, что это нужный аккаунт.',
  session_unverified: 'Расширение не смогло проверить профиль автоматически. Если видны ваши отклики, проверьте аккаунт в меню HH.',
  unverified: 'Не удалось проверить открытую вкладку. Обновите вакансию и откройте расширение снова.',
};

async function inspect() {
  try {
    const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
    snapshotAction.hidden = !tab?.url || new URL(tab.url).origin !== 'https://hh.ru';
    const id = vacancyID(tab?.url ?? '');
    const responseID = responseVacancyID(tab?.url ?? '');
    const questionID = id ?? responseID;
    questionTarget = tab?.id != null && questionID ? { tabId: tab.id, vacancyID: questionID } : undefined;
    questionsAction.hidden = !questionTarget;
    const history = isNegotiationsPage(tab?.url ?? '');
    copyResponses.hidden = !history;
    if (history) snapshotAction.hidden = true;
    const state = tab?.id != null && (id !== null || history)
      ? (await chrome.scripting.executeScript({target: {tabId: tab.id}, func: inspectVacancy, args: [id, false]}))[0]?.result
      : 'wrong_page';
    const result = state ?? 'unverified';
    status.textContent = responseID && questionTarget ? 'Анкета отклика открыта.' : labels[result];
    if (result === 'vacancy_unavailable') {
      questionTarget = undefined;
      questionsAction.hidden = true;
    }
    letterTarget = id !== null && !['wrong_page', 'vacancy_unavailable', 'login', 'challenge', 'unverified'].includes(result) ? questionTarget : undefined;
    form.hidden = !letterTarget;
  } catch {
    status.textContent = labels.unverified;
    form.hidden = true;
    letterTarget = undefined;

  }
}
form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (!letterTarget || fill.disabled) return;
  fill.disabled = true;
  try {
    const [{ result } = {}] = await chrome.scripting.executeScript({
      target: { tabId: letterTarget.tabId },
      func: fillLetter,
      args: [letterTarget.vacancyID, letter.value],
    });
    status.textContent = fillLabels[result ?? 'field_unavailable'];
    if (result === 'filled') letter.value = '';
  } catch {
    status.textContent = fillLabels.field_unavailable;
  } finally {
    fill.disabled = false;
  }
});
snapshotAction.addEventListener('click', async () => {
  snapshotAction.disabled = true;
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    if (tab?.id == null) return;
    const [snapshot] = await chrome.scripting.executeScript({
      target: { tabId: tab.id }, func: questionnaireSnapshot, args: [],
    });
    if (!snapshot?.result) {
      status.textContent = 'Откройте страницу анкеты на HH.';
      return;
    }
    const objectURL = URL.createObjectURL(new Blob([snapshot.result], { type: 'text/html;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = objectURL;
    link.download = 'hh-questionnaire-structure.html';
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(objectURL), 1000);
    status.textContent = 'HTML-снимок структуры скачан.';
  } catch {
    status.textContent = 'Не удалось скачать структуру страницы HH.';
  } finally {
    snapshotAction.disabled = false;
  }
});
questionsAction.addEventListener('click', async () => {
  const current = questionTarget;
  if (!current || questionsAction.disabled) return;
  questionsAction.disabled = true;
  try {
    const [scan] = await chrome.scripting.executeScript({
      target: { tabId: current.tabId },
      func: questionnaire,
      args: [current.vacancyID],
    });
    if (!scan?.documentId || !scan.result?.questions.length) {
      if (scan?.result) await recordQuestionnaire(scan.result);
      status.textContent = scan?.result?.manual
        ? 'В анкете есть вопросы, для которых нужен ручной ответ.'
        : 'В открытой вкладке не найдены распознаваемые вопросы работодателя.';
      return;
    }
    const [itmap] = await chrome.tabs.query({ url: hhExtensionDevOrigin + '/*' });
    if (itmap?.id == null) {
      status.textContent = 'Откройте IT Map на dev и войдите в свой аккаунт.';
      return;
    }
    status.textContent = 'Готовим ответы… Оставьте окно расширения открытым.';
    const questions = scan.result.questions;
    const reply = await chrome.tabs.sendMessage(itmap.id, { type: hhExtensionDraftQuestions, questions, vacancyID: current.vacancyID }, { frameId: 0 });
    const answers = Array.isArray(reply?.answers) ? reply.answers : null;
    const apiStatus = Number.isInteger(reply?.status) ? reply?.status as number : null;
    await chrome.scripting.executeScript({
      target: { tabId: current.tabId, documentIds: [scan.documentId] },
      func: (count, status) => console.info('[IT Map HH анкета]', {
        phase: 'generation', stage: count === null ? 'draft_failed' : 'draft_received', count, httpStatus: status,
      }),
      args: [answers?.length ?? null, apiStatus],
    });
    if (!answers) {
      await recordQuestionnaire(scan.result, reply?.model, 'draft_failed');
      status.textContent = apiStatus
        ? 'IT Map не подготовил ответы (HTTP ' + apiStatus + ').'
        : 'Не удалось получить ответы от IT Map. Проверьте вход и настройки модели.';
      return;
    }
    const [fillResult] = await chrome.scripting.executeScript({
      target: { tabId: current.tabId, documentIds: [scan.documentId] },
      func: questionnaire,
      args: [current.vacancyID, questions, answers],
    });
    const result = fillResult?.result;
    if (!result || result.questions.length !== questions.length ||
        result.questions.some((question, index) => question !== questions[index])) {
      await recordQuestionnaire(scan.result, reply?.model, 'questions_changed');
      status.textContent = 'Анкета изменилась. Нажмите «Подготовить ответы ИИ» ещё раз.';
      return;
    }
    await recordQuestionnaire(result, reply?.model);
    const count = result.filled;
    if (count === 0) {
      status.textContent = 'Ответы получены. Проверьте поля вручную: подходящих ответов для вставки нет.';
      return;
    }
    status.textContent = 'Заполнено ' + count + ' из ' + questions.length + '. Проверьте анкету и допишите оставшиеся ответы.' +
      (result.manual ? ' Оставшиеся варианты отметьте вручную.' : '');
  } catch {
    status.textContent = 'Не удалось подготовить или вставить ответы. Проверьте вход в IT Map и настройки модели.';
  } finally {
    questionsAction.disabled = false;
  }
});
const diagnosticsButton = document.querySelector<HTMLButtonElement>('#download-diagnostics')!;
const diagnosticsStatus = document.querySelector<HTMLParagraphElement>('#diagnostics-status')!;

async function probeITMapTab(tabId: number) {
  try {
    const reply = await chrome.tabs.sendMessage(tabId, { type: diagnosticsProbe }, { frameId: 0 });
    if (reply?.protocol === hhExtensionProtocol) return 'connected';
    if (typeof reply?.protocol === 'number') return 'protocol_mismatch';
    if (reply?.runtimeUnavailable) return 'runtime_unavailable';
  } catch {
    // В этой вкладке может отсутствовать скрипт расширения.
  }
  return 'bridge_no_reply';
}

diagnosticsButton.addEventListener('click', async () => {
  diagnosticsButton.disabled = true;
  diagnosticsStatus.textContent = 'Собираем диагностику…';
  try {
    const [{ [diagnosticsKey]: events = [] }, tabs] = await Promise.all([
      chrome.storage.local.get(diagnosticsKey),
      chrome.tabs.query({ url: hhExtensionDevOrigin + '/*' }),
    ]);
    const probes = await Promise.all(tabs.map(({ id }) => id == null ? 'tab_unavailable' : probeITMapTab(id)));
    const report = {
      schemaVersion: 1,
      questionnaire: (await chrome.storage.local.get(questionnaireKey))[questionnaireKey],
      exportedAt: new Date().toISOString(),
      extensionVersion: chrome.runtime.getManifest().version,
      protocol: hhExtensionProtocol,
      itmapTabs: probes,
      events,
    };
    const blob = new Blob([JSON.stringify(report, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'itmap-hh-diagnostics.json';
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    diagnosticsStatus.textContent = 'Диагностика скачана.';
  } catch {
    diagnosticsStatus.textContent = 'Не удалось скачать диагностику.';
  } finally {
    diagnosticsButton.disabled = false;
  }
});

copyResponses.addEventListener('click', async () => {
  copyResponses.disabled = true;
  try {
    const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
    if (tab?.id == null || !isNegotiationsPage(tab.url ?? '')) throw Error();
    const [{result} = {}] = await chrome.scripting.executeScript({
      target: { tabId: tab.id }, func: responseDiagnostics, args: [Array.from(statuses)],
    });
    if (!result) throw Error();
    const check=await chrome.tabs.sendMessage(tab.id,{type:'itmap-inspect-responses'},{frameId:0}).catch(()=>null) as {vacancies:number;recognized:number;refusals:number;refusalTexts:number}|null;
    const json = JSON.stringify({version:chrome.runtime.getManifest().version, check, ...result}, null, 2);
    try {
      await navigator.clipboard.writeText(json);
      diagnosticsStatus.textContent = check
        ? 'На странице вакансий '+check.vacancies+' · Распознано статусов '+check.recognized+' · Отказов '+check.refusals+'. Диагностика скопирована.'
        : 'Структура скопирована. Обновите страницу HH для проверки статусов.';
    } catch {
      const url = URL.createObjectURL(new Blob([json], {type:'application/json'}));
      const a = document.createElement('a');
      a.href = url;
      a.download = 'itmap-hh-responses.json';
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      diagnosticsStatus.textContent = 'Буфер обмена недоступен. Диагностика откликов скачана.';
    }
  } catch {
    diagnosticsStatus.textContent = 'Откройте «Мои отклики» на HH, дождитесь загрузки и повторите.';
  } finally {
    copyResponses.disabled = false;
  }
});

void inspect();
