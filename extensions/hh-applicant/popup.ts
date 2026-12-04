import { inspectVacancy, vacancyID, type VacancyState } from './vacancy';

declare const chrome: {
  tabs: { query(query: {active: boolean; currentWindow: boolean}): Promise<{id?: number; url?: string}[]> };
  scripting: {
    executeScript(input: {
      target: {tabId: number};
      func: typeof inspectVacancy;
      args: [string, boolean];
    }): Promise<{result?: VacancyState}[]>;
  };
};

const status = document.querySelector<HTMLParagraphElement>('#status')!;
const action = document.querySelector<HTMLButtonElement>('#focus-apply')!;
const labels: Record<VacancyState, string> = {
  wrong_page: 'Откройте карточку вакансии на hh.ru и снова нажмите на значок расширения.',
  login: 'Завершите вход на HH и откройте расширение заново.',
  challenge: 'HH запросил дополнительную проверку. Завершите её на сайте HH.',
  ready: 'Вход и кнопка отклика найдены. Проверьте резюме и подтвердите отправку на HH.',
  button_found: 'Кнопка найдена. Проверьте вход и подтвердите отклик на HH.',
  no_button: 'На открытой вакансии не найдена доступная кнопка отклика.',
  unverified: 'Не удалось проверить открытую вкладку. Обновите вакансию и откройте расширение снова.',
};

async function inspect(focus: boolean) {
  action.disabled = true;
  try {
    const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
    const id = vacancyID(tab?.url ?? '');
    const state = tab?.id && id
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
