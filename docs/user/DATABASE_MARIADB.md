# База данных — MariaDB

Срез исходников: 10.12.2026, `sprint-02`, `3ea7d0b`. **Предварительный справочник по коду, baseline и миграциям.** Фактическая структура dev/production не получена: наличие DDL в Git не доказывает его применение. После получения schema-only снимка будет выполнена сверка столбцов, типов, ограничений и миграций.

Исторический `docs/user/DATABASE.md` сохранён для SQLite/D1. Источники этой редакции: `internal/storage/baseline.json`, `db/testdata/empty-schema.sql`, `internal/dbschema/`, `db/migrations/`, SQL-запросы Go.

## Архитектура хранения

Go API и отдельный worker работают с MariaDB через database/sql и mysql-драйвер (build tag mariadb). Доверенная исходная схема рассчитана на MariaDB 10.11+. InnoDB, utf8mb4; исходная collation столбцов utf8mb4_nopad_bin, соединения utf8mb4_bin. Типы преобразованы из SQLite: INTEGER → BIGINT, REAL → DOUBLE, TEXT преимущественно LONGTEXT. Время неоднородно: BIGINT и строки в исходной схеме, DATETIME(3) в новых таблицах HH. Единицы сверяются с конкретным контрактом.

| Группа | Основные связи |
| --- | --- |
| Каталог | app_catalog хранит JSON; company_identity и agency_identity — постоянные ID, rank не ID. |
| CRM | company_crm — узел организации; company_user_state — личные признаки; company_applications и company_tasks могут ссылаться на вакансию; история отклика хранится отдельно. |
| Вакансии | company_vacancies — публикации; vacancy_role_assignments связывает их с vacancy_roles; company_vacancy_user_state — личные признаки. |
| Парсер | vacancy_candidates — первичные записи; identity, классификация, сырой текст, извлечение и публикация разделены. |
| Очередь и расходы | scheduler_jobs, scheduler_runs, scheduler_attempts; leases, журналы провайдеров и app_runtime_generation для fencing. |
| Профили | user_profiles — личные тексты и метаданные, system_prompts и prompt_model_settings — общие настройки. auth_users — отдельный реестр. |

Пользовательские данные изолирует сервер по сессии. Именованные резюме используют user_profiles с ключами пользователя, resumes:, resume2:, resume3:. Портфолио разбито на части с общей редакцией; FAQ — faq:; привязка отклика к резюме — application-resume:. Это внутренние ключи, не имена SQL-таблиц. Лимиты Go: резюме 20 000, портфолио 50 000, FAQ 40 000, пожелания 10 000. Промты: cover_letter 30 000, relevance 5 000, hh_questions 20 000, vacancy_role 5 000, vacancy_extraction 10 000. Фактические CHECK требуют сверки.

## Миграции после исходного baseline

| Файл | Назначение |
| --- | --- |
| `2026-11-24-backfill-application-resume.sql` | Привязка старых откликов к резюме через user_profiles. |
| `2026-12-02-apify-key-rotation.sql` | Ротация Apify. |
| `2026-12-02-telegram-login.sql` | Исторический вход Telegram. |
| `2026-12-02-user-directory.sql` | Реестр и аудит аккаунтов. |
| `2026-12-03-retire-telegram-login.sql` | Удаление четырёх Telegram-таблиц и двух временных колонок auth_users. |
| `2026-12-03-yandex-login.sql` | Яндекс ID. |
| `2026-12-04-user-password-audit.sql` | Добавляет password_set в enum аудита. |
| `2026-12-05-hh-application-commands.sql` | Команды откликов. |
| `2026-12-06-hh-application-queue.sql` | Очередь готовых откликов. |
| `2026-12-06-hh-question-settings.sql` | Добавляет kind hh_questions. |
| `2026-12-07-hh-keyword-active-scans.sql` | Разделяет активные HH-задания по режиму/направлению. |
| `2026-12-07-hh-question-text-limits.sql` | Лимиты FAQ и hh_questions. |
| `2026-12-07-vacancy-fallback-roles.sql` | Резервные дочерние роли. |
| `2026-12-08-cover-letter-prompt-limit.sql` | Лимит cover_letter 30 000. |
| `2026-12-08-hh-manual-application-limit.sql` | Удаление триггера лимита 10 откликов на компанию. |

Это перечень файлов, а не журнал исполнения. Миграции данных не подтверждают физическую схему.

## Новые таблицы по миграциям

Определения колонок из CREATE TABLE; учтено удаление временных полей Telegram. Не подтверждено, что они применены. Точные индексы и FK будут дополнены по live-схеме.

### apify_rotation_keys

- `slot TINYINT UNSIGNED PRIMARY KEY CHECK (slot BETWEEN 1 AND 5)`
- `key_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE`
- `encrypted VARCHAR(2048) NOT NULL`
- `suffix CHAR(4) CHARACTER SET ascii NOT NULL`
- `name VARCHAR(100) NOT NULL`
- `rotation_day TINYINT UNSIGNED NOT NULL CHECK (rotation_day BETWEEN 1 AND 31)`
- `blocked_until BIGINT NOT NULL DEFAULT 0`
- `account_json TEXT NOT NULL`

### apify_rotation_legacy

- `profile ENUM('free','starter') PRIMARY KEY`
- `name VARCHAR(100) NOT NULL`
- `rotation_day TINYINT UNSIGNED NOT NULL CHECK (rotation_day BETWEEN 1 AND 31)`
- `credential_version CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `blocked_until BIGINT NOT NULL DEFAULT 0`

### auth_user_admin_lock

- `id TINYINT PRIMARY KEY`
- `initialized BOOLEAN NOT NULL DEFAULT FALSE`

### auth_users

- `login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY`
- `name VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `role ENUM('admin','user') NOT NULL`
- `password_hash VARBINARY(64) NOT NULL`
- `active BOOLEAN NOT NULL DEFAULT TRUE`

### auth_user_audit

- `id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY`
- `actor VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `target VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `action ENUM('create','delete','phone_propose','phone_reset') NOT NULL` — последующая миграция добавляет password_set.
- `created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)`

### yandex_login_links

- `login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY`
- `subject VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE`

### yandex_login_attempts

- `state_hash BINARY(32) PRIMARY KEY`
- `verifier CHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `session_hash BINARY(32) NOT NULL`
- `expires_at BIGINT NOT NULL`

### yandex_login_sessions

- `token_hash BINARY(32) PRIMARY KEY`
- `login VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `expires_at BIGINT NOT NULL`

### hh_application_commands

- `id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY`
- `user_name VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL`
- `vacancy_id BIGINT NOT NULL`
- `hh_vacancy_id VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'prepared'`
- `confirmed_at DATETIME(3) NOT NULL`
- `expires_at DATETIME(3) NOT NULL`

### hh_application_queue

- `id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY`
- `user_name VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_nopad_bin NOT NULL`
- `hh_vacancy_id VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `vacancy_id BIGINT NOT NULL`
- `resume_selection INT NOT NULL`
- `resume_revision BIGINT NOT NULL`
- `input_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL`
- `letter_markdown MEDIUMTEXT NOT NULL`
- `status VARCHAR(24) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'waiting_browser'`
- `created_at DATETIME(3) NOT NULL DEFAULT UTC_TIMESTAMP(3)`

Команды HH и очередь имеют уникальность пользователь + внешний ID вакансии HH. Очередь индексирует status, created_at, id; хранит выбранное резюме, его редакцию, хеш и письмо. Статус команды не подтверждает доставку работодателю. Реестр содержит хеш пароля, роль; OAuth и ключи не публикуются.

## Изменения существующих таблиц

- scheduler_jobs: виртуальная невидимая колонка _d1_active_scan в миграции 07.12 разделяет активные задания: 1 — обычное, 2/3 — два направления фраз HH, NULL — неактивное.
- system_prompts и prompt_model_settings: hh_questions в CHECK kind. Ограничения длины system_prompts расширены отдельными миграциями.
- user_profiles: CHECK 40 000 для faq:, 20 000 для обычной строки; портфолио хранится частями.
- company_applications: предусмотрено удаление триггера company_applications_max_10; старый baseline ещё содержит его.

## Справочник исходных таблиц

Все 72 таблиц исходного MariaDB baseline. Типы из `internal/storage/baseline.json`, **не итоговый SHOW CREATE TABLE**. Без длины, NULL, DEFAULT, индексов, FK и выражений; изменения выше имеют приоритет в реконструкции. Порядок — алфавитный.

### __appgarden_migrations

| Колонка | Тип baseline |
| --- | --- |
| applied_at | longtext |
| id | bigint |
| name | longtext |

### agency_identity

| Колонка | Тип baseline |
| --- | --- |
| agency_name | longtext |
| id | bigint |

### apify_account_usage

| Колонка | Тип baseline |
| --- | --- |
| account_id | longtext |
| id | varchar |
| period_end | longtext |
| period_start | longtext |
| provider_used_usd | double |
| updated_at | bigint |

### apify_runs

| Колонка | Тип baseline |
| --- | --- |
| account_id | longtext |
| charged_usd | double |
| created_at | bigint |
| dataset_id | longtext |
| error_code | longtext |
| generation | longtext |
| id | varchar |
| key_hash | longtext |
| operation_key | longtext |
| period_end | longtext |
| period_start | longtext |
| profile | longtext |
| reserved_usd | double |
| run_id | longtext |
| state | longtext |
| updated_at | bigint |

### apify_settings

| Колонка | Тип baseline |
| --- | --- |
| enabled | bigint |
| free_account_json | longtext |
| free_error | longtext |
| free_key_encrypted | longtext |
| free_key_suffix | longtext |
| id | bigint |
| paid_allowed | bigint |
| revision | bigint |
| starter_account_json | longtext |
| starter_error | longtext |
| starter_key_encrypted | longtext |
| starter_key_suffix | longtext |

### app_catalog

| Колонка | Тип baseline |
| --- | --- |
| data_json | longtext |
| id | bigint |
| updated_at | longtext |

### app_runtime_generation

| Колонка | Тип baseline |
| --- | --- |
| generation | longtext |
| id | bigint |
| updated_at | longtext |

### application_creation_receipts

| Колонка | Тип baseline |
| --- | --- |
| created_application_id | bigint |
| created_at | longtext |
| generation | longtext |
| idempotency_key | varchar |
| request_hash | longtext |
| user_name | varchar |

### company_application_status_history

| Колонка | Тип baseline |
| --- | --- |
| application_id | bigint |
| changed_at | longtext |
| from_status | longtext |
| id | bigint |
| to_status | longtext |

### company_applications

| Колонка | Тип baseline |
| --- | --- |
| application_sources | longtext |
| comment_md | longtext |
| company_name | varchar |
| created_at | longtext |
| id | bigint |
| recruiter_contact_type | longtext |
| recruiter_email | longtext |
| recruiter_name | longtext |
| recruiter_phone | longtext |
| status | longtext |
| updated_at | longtext |
| user_name | longtext |
| vacancy_id | bigint |

### company_crm

| Колонка | Тип baseline |
| --- | --- |
| comment_md | longtext |
| company_name | varchar |
| favorite | bigint |
| status | longtext |
| updated_at | longtext |

### company_identity

| Колонка | Тип baseline |
| --- | --- |
| company_name | longtext |
| id | bigint |

### company_status_history

| Колонка | Тип baseline |
| --- | --- |
| changed_at | longtext |
| company_name | varchar |
| from_status | longtext |
| id | bigint |
| to_status | longtext |
| user_name | longtext |

### company_tasks

| Колонка | Тип baseline |
| --- | --- |
| company_name | varchar |
| completed | bigint |
| completed_at | longtext |
| created_at | longtext |
| due_at | longtext |
| google_event_html_link | longtext |
| google_event_id | longtext |
| google_sync_error | longtext |
| google_sync_status | longtext |
| id | bigint |
| note | longtext |
| type | longtext |
| user_name | longtext |
| vacancy_id | bigint |

### company_user_state

| Колонка | Тип baseline |
| --- | --- |
| comment_md | longtext |
| company_name | varchar |
| favorite | bigint |
| hidden | bigint |
| status | longtext |
| updated_at | longtext |
| user_name | longtext |

### company_vacancies

| Колонка | Тип baseline |
| --- | --- |
| application_status | longtext |
| archived | bigint |
| company_name | varchar |
| cover_letter_md | longtext |
| cover_letter_subject | longtext |
| created_at | longtext |
| description_md | longtext |
| entity_type | longtext |
| id | bigint |
| last_checked_at | longtext |
| level | longtext |
| loaded_at | longtext |
| published_at | longtext |
| real_company_name | longtext |
| relevance | bigint |
| role | longtext |
| salary_from | bigint |
| salary_to | bigint |
| title | longtext |
| updated_at | longtext |
| url | longtext |

### company_vacancy_state

| Колонка | Тип baseline |
| --- | --- |
| company_name | varchar |
| initialized_at | longtext |

### company_vacancy_user_state

| Колонка | Тип baseline |
| --- | --- |
| favorite | bigint |
| hidden | bigint |
| relevance | bigint |
| updated_at | longtext |
| user_name | longtext |
| vacancy_id | bigint |

### cover_letter_generation_leases

| Колонка | Тип baseline |
| --- | --- |
| expires_at | bigint |
| generation | longtext |
| input_hash | longtext |
| owner_token | longtext |
| user_name | varchar |
| vacancy_id | bigint |

### firecrawl_request_lease

| Колонка | Тип baseline |
| --- | --- |
| expires_at | bigint |
| generation | longtext |
| id | bigint |
| owner_token | longtext |

### firecrawl_settings

| Колонка | Тип baseline |
| --- | --- |
| checked_at | longtext |
| concurrency | bigint |
| connection_status | longtext |
| enabled | bigint |
| enhanced_allowed | bigint |
| favorites_only | bigint |
| free_key_hash | longtext |
| free_usage_json | longtext |
| hobby_checked_at | longtext |
| hobby_connection_status | longtext |
| hobby_key_encrypted | longtext |
| hobby_key_hash | longtext |
| hobby_key_suffix | longtext |
| hobby_last_error | longtext |
| hobby_usage_json | longtext |
| id | bigint |
| key_encrypted | longtext |
| key_suffix | longtext |
| last_error | longtext |
| max_pages | bigint |
| mode | longtext |
| proxy | longtext |
| revision | bigint |
| scheduler_json | longtext |
| timeout_ms | bigint |

### firecrawl_usage_events

| Колонка | Тип baseline |
| --- | --- |
| active_until | bigint |
| charged_credits | double |
| error_code | longtext |
| finished_at | bigint |
| generation | longtext |
| id | varchar |
| key_hash | longtext |
| operation | longtext |
| outcome | longtext |
| period_end | longtext |
| period_start | longtext |
| profile | longtext |
| provider_status | bigint |
| reserved_credits | bigint |
| started_at | bigint |

### firecrawl_usage_periods

| Колонка | Тип baseline |
| --- | --- |
| checked_at | bigint |
| key_hash | varchar |
| period_end | varchar |
| period_start | varchar |
| plan_credits | bigint |
| provider_used_high | bigint |
| remaining_credits | bigint |

### google_calendar_connection

| Колонка | Тип baseline |
| --- | --- |
| account_email | longtext |
| calendar_id | longtext |
| connected_at | longtext |
| id | bigint |
| refresh_token_encrypted | longtext |
| updated_at | longtext |

### google_calendar_user_connection

| Колонка | Тип baseline |
| --- | --- |
| account_email | longtext |
| calendar_id | longtext |
| connected_at | longtext |
| refresh_token_encrypted | longtext |
| updated_at | longtext |
| user_name | varchar |

### hiring_contacts

| Колонка | Тип baseline |
| --- | --- |
| company_name | varchar |
| created_at | longtext |
| email | longtext |
| facebook_url | longtext |
| full_name | longtext |
| id | bigint |
| linkedin_url | longtext |
| phone | longtext |
| position | bigint |
| setka_url | longtext |
| specialization | longtext |
| telegram | longtext |
| updated_at | longtext |

### openai_settings

| Колонка | Тип baseline |
| --- | --- |
| id | bigint |
| key_encrypted | longtext |
| key_suffix | longtext |
| revision | bigint |
| updated_at | longtext |

### openrouter_ai_logs

| Колонка | Тип baseline |
| --- | --- |
| actual_model | longtext |
| created_at | longtext |
| error_code | longtext |
| fallback_used | bigint |
| id | bigint |
| requested_primary_model | longtext |
| success | bigint |
| task | longtext |

### openrouter_model_metrics

| Колонка | Тип baseline |
| --- | --- |
| failure_count | bigint |
| last_duration_ms | bigint |
| last_failure_at | longtext |
| last_failure_duration_ms | bigint |
| last_success_at | longtext |
| model_id | varchar |
| success_count | bigint |
| total_duration_ms | bigint |

### openrouter_settings

| Колонка | Тип baseline |
| --- | --- |
| cache_json | longtext |
| connection_status | longtext |
| id | bigint |
| key_encrypted | longtext |
| key_suffix | longtext |
| last_error | longtext |
| last_used_at | longtext |
| last_used_model | longtext |
| models_synced_at | longtext |
| primary_model_id | longtext |
| revision | bigint |

### parser_candidate_intakes

| Колонка | Тип baseline |
| --- | --- |
| candidate_token | varchar |
| parser | longtext |
| received_at | longtext |
| source_id | longtext |

### parser_error_daily

| Колонка | Тип baseline |
| --- | --- |
| day | varchar |
| first_sample_at | bigint |
| last_sample_at | bigint |
| owner_name | varchar |
| p1_peak | bigint |
| p2_peak | bigint |

### prompt_model_settings

| Колонка | Тип baseline |
| --- | --- |
| kind | varchar |
| openai_model | longtext |
| openrouter_model | longtext |
| provider | longtext |
| reasoning_effort | longtext |
| revision | bigint |
| updated_at | longtext |

### scheduler_attempts

| Колонка | Тип baseline |
| --- | --- |
| company_id | bigint |
| cost_usd | double |
| credits | double |
| finished_at | bigint |
| id | varchar |
| job_id | longtext |
| message | longtext |
| model | longtext |
| provider | longtext |
| reason_code | longtext |
| reserved_usd | double |
| result_json | longtext |
| run_id | longtext |
| source_id | longtext |
| started_at | bigint |
| status | longtext |
| type | longtext |

### scheduler_jobs

| Колонка | Тип baseline |
| --- | --- |
| _d1_active_scan | * |
| agency_id | bigint |
| attempts | bigint |
| candidate_id | bigint |
| company_id | bigint |
| completed_at | bigint |
| created_at | bigint |
| dedupe_key | longtext |
| generation | longtext |
| id | varchar |
| last_error | longtext |
| locked_by | longtext |
| locked_until | bigint |
| max_attempts | bigint |
| payload | longtext |
| priority | bigint |
| reason_code | longtext |
| run_after | bigint |
| source_id | longtext |
| status | longtext |
| type | longtext |
| updated_at | bigint |

### scheduler_runs

| Колонка | Тип baseline |
| --- | --- |
| cursor_id | bigint |
| errors | bigint |
| finished_at | bigint |
| generation | longtext |
| id | varchar |
| lease_until | bigint |
| processed | bigint |
| ready | bigint |
| reason | longtext |
| remaining | bigint |
| started_at | bigint |
| status | longtext |
| succeeded | bigint |
| trigger | longtext |

### system_prompts

| Колонка | Тип baseline |
| --- | --- |
| kind | varchar |
| markdown | longtext |
| revision | bigint |
| updated_at | longtext |

### telegram_channels

| Колонка | Тип baseline |
| --- | --- |
| comment | longtext |
| created_at | longtext |
| id | bigint |
| last_successful_check_at | longtext |
| name | longtext |
| normalized_username | longtext |
| updated_at | longtext |
| url | longtext |
| username | longtext |

### user_profiles

| Колонка | Тип baseline |
| --- | --- |
| resume_md | longtext |
| revision | bigint |
| updated_at | longtext |
| user_name | varchar |

### vacancy_audit_runs

| Колонка | Тип baseline |
| --- | --- |
| completed_at | longtext |
| deleted_count | bigint |
| publication_date_update_count | bigint |
| run_id | varchar |

### vacancy_candidate_classification_leases

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| expires_at | bigint |
| generation | longtext |
| owner_token | longtext |

### vacancy_candidate_identities

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| identity_key | varchar |

### vacancy_candidates

| Колонка | Тип baseline |
| --- | --- |
| acquisition_method | longtext |
| agency_id | bigint |
| canonical_url | longtext |
| company_id | bigint |
| company_name_raw | longtext |
| created_at | longtext |
| creation_token | longtext |
| external_job_id | longtext |
| first_seen_at | longtext |
| id | bigint |
| import_key | longtext |
| last_seen_at | longtext |
| main_vacancy_id | bigint |
| source_id | longtext |
| source_namespace | longtext |
| source_url | longtext |
| title_hash | longtext |
| title_raw | longtext |
| title_revision | bigint |
| title_updated_at | longtext |
| updated_at | longtext |
| vacancy_url | longtext |

### vacancy_classification_attempts

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| classified_at | longtext |
| cost_usd | double |
| duration_ms | bigint |
| errors_json | longtext |
| id | varchar |
| model_id | longtext |
| model_key | longtext |
| outcome | longtext |
| requested_roles_json | longtext |
| title_hash | longtext |
| title_raw | longtext |
| title_revision | bigint |

### vacancy_classification_jobs

| Колонка | Тип baseline |
| --- | --- |
| created_at | bigint |
| duration_ms | bigint |
| generation | longtext |
| id | varchar |
| items_json | longtext |
| lease_until | bigint |
| owner_token | longtext |
| reason | longtext |
| request_key | longtext |
| state | longtext |
| updated_at | bigint |

### vacancy_classification_slots

| Колонка | Тип baseline |
| --- | --- |
| expires_at | bigint |
| generation | longtext |
| owner_token | longtext |
| slot | bigint |

### vacancy_classifications

| Колонка | Тип baseline |
| --- | --- |
| attempt_id | varchar |
| candidate_id | bigint |
| classified_at | longtext |
| decision | longtext |
| id | bigint |
| model_id | longtext |
| model_key | longtext |
| prompt_revision | bigint |
| prompt_version | longtext |
| root_role_id | bigint |
| root_role_name | longtext |
| title_hash | longtext |
| title_revision | bigint |

### vacancy_content_fetches

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| credits | double |
| duration_ms | bigint |
| error_code | longtext |
| final_url | longtext |
| firecrawl_mode | longtext |
| id | varchar |
| message | longtext |
| snapshot_id | varchar |
| source_url | longtext |
| started_at | bigint |
| status | longtext |

### vacancy_cover_letters

| Колонка | Тип baseline |
| --- | --- |
| created_at | longtext |
| markdown | longtext |
| override_shared | bigint |
| revision | bigint |
| subject | longtext |
| user_name | longtext |
| vacancy_id | bigint |

### vacancy_detail_jobs

| Колонка | Тип baseline |
| --- | --- |
| created_at | bigint |
| duration_ms | bigint |
| generation | longtext |
| id | varchar |
| items_json | longtext |
| lease_until | bigint |
| owner_token | longtext |
| reason | longtext |
| request_key | longtext |
| state | longtext |
| updated_at | bigint |

### vacancy_detail_leases

| Колонка | Тип baseline |
| --- | --- |
| expires_at | bigint |
| generation | longtext |
| lease_key | varchar |
| owner_token | longtext |

### vacancy_detail_settings

| Колонка | Тип baseline |
| --- | --- |
| id | bigint |
| markdown | longtext |
| model_revision | bigint |
| openai_model | longtext |
| prompt_revision | bigint |
| provider | longtext |
| reasoning_effort | longtext |
| updated_at | longtext |

### vacancy_discovery_runs

| Колонка | Тип baseline |
| --- | --- |
| agency_id | bigint |
| company_id | bigint |
| created_at | bigint |
| expires_at | bigint |
| generation | longtext |
| id | varchar |
| result_json | longtext |
| settings_revision | bigint |
| source_id | longtext |
| source_revision | bigint |
| source_url | longtext |
| user_name | longtext |

### vacancy_employer_guesses

| Колонка | Тип baseline |
| --- | --- |
| agency_vacancy_id | bigint |
| created_at | longtext |
| employer_name | longtext |
| external_vacancy_url | longtext |
| id | bigint |
| linked_company_name | varchar |
| matched_vacancy_id | bigint |
| position | bigint |
| updated_at | longtext |

### vacancy_extractions

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| config_hash | longtext |
| cost_usd | double |
| diagnostics | longtext |
| duration_ms | bigint |
| error_code | longtext |
| extracted_data | longtext |
| id | varchar |
| input_tokens | bigint |
| model_id | longtext |
| output_tokens | bigint |
| processed_at | longtext |
| prompt_version | longtext |
| provider | longtext |
| schema_version | bigint |
| snapshot_id | varchar |
| status | longtext |

### vacancy_import_batches

| Колонка | Тип baseline |
| --- | --- |
| created_at | longtext |
| generation | longtext |
| id | varchar |
| items_json | longtext |
| request_key | longtext |
| state | longtext |

### vacancy_import_operations

| Колонка | Тип baseline |
| --- | --- |
| action | longtext |
| batch_id | longtext |
| candidate_id | bigint |
| changes_json | longtext |
| error_code | longtext |
| id | varchar |
| input_hash | longtext |
| message | longtext |
| processed_at | longtext |
| status | longtext |
| vacancy_id | bigint |

### vacancy_import_write_context

| Колонка | Тип baseline |
| --- | --- |
| generation | longtext |
| owner_token | longtext |
| vacancy_id | bigint |

### vacancy_parser_fields

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| field | varchar |
| manual | bigint |
| vacancy_id | bigint |
| value_json | longtext |

### vacancy_parser_roles

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| role_id | bigint |
| vacancy_id | bigint |

### vacancy_publication_keys

| Колонка | Тип baseline |
| --- | --- |
| identity_key | varchar |
| vacancy_id | bigint |

### vacancy_publication_sources

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| canonical_url | longtext |
| external_job_id | longtext |
| extraction_id | varchar |
| source_namespace | longtext |
| updated_at | longtext |
| url | longtext |
| vacancy_id | bigint |

### vacancy_raw_snapshot_parts

| Колонка | Тип baseline |
| --- | --- |
| markdown_raw | longtext |
| part_index | bigint |
| snapshot_id | varchar |

### vacancy_raw_snapshots

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| content_hash | longtext |
| content_status | longtext |
| created_at | longtext |
| diagnostics | longtext |
| fetched_at | longtext |
| final_url | longtext |
| firecrawl_credits | double |
| firecrawl_mode | longtext |
| id | varchar |
| markdown_raw | longtext |
| source_url | longtext |

### vacancy_relevance_profile_state

| Колонка | Тип baseline |
| --- | --- |
| applied_at | longtext |
| profile_version | longtext |
| user_name | varchar |

### vacancy_role_assignments

| Колонка | Тип baseline |
| --- | --- |
| role_id | bigint |
| vacancy_id | bigint |

### vacancy_role_classification

| Колонка | Тип baseline |
| --- | --- |
| markdown | longtext |
| parsing_enabled | bigint |
| revision | bigint |
| role_id | bigint |
| updated_at | longtext |

### vacancy_role_results

| Колонка | Тип baseline |
| --- | --- |
| candidate_id | bigint |
| config_hash | longtext |
| cost_usd | double |
| duration_ms | bigint |
| error_code | longtext |
| id | varchar |
| input_hash | longtext |
| input_tokens | bigint |
| message | longtext |
| model_id | longtext |
| output_tokens | bigint |
| processed_at | longtext |
| prompt_version | longtext |
| provider | longtext |
| role_ids | longtext |
| snapshot_id | varchar |
| status | longtext |
| tree_hash | longtext |

### vacancy_role_settings

| Колонка | Тип baseline |
| --- | --- |
| id | bigint |
| markdown | longtext |
| model_revision | bigint |
| openai_model | longtext |
| openrouter_model | longtext |
| prompt_revision | bigint |
| provider | longtext |
| reasoning_effort | longtext |
| updated_at | longtext |

### vacancy_roles

| Колонка | Тип baseline |
| --- | --- |
| _d1_ascii_nocase_name | * |
| created_at | longtext |
| id | bigint |
| name | longtext |
| parent_id | bigint |
| sort_order | bigint |
| stable_key | longtext |
| updated_at | longtext |

### vacancy_source_parsing

| Колонка | Тип baseline |
| --- | --- |
| agency_id | bigint |
| auto_enabled | bigint |
| company_id | bigint |
| config_json | longtext |
| enabled | bigint |
| interval_days | bigint |
| last_attempt_at | bigint |
| last_error | longtext |
| last_result | longtext |
| last_success_at | longtext |
| method | longtext |
| next_run_at | bigint |
| revision | bigint |
| source_id | longtext |
| source_url | longtext |

### vacancy_telegram_sources

| Колонка | Тип baseline |
| --- | --- |
| channel_id | bigint |
| created_at | longtext |
| id | bigint |
| message_url | longtext |
| telegram_contact | longtext |
| updated_at | longtext |
| vacancy_id | bigint |

## Служебные схемы и эксплуатация

В internal/dbschema есть отдельные метаданные go_consumer_control, go_consumer_schema_version и go_hh_attempt_bindings. Они не доказывают применение соответствующего DDL. schema-init создаёт доверенные недостающие объекты в пустой/пустой частичной базе; не является обычной автоматической миграцией рабочей БД. JSON backup v39 — формат переноса приложения, не полный SQL-снимок. Состав резервирования новых таблиц и операционных журналов требует отдельной сверки.

## Окончательная сверка

Нужен schema-only экспорт MariaDB: определения таблиц, индексы, FK, CHECK, триггеры и при наличии обезличенный журнал миграций. Данные кандидатов, пароли, токены и письма не требуются. Никакие DDL и восстановление не выполнялись.

См. [Методы API](API.md), [Импорт и экспорт](TRANSFER_FORMATS.md).
