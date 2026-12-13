-- После миграции application-resumes. У старых команд нет номера резюме.
ALTER TABLE hh_application_commands
  ADD COLUMN IF NOT EXISTS resume_id TINYINT NOT NULL DEFAULT 1 CHECK (resume_id BETWEEN 1 AND 3),
  ADD UNIQUE INDEX IF NOT EXISTS hh_application_user_vacancy_resume (user_name,hh_vacancy_id,resume_id),
  DROP INDEX IF EXISTS hh_application_user_vacancy;
