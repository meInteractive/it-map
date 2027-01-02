# Методы API — Go

Срез исходников: 10.12.2026, `sprint-02`, `3ea7d0b`. Источник: `internal/httpapi/handler.go` и обработчики `internal/httpapi/`. Это реестр Go-маршрутов и основных контрактов, не подтверждение работы каждого маршрута на dev или production. Исторический `docs/user/API.md` сохранён для JS/D1.

## Общий контракт

- Стандартный Go net/http ServeMux. Префикс /api, версии в URL нет; ряд маршрутов условно регистрируется при подключённом сервисе.
- Личные данные выбираются по сессии, административные права проверяются сервером. Для операций записи проверяется Origin; передавайте revision/generation, где предусмотрено контрактом.
- JSON обычно с Cache-Control private, no-store; исключения — файлы, OAuth, 204 и потоки. Типовые коды: 400 ввод, 401 сессия, 403 права/Origin, 404 запись, 405 метод, 409 конфликт, 413 размер, 502 внешний сервис, 503 недоступность. Тело часто содержит error и иногда code. Точные ошибки зависят от handler.
- Неизвестные или неперенесённые маршруты могут вернуть 503 backend_not_migrated. Не повторять автоматически запись с неизвестным результатом.
- Ниже реестр методов и назначения, а не полная OpenAPI-спецификация: JSON всех старых CRUD-методов и фильтров требует отдельной сверки. Примеры не используют реальные данные.

## Авторизация и пользователи

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/health/live` | Жив ли HTTP-процесс |
| GET | `/health/ready` | В данном конструкторе отвечает 503 not_ready |
| POST | `/auth` | Вход, форма логина и пароля |
| GET | `/logout` | Выход |
| GET | `/api/session` | Текущая сессия: name, role, isAdmin |
| GET, POST, PATCH, DELETE | `/api/session/users` | Реестр, создание, изменение пароля и удаление (админ) |
| GET, POST | `/api/session/yandex` | Статус и начало входа/привязки/отвязки Яндекс ID |
| GET, POST | `/api/session/yandex/callback` | Завершение OAuth |

Реестр: JSON login, role, password в зависимости от действия; последнего администратора удалить нельзя. Яндекс ID: GET возвращает enabled и linked; POST принимает форму action=login, bind или unlink. Для bind/unlink нужны сессия и пароль. Telegram-вход выведен из действующего контракта.

## Каталог и CRM

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/api/companies/search`, `/api/agencies/search` | Поиск по имени; агентский search — совместимый алиас |
| GET | `/api/companies/list`, `/api/agencies/list` | Компактный список |
| GET | `/api/companies/map`, `/api/agencies/map` | Проекция для карты |
| GET | `/api/companies/detail`, `/api/agencies/detail` | Карточка по name |
| GET | `/api/companies/{id}`, `/api/agencies/{id}` | Карточка по числовому ID |
| GET, PUT | `/api/crm` | Личная CRM организации |
| PUT | `/api/crm/favorite`, `/api/crm/hidden-company` | Избранное и скрытие |
| GET | `/api/crm/favorites`, `/api/crm/hidden-companies` | Личные списки |
| GET, POST | `/api/hiring-contacts` | Контакты |
| PUT, DELETE | `/api/hiring-contacts/{id}` | Изменение/удаление контакта |
| GET, POST | `/api/channels` | Каналы; создание административное |
| PUT, DELETE | `/api/channels/{id}` | Изменение/удаление канала |

Компактные списки возвращают companies, карточка — company. ID организации не равен месту рейтинга. Личные данные определяются сессией; точные права на запись контактов и CRM проверяются соответствующими обработчиками.

## Вакансии, роли и отклики

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/api/vacancies/list` | Фильтруемый список |
| GET, POST | `/api/vacancies` | Вакансии организации/канала, ручное создание |
| GET, PUT, DELETE | `/api/vacancies/{id}` | Карточка, изменение, удаление/архивирование |
| PUT | `/api/vacancies/{id}/state` | Личное состояние |
| POST | `/api/vacancies/{id}/relevance` | Расчёт релевантности |
| POST | `/api/vacancies/{id}/cover-letter`, `/api/vacancies/{id}/cover-letter/regenerate` | Генерация письма |
| POST | `/api/vacancies/{id}/apply`, `/api/vacancies/{id}/apply/create` | CRM-операция отклика, не доказательство доставки на HH |
| GET, POST | `/api/vacancy-roles` | Чтение и создание ролей |
| PUT, DELETE | `/api/vacancy-roles/{id}` | Изменение и удаление роли |
| GET | `/api/vacancy-roles/roots`, `/api/vacancy-roles/leaves`, `/api/vacancy-roles/{id}/descendants` | Проекции дерева |
| GET | `/api/crm/applications` | Личные отклики |
| GET, POST | `/api/applications` | Отклики организации и создание |
| GET | `/api/applications/create-context` | Контекст формы |
| POST | `/api/applications/create` | Создание |
| GET, PUT, DELETE | `/api/applications/{id}` | Карточка и изменение |
| GET | `/api/applications/export` | Экспорт при подключённом сервисе |

Удаление вакансии может означать архивирование. ИИ-генерация может расходовать бюджет. Операции CRM не означают отправку через HH. Дерево ролей имеет отдельные проверки доступа и связей.

## Задачи и календарь

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET, POST | `/api/tasks` | Личные задачи |
| PUT | `/api/tasks/{id}` | Завершение и перенос при подключённом сервисе |
| GET | `/api/google-calendar/status`, `/api/google-calendar/connect`, `/api/google-calendar/callback` | Статус и OAuth календаря |
| POST | `/api/google-calendar/sync`, `/api/google-calendar/disconnect` | Синхронизация и отключение |

Google Calendar — отдельная интеграция, не вход в IT Map.

## Профиль и промты

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET, PUT | `/api/profile/resume` | Совместимый редактор |
| GET, PUT | `/api/profile/resumes` | Именованные резюме |
| GET, PUT | `/api/profile/portfolio` | Портфолио |
| GET, PUT | `/api/profile/faq` | FAQ |
| GET, PUT | `/api/profile/vacancy-direction` | Направление |
| GET, PUT | `/api/profile/vacancy-preferences` | Пожелания |
| GET | `/api/profile/vacancy-preferences/history` | История/примеры |
| GET | `/api/profile/prompts`, `/api/profile/prompt-models` | Общие промты и модели (админ) |
| PUT | `/api/profile/prompts/{kind}`, `/api/profile/prompt-models/{kind}` | Настройка конкретного промта/модели (админ) |
| GET, PUT | `/api/profile/prompts/relevance-weights` | Правила релевантности (админ) |

Для сохранения передаётся revision (409 при конфликте). Резюме: resumeMd/revision, до 20 000 символов; портфолио: portfolioMd/revision, до 50 000; FAQ: markdown/revision, до 40 000; пожелания: markdown/revision, до 10 000. Именованные резюме: primary, revision, legacyRevision, items с id, name, markdown; GET view=options скрывает текст. Общие kind: cover_letter (30 000), relevance (5 000), hh_questions (20 000), vacancy_role (5 000), vacancy_extraction (10 000). PUT промта: markdown/revision; модели: provider, openAIModel, openRouterModel, reasoningEffort, revision. Лимиты Go требуют совместимой БД.

## Отклики HH и расширение

| Метод | Путь | Назначение |
| --- | --- | --- |
| POST | `/api/vacancies/{id}/hh-command` | Подготовка подтверждённой команды |
| POST | `/api/vacancies/{id}/hh-queue` | Сохранение подтверждённого резюме и письма в очередь |
| GET | `/api/hh-application-queue/schedule` | Предварительный план |
| POST | `/api/hh-application-commands/{commandID}/claim` | Получение права действия |
| POST | `/api/hh-application-commands/{commandID}/browser-result` | Фиксация результата браузера |
| POST | `/api/hh-application-commands/{commandID}/trace` | Техническая диагностика |
| POST | `/api/hh/question-drafts` | Черновики ответов |

Команда: JSON confirmed=true, необязательный retryCommandId; ответ id, vacancyId, hhVacancyId, status, expiresAt. Claim и browser-result принимают hhVacancyId в query, последний также result=clicked, blocked или vacancy_unavailable. Успешное действие возвращает 204; 409 — команда недоступна/использована. Clicked не доказывает доставки. Очередь: confirmed, resumeId, letterMarkdown; сверяет сохранённые данные. План: slots, attemptLimit=50, windowHours=24, intervalSeconds=180, provisional. Это предварительный расчёт, не доказательство автоматической отправки. Trace: ограниченный stage, version и mode; не передавать тексты анкет. Question-drafts: questions — 1–20 строк до 1200 символов; answers содержит index, answer, needsReview. Используются FAQ, основное резюме, портфолио, пожелания; требуется ручная проверка сомнительных ответов.

## Парсер: классификация, полные тексты, импорт

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/api/classification/settings` | Настройки |
| POST | `/api/classification/test` | Ручной тест |
| PUT | `/api/classification/roles/{id}`, `/api/classification/prompts/{id}` | Настройки ролей/промтов |
| GET, POST | `/api/classification/jobs` | Список и создание пакета |
| GET | `/api/classification/jobs/{id}` | Карточка пакета |
| POST | `/api/classification/jobs/{id}/resume` | Возобновление |
| GET | `/api/vacancy-details`, `/api/vacancy-details/{id}` | Диагностика и первичная вакансия |
| GET | `/api/vacancy-details/jobs/{id}` | Пакет текстов |
| POST | `/api/vacancy-details/jobs` | Создание пакета |
| POST | `/api/vacancy-details/jobs/{id}/run`, `/api/vacancy-details/jobs/{id}/resume` | Запуск/возобновление |
| GET | `/api/vacancy-import`, `/api/vacancy-import/history/{id}` | Диагностика и история |
| POST | `/api/vacancy-import/preview`, `/api/vacancy-import/roles/{id}` | Предпросмотр и роли |
| GET | `/api/vacancy-import/batches/{id}` | Пакет |
| POST | `/api/vacancy-import/batches/{id}/confirm`, `/api/vacancy-import/batches/{id}/run` | Подтверждение и исполнение |

Административные операции парсера. Создание пакета и его выполнение различаются. Платные вызовы требуют разрешённых настроек и бюджета.

## HH, Apify, Firecrawl, ИИ

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/api/hh/professional-roles` | Справочник HH |
| GET, PUT | `/api/hh/role-settings` | Соответствие ролей |
| GET, PUT, POST | `/api/hh/keyword-settings` | Фразы и постановка ручного RSS-задания |
| GET, PUT | `/api/apify/settings`, `/api/apify/rotation` | Настройки и ротация |
| GET | `/api/apify/usage`, `/api/apify/hh-sources` | Расход и источники |
| GET, PUT | `/api/apify/hh-source` | Источник по companyId |
| PUT | `/api/firecrawl/sources/{companyId}/hh` | Совместимый маршрут HH |
| PUT | `/api/apify/key` | Ключ |
| POST | `/api/apify/check` | Проверка |
| GET | `/api/firecrawl/settings`, `/api/firecrawl/usage` | Настройки и расход |
| PUT | `/api/firecrawl/key`, `/api/firecrawl/mode` | Ключ и режим |
| POST | `/api/firecrawl/check`, `/api/firecrawl/usage/refresh` | Проверка и обновление |
| GET | `/api/openai`, `/api/openrouter`, `/api/openrouter/logs`, `/api/openrouter/jev` | Настройки, журнал, каталог JEV при подключении |
| PUT | `/api/openai/key`, `/api/openrouter/key` | Ключи |
| POST | `/api/openai/refresh`, `/api/openai/test`, `/api/openrouter/check`, `/api/openrouter/refresh`, `/api/openrouter/test` | Проверки и обновления |

PUT role-settings: generation, roleId, revision, roleIds; PUT keyword-settings: generation, direction, revision, phrases. Пустой список пропускает направление. Сообщение обработчика о лимите указывает 30 фраз по 120 символов; окончательный максимум определяется HHKeywordLimit. POST keyword-settings ставит RSS-задание, 202 не означает завершённый поиск. Настройка источника не запускает Apify. Общий legacy GET /api/firecrawl/sources не зарегистрирован как полноценный Go-маршрут. Ключи не возвращаются открытым текстом.

## Планировщик и статистика

| Метод | Путь | Назначение |
| --- | --- | --- |
| GET | `/api/scheduler` | Сводка |
| PUT | `/api/scheduler/settings` | Настройки |
| GET, POST | `/api/scheduler/run` | Чтение/запуск |
| POST | `/api/scheduler/resume` | Возобновление |
| POST | `/api/scheduler/target-hh`, `/api/scheduler/target-hh/stage`, `/api/scheduler/target-hh/continue` | Адресная обработка |
| POST | `/api/scheduler/probe` | Диагностическая проверка |
| GET | `/api/scheduler/queue`, `/api/scheduler/queue/debug` | Очередь |
| POST | `/api/scheduler/jobs/{id}/retry`, `/api/scheduler/jobs/{id}/cancel` | Повтор/отмена допустимого задания |
| GET | `/api/scheduler/issues`, `/api/scheduler/funnel`, `/api/scheduler/unit-cost`, `/api/scheduler/expense-repeats`, `/api/scheduler/ai-spending/debug` | Проблемы, воронка, расход |
| GET | `/api/scheduler/hh-schedule` | Сроки HH |
| GET | `/api/scheduler/hh-search-statistics` | Сравнение способов |
| POST | `/api/internal/scheduler/tick` | Служебный маршрут, Bearer-авторизация |

HH search statistics: единственный query-параметр days=1, 7 или 30. Ответ roles, keywords, unknown (runs, found, published), overlap. Запуски, уникальные находки и первые публикации — разные величины; overlap — найденные обоими способами HH ID. Чтение не запускает парсер. Повторы и ручные запуски могут изменять очередь и расходовать бюджет.

## Импорт, экспорт, копии и документация

| Метод | Путь | Назначение |
| --- | --- | --- |
| POST | `/api/companies/import`, `/api/companies/recalculate-rating` | Импорт каталога и рейтинг |
| POST | `/api/vacancies/import` | Импорт вакансий |
| GET | `/api/exports/vacancies`, `/api/exports/companies`, `/api/exports/companies-vacancies`, `/api/exports/companies-reviews` | Excel |
| GET, POST | `/api/backup` | JSON v39 и восстановление |
| POST | `/api/backup/validate` | Проверка копии |
| GET | `/api/docs`, `/api/docs/{section}` | Манифест и Markdown |

GET backup поддерживает format=gzip. JSON v39 не равен SQL-копии MariaDB. Restore меняет поколение данных. Документация доступна администратору, download=1 скачивает Markdown; не обращается к бизнес-таблицам.

## Границы проверки

Маршруты сопоставлены с исходниками, эксплуатационная доступность и полный набор запросов/ответов пока не проверены. Старые MCP и D1-экспорты не следует считать действующим Go API. Реальные отклики, платные вызовы и запись не выполнялись.

См. [База данных](DATABASE.md), [Устройство кода](CODE_GUIDE.md), [Импорт и экспорт](TRANSFER_FORMATS.md).
