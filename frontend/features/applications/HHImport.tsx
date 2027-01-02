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
  pages?: number;
  start?: number;
  nextPage?: number;
  reason?: 'login' | 'challenge' | 'markup' | 'empty';
}
interface Details {
  title: string;
  description: string;
  employer: string;
  publishedAt?: string;
  name: string;
}
function read<T>(nonce: string, vacancy?: string, startPage?: number): Promise<T> {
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
      { type: 'itmap-import-hh', nonce, requestID, vacancy, startPage },
      hhExtensionDevOrigin,
    );
  });
}
async function save(
  resumeId: number,
  row: Row,
  detail?: Details | { dateOnly: true; publishedAt: string },
) {
  return request<{ result: string; needDate?: boolean }>('/api/applications/import-hh', {
    method: 'POST',
    body: JSON.stringify({ resumeId, vacancy: row.vacancy, status: row.status, ...detail }),
  });
}
export function HHImport({
  user,
  resumeId,
  locked,
}: {
  user: string;
  resumeId?: number;
  locked: boolean;
}) {
  const storageKey =
    resumeId && user ? 'itmap:hh-import:' + encodeURIComponent(user) + ':' + resumeId : '';
  function report(message: string) {
    const summary = 'Последний импорт · ' + new Date().toLocaleString('ru-RU') + ' · ' + message;
    if (storageKey) {
      try {
        sessionStorage.setItem(storageKey, summary);
      } catch {
        /* Хранилище браузера недоступно. */
      }
    }
    if (active.current && currentKey.current === storageKey) setText(summary);
  }
  const currentKey = useRef(storageKey);
  currentKey.current = storageKey;
  const [busy, setBusy] = useState(false);
  const [text, setText] = useState('');
  const [first, setFirst] = useState('1');
  const [continuation, setContinuation] = useState<{ resume: number; page: number }>();
  useEffect(() => {
    setFirst('1');
    setContinuation(undefined);
    try {
      setText(storageKey ? (sessionStorage.getItem(storageKey) ?? '') : '');
    } catch {
      setText('');
    }
  }, [storageKey]);
  const active = useRef('');
  useEffect(
    () => () => {
      active.current = '';
    },
    [],
  );
  async function run(start = Number(first)) {
    if (!Number.isInteger(start) || start < 1 || start > 10000) {
      setText('Введите номер страницы от 1 до 10000.');
      return;
    }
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
      const page = await read<Page>(nonce, undefined, start);
      opened = true;
      if ((page.start ?? 1) !== start) {
        setText(
          'Не удалось открыть выбранную страницу. Обновите расширение HH до версии 0.5.28 или новее.',
        );
        return;
      }
      setContinuation(page.nextPage ? { resume: resumeId, page: page.nextPage } : undefined);
      const summary = page.pages
        ? 'Страниц прочитано ' +
          page.pages +
          ' · Найдено вакансий ' +
          (page.rows.length + page.skipped) +
          ' · '
        : '';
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
        report(
          'Сохранено 0 · ' +
            summary +
            ((page.reason && reasons[page.reason]) ||
              'Не нашли отклики. Проверьте вход на HH и страницу «Мои отклики».'),
        );
        return;
      }
      let refusals = 0,
        confirmed = 0;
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
        dates: 'Дат публикации добавлено',
        missingDates: 'Не удалось получить дату публикации',
        errors: 'Ошибок',
      };
      if (page.skipped) counts.skipped = page.skipped;
      for (const [i, row] of page.rows.entries()) {
        if (active.current !== nonce) return;
        if (currentKey.current === storageKey)
          setText('Резюме №' + resumeId + ' · ' + (i + 1) + ' из ' + page.rows.length);
        let result = 'errors';
        try {
          const synced = await save(resumeId, row);
          result = synced.result;
          if (result === 'detail') {
            const detail = await read<Details>(nonce, row.vacancy);
            if (active.current !== nonce) return;
            result = (await save(resumeId, row, detail)).result;
          } else if (synced.needDate) {
            // Статус уже сохранён. Недоступная вакансия не отменяет синхронизацию.
            try {
              const { publishedAt } = await read<Details>(nonce, row.vacancy);
              if (active.current !== nonce) return;
              if (!publishedAt) counts.missingDates = (counts.missingDates ?? 0) + 1;
              else if (
                (await save(resumeId, row, { dateOnly: true, publishedAt })).result === 'dated'
              )
                counts.dates = (counts.dates ?? 0) + 1;
            } catch {
              counts.missingDates = (counts.missingDates ?? 0) + 1;
            }
          }
        } catch (error) {
          result = error instanceof ApiError && error.status === 409 ? 'conflict' : 'errors';
        }
        if (
          ['отказ', 'отказано', 'отказ работодателя', 'отклонён', 'отклонен'].includes(
            row.status.toLowerCase(),
          )
        ) {
          refusals++;
          if (['created', 'updated', 'vacancy', 'company', 'unchanged'].includes(result))
            confirmed++;
        }
        counts[result] = (counts[result] ?? 0) + 1;
      }
      report(
        'Резюме №' +
          resumeId +
          ' · ' +
          summary +
          'Импортировано ' +
          ['created', 'updated', 'vacancy', 'company'].reduce((n, k) => n + (counts[k] ?? 0), 0) +
          ' · ' +
          Object.entries(counts)
            .map(([k, v]) => (titles[k] ?? 'Пропущено') + ' ' + v)
            .join(' · ') +
          ' · Отказов распознано ' +
          refusals +
          ' · Подтверждено в IT Map ' +
          confirmed +
          ' из ' +
          refusals +
          ' отказов' +
          (page.limited ? ' · Прочитана только часть истории.' : ''),
      );
    } catch {
      report('Проверьте вход на HH, установите актуальное расширение и обновите страницу.');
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
      <label>
        Начать со страницы HH{' '}
        <input
          type="number"
          min={1}
          max={10000}
          style={{ width: 76 }}
          value={first}
          disabled={busy || locked}
          onChange={(e) => {
            setFirst(e.target.value);
            setContinuation(undefined);
          }}
        />
      </label>
      <button
        type="button"
        className="vacancy-source-button"
        disabled={busy || locked}
        onClick={() => void run()}
      >
        Импорт из HH
      </button>
      {continuation && continuation.resume === resumeId && (
        <button
          type="button"
          className="vacancy-source-button"
          disabled={busy || locked}
          onClick={() => {
            setFirst(String(continuation.page));
            void run(continuation.page);
          }}
        >
          Продолжить со страницы {continuation.page}
        </button>
      )}
      {text && (
        <small role="status" style={{ flexBasis: '100%', overflowWrap: 'anywhere' }}>
          {text}
        </small>
      )}
    </>
  );
}
