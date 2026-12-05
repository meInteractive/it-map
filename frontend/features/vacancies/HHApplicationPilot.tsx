import { useRef, useState } from 'react';
import { mutate } from '../../api/client';
import { renderedClipboard, writeRichClipboard } from '../../lib/clipboard';
import {
  hhExtensionDevOrigin,
  hhExtensionOpenVacancy,
  hhExtensionVacancyOpened,
  isHHVacancyID,
} from '../../../shared/hh-extension-protocol';

function openVacancy(vacancyID: string): Promise<boolean> {
  const nonce = crypto.randomUUID();
  return new Promise((resolve) => {
    function finish(opened: boolean) {
      window.clearTimeout(timeout);
      window.removeEventListener('message', receive);
      resolve(opened);
    }
    function receive(event: MessageEvent) {
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        event.data?.type === hhExtensionVacancyOpened &&
        event.data.nonce === nonce
      )
        finish(event.data.opened === true);
    }
    const timeout = window.setTimeout(() => finish(false), 2500);
    window.addEventListener('message', receive);
    window.postMessage({ type: hhExtensionOpenVacancy, nonce, vacancyID }, hhExtensionDevOrigin);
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
    pending.current = true;
    setBusy(true);
    setMessage('');
    let copied = false;
    try {
      if (letter) {
        const element = letter();
        const plain = element && renderedClipboard(element).plain;
        if (!plain) {
          setMessage('Подготовьте текст сопроводительного письма.');
          return;
        }
        try {
          await writeRichClipboard(plain);
          copied = true;
        } catch {
          setMessage('Не удалось скопировать письмо. Проверьте доступ к буферу обмена.');
          return;
        }
      }
      const command = await mutate<{ hhVacancyId: string; status: string }>(
        '/api/vacancies/' + id + '/hh-command',
        'POST',
        { confirmed: true },
      );
      if (command.status !== 'prepared') {
        setMessage('Команда уже была запущена. Проверьте состояние отклика на HH.');
        return;
      }
      const remoteID = command.hhVacancyId;
      if (!isHHVacancyID(remoteID) || href !== 'https://hh.ru/vacancy/' + remoteID) {
        setMessage('Вакансия в команде не совпала с открытой карточкой.');
        return;
      }
      setMessage(
        (await openVacancy(remoteID))
          ? copied
            ? 'Вакансия открыта. Вставьте скопированное письмо в форму HH и проверьте его перед отправкой.'
            : 'Вакансия открыта. Проверьте аккаунт и завершите отклик на HH.'
          : (copied ? 'Письмо скопировано. ' : '') +
              'Расширение не подтвердило открытие вкладки. Проверьте вкладки или откройте вакансию на HH вручную.',
      );
    } catch {
      setMessage(
        (copied ? 'Письмо скопировано. ' : '') + 'Не удалось подготовить команду отклика.',
      );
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
        {letter ? 'Скопировать письмо и открыть HH' : 'Подготовить отклик через расширение'}
      </button>
      {message && (
        <p className="vacancy-editor-hint" role="status">
          {message}
        </p>
      )}
    </div>
  );
}
