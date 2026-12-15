import { ResumeStatuses } from './ResumeStatuses';
import { useResumeVacancies } from './useResumeVacancies';
import {
  defaultVacancyDirection,
  directionRoleIds,
  matchesVacancyDirection,
  type VacancyDirection,
} from './direction';
import { publicationPeriods, type PublicationPeriod } from '../../../shared/publication-period';
import { VacancyRelevance } from './Relevance';
import { httpVacancySource, vacancySourceLabel } from './sources';
import { useSectionState } from '../../hooks/useSectionState';
import { useEffect, useRef, useState } from 'react';
import {
  useApi,
  mutate,
  load,
  request,
  invalidate,
  invalidateMutation,
  ApiError,
} from '../../api/client';
import { ErrorText, Heading, Icon, State, rank, safeUrl } from '../../components/Common';
import type {
  Entity,
  EntityType,
  Navigation,
  Vacancy,
  VacancyList,
  VacancyDeletionResult,
  VacancyDetail,
  VacancyDetailResponse,
} from '../../../shared/contracts';
import type { Filters } from '../companies/Filters';
import {
  comparePublication,
  compareVacancies,
  applicationFilters,
  type ApplicationFilter,
  matchesApplication,
  publicationLabel,
  vacancyDateLabel,
  displayEntity,
  employerName,
  isMisassigned,
  vacancySalary,
  visibleVacancy,
  type VacancyFilters,
} from './model';
import { vacancyRoleText } from './RoleTree';
import { createQuickApplyIntent, quickApply, type QuickApplyIntent } from './quick-apply';
export function VacancyActions({
  v,
  entities,
  admin,
  nav,
  flags = false,
  manualHH = false,
  resumeId,
}: {
  v: Vacancy;
  entities: Entity[];
  admin: boolean;
  nav: Navigation;
  flags?: boolean;
  manualHH?: boolean;
  resumeId?: number;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState<unknown>();
  const pending = useRef(false),
    alive = useRef(true);
  const uncertainDeletion = useRef<{ id: number; archived: boolean } | undefined>(undefined);
  const intent = useRef<Record<number, QuickApplyIntent>>({});
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  const site = entities.find((e) => e.name === v.companyName)?.applicationUrl;
  async function action(path: string, method: string, body?: unknown) {
    if (pending.current || (path === '/apply' && v.applicationId)) return;
    pending.current = true;
    setBusy(true);
    setError(undefined);
    let sentDelete = false;
    try {
      if (path === '/apply') {
        await quickApply(
          (intent.current[resumeId ?? 0] ??= createQuickApplyIntent(v, resumeId)),
          () => alive.current,
        );
        return;
      }
      const url = '/api/vacancies/' + v.id + path;
      // После неизвестного результата DELETE сначала выясняем, прошёл ли COMMIT.
      // Для linked-вакансии второй DELETE уже означает безвозвратное удаление.
      if (method === 'DELETE' && uncertainDeletion.current?.id === v.id) {
        let current: VacancyDetailResponse;
        try {
          current = await request<VacancyDetailResponse>('/api/vacancies/' + v.id, {
            cache: 'no-store',
          });
        } catch (e) {
          if (e instanceof ApiError && e.status === 404) {
            uncertainDeletion.current = undefined;
            invalidateMutation(url, 'DELETE');
            nav.vacancyDeleted?.(v.id);
            return;
          }
          throw e;
        }
        if (!current?.vacancy || current.vacancy.id !== v.id)
          throw new ApiError('Не удалось проверить состояние вакансии перед удалением.', 503);
        // Сверяем с состоянием, для которого пользователь видел подтверждение.
        // Если UI ещё не получил новое archived, второй этап запрещён.
        if (current.vacancy.archived !== v.archived) {
          uncertainDeletion.current = { id: v.id, archived: current.vacancy.archived };
          invalidate((key) => key.startsWith('/api/vacancies') || key.startsWith('/api/companies'));
          throw new ApiError(
            'Вакансия уже изменила состояние. Список обновлён; подтвердите удаление заново.',
            409,
          );
        }
        uncertainDeletion.current = undefined;
      }
      sentDelete = method === 'DELETE';
      const result = await mutate<VacancyDeletionResult>(url, method, body);
      if (method === 'DELETE') {
        uncertainDeletion.current = undefined;
        if (result.archived) {
          alert('У вакансии есть связанный отклик или задача, поэтому она помечена как архивная.');
        } else {
          nav.vacancyDeleted?.(v.id);
          if (result.preservedApplication || result.preservedTask) {
            alert(
              'Вакансия удалена окончательно. Связанные отклики и задачи сохранены без привязки к ней.',
            );
          }
        }
      }
    } catch (e) {
      if (sentDelete) uncertainDeletion.current = { id: v.id, archived: v.archived };
      if (alive.current) setError(e);
    } finally {
      pending.current = false;
      if (alive.current) setBusy(false);
    }
  }
  function remove() {
    const confirmation = v.archived
      ? 'Удалить архивную вакансию «' +
        v.title +
        '» окончательно? Связанные отклики и задачи сохранятся, но больше не будут привязаны к этой вакансии.'
      : 'Удалить вакансию «' +
        v.title +
        '» вместе со ссылкой и всеми полями? Если к ней привязан отклик или задача, вакансия останется в базе и будет помечена как архивная.';
    if (confirm(confirmation)) void action('', 'DELETE');
  }
  return (
    <>
      <div className="vacancy-row-actions">
        {flags && (
          <>
            <button
              className={'favorite-toggle vacancy-state-toggle' + (v.favorite ? ' active' : '')}
              aria-label="Избранная вакансия"
              aria-pressed={v.favorite}
              disabled={busy}
              onClick={() => void action('/state', 'PUT', { favorite: !v.favorite })}
            >
              <Icon name="star" />
            </button>
            <button
              className={'hidden-toggle vacancy-state-toggle' + (v.hidden ? ' active' : '')}
              aria-label="Скрытая вакансия"
              aria-pressed={v.hidden}
              disabled={busy}
              onClick={() => void action('/state', 'PUT', { hidden: !v.hidden })}
            >
              <Icon name="eyeOff" />
            </button>
          </>
        )}
        {safeUrl(site) && (
          <a
            className="vacancy-source-button"
            href={safeUrl(site)}
            target="_blank"
            rel="noreferrer"
          >
            Сайт
          </a>
        )}
        <button
          className="vacancy-apply"
          disabled={busy || !!v.applicationId}
          onClick={() => void action('/apply', 'POST')}
        >
          {v.applicationId ? 'Отклик создан' : manualHH ? 'Отметить отклик в CRM' : 'Откликнуться'}
        </button>
        {admin && (
          <button
            className="job-delete"
            title="Удалить вакансию"
            aria-label={'Удалить вакансию «' + v.title + '»'}
            disabled={busy}
            onClick={remove}
          >
            <Icon name="trash" />
          </button>
        )}
      </div>
      <ErrorText error={error} />
    </>
  );
}
export function VacancyTable({
  resumeId,
  records,
  entities,
  type = 'company',
  context = false,
  nav,
  admin,
}: {
  resumeId?: number;
  records: Vacancy[];
  entities: Entity[];
  type?: EntityType;
  context?: boolean;
  nav: Navigation;
  admin: boolean;
}) {
  const headers = [
    'Название',
    'Роль',
    ...(context && type !== 'company' ? [type === 'agency' ? 'Агентство' : 'Канал'] : []),
    'Компания',
    'Вилка зарплат',
    'Уровень',
    'Релевантность',
    'Статус отклика',
    'Дата публикации',
    'Источник',
    'Действия',
  ];
  return (
    <table className={'vacancies-table' + (context && type !== 'company' ? ' with-entity' : '')}>
      <colgroup>
        {[
          'title',
          'role',
          ...(context && type !== 'company' ? ['entity'] : []),
          'company',
          'salary',
          'level',
          'relevance',
          'status',
          'date',
          'source',
          'actions',
        ].map((key) => (
          <col key={key} className={'vacancy-col-' + key} />
        ))}
      </colgroup>
      <thead>
        <tr>
          {headers.map((h) => (
            <th key={h} scope="col" aria-label={h === 'Релевантность' ? h : undefined}>
              {h === 'Релевантность' ? null : h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {records.map((v) => {
          const company = employerName(v),
            salary = vacancySalary(v, entities, type),
            roleLabel = vacancyRoleText(v),
            source = httpVacancySource(v.url);
          return (
            <tr key={v.id} className={isMisassigned(v) ? 'vacancy-misassigned' : ''}>
              <td data-label="Вакансия">
                <button
                  className="vacancy-title-button"
                  onClick={() => nav.openVacancy(v.id, type)}
                >
                  {v.title}
                </button>
                {isMisassigned(v) && (
                  <div className="vacancy-misassigned-note">Ошибка привязки</div>
                )}
              </td>
              <td data-label="Роль">
                <span className={'vacancy-role' + (!roleLabel ? ' empty' : '')}>
                  {roleLabel || '—'}
                </span>
              </td>
              {context && type !== 'company' && (
                <td data-label={type === 'agency' ? 'Агентство' : 'Канал'}>
                  <button
                    className="vacancy-company-button"
                    onClick={() =>
                      type === 'channel'
                        ? nav.openChannel(v.telegramSources[0].channelId)
                        : nav.openCompany(displayEntity(v, type), 'agency')
                    }
                  >
                    {displayEntity(v, type)}
                  </button>
                </td>
              )}
              <td data-label="Компания">
                {v.entityType !== 'channel' &&
                entities.some((e) => e.name === company && e.entityType !== 'agency') ? (
                  <button
                    className="vacancy-company-button"
                    onClick={() => nav.openCompany(company)}
                  >
                    {company}
                  </button>
                ) : (
                  <span className="vacancy-company-name">{company || '—'}</span>
                )}
              </td>
              <td data-label="Зарплата">
                <span
                  className={salary.estimated ? 'vacancy-salary-estimate' : ''}
                  title={
                    salary.estimated
                      ? 'Оценка по вилке работодателя для указанного уровня; зарплата в вакансии не указана.'
                      : undefined
                  }
                >
                  {salary.value}
                </span>
              </td>
              <td data-label="Уровень">
                <span className={'vacancy-level' + (!v.level ? ' empty' : '')}>
                  {v.level || '—'}
                </span>
              </td>
              <td data-label="Релевантность" className="vacancy-relevance-cell">
                <VacancyRelevance
                  resume={v.relevanceResume}
                  id={v.id}
                  value={v.relevance}
                  title={v.title}
                />
              </td>
              <td data-label="Статус">
                <div className="vacancy-status-stack">
                  {v.archived && <span className="vacancy-archive-badge">Архивная</span>}
                  <ResumeStatuses v={v} />
                </div>
              </td>
              <td data-label="Дата">{publicationLabel(v)}</td>
              <td data-label="Источник">
                {source ? (
                  <a
                    className="vacancy-table-source"
                    href={source}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {vacancySourceLabel(source)}
                  </a>
                ) : (
                  v.telegramSources?.[0]?.channelName || '—'
                )}
              </td>
              <td data-label="Действия" className="vacancy-delete-cell">
                <VacancyActions
                  resumeId={resumeId}
                  v={v}
                  entities={entities}
                  admin={admin}
                  nav={nav}
                />
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
export function CompanyJobFacts({
  v,
  entities,
  type,
}: {
  v: Vacancy;
  entities: Entity[];
  type: EntityType;
}) {
  const salary = vacancySalary(v, entities, type);
  return (
    <div className="job-facts">
      <span className="job-fact">
        <span
          className={salary.estimated ? 'vacancy-salary-estimate' : undefined}
          title={
            salary.estimated
              ? 'Оценка по вилке работодателя для указанного уровня; зарплата в вакансии не указана.'
              : undefined
          }
        >
          {salary.value}
        </span>
      </span>
      {vacancyRoleText(v) && <span className="job-fact">{vacancyRoleText(v)}</span>}
      {v.level && <span className="job-fact">{v.level}</span>}
      {v.entityType === 'agency' && (
        <>
          <span className="job-fact">Агентство: {v.companyName}</span>
          {v.realCompanyName && <span className="job-fact">Работодатель: {v.realCompanyName}</span>}
        </>
      )}
      <span className="job-fact">
        Релевантность:{' '}
        {v.relevance == null || String(v.relevance) === '' ? '—' : Number(v.relevance) + '%'}{' '}
        {v.relevanceResume && (
          <span title={v.relevanceResume.name} aria-label={v.relevanceResume.name} role="img">
            {v.relevanceResume.emoji}
          </span>
        )}
      </span>
      <span className="job-fact">Опубликована: {publicationLabel(v)}</span>
      {v.loadedAt && <span className="job-fact">Загружена: {vacancyDateLabel(v.loadedAt)}</span>}
      {v.archived && <span className="vacancy-archive-badge">Архивная</span>}
    </div>
  );
}
export function CompanyJobs({
  companyName,
  type = 'company',
  nav,
  admin,
  onCreate,
  onEdit,
}: {
  companyName: string;
  type?: EntityType;
  nav: Navigation;
  admin: boolean;
  onCreate: () => void;
  onEdit: (v: VacancyDetail) => void;
}) {
  const q = useApi<Omit<VacancyList, 'vacancies'> & { vacancies: VacancyDetail[] }>(
    '/api/vacancies?company=' + encodeURIComponent(companyName),
  );
  const [editing, setEditing] = useState<number | null>(null),
    [editError, setEditError] = useState<unknown>();
  const pending = useRef(false),
    sequence = useRef(0);
  useEffect(() => {
    pending.current = false;
    setEditing(null);
    setEditError(undefined);
    return () => {
      sequence.current++;
      pending.current = false;
    };
  }, [companyName, type]);
  async function edit(id: number) {
    if (!admin || pending.current) return;
    pending.current = true;
    const current = sequence.current;
    setEditing(id);
    setEditError(undefined);
    try {
      const detail = await load<VacancyDetailResponse>('/api/vacancies/' + id);
      if (current === sequence.current) onEdit(detail.vacancy);
    } catch (error) {
      if (current === sequence.current) setEditError(error);
    } finally {
      if (current === sequence.current) {
        pending.current = false;
        setEditing(null);
      }
    }
  }
  const resume = useResumeVacancies();
  const vacancies = q.data?.vacancies.map(resume.project).filter((v) => !v.hidden) || [];
  return (
    <>
      <div className="jobs-heading">
        <h2>Подходящие вакансии</h2>
        <span className="jobs-count">{vacancies.length}</span>
        {admin && (
          <button className="company-application-new" onClick={onCreate}>
            Добавить вакансию
          </button>
        )}
      </div>
      <ErrorText error={editError} />
      <State loading={!q.data && q.loading} error={q.error}>
        {vacancies.length ? (
          vacancies.map((v) => (
            <article className="job" key={v.id}>
              <div className="job-header">
                <button
                  className="vacancy-title-button"
                  onClick={() => nav.openVacancy(v.id, type)}
                >
                  {v.title}
                </button>
                {admin && (
                  <div className="job-header-actions">
                    <button
                      type="button"
                      className="job-full"
                      disabled={editing !== null}
                      onClick={() => void edit(v.id)}
                    >
                      {editing === v.id ? 'Загрузка…' : 'Редактировать'}
                    </button>
                  </div>
                )}
              </div>
              <CompanyJobFacts v={v} entities={q.data?.entities || []} type={type} />
              {safeUrl(v.url) && /^https?:/i.test(v.url) && (
                <a href={safeUrl(v.url)} target="_blank" rel="noopener noreferrer">
                  Открыть вакансию <Icon name="externalLink" />
                </a>
              )}
              <div>
                <ResumeStatuses v={v} />
              </div>
              <VacancyActions
                resumeId={resume.id}
                v={v}
                entities={q.data?.entities || []}
                admin={admin}
                nav={nav}
              />
              <button className="job-full" onClick={() => nav.openVacancy(v.id, type)}>
                Полный текст
              </button>
            </article>
          ))
        ) : (
          <div className="empty">Подходящих вакансий пока нет.</div>
        )}
      </State>
    </>
  );
}
export default function Vacancies({
  nav,
  admin,
  filters,
  vacancyFilters,
  direction = defaultVacancyDirection,
  query,
  onCount,
  type = 'company',
}: {
  nav: Navigation;
  type?: EntityType;
  admin: boolean;
  filters: Filters;
  vacancyFilters: VacancyFilters;
  direction?: VacancyDirection;
  query: string;
  onCount: (n: number) => void;
}) {
  const [period, setPeriod] = useSectionState<PublicationPeriod>('vacancies:period', 'week');
  const q = useApi<VacancyList>('/api/vacancies/list?period=' + period, {
      refreshIntervalMs: 60000,
    }),
    [sort, setSort] = useSectionState('vacancies:sort', 'company');
  const entities = q.data?.entities || [],
    directory = new Map(entities.map((e) => [e.name, e]));
  const [application, setApplication] = useSectionState<ApplicationFilter>(
    'vacancies:application',
    'all',
  );
  const roleTree = q.data?.roleTree || [];
  const allowedRoles = directionRoleIds(roleTree, direction);
  const scopedFilters = {
    ...vacancyFilters,
    roleIds: vacancyFilters.roleIds.filter((id) => allowedRoles === null || allowedRoles.has(id)),
  };
  const resume = useResumeVacancies();
  // До выбора активного резюме applicationId учитывает отклики по всем резюме.
  const rows = (q.data?.vacancies || [])
    .filter((v) => matchesApplication(v, application))
    .map(resume.project)
    .filter(
      (v) =>
        matchesVacancyDirection(v, allowedRoles, direction) &&
        visibleVacancy(v, type, directory, filters, scopedFilters, query, roleTree),
    );
  useEffect(() => onCount(rows.length), [rows.length, onCount]);
  const comparator = (a: Vacancy, b: Vacancy) => compareVacancies(a, b, sort, type);
  const groups = new Map<string, Vacancy[]>();
  rows.forEach((v) => {
    const name = displayEntity(v, type);
    groups.set(name, [...(groups.get(name) || []), v]);
  });
  const groupRows = [...groups.entries()].sort((a, b) =>
    type === 'channel'
      ? a[0].localeCompare(b[0], 'ru')
      : (directory.get(a[0])?.rank || Infinity) - (directory.get(b[0])?.rank || Infinity) ||
        a[0].localeCompare(b[0], 'ru'),
  );
  return (
    <div className="vacancies-shell">
      <Heading
        actionsClassName="vacancies-heading-actions"
        title={'Вакансии ' + { company: 'компаний', agency: 'агентств', channel: 'каналов' }[type]}
        subtitle="Сохранённые вакансии и статусы откликов"
      >
        {resume.control}
        <label className="vacancy-date-control">
          <span>Дата публикации</span>
          <select
            className="vacancy-date-select"
            aria-label="Дата публикации вакансии"
            value={period}
            onChange={(e) => setPeriod(e.target.value as PublicationPeriod)}
          >
            {Object.entries(publicationPeriods).map(([key, title]) => (
              <option key={key} value={key}>
                {title}
              </option>
            ))}
          </select>
        </label>
        <label className="vacancy-date-control">
          <span>Отклик</span>
          <select
            className="vacancy-date-select"
            aria-label="Отклик"
            value={application}
            onChange={(e) => setApplication(e.target.value as ApplicationFilter)}
          >
            {Object.entries(applicationFilters).map(([key, label]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <div className="vacancy-sort-control">
          <span className="vacancy-sort-label">Сортировка</span>
          <div className="vacancy-sort-modes">
            {Object.entries({
              company: 'По компаниям',
              date: 'Сначала свежие',
              relevance: 'По релевантности',
            }).map(([k, label]) => (
              <button
                key={k}
                className="vacancy-sort-mode"
                aria-pressed={sort === k}
                onClick={() => setSort(k)}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
        <span className="applications-count">{rows.length}</span>
      </Heading>
      {q.error ? (
        <div className="vacancies-empty" role="alert">
          <p>{q.error.message}</p>
          <button
            type="button"
            className="job-full"
            disabled={q.loading}
            onClick={() => q.reload()}
          >
            {q.loading ? 'Загрузка…' : 'Повторить загрузку'}
          </button>
        </div>
      ) : (
        <State loading={!q.data && q.loading}>
          <div className="vacancies-groups">
            {!rows.length ? (
              <div className="vacancies-empty">В выбранных фильтрах вакансий нет.</div>
            ) : sort === 'company' ? (
              groupRows.map(([name, records]) => (
                <section className="vacancies-group" key={name}>
                  <div className="vacancies-group-head">
                    <div>
                      <button
                        className="vacancies-company"
                        onClick={() =>
                          type === 'channel'
                            ? nav.openChannel(records[0].telegramSources[0].channelId)
                            : nav.openCompany(name, type)
                        }
                      >
                        {name}
                      </button>
                      {type !== 'channel' && (
                        <span className="vacancies-company-rank">
                          {rank(directory.get(name)?.rank)}
                        </span>
                      )}
                      {type !== 'company' && (
                        <span className="agency-badge">
                          {type === 'agency' ? 'Агентство' : 'Канал'}
                        </span>
                      )}
                    </div>
                    <span className="jobs-count">{records.length}</span>
                  </div>
                  <VacancyTable
                    resumeId={resume.id}
                    records={[...records].sort(comparePublication)}
                    entities={entities}
                    type={type}
                    nav={nav}
                    admin={admin}
                  />
                </section>
              ))
            ) : (
              <section className="vacancies-group vacancies-flat">
                <VacancyTable
                  resumeId={resume.id}
                  records={[...rows].sort(comparator)}
                  entities={entities}
                  type={type}
                  context
                  nav={nav}
                  admin={admin}
                />
              </section>
            )}
          </div>
        </State>
      )}
    </div>
  );
}
