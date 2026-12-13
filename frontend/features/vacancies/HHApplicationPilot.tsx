import { useEffect, useRef, useState } from 'react';
import { mutate } from '../../api/client';
import { checkHHExtensionConnection, hhExtensionConnectionErrors } from '../../lib/hh-extension';
import {
  hhExtensionDevOrigin,
  hhExtensionStartApplication,
  hhExtensionTrace,
  hhExtensionStartWithLetter,
  isHHExtensionLetter,
  isHHCommandID,
  hhExtensionVacancyOpened,
  isHHVacancyID,
} from '../../../shared/hh-extension-protocol';

const unavailableMessage =
  'HH сообщает, что вакансия недоступна или в архиве. Отклик не отправлен.';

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
  resumeId,
  href,
  letter,
  disabled = false,
}: {
  id: number;
  resumeId?: number;
  href: string;
  letter?: () => Promise<string | undefined>;
  disabled?: boolean;
}) {
  const pending = useRef(false);
  const active = useRef(false);
  const commandID = useRef<string | undefined>(undefined);
  const [unavailable, setUnavailable] = useState(false);
  useEffect(() => {
    active.current = true;
    function receive(event: MessageEvent) {
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        event.data?.type === hhExtensionTrace &&
        event.data.stage === 'vacancy_unavailable' &&
        commandID.current &&
        event.data.commandID === commandID.current
      )
        setUnavailable(true);
    }
    window.addEventListener('message', receive);
    return () => {
      active.current = false;
      window.removeEventListener('message', receive);
    };
  }, []);
  const [retryID, setRetryID] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  if (typeof location === 'undefined' || location.origin !== hhExtensionDevOrigin) return null;

  async function prepare(retryCommandId?: string) {
    if (disabled || pending.current) return;
    if (
      retryCommandId &&
      !window.confirm(
        'Повторить автоматический отклик? Подтверди, что вакансии ещё нет в «Моих откликах» на HH.',
      )
    )
      return;
    if (
      !retryCommandId &&
      !letter &&
      !window.confirm(
        'Отправить отклик без письма из текущего аккаунта HH? HH может отправить его сразу.',
      )
    ) {
      return;
    }
    pending.current = true;
    setBusy(true);
    setMessage('');
    setRetryID(undefined);
    setUnavailable(false);
    commandID.current = undefined;
    try {
      const connection = await checkHHExtensionConnection();
      if (!active.current) return;
      if (connection !== 'connected') {
        setMessage(hhExtensionConnectionErrors[connection]);
        return;
      }
      const plain = letter ? await letter() : undefined;
      if (!active.current) return;
      if (letter && !isHHExtensionLetter(plain)) {
        setMessage(
          plain ? 'Подготовьте письмо длиной до 20 000 символов.' : 'Готовое письмо не получено.',
        );
        return;
      }
      const command = await mutate<{
        id: string;
        hhVacancyId: string;
        status: string;
        expiresAt: string;
      }>('/api/vacancies/' + id + '/hh-command', 'POST', {
        confirmed: true,
        retryCommandId,
        resumeId,
      });
      if (command.status === 'already_recorded') {
        setMessage('Отклик на эту вакансию уже отмечен в IT Map.');
        return;
      }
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
      if (command.status === 'vacancy_unavailable') {
        setUnavailable(true);
        return;
      }
      if (command.status !== 'prepared') {
        if (
          isHHCommandID(command.id) &&
          Date.parse(command.expiresAt) <= Date.now() &&
          ['awaiting_hh', 'action_blocked', 'started'].includes(command.status)
        ) {
          setRetryID(command.id);
          setMessage(
            'Предыдущая попытка завершилась без подтверждения. Проверь «Мои отклики» на HH.',
          );
          return;
        }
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
      if (!active.current) return;
      commandID.current = command.id;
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
      {retryID && (
        <button
          type="button"
          className="vacancy-source-button"
          disabled={disabled || busy}
          onClick={() => void prepare(retryID)}
        >
          Повторить отклик на HH
        </button>
      )}
      {(message || unavailable) && (
        <p className="vacancy-editor-hint" role="status">
          {unavailable ? unavailableMessage : message}
        </p>
      )}
    </div>
  );
}
