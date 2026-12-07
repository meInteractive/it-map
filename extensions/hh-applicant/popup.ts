import { hhExtensionDevOrigin, hhExtensionDraftQuestions } from '../../shared/hh-extension-protocol';
import { questionnaireSnapshot } from './questionnaire-snapshot';
import { questionnaire, type QuestionDraft } from './questions';
import { fillLetter, type LetterFillResult } from './letter';
import { inspectVacancy, isNegotiationsPage, vacancyID, type VacancyState } from './vacancy';

declare const chrome: {
  runtime: { getManifest(): { version: string } };
  tabs: {
    query(query: {active?: boolean; currentWindow?: boolean; url?: string}): Promise<{id?: number; url?: string}[]>;
    sendMessage(id: number, message: unknown, options: { frameId: number }): Promise<{ answers?: QuestionDraft[]; status?: number } | null>;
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
    questionTarget = tab?.id != null && id ? { tabId: tab.id, vacancyID: id } : undefined;
    questionsAction.hidden = !questionTarget;
    const history = isNegotiationsPage(tab?.url ?? '');
    const state = tab?.id != null && (id !== null || history)
      ? (await chrome.scripting.executeScript({target: {tabId: tab.id}, func: inspectVacancy, args: [id, false]}))[0]?.result
      : 'wrong_page';
    const result = state ?? 'unverified';
    status.textContent = labels[result];
    letterTarget = !['wrong_page', 'login', 'challenge', 'unverified'].includes(result) ? questionTarget : undefined;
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
      status.textContent = scan?.result?.manual
        ? 'В анкете есть вопросы с флажками или личным подтверждением. Ответьте на них вручную.'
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
    const reply = await chrome.tabs.sendMessage(itmap.id, { type: hhExtensionDraftQuestions, questions }, { frameId: 0 });
    const answers = Array.isArray(reply?.answers) ? reply.answers : null;
    const apiStatus = Number.isInteger(reply?.status) ? reply.status as number : null;
    await chrome.scripting.executeScript({
      target: { tabId: current.tabId, documentIds: [scan.documentId] },
      func: (count, status) => console.info('[IT Map HH анкета]', {
        phase: 'generation', stage: count === null ? 'draft_failed' : 'draft_received', count, httpStatus: status,
      }),
      args: [answers?.length ?? null, apiStatus],
    });
    if (!answers) {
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
      status.textContent = 'Анкета изменилась. Нажмите «Подготовить ответы ИИ» ещё раз.';
      return;
    }
    const count = result.filled;
    if (count === 0) {
      status.textContent = 'Ответы получены. Проверьте поля вручную: подходящих ответов для вставки нет.';
      return;
    }
    status.textContent = 'Заполнено ' + count + ' из ' + questions.length + '. Проверьте анкету и допишите оставшиеся ответы.' +
      (result.manual ? ' Флажки и личные подтверждения заполните вручную.' : '');
  } catch {
    status.textContent = 'Не удалось подготовить или вставить ответы. Проверьте вход в IT Map и настройки модели.';
  } finally {
    questionsAction.disabled = false;
  }
});
void inspect();
