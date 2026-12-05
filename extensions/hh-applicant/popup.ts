import { inspectVacancy, isNegotiationsPage, vacancyID, type VacancyState } from './vacancy';

declare const chrome: {
  tabs: { query(query: {active: boolean; currentWindow: boolean}): Promise<{id?: number; url?: string}[]> };
  scripting: {
    executeScript(input: {
      target: {tabId: number};
      func: typeof inspectVacancy;
      args: [string | null, boolean];
    }): Promise<{result?: VacancyState}[]>;
  };
};

const status = document.querySelector<HTMLParagraphElement>('#status')!;
const action = document.querySelector<HTMLButtonElement>('#focus-apply')!;
const labels: Record<VacancyState, string> = {
  wrong_page: 'Откройте карточку вакансии на hh.ru и снова нажмите на значок расширения.',
  login: 'Завершите вход на HH и откройте расширение заново.',
  challenge: 'HH запросил дополнительную проверку. Завершите её на сайте HH.',
  ready: 'Виден профиль соискателя и кнопка отклика. Перед нажатием проверьте аккаунт и резюме: HH может отправить отклик сразу.',
  button_found: 'Кнопка найдена. Перед нажатием проверьте вход, аккаунт и резюме: HH может отправить отклик сразу.',
  no_button: 'На открытой вакансии не найдена доступная кнопка отклика.',
  applicant_session: 'На странице откликов виден профиль соискателя. Проверьте в меню HH, что открыт нужный аккаунт.',
  session_unverified: 'Профиль соискателя не распознан. Проверьте вход в меню HH.',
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
    const canFocus = result === 'ready' || result === 'button_found';
    action.hidden = !canFocus;
    if (focus && canFocus) window.close();
  } catch {
    status.textContent = labels.unverified;
    action.hidden = true;
  } finally {
    action.disabled = false;
  }
}
action.addEventListener('click', () => void inspect(true));
void inspect(false);
