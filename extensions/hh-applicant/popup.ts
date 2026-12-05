import { fillLetter, type LetterFillResult } from './letter';
import { inspectVacancy, isNegotiationsPage, vacancyID, type VacancyState } from './vacancy';

declare const chrome: {
  tabs: { query(query: {active: boolean; currentWindow: boolean}): Promise<{id?: number; url?: string}[]> };
  scripting: {
    executeScript<Args extends unknown[], Result>(input: {
      target: {tabId: number};
      func: (...args: Args) => Result;
      args: Args;
    }): Promise<{result?: Result}[]>;
  };
};

const status = document.querySelector<HTMLParagraphElement>('#status')!;
const action = document.querySelector<HTMLButtonElement>('#focus-apply')!;
const form = document.querySelector<HTMLFormElement>('#letter-form')!;
const letter = document.querySelector<HTMLTextAreaElement>('#letter-text')!;
const fill = document.querySelector<HTMLButtonElement>('#fill-letter')!;
let target: { tabId: number; vacancyID: string } | undefined;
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
  ready: 'Виден профиль соискателя и кнопка отклика. Перед нажатием проверьте аккаунт и резюме: HH может отправить отклик сразу.',
  button_found: 'Кнопка найдена. Перед нажатием проверьте вход, аккаунт и резюме: HH может отправить отклик сразу.',
  no_button: 'На открытой вакансии не найдена доступная кнопка отклика.',
  applicant_session: 'На странице откликов виден профиль соискателя. Проверьте в меню HH, что открыт нужный аккаунт.',
  history_visible: 'Страница «Мои отклики» открыта. Проверьте в меню HH, что это нужный аккаунт.',
  session_unverified: 'Расширение не смогло проверить профиль автоматически. Если видны ваши отклики, проверьте аккаунт в меню HH.',
  unverified: 'Не удалось проверить открытую вкладку. Обновите вакансию и откройте расширение снова.',
};

async function inspect(focus: boolean) {
  action.disabled = true;
  try {
    const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
    const id = vacancyID(tab?.url ?? '');
    const history = isNegotiationsPage(tab?.url ?? '');
    const state = tab?.id != null && (id !== null || history)
      ? (await chrome.scripting.executeScript({target: {tabId: tab.id}, func: inspectVacancy, args: [id, focus]}))[0]?.result
      : 'wrong_page';
    const result = state ?? 'unverified';
    status.textContent = labels[result];
    target = tab?.id != null && id && !['wrong_page', 'login', 'challenge', 'unverified'].includes(result)
      ? { tabId: tab.id, vacancyID: id }
      : undefined;
    form.hidden = !target;
    const canFocus = result === 'ready' || result === 'button_found';
    action.hidden = !canFocus;
    if (focus && canFocus) window.close();
  } catch {
    status.textContent = labels.unverified;
    action.hidden = true;
    form.hidden = true;
    target = undefined;
  } finally {
    action.disabled = false;
  }
}
action.addEventListener('click', () => void inspect(true));
form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (!target || fill.disabled) return;
  fill.disabled = true;
  try {
    const [{ result } = {}] = await chrome.scripting.executeScript({
      target: { tabId: target.tabId },
      func: fillLetter,
      args: [target.vacancyID, letter.value],
    });
    status.textContent = fillLabels[result ?? 'field_unavailable'];
    if (result === 'filled') letter.value = '';
  } catch {
    status.textContent = fillLabels.field_unavailable;
  } finally {
    fill.disabled = false;
  }
});
void inspect(false);
