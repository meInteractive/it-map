import { useRef, useState } from 'react';
import { mutate, useApi } from '../../api/client';
import { ActionForm, Field, State } from '../../components/Common';
import { useDirty } from '../../hooks/useDirty';

const keywordLimit = 100;

const directions = [
  ['root-it-manager', 'IT Manager'],
  ['root-journalist', 'Журналист'],
] as const;

type Direction = (typeof directions)[number][0];
type Selection = { revision: number; phrases: string[] };
type Settings = { generation: string; directions: Record<Direction, Selection> };

type RSSCompany = {
  companyId: number;
  companyName: string;
  enabled: boolean;
  supported: boolean;
  rssAvailable?: boolean;
  config?: { hhTransport?: 'rss' | 'apify' };
};

function KeywordRun({
  direction,
  revision,
  generation,
  disabled,
}: {
  direction: Direction;
  revision: number;
  generation: string;
  disabled: boolean;
}) {
  const sources = useApi<{ sources: RSSCompany[] }>('/api/apify/hh-sources');
  const companies = (sources.data?.sources ?? []).filter(
    (source) =>
      source.enabled &&
      source.supported &&
      source.rssAvailable &&
      source.config?.hhTransport === 'rss',
  );
  const [company, setCompany] = useState('');
  const [queued, setQueued] = useState(false);
  const request = useRef<string>(undefined);
  const available = companies.some((source) => String(source.companyId) === company);
  return (
    <State loading={!sources.data && sources.loading} error={sources.error}>
      {sources.data && (
        <ActionForm
          lockWhileBusy
          onSubmit={async () => {
            if (disabled || !available || queued) return;
            request.current ??= crypto.randomUUID();
            await mutate('/api/hh/keyword-settings', 'POST', {
              generation,
              direction,
              revision,
              companyId: Number(company),
              requestId: request.current,
            });
            setQueued(true);
          }}
        >
          {(busy) => (
            <>
              <Field label="Компания для досрочного поиска">
                <select
                  className="settings-select"
                  value={company}
                  disabled={busy || disabled}
                  onChange={(event) => {
                    setCompany(event.target.value);
                    setQueued(false);
                    request.current = undefined;
                  }}
                >
                  <option value="">Выберите компанию с RSS</option>
                  {companies.map((source) => (
                    <option key={source.companyId} value={source.companyId}>
                      {source.companyName}
                    </option>
                  ))}
                </select>
              </Field>
              <button
                type="submit"
                className="settings-button secondary"
                disabled={busy || disabled || !available || queued}
              >
                Запустить поиск по фразам
              </button>
              {queued && <p role="status">Поиск поставлен в очередь HH.</p>}
            </>
          )}
        </ActionForm>
      )}
    </State>
  );
}

function KeywordForm({
  direction,
  name,
  initial,
  generation,
}: {
  direction: Direction;
  name: string;
  initial: Selection;
  generation: string;
}) {
  const [saved, setSaved] = useState(initial);
  const [draft, setDraft] = useState(initial.phrases.join('\n'));
  const [message, setMessage] = useState('');
  const dirty = draft !== saved.phrases.join('\n');
  const phrases = draft
    .split(/\r?\n/)
    .map((phrase) => phrase.trim())
    .filter(Boolean);
  const invalid =
    phrases.length > keywordLimit || phrases.some((phrase) => [...phrase].length > 120);
  useDirty(dirty);

  return (
    <article className="settings-card">
      <h3>{name}</h3>
      <ActionForm
        lockWhileBusy
        onSubmit={async () => {
          if (!dirty || invalid) return;
          const next = await mutate<Selection>('/api/hh/keyword-settings', 'PUT', {
            generation,
            direction,
            revision: saved.revision,
            phrases,
          });
          setSaved(next);
          setDraft(next.phrases.join('\n'));
          setMessage('Сохранено.');
        }}
      >
        {(busy) => (
          <>
            <Field label={`Ключевые фразы · ${name}`}>
              <textarea
                className="settings-input"
                rows={5}
                value={draft}
                disabled={busy}
                onChange={(event) => {
                  setDraft(event.target.value);
                  setMessage('');
                }}
              />
            </Field>
            <p>
              {phrases.length} из {keywordLimit} фраз
            </p>
            {invalid && (
              <p role="alert">Допускается до {keywordLimit} фраз длиной до 120 символов.</p>
            )}
            <button type="submit" className="settings-button" disabled={busy || !dirty || invalid}>
              Сохранить фразы
            </button>
            {message && <p role="status">{message}</p>}
          </>
        )}
      </ActionForm>
      <KeywordRun
        direction={direction}
        revision={saved.revision}
        generation={generation}
        disabled={dirty || !saved.phrases.length}
      />
    </article>
  );
}

export default function HHKeywordSettings() {
  const { data, error, loading } = useApi<Settings>('/api/hh/keyword-settings');
  return (
    <section className="parser-role-settings">
      <h2>Ключевые фразы HH</h2>
      <p>Одна фраза на строку. Пустой список отключает поиск по фразам для направления.</p>
      <State loading={!data && loading} error={error}>
        {data?.directions && (
          <div className="settings-grid">
            {directions.map(([direction, name]) => (
              <KeywordForm
                key={data.generation + ':' + direction + ':' + data.directions[direction].revision}
                direction={direction}
                name={name}
                initial={data.directions[direction]}
                generation={data.generation}
              />
            ))}
          </div>
        )}
      </State>
    </section>
  );
}
