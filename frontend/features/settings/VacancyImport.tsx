import { useEffect, useRef, useState } from 'react';
import { useApi, mutate, onCacheEvent } from '../../api/client';
import { ActionForm, Field, State, dateLabel, safeUrl } from '../../components/Common';
interface Candidate {
  id: number;
  title: string;
  companyName: string | null;
  mainVacancyId: number | null;
}
interface BatchItem {
  id: number;
  action: string;
  outcome: string;
  reason: string | null;
  code?: string;
  result?: { vacancyId: number; action: string };
}
interface Batch {
  id: string;
  state: string;
  createdAt: string;
  items: BatchItem[];
  completed: number;
  total: number;
}
interface Resolution {
  existingVacancyId?: number;
  createNew?: boolean;
}
interface Plan {
  candidateId: number;
  status: string;
  code?: string;
  reason?: string;
  targetId: number | null;
  companyName?: string;
  changes: { field: string; before: unknown; after: unknown; action: string; reason: string }[];
  rolePaths: string[];
  possibleDuplicates: { id: number; title: string; url: string }[];
  sourceUrls?: string[];
  notes?: string[];
  unmappedMetadata?: Record<string, unknown>;
}
interface Preview {
  batch: Batch;
  plans: Plan[];
  summary: Record<string, number>;
}
interface History {
  id: string;
  action: string;
  status: string;
  processed_at: string;
  message: string;
  vacancy_id: number | null;
  changes_json: string;
}
const names: Record<string, string> = {
  url: 'Основная ссылка',
  create: 'Будет создано',
  update: 'Будет обновлено',
  unchanged: 'Без изменений',
  possible_duplicate: 'Возможные дубли',
  blocked: 'Заблокировано',
  title: 'Заголовок',
  description_md: 'Описание',
  salary_from: 'Зарплата от',
  salary_to: 'Зарплата до',
  level: 'Уровень',
  published_at: 'Дата публикации',
};
const show = (v: unknown) =>
  v === null || v === undefined || v === ''
    ? 'Не указано'
    : typeof v === 'string'
      ? v
      : JSON.stringify(v);
export default function VacancyImport() {
  const q = useApi<{ candidates: Candidate[]; batches: Batch[] }>('/api/vacancy-import');
  const [ids, setIds] = useState(''),
    [selected, setSelected] = useState<number[]>([]),
    [resolutions, setResolutions] = useState<Record<string, Resolution>>({}),
    [preview, setPreview] = useState<Preview>(),
    [message, setMessage] = useState(''),
    [historyId, setHistoryId] = useState<number>();
  const history = useApi<{ history: History[] }>(
      historyId ? '/api/vacancy-import/history/' + historyId : null,
    ),
    intent = useRef<{ signature: string; id: string } | undefined>(undefined),
    epoch = useRef(0);
  useEffect(
    () =>
      onCacheEvent((e) => {
        if (e.type === 'reset') {
          epoch.current++;
          intent.current = undefined;
          setPreview(undefined);
          setSelected([]);
          setIds('');
          setMessage('');
          setHistoryId(undefined);
          setResolutions({});
        }
      }),
    [],
  );
  const batches = q.data?.batches || [],
    pending = batches.some(
      (b) => b.state === 'running' || (b.state === 'pending' && b.completed === 0),
    );
  useEffect(() => {
    if (!pending) return;
    const timer = setInterval(q.reload, 3000);
    return () => clearInterval(timer);
  }, [pending]);
  const chosen = () =>
    ids.trim()
      ? ids
          .split(/[,;\s]+/)
          .filter(Boolean)
          .map(Number)
      : selected;
  function choose(id: number, checked: boolean) {
    setSelected((old) => (checked ? [...old, id] : old.filter((x) => x !== id)));
    setPreview(undefined);
    intent.current = undefined;
  }
  async function check() {
    const candidateIds = [...new Set(chosen())];
    if (
      !candidateIds.length ||
      candidateIds.length > 20 ||
      candidateIds.some((n) => !Number.isSafeInteger(n) || n < 1)
    )
      throw new Error('Выберите от1до20 корректных ID.');
    const filtered = Object.fromEntries(
        candidateIds.filter((id) => resolutions[id]).map((id) => [id, resolutions[id]]),
      ),
      signature = JSON.stringify([candidateIds, filtered]);
    if (intent.current?.signature !== signature)
      intent.current = { signature, id: crypto.randomUUID() };
    const at = epoch.current;
    const p = await mutate<Preview>('/api/vacancy-import/preview', 'POST', {
      candidateIds,
      resolutions: filtered,
      requestId: intent.current.id,
    });
    if (at !== epoch.current) return;
    setPreview(p);
    setMessage('Предпросмотр готов. Основные вакансии ещё не изменены.');
    q.reload();
  }
  function resolve(id: number, r: Resolution) {
    setResolutions((old) => ({ ...old, [id]: r }));
    setPreview(undefined);
    intent.current = undefined;
    setMessage('Решение выбрано. Повторите проверку импорта.');
  }
  const importable =
    preview && preview.plans.some((p) => ['create', 'update', 'unchanged'].includes(p.status));
  return (
    <section className="settings-card vacancy-import">
      <h2>Импорт подготовленных вакансий</h2>
      <p className="resume-hint">
        Это инструмент ручного импорта и разрешения исключений. В автоматическом конвейере
        подходящие вакансии импортируются без подтверждения. Здесь подтверждение применяется только
        к явно выбранному ручному пакету. Firecrawl при импорте не вызывается.
      </p>
      <State loading={!q.data && q.loading} error={q.error}>
        <details>
          <summary>Последние подготовленные записи (до50)</summary>
          {(q.data?.candidates || []).map((c) => (
            <label className="import-candidate" key={c.id}>
              <input
                type="checkbox"
                checked={selected.includes(c.id)}
                onChange={(e) => choose(c.id, e.target.checked)}
              />{' '}
              #{c.id} · {c.title} · {c.companyName || 'Компания не привязана'}
              {c.mainVacancyId ? ' · основная #' + c.mainVacancyId : ''}
            </label>
          ))}
        </details>
      </State>
      <ActionForm lockWhileBusy onSubmit={check}>
        {(busy) => (
          <>
            <Field label="ID первичных вакансий через запятую (не более20)">
              <input
                className="settings-input"
                value={ids}
                onChange={(e) => {
                  setIds(e.target.value);
                  setPreview(undefined);
                  intent.current = undefined;
                }}
                placeholder="Или выберите записи выше"
              />
            </Field>
            <button className="settings-button" disabled={busy}>
              {busy ? 'Проверяем…' : 'Проверить импорт'}
            </button>
          </>
        )}
      </ActionForm>
      <p role="status">{message}</p>
      {preview && (
        <>
          <p>
            {Object.entries(preview.summary)
              .map(([k, v]) => (names[k] || k) + ': ' + v)
              .join(' · ')}
          </p>
          {preview.plans.map((p) => (
            <article className="settings-card" key={p.candidateId}>
              <h3>
                Первичная #{p.candidateId} · {names[p.status] || p.status}
              </h3>
              <p>
                {p.companyName || 'Компания не определена'}
                {p.targetId ? ' → основная #' + p.targetId : ''}
              </p>
              {p.reason && <p role="status">{p.reason}</p>}
              <p>Роли: {p.rolePaths.join('; ') || 'Не определены'}.</p>
              {p.code === 'roles_pending' && (
                <ActionForm
                  lockWhileBusy
                  onSubmit={async () => {
                    const at = epoch.current;
                    const result = await mutate<{ queued: number }>(
                      '/api/vacancy-import/roles/' + p.candidateId,
                      'POST',
                      {},
                    );
                    if (at === epoch.current) {
                      setPreview(undefined);
                      setMessage(
                        result.queued
                          ? 'Определение ролей поставлено в очередь. Повторите проверку после обработки.'
                          : 'Актуальные роли уже сохранены. Повторите проверку импорта.',
                      );
                    }
                  }}
                >
                  {(busy) => (
                    <>
                      <p className="resume-hint">
                        Используется выбранная генеративная модель. Этот отдельный запрос может
                        расходовать токены; повтор при неизменных данных использует сохранённый
                        результат.
                      </p>
                      <button className="settings-button secondary" disabled={busy}>
                        Определить конечные роли
                      </button>
                    </>
                  )}
                </ActionForm>
              )}
              {p.possibleDuplicates.length > 0 && (
                <>
                  <h4>Возможные совпадения</h4>
                  {p.possibleDuplicates.map((d) => (
                    <div className="parser-record" key={d.id}>
                      <p>
                        Основная #{d.id} · {d.title} ·{' '}
                        <a
                          href={safeUrl(d.url) || undefined}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          Источник ↗
                        </a>
                      </p>
                      <button
                        className="settings-button secondary"
                        onClick={() => resolve(p.candidateId, { existingVacancyId: d.id })}
                      >
                        Связать с #{d.id}
                      </button>
                    </div>
                  ))}
                  {p.status === 'possible_duplicate' && (
                    <button
                      className="settings-button secondary"
                      onClick={() => resolve(p.candidateId, { createNew: true })}
                    >
                      Это другая вакансия: разрешить создание новой
                    </button>
                  )}
                </>
              )}
              <details>
                <summary>Связать с другой существующей карточкой</summary>
                <ExistingTarget id={p.candidateId} onChoose={resolve} />
              </details>
              {p.changes.length > 0 && (
                <div className="docs-table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Поле</th>
                        <th>Сейчас</th>
                        <th>После импорта</th>
                        <th>Причина</th>
                      </tr>
                    </thead>
                    <tbody>
                      {p.changes.map((f) => (
                        <tr key={f.field}>
                          <th>{names[f.field] || f.field}</th>
                          <td>
                            <pre>{show(f.before)}</pre>
                          </td>
                          <td>
                            <pre>{show(f.after)}</pre>
                          </td>
                          <td>{f.reason}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <p>Роли после безопасного объединения: {p.rolePaths.join('; ') || '—'}</p>
              {p.sourceUrls && (
                <details>
                  <summary>Сохраняемые источники</summary>
                  {p.sourceUrls.map((url) => (
                    <p key={url}>
                      <a href={safeUrl(url) || undefined} target="_blank" rel="noopener noreferrer">
                        {url}
                      </a>
                    </p>
                  ))}
                </details>
              )}
              {p.unmappedMetadata && (
                <details>
                  <summary>Дополнительные сведения источника</summary>
                  <pre>{JSON.stringify(p.unmappedMetadata, null, 2)}</pre>
                </details>
              )}
              {p.notes?.map((note) => (
                <p className="resume-hint" key={note}>
                  {note}
                </p>
              ))}
              <button
                className="settings-button secondary"
                onClick={() => setHistoryId(p.candidateId)}
              >
                История импорта #{p.candidateId}
              </button>
            </article>
          ))}
          <ActionForm
            lockWhileBusy
            onSubmit={async () => {
              if (
                !importable ||
                !window.confirm(
                  'Импортировать просмотренный пакет? Будут применены только показанные безопасные изменения.',
                )
              )
                return;
              const at = epoch.current;
              await mutate('/api/vacancy-import/batches/' + preview.batch.id + '/confirm', 'POST', {
                confirmed: true,
              });
              if (at === epoch.current) {
                setPreview(undefined);
                setMessage('Пакет подтверждён. Сохранённый прогресс отображается ниже.');
                q.reload();
              }
            }}
          >
            {(busy) => (
              <button className="settings-button" disabled={busy || !importable}>
                Импортировать
              </button>
            )}
          </ActionForm>
        </>
      )}
      <h3>Пакеты импорта</h3>
      {batches.map((b) => (
        <article className="settings-card" key={b.id}>
          <p>
            {dateLabel(b.createdAt)} · {b.state} · {b.completed}/{b.total}
          </p>
          <details>
            <summary>Результаты пакета</summary>
            {b.items.map((i) => (
              <p key={i.id}>
                Первичная #{i.id}: {i.outcome}
                {i.result
                  ? ' → основная #' + i.result.vacancyId + ' (' + i.result.action + ')'
                  : ''}
                {i.reason ? ' · ' + i.reason : ''}
              </p>
            ))}
          </details>
          {!['preview', 'completed'].includes(b.state) && (
            <ActionForm
              lockWhileBusy
              onSubmit={async () => {
                await mutate('/api/vacancy-import/batches/' + b.id + '/run', 'POST', {});
                q.reload();
                history.reload();
              }}
            >
              {(busy) => (
                <button
                  className="settings-button secondary"
                  disabled={busy || b.state === 'running'}
                >
                  Продолжить подтверждённый пакет
                </button>
              )}
            </ActionForm>
          )}
        </article>
      ))}
      <button className="settings-button secondary" onClick={q.reload}>
        Обновить пакеты
      </button>
      {historyId && (
        <article className="settings-card">
          <h3>История первичной #{historyId}</h3>
          <State loading={!history.data && history.loading} error={history.error}>
            {history.data?.history.map((h) => (
              <details key={h.id}>
                <summary>
                  {dateLabel(h.processed_at)} · {h.action} · {h.status} · основная #
                  {h.vacancy_id || '—'}
                </summary>
                <p>{h.message}</p>
                <pre>{h.changes_json}</pre>
              </details>
            ))}
          </State>
        </article>
      )}
    </section>
  );
}
function ExistingTarget({
  id,
  onChoose,
}: {
  id: number;
  onChoose: (id: number, resolution: Resolution) => void;
}) {
  const [target, setTarget] = useState('');
  return (
    <ActionForm
      onSubmit={async () => {
        const existingVacancyId = Number(target);
        if (!Number.isSafeInteger(existingVacancyId) || existingVacancyId < 1)
          throw new Error('Укажите ID основной вакансии.');
        onChoose(id, { existingVacancyId });
      }}
    >
      {(busy) => (
        <>
          <Field label="ID основной вакансии">
            <input
              className="settings-input"
              type="number"
              min={1}
              required
              value={target}
              onChange={(e) => setTarget(e.target.value)}
            />
          </Field>
          <button className="settings-button secondary" disabled={busy}>
            Выбрать карточку и перепроверить
          </button>
        </>
      )}
    </ActionForm>
  );
}
