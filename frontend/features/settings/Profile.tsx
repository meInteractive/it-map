import { ClassificationPrompts } from './Classification';
import { useState, type ReactNode } from 'react';
import { useApi, mutate } from '../../api/client';
import { ActionForm, State, dateLabel } from '../../components/Common';
import { MarkdownEditor } from '../../components/Markdown';
import { PromptModel, type PromptModelSettings } from './PromptModel';
import RelevanceRules from './RelevanceRules';
import { useBrowserResume, type Resumes } from './ResumeSelect';
import { confirmNavigation, useDirty } from '../../hooks/useDirty';
interface RevisionText {
  revision: number;
  updatedAt: string;
  resumeMd?: string;
  portfolioMd?: string;
  maxLength?: number;
  markdown?: string;
}
export function RevisionEditor({
  initial,
  url,
  field,
  limit,
  title,
  description,
  children,
  defaultValue,
}: {
  children?: ReactNode;
  defaultValue?: string;
  initial: RevisionText;
  url: string;
  field: 'resumeMd' | 'portfolioMd' | 'markdown';
  limit: number;
  title: string;
  description: string;
}) {
  const [value, setValue] = useState(initial[field] || ''),
    [saved, setSaved] = useState(initial[field] || ''),
    [revision, setRevision] = useState(initial.revision),
    [updated, setUpdated] = useState(initial.updatedAt),
    [message, setMessage] = useState('');
  useDirty(value !== saved);
  return (
    <article className="resume-card">
      <h2>{title}</h2>
      <p className="resume-hint">{description}</p>
      <ActionForm
        className="resume-form"
        onSubmit={async () => {
          if (Array.from(value).length > limit)
            throw new Error('Превышен лимит ' + limit + ' символов.');
          const sent = value;
          const result = await mutate<RevisionText>(url, 'PUT', { [field]: sent, revision });
          setSaved(result[field] || '');
          setRevision(result.revision);
          setUpdated(result.updatedAt);
          setMessage('Сохранено.');
        }}
      >
        {(busy) => (
          <>
            <MarkdownEditor
              label={title}
              value={value}
              onChange={(v) => {
                setValue(v);
                setMessage('');
              }}
              limit={limit}
              className="resume-editor"
              footer={
                <button
                  type="submit"
                  className="settings-button"
                  disabled={busy || value === saved || Array.from(value).length > limit}
                >
                  {field === 'markdown' ? 'Сохранить' : 'Сохранить ' + title.toLowerCase()}
                </button>
              }
            />
            <button
              type="button"
              className="settings-button secondary"
              hidden={defaultValue === undefined}
              onClick={() => {
                if (defaultValue !== undefined) {
                  setValue(defaultValue);
                  setMessage('Стандартный текст восстановлен в редакторе. Сохраните промт.');
                }
              }}
            >
              Восстановить стандартный промт
            </button>
            <div className={'resume-status' + (message ? ' success' : '')} role="status">
              {message || (value !== saved ? 'Есть несохранённые изменения.' : 'Изменений нет.')}
            </div>
            <div className="resume-status">Обновлено: {dateLabel(updated)}</div>
          </>
        )}
      </ActionForm>
      {children}
    </article>
  );
}
const resumeTabs = [
  ['resume', 'Резюме', ResumeSettings],
  ['preferences', 'Пожелания к вакансии', VacancyPreferences],
  ['portfolio', 'Портфолио', Portfolio],
  ['faq', 'FAQ', CandidateFAQ],
] as const;

function SettingsTabs<ID extends string>({
  tabs,
  initial,
  prefix,
  label,
  render,
}: {
  tabs: readonly (readonly [ID, string, ...unknown[]])[];
  initial: ID;
  prefix: string;
  label: string;
  render: (id: ID) => ReactNode;
}) {
  const [active, setActive] = useState<ID>(initial);
  return (
    <>
      <div
        className="resume-settings-tabs"
        role="tablist"
        aria-label={label}
        onKeyDown={(event) => {
          if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
          const tabs = Array.from(event.currentTarget.querySelectorAll('button'));
          const index = tabs.indexOf(document.activeElement as HTMLButtonElement);
          const next =
            event.key === 'Home'
              ? 0
              : event.key === 'End'
                ? tabs.length - 1
                : (index + (event.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length;
          event.preventDefault();
          tabs[next]?.focus();
        }}
      >
        {tabs.map(([id, label]) => (
          <button
            key={id}
            role="tab"
            type="button"
            id={prefix + '-tab-' + id}
            aria-controls={prefix + '-panel-' + id}
            aria-selected={active === id}
            tabIndex={active === id ? 0 : -1}
            onClick={() => {
              if (active !== id && confirmNavigation()) setActive(id);
            }}
          >
            {label}
          </button>
        ))}
      </div>
      {tabs.map(([id]) => (
        <div
          key={id}
          id={prefix + '-panel-' + id}
          role="tabpanel"
          aria-labelledby={prefix + '-tab-' + id}
          hidden={active !== id}
        >
          {active === id && render(id)}
        </div>
      ))}
    </>
  );
}

export function Resume() {
  return (
    <SettingsTabs
      tabs={resumeTabs}
      initial="resume"
      prefix="resume-settings"
      label="Разделы резюме"
      render={(id) => {
        const Panel = resumeTabs.find(([tab]) => tab === id)![2];
        return <Panel />;
      }}
    />
  );
}

function ResumeSettings() {
  const q = useApi<Resumes>('/api/profile/resumes');
  return (
    <>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && <ResumeCollection initial={q.data} />}
      </State>
      {q.error && <button onClick={q.reload}>Повторить загрузку резюме</button>}
    </>
  );
}
function CandidateFAQ() {
  const q = useApi<RevisionText>('/api/profile/faq');
  return (
    <State loading={!q.data && q.loading} error={q.error}>
      {q.data && (
        <RevisionEditor
          initial={q.data}
          url="/api/profile/faq"
          field="markdown"
          limit={q.data.maxLength ?? 40000}
          title="FAQ"
          description="Запишите свои ответы на типовые вопросы работодателей, например об ожидаемой зарплате."
        />
      )}
    </State>
  );
}

function VacancyPreferences() {
  const q = useApi<RevisionText>('/api/profile/vacancy-preferences');
  const [showHistory, setShowHistory] = useState(false);
  return (
    <State loading={!q.data && q.loading} error={q.error}>
      {q.data && (
        <RevisionEditor
          initial={q.data}
          url="/api/profile/vacancy-preferences"
          field="markdown"
          limit={10000}
          title="Пожелания к вакансии"
          description="Опишите, какие роли интересуют, что нежелательно и что вы точно исключаете."
        >
          <button
            type="button"
            className="settings-button secondary"
            onClick={() => setShowHistory(!showHistory)}
          >
            {showHistory ? 'Скрыть примеры из истории' : 'Показать примеры из истории'}
          </button>
          {showHistory && <VacancyHistory />}
        </RevisionEditor>
      )}
    </State>
  );
}

function VacancyHistory() {
  const q = useApi<{ applications: string[]; hidden: string[] }>(
    '/api/profile/vacancy-preferences/history',
  );
  return (
    <State loading={!q.data && q.loading} error={q.error}>
      {q.data && (
        <div>
          <h3>Недавние отклики</h3>
          {q.data.applications.length ? (
            <ul>
              {q.data.applications.map((title) => (
                <li key={title}>{title}</li>
              ))}
            </ul>
          ) : (
            <p>Пока нет примеров.</p>
          )}
          <h3>Скрытые вакансии</h3>
          {q.data.hidden.length ? (
            <ul>
              {q.data.hidden.map((title) => (
                <li key={title}>{title}</li>
              ))}
            </ul>
          ) : (
            <p>Пока нет примеров.</p>
          )}
        </div>
      )}
    </State>
  );
}

function ResumeCollection({ initial }: { initial: Resumes }) {
  const [saved, setSaved] = useState(initial);
  const [draft, setDraft] = useState(initial);
  const browser = useBrowserResume(saved);
  const [active, setActive] = useState(browser.id ?? initial.primary);
  const [message, setMessage] = useState('');
  const item = draft.items.find((resume) => resume.id === active) ?? draft.items[0];
  const dirty = draft !== saved;
  const invalid = draft.items.some(
    (resume) =>
      !resume.name.trim() ||
      Array.from(resume.name).length > 120 ||
      Array.from(resume.markdown).length > 20000,
  );
  useDirty(dirty);
  function changeItem(
    patch: Partial<Pick<Resumes['items'][number], 'name' | 'markdown' | 'emoji'>>,
  ) {
    setMessage('');
    setDraft({
      ...draft,
      items: draft.items.map((resume) => (resume.id === active ? { ...resume, ...patch } : resume)),
    });
  }
  return (
    <article className="resume-card">
      <h2>Резюме</h2>
      <ActionForm
        lockWhileBusy
        className="resume-form resume-collection-form"
        onSubmit={async () => {
          if (invalid) throw new Error('Проверьте названия и объём резюме.');
          const result = await mutate<Resumes>('/api/profile/resumes', 'PUT', draft);
          setSaved(result);
          setDraft(result);
          setMessage('Сохранено.');
        }}
      >
        {(busy) => (
          <>
            <div className="resume-collection-toolbar">
              <label className="crm-field">
                <span>Редактируемое резюме</span>
                <select
                  className="settings-select"
                  value={item.id}
                  onChange={(event) => setActive(Number(event.target.value))}
                >
                  {draft.items.map((resume) => (
                    <option key={resume.id} value={resume.id}>
                      {resume.emoji && resume.emoji + ' '}
                      {resume.name || 'Без названия'}
                    </option>
                  ))}
                </select>
              </label>
              <button
                type="button"
                className="settings-button secondary"
                disabled={busy || draft.items.length >= 3}
                onClick={() => {
                  const id = draft.items.length + 1;
                  setDraft({
                    ...draft,
                    items: [
                      ...draft.items,
                      {
                        id,
                        name: 'Резюме ' + id,
                        markdown: '',
                        emoji: draft.emojiOptions?.find(
                          (icon) => !draft.items.some((r) => r.emoji === icon),
                        ),
                      },
                    ],
                  });
                  setActive(id);
                  setMessage('');
                }}
              >
                Добавить резюме
              </button>
            </div>
            <label className="crm-field">
              <span>Название</span>
              <input
                className="field resume-name-input"
                value={item.name}
                onChange={(event) => changeItem({ name: event.target.value })}
              />
            </label>
            {draft.emojiOptions?.length ? (
              <fieldset className="resume-emoji-picker">
                <legend>Эмодзи резюме</legend>
                <div>
                  {draft.emojiOptions.map((icon) => {
                    const other = draft.items.find((r) => r.id !== item.id && r.emoji === icon);
                    return (
                      <button
                        key={icon}
                        type="button"
                        aria-label={'Эмодзи ' + icon}
                        aria-pressed={item.emoji === icon}
                        disabled={busy || !!other}
                        title={other ? 'Используется для «' + other.name + '»' : 'Выбрать ' + icon}
                        onClick={() => changeItem({ emoji: icon })}
                      >
                        {icon}
                      </button>
                    );
                  })}
                </div>
                <small>
                  Значок будет виден рядом со статусом отклика. У каждого резюме свой значок.
                </small>
              </fieldset>
            ) : null}
            <label className="resume-primary-option">
              <input
                type="radio"
                disabled={item.id > saved.items.length}
                checked={browser.id === item.id}
                onChange={() => {
                  browser.choose?.(item.id);
                  setMessage('');
                }}
              />
              <span>Основное резюме в этом браузере</span>
            </label>
            <MarkdownEditor
              key={item.id}
              label="Текст резюме"
              value={item.markdown}
              onChange={(markdown) => changeItem({ markdown })}
              limit={20000}
              className="resume-editor"
              footer={
                <button
                  type="submit"
                  className="settings-button"
                  disabled={busy || !dirty || invalid}
                >
                  Сохранить резюме
                </button>
              }
            />
            {message && (
              <div className="resume-status success" role="status">
                {message}
              </div>
            )}
          </>
        )}
      </ActionForm>
    </article>
  );
}
function Portfolio() {
  const q = useApi<RevisionText>('/api/profile/portfolio');
  return (
    <>
      <State loading={!q.data && q.loading} error={q.error}>
        {q.data && (
          <RevisionEditor
            initial={q.data}
            url="/api/profile/portfolio"
            field="portfolioMd"
            limit={q.data.maxLength ?? 50000}
            title="Портфолио"
            description="Описание реализованных проектов для сопроводительных писем. Для каждого проекта используйте подзаголовки «Название», «Предметная область», «Технические детали» и «Описание»."
          />
        )}
      </State>
      {q.error && <button onClick={q.reload}>Повторить загрузку портфолио</button>}
    </>
  );
}
const promptTabs = [
  ['cover_letter', 'Сопроводительное письмо'],
  ['hh_questions', 'Вопросы работодателей'],
  ['relevance', 'Релевантность'],
  ['vacancy_extraction', 'Структурирование вакансии'],
  ['vacancy_role', 'Определение роли'],
  ['classification', 'Классификация'],
] as const;

export function Prompts() {
  const settings = useApi<{ models: Record<string, PromptModelSettings> }>(
    '/api/profile/prompt-models',
  );
  const q = useApi<{
    prompts: Record<string, RevisionText>;
    maxLengths?: Record<string, number>;
    defaults?: Record<string, string>;
  }>('/api/profile/prompts');
  return (
    <section className="prompts-settings">
      <SettingsTabs
        tabs={promptTabs}
        initial="cover_letter"
        prefix="prompt-settings"
        label="Промты и модели по задачам"
        render={(kind) => {
          if (kind === 'classification') return <ClassificationPrompts />;
          const initial = q.data?.prompts[kind];
          const title = promptTabs.find(([tab]) => tab === kind)![1];
          return (
            <State loading={!q.data && q.loading} error={q.error}>
              {initial ? (
                <RevisionEditor
                  initial={initial}
                  url={'/api/profile/prompts/' + kind}
                  field="markdown"
                  defaultValue={q.data?.defaults?.[kind]}
                  limit={q.data?.maxLengths?.[kind] ?? 5000}
                  title={title}
                  description="Общий системный промт для всех пользователей. Редактирование доступно только администратору."
                >
                  {settings.error && (
                    <button className="settings-button secondary" onClick={settings.reload}>
                      Повторить загрузку настроек модели
                    </button>
                  )}
                  <State loading={!settings.data && settings.loading} error={settings.error}>
                    {settings.data?.models?.[kind] && (
                      <PromptModel initial={settings.data.models[kind]} />
                    )}
                  </State>
                  {kind === 'relevance' && <RelevanceRules />}
                </RevisionEditor>
              ) : (
                q.data && <p>Промт для этой задачи недоступен.</p>
              )}
            </State>
          );
        }}
      />
    </section>
  );
}
