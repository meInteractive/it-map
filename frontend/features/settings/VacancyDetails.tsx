import { useEffect, useRef, useState } from 'react';
import { mutate, useApi, onCacheEvent } from '../../api/client';
import { ActionForm, Field, State, dateLabel } from '../../components/Common';
import { Markdown } from '../../components/Markdown';
interface Item {
  id: number;
  outcome: string;
  action: string;
  attempts: number;
  error: { code: string; message: string } | null;
}
interface Job {
  id: string;
  state: string;
  reason: string;
  selected: number;
  completed: number;
  canResume: boolean;
  durationMs: number;
  items: Item[];
}
interface Dashboard {
  statistics: Record<
    | 'accepted'
    | 'pendingFetch'
    | 'textLoaded'
    | 'pendingLLM'
    | 'extracted'
    | 'ready'
    | 'fetchErrors'
    | 'llmErrors',
    number
  >;
  jobs: Job[];
  candidates: {
    id: number;
    titleRaw: string;
    companyName: string | null;
    companyNameRaw: string;
    vacancyUrl: string | null;
    rawState: string | null;
    extractionId: string | null;
  }[];
}
interface Extraction {
  id: string;
  model_id: string | null;
  provider: string;
  processed_at: string;
  duration_ms: number;
  cost_usd: number | null;
  input_tokens: number | null;
  output_tokens: number | null;
  status: string;
  error_code: string | null;
  diagnostics: string;
  extracted_data: string | null;
  extractedData?: Record<string, unknown>;
}
interface Detail {
  candidate: {
    id: number;
    titleRaw: string;
    companyName: string | null;
    companyNameRaw: string;
    vacancyUrl: string | null;
  };
  currentResults: { roleId: number; name: string; decision: string | null }[];
  accepted: boolean;
  eligible: boolean;
  readyForImport: boolean;
  rawStatus: string;
  llmStatus: string;
  markdown: string | null;
  snapshot: {
    id: string;
    content_hash: string;
    content_status: string;
    fetched_at: string;
    diagnostics?: string;
    firecrawl_mode: string;
    firecrawl_credits: number | null;
    final_url: string;
  } | null;
  extraction: Extraction | null;
  fetchError: { message: string; error_code: string } | null;
  llmError: Extraction | null;
  history: {
    snapshots: { id: string; content_hash: string; content_status: string; fetched_at: string }[];
    extractions: Extraction[];
  };
}
const money = (value: number | null) =>
  value === null ? 'неизвестна' : value === 0 ? '$0' : '$' + value.toFixed(6);
function Inspector({ id, onChange }: { id: number; onChange: () => void }) {
  const q = useApi<Detail>('/api/vacancy-details/' + id),
    [message, setMessage] = useState(''),
    intent = useRef<{ action: string; id: string } | undefined>(undefined),
    epoch = useRef(0);
  useEffect(
    () =>
      onCacheEvent((e) => {
        if (e.type === 'reset') {
          epoch.current++;
          intent.current = undefined;
          setMessage('');
        }
      }),
    [],
  );
  async function process(action: string) {
    if (
      action === 'refresh' &&
      !window.confirm(
        'Заново загрузить страницу через провайдера источника (Apify для HH, Firecrawl для остальных)? Запрос расходует его бюджет. Изменённый текст получит новую версию и будет отправлен в LLM.',
      )
    )
      return;
    if (intent.current?.action !== action) intent.current = { action, id: crypto.randomUUID() };
    const at = epoch.current;
    const result = await mutate<{ queued: number; execution: string; reason?: string }>(
      '/api/vacancy-details/jobs',
      'POST',
      {
        requestId: intent.current.id,
        candidateId: id,
        action,
        ...(action === 'refresh' ? { confirmed: true } : {}),
      },
    );
    if (at !== epoch.current) return;
    intent.current = undefined;
    setMessage(
      result.queued
        ? 'Пакет создан. Результат появится после выполнения.'
        : result.reason || 'Все выбранные этапы уже актуальны.',
    );
    q.reload();
    onChange();
  }
  const d = q.data;
  return (
    <article className="settings-card">
      <h3>Первичная вакансия #{id}</h3>
      <State loading={!d && q.loading} error={q.error}>
        {d && (
          <>
            <h4>{d.candidate.titleRaw}</h4>
            <p>
              {d.candidate.companyName || d.candidate.companyNameRaw || 'Компания не указана'} ·{' '}
              {d.candidate.vacancyUrl && (
                <a href={d.candidate.vacancyUrl} target="_blank" rel="noopener noreferrer">
                  Источник ↗
                </a>
              )}
            </p>
            <p>
              JEV:{' '}
              {d.currentResults.map((r) => r.name + ': ' + (r.decision || 'ожидается')).join('; ')}.
            </p>
            <p>
              Текст: {d.rawStatus}. LLM: {d.llmStatus}. Готова к импорту:{' '}
              {d.readyForImport ? 'да' : 'нет'}.
            </p>
            {!d.eligible && (
              <p role="status">
                Обработка доступна только с актуальным match активного направления и допустимым URL.
              </p>
            )}
            {d.fetchError && <p className="error">Загрузка: {d.fetchError.message}</p>}
            {d.llmError && (
              <p className="error">
                LLM: {JSON.parse(d.llmError.diagnostics).message || d.llmError.error_code}
              </p>
            )}
            <ActionForm lockWhileBusy onSubmit={() => process('pipeline')}>
              {(busy) => (
                <button className="settings-button" disabled={busy || !d.eligible}>
                  Обработать отсутствующие этапы
                </button>
              )}
            </ActionForm>
            <ActionForm lockWhileBusy onSubmit={() => process('fetch')}>
              {(busy) => (
                <button
                  className="settings-button secondary"
                  disabled={busy || !d.eligible || d.rawStatus === 'loaded'}
                >
                  Загрузить отсутствующий текст
                </button>
              )}
            </ActionForm>
            <ActionForm lockWhileBusy onSubmit={() => process('llm')}>
              {(busy) => (
                <button
                  className="settings-button secondary"
                  disabled={busy || !d.eligible || d.rawStatus !== 'loaded'}
                >
                  Повторить LLM по сохранённому тексту
                </button>
              )}
            </ActionForm>
            <ActionForm lockWhileBusy onSubmit={() => process('refresh')}>
              {(busy) => (
                <button className="settings-button secondary" disabled={busy || !d.eligible}>
                  Обновить исходный текст…
                </button>
              )}
            </ActionForm>
            <p role="status">{message}</p>
            <p className="resume-hint">
              При неизменных тексте, промте, схеме и настройках модели используется готовый
              результат. Для перерасчёта измените промт или модель.
            </p>
            {d.snapshot && (
              <>
                <p>
                  Снимок {d.snapshot.id} · {dateLabel(d.snapshot.fetched_at)} ·{' '}
                  {d.snapshot.diagnostics && JSON.parse(d.snapshot.diagnostics).provider === 'apify'
                    ? 'Apify ' + JSON.parse(d.snapshot.diagnostics).profile
                    : 'Firecrawl ' +
                      d.snapshot.firecrawl_mode +
                      ' · кредиты: ' +
                      (d.snapshot.firecrawl_credits ?? 'неизвестны')}
                </p>
                <p className="resume-hint">SHA-256: {d.snapshot.content_hash}</p>
                <details>
                  <summary>Исходный Markdown ({d.markdown?.length || 0} символов)</summary>
                  <Markdown value={d.markdown || ''} />
                </details>
              </>
            )}
            {d.extraction && (
              <>
                <p>
                  {d.extraction.provider} · {d.extraction.model_id || 'модель неизвестна'} ·{' '}
                  {dateLabel(d.extraction.processed_at)} · {d.extraction.duration_ms} мс · стоимость{' '}
                  {money(d.extraction.cost_usd)} · токены {d.extraction.input_tokens ?? '?'}/
                  {d.extraction.output_tokens ?? '?'}
                </p>
                <p className="resume-hint">
                  Расчётная стоимость, если тариф известен, отмечена costEstimated в диагностике.
                </p>
                <details open>
                  <summary>Структурированные поля</summary>
                  <pre>{JSON.stringify(d.extraction.extractedData, null, 2)}</pre>
                </details>
                <details>
                  <summary>Диагностика источника</summary>
                  <pre>{JSON.stringify(JSON.parse(d.extraction.diagnostics), null, 2)}</pre>
                </details>
              </>
            )}
            <details>
              <summary>
                История: снимков {d.history.snapshots.length}, обработок{' '}
                {d.history.extractions.length} (до 100 последних)
              </summary>
              {d.history.snapshots.map((s) => (
                <p key={s.id}>
                  {dateLabel(s.fetched_at)} · {s.content_status} · {s.content_hash}
                </p>
              ))}
              {d.history.extractions.map((e) => (
                <details key={e.id}>
                  <summary>
                    {dateLabel(e.processed_at)} · {e.model_id || e.provider} · {e.status} ·
                    стоимость {money(e.cost_usd)}
                  </summary>
                  <pre>{e.extracted_data || e.diagnostics}</pre>
                </details>
              ))}
            </details>
          </>
        )}
      </State>
      <button className="settings-button secondary" onClick={q.reload}>
        Обновить карточку
      </button>
    </article>
  );
}
export default function VacancyDetails() {
  const q = useApi<Dashboard>('/api/vacancy-details'),
    [candidate, setCandidate] = useState(''),
    [selected, setSelected] = useState<number>(),
    [limit, setLimit] = useState(20),
    [message, setMessage] = useState(''),
    intent = useRef<string | undefined>(undefined),
    epoch = useRef(0);
  useEffect(
    () =>
      onCacheEvent((e) => {
        if (e.type === 'reset') {
          epoch.current++;
          intent.current = undefined;
          setSelected(undefined);
          setMessage('');
        }
      }),
    [],
  );
  const pending = q.data?.jobs?.some((j) => ['queued', 'running'].includes(j.state));
  useEffect(() => {
    if (!pending) return;
    const timer = setInterval(q.reload, 3000);
    return () => clearInterval(timer);
  }, [pending]);
  const labels: Record<keyof Dashboard['statistics'], string> = {
    accepted: 'Подходящих первичных',
    pendingFetch: 'Ожидают текста',
    textLoaded: 'Текст загружен',
    pendingLLM: 'Ожидают LLM',
    extracted: 'Структурированы',
    ready: 'Готовы к импорту',
    fetchErrors: 'Ошибки загрузки',
    llmErrors: 'Ошибки LLM',
  };
  return (
    <section className="settings-card vacancy-details">
      <h2>Обработка полных текстов</h2>
      <p className="resume-hint">
        JEV match → исходный Markdown → структурированные поля. Готовность учитывает актуальные
        роли, текст, промт и модель. Основные карточки вакансий появятся на следующем этапе импорта.
      </p>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && (
          <>
            <dl className="fulltext-stats">
              {(Object.keys(labels) as (keyof typeof labels)[]).map((k) => (
                <div key={k}>
                  <dt>{labels[k]}</dt>
                  <dd>{q.data!.statistics[k]}</dd>
                </div>
              ))}
            </dl>
            <ActionForm
              lockWhileBusy
              onSubmit={async () => {
                intent.current ??= crypto.randomUUID();
                const at = epoch.current;
                const result = await mutate<{ queued: number; execution: string; reason?: string }>(
                  '/api/vacancy-details/jobs',
                  'POST',
                  { requestId: intent.current, limit },
                );
                if (at === epoch.current) {
                  intent.current = undefined;
                  setMessage(
                    result.queued
                      ? 'Добавлено в пакет: ' + result.queued + '.'
                      : 'Нет ожидающих подходящих вакансий.',
                  );
                  q.reload();
                }
              }}
            >
              {(busy) => (
                <>
                  <Field label="Размер пакета (1–20)">
                    <input
                      className="settings-input"
                      type="number"
                      required
                      min={1}
                      max={20}
                      value={limit}
                      onChange={(e) => {
                        setLimit(Number(e.target.value));
                        intent.current = undefined;
                      }}
                    />
                  </Field>
                  <button className="settings-button" disabled={busy}>
                    Обработать ожидающие подходящие вакансии
                  </button>
                </>
              )}
            </ActionForm>
            <p role="status">{message}</p>
            <button className="settings-button secondary" onClick={q.reload}>
              Обновить статистику
            </button>
            <ActionForm
              onSubmit={async () => {
                setSelected(Number(candidate));
              }}
            >
              {(busy) => (
                <>
                  <Field label="ID первичной вакансии">
                    <input
                      className="settings-input"
                      type="number"
                      min={1}
                      required
                      value={candidate}
                      onChange={(e) => setCandidate(e.target.value)}
                    />
                  </Field>
                  <button className="settings-button secondary" disabled={busy}>
                    Открыть результат
                  </button>
                </>
              )}
            </ActionForm>
            <details>
              <summary>Последние подходящие вакансии (до 50)</summary>
              {q.data.candidates.map((c) => (
                <div className="parser-record" key={c.id}>
                  <button className="settings-button secondary" onClick={() => setSelected(c.id)}>
                    #{c.id} · {c.titleRaw}
                  </button>
                  <p>
                    {c.companyName || c.companyNameRaw} ·{' '}
                    {c.rawState === 'valid' ? 'текст сохранён' : 'ожидается текст'} ·{' '}
                    {c.extractionId ? 'структурирована' : 'ожидается LLM'}
                  </p>
                </div>
              ))}
            </details>
            <h3>Пакеты</h3>
            <p className="resume-hint">
              Пакеты выполняет Go-воркер. Завершённые этапы сохраняются, а повтор доступен для
              заданий, которые можно безопасно запустить снова.
            </p>
            {q.data.jobs.map((j) => (
              <article className="settings-card" key={j.id}>
                <p>
                  {j.state} · {j.completed}/{j.selected} · {Math.round(j.durationMs / 1000)} с
                </p>
                {j.reason && <p role="status">{j.reason}</p>}
                <details>
                  <summary>Записи пакета</summary>
                  {j.items.map((i) => (
                    <p key={i.id}>
                      #{i.id}: {i.outcome} · попыток {i.attempts}
                      {i.error ? ' · ' + i.error.message : ''}
                    </p>
                  ))}
                </details>
                {j.canResume && (
                  <ActionForm
                    lockWhileBusy
                    onSubmit={async () => {
                      await mutate('/api/vacancy-details/jobs/' + j.id + '/run', 'POST', {});
                      q.reload();
                    }}
                  >
                    {(busy) => (
                      <button className="settings-button secondary" disabled={busy}>
                        {busy ? 'Продолжаем…' : 'Продолжить пакет'}
                      </button>
                    )}
                  </ActionForm>
                )}
              </article>
            ))}
          </>
        )}
      </State>
      {selected && <Inspector key={selected} id={selected} onChange={q.reload} />}
    </section>
  );
}
