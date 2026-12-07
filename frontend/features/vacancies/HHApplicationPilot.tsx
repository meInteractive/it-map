import { useRef, useState } from 'react';
import { mutate } from '../../api/client';
import { checkHHExtensionConnection } from '../../lib/hh-extension';
import { renderedClipboard } from '../../lib/clipboard';
import {
  hhExtensionDevOrigin,
  hhExtensionStartApplication,
  hhExtensionStartWithLetter,
  isHHExtensionLetter,
  isHHCommandID,
  hhExtensionVacancyOpened,
  isHHVacancyID,
} from '../../../shared/hh-extension-protocol';

type OpenResult = 'opened' | 'runtime_unavailable' | 'open_failed' | 'no_ack';

function openVacancy(vacancyID: string, commandID: string, letter?: string): Promise<OpenResult> {
  const nonce = crypto.randomUUID();
  return new Promise((resolve) => {
    function finish(result: OpenResult) {
      window.clearTimeout(timeout);
      window.removeEventListener('message', receive);
      resolve(result);
    }
    function receive(event: MessageEvent) {
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        event.data?.type === hhExtensionVacancyOpened &&
        event.data.nonce === nonce
      )
        finish(
          event.data.opened === true
            ? 'opened'
            : event.data.runtimeUnavailable === true
              ? 'runtime_unavailable'
              : 'open_failed',
        );
    }
    const timeout = window.setTimeout(() => finish('no_ack'), 10000);
    window.addEventListener('message', receive);
    window.postMessage(
      letter
        ? { type: hhExtensionStartWithLetter, nonce, vacancyID, commandID, letter }
        : { type: hhExtensionStartApplication, nonce, vacancyID, commandID },
      hhExtensionDevOrigin,
    );
  });
}

export function HHApplicationPilot({
  id,
  href,
  letter,
  disabled = false,
}: {
  id: number;
  href: string;
  letter?: () => HTMLElement | null;
  disabled?: boolean;
}) {
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  if (typeof location === 'undefined' || location.origin !== hhExtensionDevOrigin) return null;

  async function prepare() {
    if (disabled || pending.current) return;
    const confirmation = letter
      ? 'Отправить отклик и готовое сопроводительное письмо из текущего аккаунта HH?'
      : 'Отправить отклик без письма из текущего аккаунта HH? HH может отправить его сразу.';
    if (!window.confirm(confirmation)) return;
    pending.current = true;
    setBusy(true);
    setMessage('');
    try {
      const element = letter?.();
      const plain = element ? renderedClipboard(element).plain : undefined;
      if (letter && !isHHExtensionLetter(plain)) {
        setMessage('Подготовьте письмо длиной до 20 000 символов.');
        return;
      }
      if (!(await checkHHExtensionConnection())) {
        setMessage(
          'Расширение HH не отвечает. Проверьте, что оно включено, и обновите вкладку IT Map.',
        );
        return;
      }
      const command = await mutate<{ id: string; hhVacancyId: string; status: string }>(
        '/api/vacancies/' + id + '/hh-command',
        'POST',
        { confirmed: true },
      );
      const trace = (stage: string) => {
        const query = new URLSearchParams({
          stage,
          mode: plain ? 'with_letter' : 'without_letter',
        });
        void mutate('/api/hh-application-commands/' + command.id + '/trace?' + query, 'POST').catch(
          () => {},
        );
      };
      trace(command.status === 'prepared' ? 'prepared' : 'already_reserved');
      if (command.status !== 'prepared') {
        const message =
          command.status === 'action_blocked'
            ? 'Расширение не нажало кнопку. Проверьте вход и доступность отклика на HH.'
            : command.status === 'awaiting_hh'
              ? 'Расширение нажало кнопку. Проверьте, появился ли отклик на HH.'
              : 'Команда уже была зарезервирована, но результат не получен. Сначала проверьте «Мои отклики» на HH.';
        setMessage(message);
        return;
      }
      const remoteID = command.hhVacancyId;
      if (
        !isHHCommandID(command.id) ||
        !isHHVacancyID(remoteID) ||
        href !== 'https://hh.ru/vacancy/' + remoteID
      ) {
        setMessage('Вакансия в команде не совпала с открытой карточкой.');
        return;
      }
      trace('handoff_sent');
      const result = await openVacancy(remoteID, command.id, plain);
      if (result !== 'opened') trace('handoff_' + result);
      setMessage(
        result === 'opened'
          ? plain
            ? 'Вакансия открыта. Расширение попробует откликнуться и приложить письмо после подтверждения HH. Проверьте результат на HH.'
            : 'Вакансия открыта. Расширение попробует нажать доступную кнопку отклика. Проверьте результат на HH.'
          : result === 'runtime_unavailable'
            ? 'Фоновый процесс расширения недоступен. Проверьте расширение и обновите вкладку IT Map.'
            : result === 'open_failed'
              ? 'Расширение ответило, что не смогло открыть вкладку HH. Проверьте состояние Chrome перед повтором.'
              : 'Расширение не подтвердило открытие. Проверьте результат на HH и версию расширения перед повтором.',
      );
    } catch {
      setMessage('Не удалось подготовить команду отклика.');
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  return (
    <div>
      <button
        type="button"
        className="vacancy-source-button"
        disabled={disabled || busy}
        onClick={() => void prepare()}
      >
        {letter ? 'Откликнуться на HH с письмом' : 'Откликнуться на HH без письма'}
      </button>
      {message && (
        <p className="vacancy-editor-hint" role="status">
          {message}
        </p>
      )}
    </div>
  );
}
