import { useEffect, useRef, useState } from 'react';
import { checkHHExtensionConnection } from '../../lib/hh-extension';
import { ApiError, invalidate, request } from '../../api/client';
import { hhExtensionDevOrigin } from '../../../shared/hh-extension-protocol';

interface Row {
  vacancy: string;
  status: string;
}
interface Page {
  rows: Row[];
  skipped: number;
  limited?: boolean;
  reason?: 'login' | 'challenge' | 'markup' | 'empty';
}
interface Details {
  title: string;
  description: string;
  employer: string;
  name: string;
}
function read<T>(nonce: string, vacancy?: string): Promise<T> {
  const requestID = crypto.randomUUID();
  return new Promise((resolve, reject) => {
    function finish(data?: T) {
      window.clearTimeout(timer);
      window.removeEventListener('message', receive);
      if (data) resolve(data);
      else reject(Error());
    }
    function receive(event: MessageEvent) {
      const message = event.data;
      if (
        event.source === window &&
        event.origin === hhExtensionDevOrigin &&
        message?.type === 'itmap-import-hh-result' &&
        message.nonce === nonce &&
        message.requestID === requestID
      )
        finish(message.data?.error ? undefined : message.data);
    }
    const timer = window.setTimeout(() => finish(), vacancy ? 16000 : 75000);
    window.addEventListener('message', receive);
    window.postMessage(
      { type: 'itmap-import-hh', nonce, requestID, vacancy },
      hhExtensionDevOrigin,
    );
  });
}
async function save(resumeId: number, row: Row, detail?: Details) {
  return (
    await request<{ result: string }>('/api/applications/import-hh', {
      method: 'POST',
      body: JSON.stringify({ resumeId, vacancy: row.vacancy, status: row.status, ...detail }),
    })
  ).result;
}
export function HHImport({ resumeId, locked }: { resumeId?: number; locked: boolean }) {
  const [busy, setBusy] = useState(false);
  const [text, setText] = useState('');
  const active = useRef('');
  useEffect(
    () => () => {
      active.current = '';
    },
    [],
  );
  async function run() {
    if (active.current || locked) return;
    if (!resumeId) {
      setText('Для импорта выберите одно резюме в фильтре.');
      return;
    }
    if (location.origin !== hhExtensionDevOrigin) {
      setText('Расширение HH доступно на dev-сайте IT Map.');
      return;
    }
    const nonce = crypto.randomUUID();
    active.current = nonce;
    setBusy(true);
    setText('Читаем отклики в открытом аккаунте HH…');
    let opened = false;
    try {
      if ((await checkHHExtensionConnection()) !== 'connected') throw Error();
      if (active.current !== nonce) return;
      const page = await read<Page>(nonce);
      opened = true;
      if (!page.rows?.length) {
        const reasons = {
          login: 'Войдите на HH и повторите импорт.',
          challenge: 'Пройдите проверку на HH и повторите импорт.',
          markup:
            'На странице HH найдены вакансии, но не распознаны статусы откликов. Количество вакансий — ' +
            page.skipped +
            '.',
          empty:
            'На странице «Мои отклики» не найдены ссылки на вакансии. Проверьте, что история загрузилась и в ней есть отклики.',
        };
        setText(
          (page.reason && reasons[page.reason]) ||
            'Не нашли отклики. Проверьте вход на HH и страницу «Мои отклики».',
        );
        return;
      }
      const counts: Record<string, number> = {};
      const titles: Record<string, string> = {
        created: 'Добавлено',
        updated: 'Обновлено',
        vacancy: 'Новых вакансий с откликами',
        unchanged: 'Без изменений',
        company: 'Новых компаний с вакансиями и откликами',
        conflict: 'Конфликт вакансии или работодателя',
        unknownStatus: 'Неизвестный статус',
        adminRequired: 'Нужны права администратора',
        skipped: 'Не прочитано',
        errors: 'Ошибок',
      };
      if (page.skipped) counts.skipped = page.skipped;
      for (const [i, row] of page.rows.entries()) {
        if (active.current !== nonce) return;
        setText('Резюме №' + resumeId + ' · ' + (i + 1) + ' из ' + page.rows.length);
        let result = 'errors';
        try {
          result = await save(resumeId, row);
          if (result === 'detail') {
            const detail = await read<Details>(nonce, row.vacancy);
            if (active.current !== nonce) return;
            result = await save(resumeId, row, detail);
          }
        } catch (error) {
          result = error instanceof ApiError && error.status === 409 ? 'conflict' : 'errors';
        }
        counts[result] = (counts[result] ?? 0) + 1;
      }
      setText(
        'Резюме №' +
          resumeId +
          ' · ' +
          Object.entries(counts)
            .map(([k, v]) => (titles[k] ?? 'Пропущено') + ' ' + v)
            .join(' · ') +
          (page.limited ? ' · Прочитана только часть истории.' : ''),
      );
    } catch {
      setText('Проверьте вход на HH, установите актуальное расширение и обновите страницу.');
    } finally {
      if (opened) void read(nonce, 'close').catch(() => {});
      if (active.current === nonce) {
        active.current = '';
        setBusy(false);
      }
      if (opened)
        invalidate((k) =>
          /^\/api\/(crm|applications|vacancies|companies|agencies)([/?]|$)/.test(k),
        );
    }
  }
  return (
    <>
      <button
        type="button"
        className="vacancy-source-button"
        disabled={busy || locked}
        onClick={() => void run()}
      >
        Импорт из HH
      </button>
      {text && (
        <small role="status" style={{ flexBasis: '100%', overflowWrap: 'anywhere' }}>
          {text}
        </small>
      )}
    </>
  );
}
