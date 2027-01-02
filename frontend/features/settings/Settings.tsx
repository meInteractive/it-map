import { HHExtensionCheck } from './HHExtensionCheck';
import { ParsingSettings } from './Classification';
import { lazy, Suspense } from 'react';
import type { Session } from '../../../shared/contracts';
import { Heading, ActionForm } from '../../components/Common';
import { CalendarCard } from '../tasks/Tasks';
import { VacancyDirectionSetting } from './VacancyDirectionSetting';
import { YandexProfile } from '../../components/YandexLogin';
import { Resume, Prompts } from './Profile';
import { ExportCard, ImportCard, BackupRestore } from './Transfer';
import { exportHelp, TransferFormatHelp } from './TransferHelp';
import { mutate } from '../../api/client';
import { settingsSections } from './sections';
import { confirmNavigation } from '../../hooks/useDirty';
const AIProviders = lazy(() => import('./AIProviders')),
  Documentation = lazy(() => import('./Documentation')),
  Roles = lazy(() => import('./Roles')),
  Users = lazy(() => import('./Users'));
export default function Settings({
  user,
  tab = 'general',
  onTabChange,
}: {
  user: Session;
  tab?: string;
  onTabChange?: (tab: string) => void;
}) {
  const tabs = settingsSections(user.isAdmin, user.canManageUsers);
  const selected = tabs.find(([key]) => key === tab) || tabs[0];
  tab = selected[0];
  return (
    <div className="settings-shell">
      <Heading
        title={'Настройки · ' + selected[1]}
        subtitle="Аккаунт, интеграции и параметры приложения"
      />
      <div
        role="region"
        aria-label={selected[1]}
        id={
          'settings' +
          ({
            general: 'General',
            resume: 'Resume',
            roles: 'Roles',
            prompts: 'Prompts',
            parsing: 'Parsing',
            ai: 'Ai',
            docs: 'Docs',
            users: 'Users',
          }[tab] || 'General') +
          'Panel'
        }
      >
        <Suspense fallback={<div className="empty">Загрузка…</div>}>
          {tab === 'resume' ? (
            <Resume />
          ) : tab === 'roles' && user.isAdmin ? (
            <Roles />
          ) : tab === 'prompts' && user.isAdmin ? (
            <Prompts />
          ) : tab === 'users' && user.isAdmin && user.canManageUsers ? (
            <Users />
          ) : tab === 'parsing' && user.isAdmin ? (
            <ParsingSettings onNavigate={onTabChange} />
          ) : tab === 'ai' && user.isAdmin ? (
            <AIProviders />
          ) : tab === 'docs' && user.isAdmin ? (
            <Documentation />
          ) : (
            <div className="settings-grid">
              <div className="settings-group-heading">
                <h2>Аккаунт</h2>
                <p>Текущий пользователь и управление сеансом.</p>
              </div>
              <article className="settings-card account-settings-card">
                <h2>{user.name}</h2>
                <p>
                  Роль: <b>{user.isAdmin ? 'Администратор' : 'Пользователь'}</b>
                </p>
                <VacancyDirectionSetting />
                <YandexProfile />
                <div className="settings-actions">
                  <a
                    className="settings-button secondary"
                    href="/logout"
                    onClick={(e) => {
                      if (!confirmNavigation()) e.preventDefault();
                    }}
                  >
                    Выйти из аккаунта
                  </a>
                </div>
              </article>
              <div className="settings-group-heading">
                <h2>Интеграции</h2>
                <p>Подключения к внешним сервисам для задач и напоминаний.</p>
              </div>
              <CalendarCard />
              <HHExtensionCheck />
              <article className="settings-card">
                <h2>Отклики на HH</h2>
                <p>
                  Для проверки входа откройте «Мои отклики» на HH в этом браузере. Вход и выбор
                  резюме для отправки выполняются на HH.
                </p>
                <div className="settings-actions">
                  <a
                    className="settings-button secondary"
                    href="https://hh.ru/applicant/negotiations"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    Открыть мои отклики на HH
                  </a>
                </div>
              </article>
              {user.isAdmin && (
                <>
                  <div className="settings-group-heading">
                    <h2>Компании</h2>
                    <p>Импорт и экспорт каталога работодателей.</p>
                  </div>
                  <ExportCard
                    title="Источники вакансий"
                    description={exportHelp.vacancySources}
                    url="/api/exports/companies-vacancies"
                    unranked
                  />
                  <ExportCard
                    title="Источники отзывов"
                    description={exportHelp.reviewSources}
                    url="/api/exports/companies-reviews"
                  />
                  <ImportCard />
                  <ExportCard
                    title="Экспорт компаний"
                    description={exportHelp.companies}
                    url="/api/exports/companies"
                  />
                  <article className="settings-card">
                    <h2>Пересчитать рейтинг</h2>
                    <p>
                      Пересчитывает компании по текущей формуле и агентства с полным набором из
                      восьми оценок. При импорте компаний рейтинг рассчитывается автоматически; для
                      агентств используйте эту кнопку.
                    </p>
                    <ActionForm
                      onSubmit={async () => {
                        await mutate('/api/companies/recalculate-rating', 'POST');
                      }}
                    >
                      {(busy) => (
                        <button className="settings-button" disabled={busy} type="submit">
                          Пересчитать рейтинг
                        </button>
                      )}
                    </ActionForm>
                  </article>
                  <TransferFormatHelp />
                  <div className="settings-group-heading">
                    <h2>Вакансии</h2>
                    <p>Обмен сохранёнными вакансиями в формате Excel.</p>
                  </div>
                  <ImportCard vacancies />
                  <ExportCard
                    title="Экспорт вакансий"
                    description={exportHelp.vacancies}
                    url="/api/exports/vacancies"
                  />
                  <TransferFormatHelp vacancies />
                  <div className="settings-group-heading">
                    <h2>Резервное копирование</h2>
                    <p>Полный бэкап данных приложения в JSON.</p>
                  </div>
                  <ExportCard
                    title="Скачать бэкап"
                    description={exportHelp.backup}
                    url="/api/backup"
                    backup
                  />
                  <BackupRestore />
                  <div className="settings-note">
                    Храните бэкап в защищённом месте: он содержит личные данные и зашифрованные
                    подключения. Для подключений на другом сервере потребуются прежние ключи
                    шифрования либо повторное подключение.
                  </div>
                </>
              )}
            </div>
          )}
        </Suspense>
      </div>
    </div>
  );
}
