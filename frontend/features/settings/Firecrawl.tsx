import { CatalogSourceScheduling } from './CatalogSourceScheduling';
import type { ApifyState } from './Apify';
import CopyDebugJSON from './CopyDebugJSON';
import { firecrawlUsageSnapshot } from '../../../shared/provider-debug.mjs';
import { useContext, useEffect, useRef, useState } from 'react';
import { useApi, mutate, request, onCacheEvent } from '../../api/client';
import { ActionForm, ErrorText, Field, State, dateLabel } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';
export interface FirecrawlState {
  readOnly?: boolean;
  canUpdateKey?: boolean;
  mode: 'free' | 'hobby';
  profiles: Record<
    'free' | 'hobby',
    {
      configured: boolean;
      keyMask: string;
      connectionStatus: string;
      lastError: string;
      checkedAt: string | null;
    }
  >;
  sameKey: boolean;
  limits: {
    credits: number;
    scrapePerMinute: number;
    browsers: number;
    appConcurrency: number;
    priceUsd: number;
  };
  configured: boolean;
  keyMask: string;
  enabled: boolean;
  favoritesOnly: boolean;
  maxPages: number;
  concurrency: 1;
  timeoutMs: number;
  proxy: 'basic' | 'enhanced';
  enhancedAllowed: boolean;
  revision: number;
  connectionStatus: string;
  lastError: string;
  checkedAt: string | null;
}
export interface ListingConfig {
  useEnhancedProxy?: boolean;
  adapter: string;
  html: boolean;
  titleClass: string;
  detailPathPrefix: string;
  allowedHosts: string[];
  pagination: { queryParam: string } | null;
}
export interface ParsingSource {
  companyId: number | null;
  agencyId?: number | null;
  ownerKey?: string;
  entityType?: string;
  companyName: string;
  sourceId: string;
  sourceName: string;
  url: string;
  supported: boolean;
  reason: string | null;
  enabled: boolean;
  method: string;
  config: ListingConfig;
  revision: number;
  lastSuccessAt: string | null;
  lastError: string;
}
export interface DiscoveryResult {
  rawRows?: number;
  quarantinedCount?: number;
  coverage?: {
    datasetComplete?: boolean;
    hhComplete?: boolean;
    total?: number;
    complete?: boolean;
  };
  provider?: string;
  apifyProfile?: string;
  apifyRunId?: string;
  runId: string;
  classification?: {
    queued: number;
    reused: number;
    jobIds: string[];
    execution?: string;
    error?: string;
    reason?: string;
  };
  paused?: { code: string; pageUrl: string; visited: string[]; remainingPages: number } | null;
  status: 'complete' | 'partial' | 'error';
  source: {
    companyId: number;
    companyName: string;
    sourceId: string;
    sourceName: string;
    url: string;
  };
  mode: string;
  adapter: string;
  proxy: string;
  maxPages: number;
  requests: number;
  loadedPages: number;
  found: number;
  newCount: number;
  existingCount: number;
  savedNew: number;
  savedExisting: number;
  durationMs: number;
  creditsReported: number | null;
  creditsEstimate: number;
  creditEstimateNote: string;
  expiresAt: string;
  savedAt?: string;
  errors: {
    code: string;
    message: string;
    providerStatus: number | null;
    targetStatus: number | null;
  }[];
  saveErrors: { title: string; message: string }[];
  warnings: string[];
  jobs: {
    title: string;
    url: string;
    existingId: number | null;
    saveState: 'unsaved' | 'new' | 'existing' | 'error';
    saveError?: string;
    processingStatus?: string;
  }[];
  pages: {
    url: string;
    finalUrl?: string;
    found?: number;
    providerStatus: number | null;
    targetStatus: number | null;
    diagnostics?: {
      hasMarkdown: boolean;
      hasHtml: boolean;
      hasLinks: boolean;
      linkCount: number;
      pairCount: number;
      rejected: number;
      unpaired: number;
      ambiguous: number;
    };
    error?: { message: string };
  }[];
}
function ConnectionForm({ state, mode }: { state: FirecrawlState; mode: 'free' | 'hobby' }) {
  const profile =
    state.profiles?.[mode] ??
    (mode === 'free'
      ? state
      : {
          configured: false,
          keyMask: '',
          connectionStatus: 'missing',
          lastError: '',
          checkedAt: null,
        });
  const [key, setKey] = useState(''),
    [message, setMessage] = useState('');
  const q = useApi<FirecrawlState>('/api/firecrawl/settings');
  useDirty(!!key);
  const names: Record<string, string> = {
    missing: 'Ключ не настроен',
    unchecked: 'Подключение ещё не проверено',
    connected: 'Подключение проверено',
    error: 'Ошибка подключения',
  };
  return (
    <article className="settings-card">
      <h3>Подключение Firecrawl {mode === 'free' ? 'Free' : 'Hobby'}</h3>
      <p>
        {names[profile.connectionStatus] || profile.connectionStatus}
        {profile.keyMask && <> · {profile.keyMask}</>}
      </p>
      <ErrorText error={profile.lastError} />
      {state.readOnly && mode === 'hobby' && state.mode === 'hobby' && (
        <p className="resume-hint">
          При замене активного ключа Hobby Firecrawl переключится на Free.
        </p>
      )}
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          if (key.trim().startsWith('apify_api_')) {
            throw new Error(
              'Это токен Apify. Сохраните его в разделе «Подключения и тариф Apify», выбрав Free или Starter.',
            );
          }
          await mutate('/api/firecrawl/key', 'PUT', {
            apiKey: key,
            revision: state.revision,
            mode,
          });
          setKey('');
          setMessage('Ключ сохранён. Проверьте подключение.');
        }}
      >
        {(busy) => (
          <>
            <Field label={'API-ключ Firecrawl ' + (mode === 'free' ? 'Free' : 'Hobby')}>
              <input
                className="settings-input"
                type="password"
                autoComplete="new-password"
                value={key}
                onChange={(e) => setKey(e.target.value)}
                placeholder="fc-…"
                required
              />
            </Field>
            <button className="settings-button" disabled={busy || !key.trim()}>
              Сохранить ключ Firecrawl {mode === 'free' ? 'Free' : 'Hobby'}
            </button>
          </>
        )}
      </ActionForm>
      {(!state.readOnly || state.canUpdateKey) && (
        <ActionForm
          lockWhileBusy
          disabled={!profile.configured}
          onSubmit={async () => {
            try {
              const response = await mutate<{ remainingCredits: number }>(
                '/api/firecrawl/check',
                'POST',
                { mode },
              );
              setMessage(
                'Подключение работает. Осталось кредитов: ' +
                  response.remainingCredits.toLocaleString('ru-RU') +
                  '.',
              );
            } catch (error) {
              setMessage('');
              q.reload();
              throw error;
            }
          }}
        >
          {(busy) => (
            <button className="settings-button secondary" disabled={busy || !profile.configured}>
              {busy ? 'Проверяем…' : 'Проверить подключение'}
            </button>
          )}
        </ActionForm>
      )}
      <p className="resume-status" role="status">
        {message}
      </p>
      {(!state.readOnly || state.canUpdateKey) && (
        <p className="resume-hint">
          Проверка подключения не загружает сайты. Последняя проверка:{' '}
          {dateLabel(profile.checkedAt)}.
        </p>
      )}
    </article>
  );
}
function ModeForm({ state }: { state: FirecrawlState }) {
  const hobby = state.mode === 'hobby';
  return (
    <article className="settings-card">
      <h3>Режим Firecrawl</h3>
      <p>{hobby ? 'Платный (Hobby)' : 'Бесплатный (Free)'}</p>
      <p>
        {hobby
          ? 'Возможности и лимиты Hobby, приблизительно $19 в месяц и до 5000 кредитов. Требуется заранее оформленная подписка Firecrawl.'
          : 'Бесплатный режим Firecrawl. Лимит до 1025 кредитов за расчётный месяц. Платные возможности и повышенные лимиты отключены.'}
      </p>
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          if (
            !hobby &&
            !window.confirm(
              'Вы разрешаете it-map использовать повышенные лимиты Firecrawl Hobby. Подписка оплачивается отдельно в Firecrawl. Дополнительная покупка кредитов не разрешается. Подтверждаете, что подписка Hobby уже оформлена, а pay-as-you-go выключен?',
            )
          )
            return;
          await mutate('/api/firecrawl/mode', 'PUT', {
            mode: hobby ? 'free' : 'hobby',
            revision: state.revision,
            ...(!hobby ? { confirmed: true } : {}),
          });
        }}
      >
        {(busy) => (
          <label>
            <input
              type="checkbox"
              checked={hobby}
              disabled={busy || (!hobby && !state.profiles?.hobby.configured)}
              onChange={(e) => e.currentTarget.form?.requestSubmit()}
            />{' '}
            Разрешить использование платного тарифа Firecrawl Hobby
          </label>
        )}
      </ActionForm>
      {!state.profiles?.hobby.configured && <p>Для включения Hobby сначала сохраните его ключ.</p>}
      <p className="resume-hint">
        Переключатель управляет разрешениями it-map. Подписка и биллинг управляются отдельно в
        Firecrawl. Выключение блокирует новые платные запросы; уже отправленный запрос может
        завершиться со списанием кредитов.
      </p>
      <p className="resume-hint">
        Для изоляции используйте разные команды Firecrawl. Ключи одной команды расходуют общий
        баланс. Программный профиль Free не отменяет оплату подписки у провайдера.
      </p>
      {state.sameKey && <p>В обоих профилях сохранён один ключ: баланс и тариф Firecrawl общие.</p>}
    </article>
  );
}
export interface FirecrawlBudgetView {
  mode: 'free' | 'hobby';
  fresh: boolean;
  status: string;
  reason: string;
  checkedAt: number | null;
  limits: { credits: number; scrapePerMinute: number; browsers: number; appConcurrency: number };
  budget: {
    providerRemaining: number;
    providerPlanCredits: number;
    providerUsedEstimate: number | null;
    localReported: number;
    localEstimated: number;
    reserved: number;
    effectiveUsed: number;
    remaining: number;
    periodStart: string;
    periodEnd: string;
    minimumReserve: number;
  } | null;
}
export function FirecrawlBudget({ mode }: { mode: 'free' | 'hobby' }) {
  const q = useApi<FirecrawlBudgetView>('/api/firecrawl/usage?mode=' + mode);
  const [now, setNow] = useState(Date.now());
  const session = useApi<{ isAdmin: boolean }>('/api/session');
  const isAuthorized = () => Boolean(session.data?.isAdmin && !session.error);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(timer);
  }, []);
  const view = q.data,
    fresh = !!(view?.fresh && view.checkedAt && now - view.checkedAt <= 60000);
  return (
    <article className="settings-card">
      <div className="scheduler-actions">
        <h3>Бюджет Firecrawl {mode === 'hobby' ? 'Hobby' : 'Free'}</h3>
        <CopyDebugJSON
          section="firecrawl_usage"
          isAuthorized={isAuthorized}
          disabled={!view || !!q.error || !isAuthorized()}
          getSnapshot={() => firecrawlUsageSnapshot(view!)}
        />
      </div>
      <State loading={!view && q.loading} error={q.error}>
        {view && (
          <>
            <p>
              Лимит: {view.limits.credits.toLocaleString('ru-RU')} кредитов за расчётный период.
              Scrape: {view.limits.scrapePerMinute}/мин, параллельность приложения:{' '}
              {view.limits.appConcurrency}.
            </p>
            <p>
              Обновлено: {dateLabel(view.checkedAt ? new Date(view.checkedAt).toISOString() : null)}
              .
            </p>
            {fresh && view.budget ? (
              <>
                <p>
                  Период: {dateLabel(view.budget.periodStart)} → {dateLabel(view.budget.periodEnd)}.
                </p>
                <p>
                  По API Firecrawl: пакет {view.budget.providerPlanCredits}, остаток{' '}
                  {view.budget.providerRemaining}. Использование по разнице баланса:{' '}
                  {view.budget.providerUsedEstimate ?? 'неизвестно'} (оценка).
                </p>
                {mode === 'free' && view.budget.providerPlanCredits > view.limits.credits && (
                  <p className="resume-hint">
                    Ключ относится к пакету {view.budget.providerPlanCredits} кредитов. Профиль Free
                    ограничивает it-map до {view.limits.credits} и не отменяет подписку Firecrawl.
                  </p>
                )}
                <p>
                  Журнал it-map: подтверждено {view.budget.localReported}, неизвестный расход и
                  резервы, верхняя оценка {view.budget.localEstimated}, активный резерв{' '}
                  {view.budget.reserved}.
                </p>
                <p>
                  Верхняя оценка использования: {view.budget.effectiveUsed} / {view.limits.credits}.
                  Безопасный остаток: {view.budget.remaining}.
                </p>
                <p role="status">
                  Статус: {view.status === 'available' ? 'Доступен' : view.reason || 'Заблокирован'}
                  .
                </p>
              </>
            ) : (
              <p role="status">
                Текущие значения неизвестны: {view.reason || 'статистика устарела'}. Обновите
                статистику.
              </p>
            )}
            <p className="resume-hint">
              Перед каждым Scrape сервер проверяет статистику заново. Расход API и локальный журнал
              суммируются консервативно, поскольку API не подтверждает, какие запросы уже включены в
              баланс. Лимит может остановить сбор раньше полного расходования пакета.
            </p>
          </>
        )}
      </State>
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          try {
            await mutate('/api/firecrawl/usage/refresh', 'POST', { mode });
            setNow(Date.now());
          } catch (e) {
            q.reload();
            throw e;
          }
        }}
      >
        {(busy) => (
          <button className="settings-button secondary" disabled={busy}>
            {busy ? 'Обновляем…' : 'Обновить статистику'}
          </button>
        )}
      </ActionForm>
      {mode === 'hobby' && (
        <p className="resume-hint">
          Абонентская плата и биллинг управляются в Firecrawl независимо от переключателя. Выключите
          pay-as-you-go и задайте расход ключа в кабинете. it-map не покупает дополнительные
          кредиты.
        </p>
      )}
    </article>
  );
}
function LimitsForm({ state }: { state: FirecrawlState }) {
  const [enabled, setEnabled] = useState(state.enabled),
    [maxPages, setPages] = useState(state.maxPages),
    [timeoutMs, setTimeoutMs] = useState(state.timeoutMs),
    [proxy, setProxy] = useState(state.proxy),
    [enhancedAllowed, setEnhanced] = useState(state.enhancedAllowed);
  useDirty(
    enabled !== state.enabled ||
      maxPages !== state.maxPages ||
      timeoutMs !== state.timeoutMs ||
      proxy !== state.proxy ||
      enhancedAllowed !== state.enhancedAllowed,
  );
  return (
    <article className="settings-card">
      <h3>Сбор через Firecrawl</h3>
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          await mutate('/api/firecrawl/settings', 'PUT', {
            enabled,
            maxPages,
            timeoutMs,
            concurrency: 1,
            proxy,
            enhancedAllowed,
            revision: state.revision,
          });
        }}
      >
        {(busy) => (
          <>
            <label>
              <input
                type="checkbox"
                checked={enabled}
                disabled={!state.configured}
                onChange={(e) => setEnabled(e.target.checked)}
              />{' '}
              Firecrawl включён
            </label>
            <p className="resume-hint">
              Фильтр избранного общий для всех сервисов и меняется во вкладке «Источники и правила».
              Параметры ниже используются также автоматическим сбором.
            </p>
            <details>
              <summary>Расширенные параметры Firecrawl</summary>
              <div className="scheduler-stack">
                <Field label="Максимум страниц источника (1–10)">
                  <input
                    className="settings-input"
                    type="number"
                    min={1}
                    max={10}
                    required
                    value={maxPages}
                    onChange={(e) => setPages(Number(e.target.value))}
                  />
                </Field>
                <Field label="Тайм-аут страницы, секунд (5–60)">
                  <input
                    className="settings-input"
                    type="number"
                    min={5}
                    max={60}
                    required
                    value={timeoutMs / 1000}
                    onChange={(e) => setTimeoutMs(Number(e.target.value) * 1000)}
                  />
                </Field>
                <p>Параллельных запросов: 1.</p>
                <label>
                  <input
                    type="checkbox"
                    disabled={state.mode !== 'hobby'}
                    checked={enhancedAllowed}
                    onChange={(e) => {
                      setEnhanced(e.target.checked);
                      if (!e.target.checked) setProxy('basic');
                    }}
                  />{' '}
                  Разрешить расширенный прокси
                </label>
                <Field label="Режим прокси">
                  <select
                    className="settings-select"
                    value={proxy}
                    onChange={(e) => setProxy(e.target.value as FirecrawlState['proxy'])}
                  >
                    <option value="basic">basic</option>
                    <option value="enhanced" disabled={!enhancedAllowed || state.mode !== 'hobby'}>
                      enhanced
                    </option>
                  </select>
                </Field>
                <p className="resume-hint">
                  Переключение прокси вручную. При блокировке доступа сбор останавливается.
                  Включение не запускает сбор автоматически.
                </p>
              </div>
            </details>
            <button className="settings-button" disabled={busy}>
              Сохранить лимиты
            </button>
          </>
        )}
      </ActionForm>
    </article>
  );
}
function SourceForm({
  source,
  onBusy,
}: {
  source: ParsingSource;
  onBusy: (busy: boolean) => void;
}) {
  const settings = useApi<FirecrawlState>('/api/firecrawl/settings');
  const advancedAllowed = settings.data?.mode === 'hobby' && settings.data.enhancedAllowed;
  const [enabled, setEnabled] = useState(source.enabled),
    [config, setConfig] = useState(source.config),
    [hosts, setHosts] = useState(source.config.allowedHosts.join(', ')),
    [pagination, setPagination] = useState(source.config.pagination?.queryParam || '');
  useDirty(
    enabled !== source.enabled ||
      JSON.stringify(config) !== JSON.stringify(source.config) ||
      hosts !== source.config.allowedHosts.join(', ') ||
      pagination !== (source.config.pagination?.queryParam || ''),
  );
  return (
    <ActionForm
      lockWhileBusy
      onBusyChange={onBusy}
      onSubmit={async () => {
        await mutate(
          '/api/firecrawl/' +
            (source.agencyId
              ? 'agency-sources/' + source.agencyId
              : 'sources/' + source.companyId) +
            '/' +
            source.sourceId,
          'PUT',
          {
            enabled,
            sourceUrl: source.url,
            revision: source.revision,
            config: {
              ...config,
              allowedHosts: hosts
                .split(',')
                .map((h) => h.trim())
                .filter(Boolean),
              pagination: pagination.trim() ? { queryParam: pagination.trim() } : null,
            },
          },
        );
      }}
    >
      {(busy) => (
        <>
          <label>
            <input
              type="checkbox"
              checked={enabled}
              disabled={!source.supported}
              onChange={(e) => setEnabled(e.target.checked)}
            />{' '}
            Парсинг источника включён
          </label>
          {source.method !== 'apify' && (
            <details className="firecrawl-rules">
              <summary>Правила извлечения и навигации</summary>
              <label>
                <input
                  type="checkbox"
                  checked={!!config.useEnhancedProxy}
                  disabled={!advancedAllowed && !config.useEnhancedProxy}
                  onChange={(e) => setConfig({ ...config, useEnhancedProxy: e.target.checked })}
                />{' '}
                Использовать расширенный прокси для этого источника (только разрешённый Hobby)
              </label>
              <Field label="Правило списка">
                <select
                  className="settings-select"
                  value={config.adapter}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      adapter: e.target.value,
                      ...(e.target.value === 'yoomoney' ? { html: true } : {}),
                    })
                  }
                >
                  <option value="generic">Стандартные ссылки вакансий</option>
                  <option value="habr">Хабр Карьера</option>
                  <option value="getmatch">Getmatch</option>
                  <option value="rabota">rabota.ru</option>
                  <option value="selectel">Selectel</option>
                  <option value="yoomoney">ЮMoney</option>
                </select>
              </Field>
              <label>
                <input
                  type="checkbox"
                  disabled={config.adapter === 'yoomoney'}
                  checked={config.html}
                  onChange={(e) =>
                    setConfig({
                      ...config,
                      html: e.target.checked,
                      titleClass: e.target.checked ? config.titleClass : '',
                    })
                  }
                />{' '}
                Получать HTML для уточнения заголовков
              </label>
              <Field label="HTML-класс заголовка внутри ссылки (необязательно)">
                <input
                  className="settings-input"
                  value={config.titleClass}
                  disabled={!config.html}
                  onChange={(e) => setConfig({ ...config, titleClass: e.target.value })}
                  placeholder="vacancy-title"
                />
              </Field>
              <Field label="Путь карточек вакансий (необязательно)">
                <input
                  className="settings-input"
                  value={config.detailPathPrefix}
                  onChange={(e) => setConfig({ ...config, detailPathPrefix: e.target.value })}
                  placeholder="/vacancy/"
                />
              </Field>
              <Field label="Разрешённые дополнительные домены, до 3 через запятую">
                <input
                  className="settings-input"
                  value={hosts}
                  onChange={(e) => setHosts(e.target.value)}
                  placeholder="jobs.company.ru"
                />
              </Field>
              <Field label="Параметр страницы в существующей ссылке «Следующая»">
                <input
                  className="settings-input"
                  value={pagination}
                  onChange={(e) => setPagination(e.target.value)}
                  placeholder="page"
                />
              </Field>
              <p className="resume-hint">
                Используйте правила из проверенного списка вакансий. Перебор адресов и обход
                произвольных ссылок не выполняются.
              </p>
            </details>
          )}
          <button className="settings-button secondary" disabled={busy}>
            Сохранить настройки источника
          </button>
          <p>Последний успешный сбор: {dateLabel(source.lastSuccessAt)}</p>
          <ErrorText error={source.lastError} />
        </>
      )}
    </ActionForm>
  );
}
export function DiscoveryResultView({ result }: { result: DiscoveryResult }) {
  return (
    <div className="classification-result" aria-live="polite">
      <h4>
        {result.source.companyName} · {result.source.sourceName}
      </h4>
      {result.provider === 'apify' && result.paused && (
        <p role="status">
          {result.paused.code === 'apify_running'
            ? 'Actor работает. Автоматическая очередь проверит его следующим тиком; в ручной проверке нажмите «Продолжить сбор».'
            : 'Прогресс сохранён. Сохраните текущую порцию перед продолжением; новые вакансии будут получены следующими порциями.'}
        </p>
      )}
      {result.provider !== 'apify' && result.paused && (
        <p role="status">
          Сбор приостановлен. Найденные пары сохранены в результате; оставшихся страниц:{' '}
          {result.paused.remainingPages}. Можно сохранить найденные и продолжить после
          восстановления бюджета.
        </p>
      )}
      <p>
        Результат:{' '}
        {result.status === 'error'
          ? 'Ошибка обработки'
          : result.status === 'partial'
            ? 'Частичный сбор'
            : 'Сбор выполнен'}
        . Режим: {result.mode}, {result.proxy}.
      </p>
      <p>
        {result.provider === 'yoomoney-public' ? (
          <>
            Получено HTTP-ответов: {result.loadedPages}. Лимит одной порции: {result.maxPages}.
          </>
        ) : (
          <>
            Загружено страниц: {result.loadedPages} / {result.maxPages}.
          </>
        )}{' '}
        {result.provider === 'apify'
          ? 'Запусков Actor'
          : result.provider === 'yoomoney-public'
            ? 'Открытых HTTP-запросов'
            : 'Запросов Scrape'}
        : {result.requests}. Найдено: {result.found}. Новых: {result.newCount}. Уже известных:{' '}
        {result.existingCount}. Время: {(result.durationMs / 1000).toLocaleString('ru-RU')} с.
      </p>
      <p>
        {result.provider === 'apify' ? (
          <>
            Apify {result.apifyProfile || 'Free'}. Расход в USD показан в бюджете Apify. Эта порция:{' '}
            {result.jobs.length} вакансий; найдено всего: {result.found}. Новые и известные выше
            относятся к текущей порции.
          </>
        ) : result.provider === 'yoomoney-public' ? (
          <>
            Открытый каталог ЮMoney. Получено {result.found} вакансий, объявлено:{' '}
            {result.coverage?.total ?? 'ещё не получено'}. Кредиты Firecrawl не списывались.
          </>
        ) : result.creditsReported === null ? (
          <>
            Кредиты: точный расход неизвестен. Оценка: {result.creditsEstimate}.{' '}
            {result.creditEstimateNote}
          </>
        ) : (
          <>Расход Firecrawl: {result.creditsReported} кредитов по ответу API.</>
        )}
      </p>
      {result.savedAt && (
        <p>
          Сохранено новых: {result.savedNew}. Уже существующих: {result.savedExisting}. Ошибок
          сохранения: {result.saveErrors.length}. {dateLabel(result.savedAt)}
        </p>
      )}
      {result.classification && (
        <p role="status">
          Передано на классификацию JEV: {result.classification.queued}. Не требует повторной
          классификации: {result.classification.reused}.{' '}
          {result.classification.error ||
            result.classification.reason ||
            'Прогресс доступен в настройках парсинга.'}
        </p>
      )}
      {result.errors.map((e, i) => (
        <p className="error" key={i} role="alert">
          {e.message}
          {e.providerStatus !== null && <> · HTTP API {e.providerStatus}</>}
          {e.targetStatus !== null && <> · HTTP страницы {e.targetStatus}</>}
        </p>
      ))}
      {result.rawRows !== undefined && (
        <p>
          Просмотрено строк dataset: {result.rawRows}. Отклонено: {result.quarantinedCount || 0}.
          Полнота списка HH не подтверждена источником.
        </p>
      )}
      {result.warnings.map((w, i) => (
        <p key={i}>{w}</p>
      ))}
      {result.saveErrors.map((e, i) => (
        <p className="error" key={i}>
          {e.title}: {e.message}
        </p>
      ))}
      {result.jobs.length > 0 ? (
        <div className="classification-table-scroll">
          <table className="classification-table">
            <thead>
              <tr>
                <th>Название вакансии</th>
                <th>Ссылка</th>
                <th>Состояние</th>
              </tr>
            </thead>
            <tbody>
              {result.jobs.map((j, i) => (
                <tr key={i}>
                  <td>{j.title}</td>
                  <td>
                    <a href={j.url} target="_blank" rel="noopener noreferrer">
                      Открыть
                    </a>
                  </td>
                  <td>
                    {j.saveState === 'error'
                      ? j.saveError
                      : j.saveState === 'new'
                        ? 'Сохранена новая'
                        : j.saveState === 'existing'
                          ? 'Сохранена существующая'
                          : j.existingId
                            ? 'Уже существует'
                            : 'Новая'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : result.status === 'complete' ? (
        <p>
          {result.found
            ? 'Все порции источника обработаны.'
            : 'Вакансии не найдены: источник успешно обработан.'}
        </p>
      ) : (
        <p>Достоверный список вакансий не получен.</p>
      )}
      <details>
        <summary>Диагностика страниц</summary>
        {result.pages.map((p, i) => (
          <div className="parser-diagnostic" key={i}>
            <p>
              <a href={p.url} target="_blank" rel="noopener noreferrer">
                {p.url}
              </a>{' '}
              · HTTP API {p.providerStatus ?? '—'}, страницы {p.targetStatus ?? '—'}
            </p>
            {p.diagnostics && (
              <p>
                Markdown: {p.diagnostics.hasMarkdown ? 'да' : 'нет'}, HTML:{' '}
                {p.diagnostics.hasHtml ? 'да' : 'нет'}, links:{' '}
                {p.diagnostics.hasLinks ? 'да' : 'нет'}. Ссылок: {p.diagnostics.linkCount}, пар:{' '}
                {p.diagnostics.pairCount}, отклонено: {p.diagnostics.rejected}, без заголовка:{' '}
                {p.diagnostics.unpaired}, неоднозначных: {p.diagnostics.ambiguous}.
              </p>
            )}
          </div>
        ))}
      </details>
      <p className="resume-hint">
        {result.paused
          ? 'Приостановленная проверка сохраняется до завершения или восстановления базы.'
          : 'Проверка действует до ' + dateLabel(result.expiresAt) + '.'}{' '}
        Сохранение использует этот результат и не загружает сайт повторно.
      </p>
    </div>
  );
}
function SourceTester({ source, ready }: { source: ParsingSource; ready: boolean }) {
  const catalogSources = useContext(CatalogSourceScheduling);
  const [busy, setBusy] = useState(false),
    [configBusy, setConfigBusy] = useState(false),
    [result, setResult] = useState<DiscoveryResult>();
  const epoch = useRef(0);
  const pending = useApi<{ runs: { runId: string; found: number; paused: { code: string } }[] }>(
    '/api/firecrawl/pending?' +
      (source.agencyId ? 'agencyId=' + source.agencyId : 'companyId=' + source.companyId) +
      '&sourceId=' +
      source.sourceId,
  );
  useEffect(() => {
    const off = onCacheEvent((e) => {
      if (e.type === 'reset') {
        epoch.current++;
        setResult(undefined);
      }
    });
    return () => {
      epoch.current++;
      off();
    };
  }, []);
  return (
    <article className="settings-card">
      <h3>
        {source.companyName} · {source.sourceName}
      </h3>
      <p>
        <a href={source.url} target="_blank" rel="noopener noreferrer">
          {source.url}
        </a>
      </p>
      {source.reason && <p className="error">{source.reason}</p>}
      {!catalogSources && <SourceForm source={source} onBusy={setConfigBusy} />}
      {(pending.data?.runs || []).length > 0 && (
        <details>
          <summary>Приостановленные проверки ({pending.data!.runs.length})</summary>
          {pending.data!.runs.map((run) => (
            <ActionForm
              key={run.runId}
              lockWhileBusy
              onSubmit={async () => {
                const at = epoch.current;
                const saved = await request<DiscoveryResult>('/api/firecrawl/runs/' + run.runId);
                if (at === epoch.current) setResult(saved);
              }}
            >
              {(loading) => (
                <button
                  type="submit"
                  className="settings-button secondary"
                  disabled={loading || busy}
                >
                  Открыть приостановленную проверку · найдено {run.found}
                </button>
              )}
            </ActionForm>
          ))}
        </details>
      )}
      {!ready && (
        <p>
          Сохраните токен и включите {source.method === 'apify' ? 'Apify' : 'Firecrawl'} в
          настройках парсинга.
        </p>
      )}
      {!source.enabled && source.supported && (
        <p>Для проверки включите и сохраните парсинг этого источника.</p>
      )}
      <ActionForm
        lockWhileBusy
        onBusyChange={setBusy}
        disabled={!ready || !source.enabled || configBusy}
        onSubmit={async () => {
          const at = epoch.current;
          setResult(undefined);
          const next = await mutate<DiscoveryResult>('/api/firecrawl/test', 'POST', {
            ...(source.agencyId ? { agencyId: source.agencyId } : { companyId: source.companyId }),
            sourceId: source.sourceId,
          });
          if (at === epoch.current) setResult(next);
        }}
      >
        {(running) => (
          <button
            className="settings-button"
            disabled={running || !ready || !source.enabled || configBusy}
          >
            {running ? 'Собираем страницы…' : 'Проверить парсинг'}
          </button>
        )}
      </ActionForm>
      {result && (
        <>
          <DiscoveryResultView result={result} />
          {result.paused && (
            <ActionForm
              lockWhileBusy
              onBusyChange={setBusy}
              disabled={!ready || !source.enabled || configBusy}
              onSubmit={async () => {
                const at = epoch.current;
                const next = await mutate<DiscoveryResult>(
                  '/api/firecrawl/runs/' + result.runId + '/resume',
                  'POST',
                  {},
                );
                if (at === epoch.current) setResult(next);
              }}
            >
              {(running) => (
                <button
                  className="settings-button secondary"
                  disabled={running || !ready || !source.enabled || configBusy}
                >
                  {running ? 'Продолжаем…' : 'Продолжить сбор'}
                </button>
              )}
            </ActionForm>
          )}
          <ActionForm
            lockWhileBusy
            disabled={
              busy ||
              configBusy ||
              !result.jobs.length ||
              (!result.paused && Date.now() >= Date.parse(result.expiresAt))
            }
            onSubmit={async () => {
              const at = epoch.current;
              const next = await mutate<DiscoveryResult>(
                '/api/firecrawl/runs/' + result.runId + '/save',
                'POST',
                {},
              );
              if (at === epoch.current) setResult(next);
            }}
          >
            {(saving) => (
              <button
                className="settings-button"
                disabled={
                  saving ||
                  busy ||
                  configBusy ||
                  !result.jobs.length ||
                  (!result.paused && Date.now() >= Date.parse(result.expiresAt))
                }
              >
                {saving ? 'Сохраняем…' : 'Сохранить найденные'}
              </button>
            )}
          </ActionForm>
        </>
      )}
    </article>
  );
}
export function FirecrawlSourcePanel({
  companyId,
  agencyId,
  companyName,
}: { companyId?: number | null; agencyId?: number | null; companyName?: string } = {}) {
  const q = useApi<{ sources: ParsingSource[] }>(
      '/api/firecrawl/sources' +
        (agencyId ? '?agencyId=' + agencyId : companyId ? '?companyId=' + companyId : ''),
    ),
    settings = useApi<FirecrawlState>('/api/firecrawl/settings'),
    apify = useApi<ApifyState>('/api/apify/settings');
  const [company, setCompany] = useState(companyId ? String(companyId) : ''),
    [sourceId, setSource] = useState('');
  const sources = (q.data?.sources || []).filter(
      (s) => !companyName || s.companyName === companyName,
    ),
    companies = [
      ...new Map(
        sources.map((s) => [
          s.ownerKey || String(s.companyId),
          (s.agencyId ? 'Агентство · ' : '') + s.companyName,
        ]),
      ).entries(),
    ],
    chosenCompany = companies.some(([id]) => String(id) === company)
      ? company
      : String(companies[0]?.[0] || ''),
    available = sources.filter((s) => String(s.ownerKey || s.companyId) === chosenCompany),
    selected = available.find((s) => s.sourceId === sourceId) || available[0];
  return (
    <section className="parser-source-panel">
      <h3>Ручная проверка источника вакансий</h3>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && (
          <>
            {!companyName && companies.length > 0 && (
              <Field label="Организация">
                <select
                  className="settings-select"
                  value={chosenCompany}
                  onChange={(e) => {
                    setCompany(e.target.value);
                    setSource('');
                  }}
                >
                  {companies.map(([id, name]) => (
                    <option key={id} value={id}>
                      {name}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {available.length > 0 && (
              <Field label="Существующий источник">
                <select
                  className="settings-select"
                  value={selected?.sourceId || ''}
                  onChange={(e) => setSource(e.target.value)}
                >
                  {available.map((s) => (
                    <option key={s.sourceId} value={s.sourceId}>
                      {s.sourceName}
                      {!s.supported ? ' · недоступен' : ''}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {selected ? (
              <SourceTester
                key={
                  (selected.ownerKey || selected.companyId) +
                  ':' +
                  selected.sourceId +
                  ':' +
                  selected.revision
                }
                source={selected}
                ready={
                  selected.method === 'apify'
                    ? !!(
                        apify.data?.enabled &&
                        (apify.data.profiles.free.configured ||
                          (apify.data.paidAllowed && apify.data.profiles.starter.configured))
                      )
                    : !!(settings.data?.enabled && settings.data?.configured)
                }
              />
            ) : (
              <p role="status">
                {settings.data?.favoritesOnly
                  ? 'Нет доступных источников избранных организаций. Добавьте организацию в избранное или измените область во вкладке «Источники и правила».'
                  : 'Нет заполненных источников вакансий.'}
              </p>
            )}
          </>
        )}
      </State>
    </section>
  );
}
export function FirecrawlCompanyTest({
  companyId,
  agencyId,
  companyName,
}: {
  companyId?: number | null;
  agencyId?: number | null;
  companyName: string;
}) {
  const [open, setOpen] = useState(false);
  return (
    <div className="firecrawl-company">
      <button
        className="settings-button secondary"
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        Проверить парсинг источника
      </button>
      {open && (
        <FirecrawlSourcePanel companyId={companyId} agencyId={agencyId} companyName={companyName} />
      )}
    </div>
  );
}
export default function FirecrawlSettings() {
  const q = useApi<FirecrawlState>('/api/firecrawl/settings');
  return (
    <section className="settings-card firecrawl-settings">
      <h2>Firecrawl · сайты и площадки</h2>
      <p className="resume-hint">
        HH обрабатывается через Apify. Проверка отдельного источника находится во вкладке
        «Диагностика».
      </p>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && (
          <>
            <p>
              {q.data.enabled ? 'Разрешено в настройках' : 'Запрещено в настройках'} ·{' '}
              {q.data.mode === 'hobby' ? 'Hobby' : 'Free'} ·{' '}
              {q.data.configured ? 'ключ сохранён' : 'ключ не настроен'}
            </p>
            {q.data.readOnly ? (
              <>
                {q.data.canUpdateKey && <FirecrawlBudget mode={q.data.mode} />}
                {q.data.canUpdateKey && (
                  <details>
                    <summary>Подключения и тариф Firecrawl</summary>
                    <div className="settings-grid">
                      <ModeForm state={q.data} />
                      <ConnectionForm state={q.data} mode="free" />
                      <ConnectionForm state={q.data} mode="hobby" />
                    </div>
                  </details>
                )}
                <p className="resume-hint">
                  Параметры сканирования пока доступны только для просмотра.
                </p>
              </>
            ) : (
              <>
                <FirecrawlBudget mode={q.data.mode || 'free'} />
                <details>
                  <summary>Подключения, тариф и параметры Firecrawl</summary>
                  <div className="settings-grid">
                    <ModeForm state={q.data} />
                    <ConnectionForm state={q.data} mode="free" />
                    <ConnectionForm state={q.data} mode="hobby" />
                    <LimitsForm key={q.data.revision} state={q.data} />
                  </div>
                </details>
              </>
            )}
          </>
        )}
      </State>
    </section>
  );
}
