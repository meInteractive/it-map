import { ResumeStatuses } from './ResumeStatuses';
import { useResumeVacancies } from './useResumeVacancies';
import { useState } from 'react';
import { useApi } from '../../api/client';
import { State, dateLabel } from '../../components/Common';
import { Drawer } from '../../components/Drawer';
import { Markdown } from '../../components/Markdown';
import type {
  Entity,
  EntityType,
  Navigation,
  VacancyDetailResponse,
  VacancyDetail,
} from '../../../shared/contracts';
import { CompanyApplications } from '../applications/Applications';
import Tasks from '../tasks/Tasks';
import { VacancyActions } from './Vacancies';
import { vacancyContext, vacancySalary, publicationLabel, vacancyDateLabel } from './model';
import CoverLetter from './CoverLetter';
import { HHApplicationPilot } from './HHApplicationPilot';
import RelevancePreview from './RelevancePreview';
import { vacancyRoleText } from './RoleTree';
import { canonicalHHVacancyLink, vacancySourceLinks } from './sources';
export function VacancyInfo({
  v,
  entities,
  view,
  nav,
}: {
  v: VacancyDetail;
  entities: Entity[];
  view: EntityType;
  nav: Navigation;
}) {
  const salary = vacancySalary(v, entities, view);
  const links = vacancySourceLinks(v);
  return (
    <div className="vacancy-info-card">
      <h3>Краткая информация</h3>
      <div className="vacancy-drawer-facts">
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
            {v.realCompanyName && (
              <span className="job-fact">Работодатель: {v.realCompanyName}</span>
            )}
          </>
        )}
        {v.telegramSources.map((source) => (
          <span className="job-fact" key={source.channelId}>
            Канал:{' '}
            <button
              className="vacancy-company-button"
              type="button"
              onClick={() => nav.openChannel(source.channelId)}
            >
              {source.channelName}
            </button>
          </span>
        ))}
        {v.telegramSources
          .filter((source) => source.telegramContact)
          .map((source) => (
            <span className="job-fact" key={source.channelId}>
              Telegram-контакт: {source.telegramContact}
            </span>
          ))}
        <span className="job-fact">
          Релевантность: {v.relevance == null ? '—' : v.relevance + '%'}
        </span>
        <span className="job-fact">Опубликована: {publicationLabel(v)}</span>
        {v.loadedAt && <span className="job-fact">Загружена: {vacancyDateLabel(v.loadedAt)}</span>}
        <span className="job-fact">Создана: {dateLabel(v.createdAt)}</span>
        <span className="job-fact">Проверена: {dateLabel(v.lastCheckedAt)}</span>
        {v.archived && <span className="vacancy-archive-badge">Архивная</span>}
        <ResumeStatuses v={v} />
      </div>
      {links.length > 0 && (
        <section aria-label="Источники вакансии">
          <h3>Источники вакансии</h3>
          <div className="vacancy-drawer-actions">
            {links.map((source) => (
              <a
                key={source.key}
                className="vacancy-source-button"
                href={source.href}
                title={source.href}
                target="_blank"
                rel="noopener noreferrer"
              >
                {source.infoLabel}
              </a>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
export default function VacancyDrawer({
  id,
  view = 'company',
  nav,
  admin,
  onClose,
  onEdit,
}: {
  id: number;
  view?: EntityType;
  nav: Navigation;
  admin: boolean;
  onClose: () => void;
  onEdit: (v: VacancyDetail) => void;
}) {
  const q = useApi<VacancyDetailResponse>('/api/vacancies/' + id),
    [tab, setTab] = useState('description');
  const resume = useResumeVacancies();
  const v = q.data?.vacancy && resume.project(q.data.vacancy),
    context = v && vacancyContext(v, view),
    salary = v && vacancySalary(v, q.data?.entities || [], view),
    sourceLinks = v ? vacancySourceLinks(v) : [];
  const hhSource = sourceLinks.find((link) => canonicalHHVacancyLink(link.href));
  const primarySource = hhSource ?? sourceLinks[0];
  const sourceAction = primarySource && (
    <a
      className="vacancy-source-button"
      href={primarySource.href}
      target="_blank"
      rel="noopener noreferrer"
    >
      {hhSource ? hhSource.label : 'Открыть источник'}
    </a>
  );
  return (
    <Drawer
      title={v?.title || (q.error ? 'Вакансия недоступна' : 'Загрузка вакансии…')}
      subtitle={
        context && (
          <button
            className="vacancy-company-button"
            onClick={() =>
              context.channelId
                ? nav.openChannel(context.channelId)
                : nav.openCompany(context.name, context.type)
            }
          >
            {context.name}
          </button>
        )
      }
      onClose={onClose}
    >
      {v && (
        <div className="vacancy-drawer-tabs" role="tablist">
          {Object.entries({
            description: 'Описание',
            letter: 'Письмо',
            application: 'Отклик',
            tasks: 'Задачи',
            info: 'Инфо',
          }).map(([k, label]) => (
            <button
              key={k}
              className={'vacancy-drawer-tab' + (tab === k ? ' active' : '')}
              role="tab"
              aria-selected={tab === k}
              onClick={() => setTab(k)}
            >
              {label}
            </button>
          ))}
        </div>
      )}
      <div className="vacancy-drawer-body">
        <State loading={!v && q.loading} error={q.error}>
          {v && (
            <>
              {tab === 'description' ? (
                <>
                  <div className="vacancy-drawer-actions vacancy-drawer-primary-actions">
                    <VacancyActions
                      resumeId={resume.id}
                      v={v}
                      site={q.data?.entities?.find((e) => e.name === v.companyName)?.applicationUrl}
                      admin={admin}
                      nav={nav}
                      flags
                      manualHH={Boolean(hhSource)}
                    />
                    {admin && (
                      <button className="vacancy-source-button" onClick={() => onEdit(v)}>
                        Редактировать
                      </button>
                    )}
                    {sourceLinks.map((source) => (
                      <a
                        key={source.key}
                        className="vacancy-source-button"
                        href={source.href}
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        {source.label}
                      </a>
                    ))}
                    {!sourceLinks.length && (
                      <span className="job-fact">Доступных ссылок на источники нет.</span>
                    )}
                  </div>
                  <div className="job-facts">
                    <span className={salary?.estimated ? 'vacancy-salary-estimate' : undefined}>
                      {salary?.value}
                    </span>
                    {[
                      vacancyRoleText(v),
                      v.level,
                      'Релевантность: ' + (v.relevance ?? '—'),
                      v.archived ? 'Архив' : '',
                    ]
                      .filter(Boolean)
                      .map((s, i) => (
                        <span className="job-fact" key={i}>
                          {s}
                        </span>
                      ))}
                  </div>
                  <Markdown
                    className="vacancy-drawer-md markdown-content"
                    value={v.descriptionMd}
                    empty="Полный текст пока не добавлен."
                  />
                </>
              ) : tab === 'letter' ? (
                <CoverLetter
                  key={v.id}
                  v={v}
                  admin={admin}
                  ready={!q.loading && !q.error}
                  sourceAction={sourceAction}
                  hhHref={hhSource?.href}
                />
              ) : tab === 'application' ? (
                <div className="vacancy-application-form">
                  {hhSource && (
                    <p className="vacancy-editor-hint">
                      Откройте вакансию на HH, войдите в свой аккаунт и выберите резюме на HH. После
                      отправки можно отметить отклик в CRM.
                    </p>
                  )}
                  {hhSource && !v.archived && (
                    <HHApplicationPilot
                      key={v.id + '-' + resume.id}
                      resumeId={resume.id}
                      id={v.id}
                      href={hhSource.href}
                    />
                  )}
                  <CompanyApplications
                    key={v.id}
                    companyName={v.companyName}
                    vacancyId={v.id}
                    sourceAction={sourceAction}
                  />
                </div>
              ) : tab === 'tasks' ? (
                <Tasks companyName={v.companyName} vacancyId={v.id} nav={nav} />
              ) : (
                <>
                  <VacancyInfo v={v} entities={q.data?.entities || []} view={view} nav={nav} />
                  {admin && <RelevancePreview key={v.id} id={v.id} />}
                </>
              )}
            </>
          )}
        </State>
      </div>
    </Drawer>
  );
}
